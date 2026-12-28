package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func ptr[T any](value T) *T { return &value }

func tradeWrite(boardUid, categoryUid, userUid uint, title string, trade models.TradeCommonItem) models.TradeWriteParam {
	if trade.Currency == "" {
		trade.Currency = "KRW"
	}
	return models.TradeWriteParam{TradeCommonItem: trade, EditorWriteParam: models.EditorWriteParam{
		Context: context.Background(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: userUid, Title: title, Content: `<p><img src="/upload/x.webp"></p>`,
	}}
}

func TestTradeListFilterMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET row_count = 2 WHERE uid = ?", boardUid)
	seller := testdb.User(t, db, prefix, "seller", 1, 1)
	other := testdb.User(t, db, prefix, "other", 1, 1)
	write := func(title string, secret bool, trade models.TradeCommonItem) uint {
		param := tradeWrite(boardUid, categoryUid, seller, title, trade)
		param.IsSecret = secret
		result, err := service.Trade.WriteTradePost(param)
		if err != nil {
			t.Fatal(err)
		}
		return result.PostUid
	}
	cheap := write("cheap", false, models.TradeCommonItem{Price: 1000, ShippingType: models.TRADE_SHIPPING_BOTH, Location: "서울_강남"})
	costly := write("costly", false, models.TradeCommonItem{Price: 9000, ProductCondition: models.TRADE_CONDITION_USED})
	middle := write("middle", false, models.TradeCommonItem{Price: 5000, ShippingType: models.TRADE_SHIPPING_MEETUP, Location: "부산"})
	hidden := write("hidden", true, models.TradeCommonItem{Price: 3000})
	if err := service.Trade.UpdateTradeStatus(models.TradeStatusParam{BoardUid: boardUid, PostUid: costly, UserUid: seller, Status: models.TRADE_SOLD}); err != nil {
		t.Fatal(err)
	}

	list := func(user uint, page uint, filter models.TradeFilter) (uint, []uint) {
		t.Helper()
		result, err := service.Trade.GetList(models.BoardListParam{BoardUid: boardUid, UserUid: user, Page: page, Limit: 2, Trade: &filter})
		if err != nil {
			t.Fatal(err)
		}
		uids := make([]uint, 0)
		for _, item := range result.Posts {
			uids = append(uids, item.Post.Uid)
		}
		return result.TotalPostCount, uids
	}
	expect := func(name string, total uint, uids []uint, wantTotal uint, want ...uint) {
		t.Helper()
		if total != wantTotal || len(uids) != len(want) {
			t.Fatalf("%s: total %d, posts %v; want %d, %v", name, total, uids, wantTotal, want)
		}
		for i := range want {
			if uids[i] != want[i] {
				t.Fatalf("%s: posts %v, want %v", name, uids, want)
			}
		}
	}
	total, uids := list(other, 1, models.TradeFilter{Sort: models.TRADE_SORT_PRICE_ASC})
	expect("price ascending", total, uids, 3, cheap, middle)
	total, uids = list(other, 2, models.TradeFilter{Sort: models.TRADE_SORT_PRICE_ASC})
	expect("price ascending, page 2", total, uids, 3, costly)
	total, uids = list(other, 1, models.TradeFilter{Sort: models.TRADE_SORT_PRICE_DESC})
	expect("price descending", total, uids, 3, costly, middle)
	total, uids = list(other, 1, models.TradeFilter{OpenOnly: true})
	expect("open only", total, uids, 2, middle, cheap)
	total, uids = list(other, 1, models.TradeFilter{MinPrice: ptr(uint64(2000)), MaxPrice: ptr(uint64(4000))})
	expect("another member's secret price", total, uids, 0)
	total, uids = list(seller, 1, models.TradeFilter{MinPrice: ptr(uint64(2000)), MaxPrice: ptr(uint64(4000))})
	expect("own secret listing", total, uids, 1, hidden)
	total, uids = list(other, 1, models.TradeFilter{Shipping: ptr(models.TRADE_SHIPPING_MEETUP)})
	expect("meetup includes both", total, uids, 2, middle, cheap)
	total, uids = list(other, 1, models.TradeFilter{Location: "울_강"})
	expect("location", total, uids, 1, cheap)
	total, uids = list(other, 1, models.TradeFilter{Location: "%"})
	expect("wildcard is a plain character", total, uids, 0)
	total, uids = list(other, 1, models.TradeFilter{Condition: ptr(models.TRADE_CONDITION_USED), Status: ptr(models.TRADE_SOLD)})
	expect("condition and status", total, uids, 1, costly)
	result, err := service.Trade.GetList(models.BoardListParam{BoardUid: boardUid, UserUid: other, Page: 1, Limit: 2,
		Option: models.SEARCH_TITLE, Keyword: "costly", Trade: &models.TradeFilter{OpenOnly: true}})
	if err != nil || result.TotalPostCount != 0 || len(result.Posts) != 0 {
		t.Fatalf("keyword and filter together = %+v, %v", result, err)
	}
}

func TestTradeWatchContractAndReviewMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	boardUid, categoryUid := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	seller := testdb.User(t, db, prefix, "seller", 1, 1)
	buyer := testdb.User(t, db, prefix, "buyer", 1, 1)
	stranger := testdb.User(t, db, prefix, "stranger", 1, 1)
	created, err := service.Trade.WriteTradePost(tradeWrite(boardUid, categoryUid, seller, "keyboard", models.TradeCommonItem{Price: 1000}))
	if err != nil {
		t.Fatal(err)
	}
	post := models.TradePostParam{BoardUid: boardUid, PostUid: created.PostUid}
	as := func(user uint) models.TradePostParam { post.UserUid = user; return post }
	notifications := func(user uint, kind models.Noti) int {
		return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", user, kind)
	}

	if _, err := service.Trade.SetWatch(models.TradeWatchParam{TradePostParam: as(seller), Watching: true}); err == nil {
		t.Fatal("the seller watched their own listing")
	}
	for range 2 {
		state, err := service.Trade.SetWatch(models.TradeWatchParam{TradePostParam: as(buyer), Watching: true})
		if err != nil || state.Count != 1 || !state.Mine {
			t.Fatalf("watch = %+v, %v", state, err)
		}
	}
	edit := tradeWrite(boardUid, categoryUid, seller, "keyboard", models.TradeCommonItem{Price: 1000})
	modify := models.TradeModifyParam{TradeCommonItem: edit.TradeCommonItem, EditorModifyParam: models.EditorModifyParam{EditorWriteParam: edit.EditorWriteParam, PostUid: created.PostUid}}
	if err := service.Trade.ModifyTradePost(modify); err != nil || notifications(buyer, models.NOTI_TRADE_PRICE) != 0 {
		t.Fatalf("an unchanged price notified watchers: %v", err)
	}
	modify.Price = 900
	if err := service.Trade.ModifyTradePost(modify); err != nil || notifications(buyer, models.NOTI_TRADE_PRICE) != 1 {
		t.Fatalf("price change was not announced: %v", err)
	}

	// 연락한 적 없는 회원은 구매자로 고를 수 없다.
	if err := service.Trade.RequestContract(models.TradeContractParam{TradePostParam: as(seller), BuyerUid: stranger}); err == nil {
		t.Fatal("a member who never made contact was selected")
	}
	if _, err := service.Chat.SaveChatMessage(buyer, models.ChatSendMessage{TargetUserUid: seller, Message: "살게요", PostUid: created.PostUid}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Chat.SaveChatMessage(buyer, models.ChatSendMessage{TargetUserUid: stranger, Message: "x", PostUid: created.PostUid}); err == nil {
		t.Fatal("a listing was attached to an unrelated conversation")
	}
	if _, err := service.Trade.GetPartners(as(buyer)); !errors.Is(err, ErrTradeNotAllowed) {
		t.Fatalf("a buyer read the seller's contacts: %v", err)
	}
	partners, err := service.Trade.GetPartners(as(seller))
	if err != nil || len(partners) != 1 || partners[0].User.UserUid != buyer || !partners[0].AskedHere {
		t.Fatalf("partners = %+v, %v", partners, err)
	}
	if err := service.Trade.RequestContract(models.TradeContractParam{TradePostParam: as(buyer), BuyerUid: buyer}); !errors.Is(err, ErrTradeNotAllowed) {
		t.Fatalf("a buyer selected themselves: %v", err)
	}
	if err := service.Trade.RequestContract(models.TradeContractParam{TradePostParam: as(seller), BuyerUid: buyer}); err != nil {
		t.Fatal(err)
	}
	if err := service.Trade.RequestContract(models.TradeContractParam{TradePostParam: as(seller), BuyerUid: buyer}); !errors.Is(err, repositories.ErrTradeContractExists) {
		t.Fatalf("second request = %v", err)
	}
	contract, err := repos.Trade.FindContract("post_uid", created.PostUid)
	if err != nil {
		t.Fatal(err)
	}
	reply := func(user uint, accept bool) error {
		return service.Trade.ReplyContract(models.TradeContractReplyParam{ContractUid: contract.Uid, UserUid: user, Accept: accept})
	}
	review := func(user uint, rating uint8) error {
		return service.Trade.WriteReview(models.TradeReviewParam{ContractUid: contract.Uid, UserUid: user, Rating: rating, Content: "good"})
	}
	if review(buyer, 3) == nil {
		t.Fatal("a review was accepted before confirmation")
	}
	if !errors.Is(reply(seller, true), ErrTradeNotAllowed) || !errors.Is(reply(stranger, true), repositories.ErrTradeContractNotFound) {
		t.Fatal("someone other than the buyer confirmed the trade")
	}
	if err := reply(buyer, true); err != nil {
		t.Fatal(err)
	}
	if err := reply(seller, false); !errors.Is(err, repositories.ErrTradeContractNotFound) {
		t.Fatalf("the seller cancelled a confirmed trade: %v", err)
	}
	if err := service.Trade.UpdateTradeStatus(models.TradeStatusParam{BoardUid: boardUid, PostUid: created.PostUid, UserUid: seller, Status: models.TRADE_AVAILABLE}); err == nil {
		t.Fatal("a confirmed trade was reopened")
	}

	view := func(user uint) models.TradeViewResult {
		t.Helper()
		result, err := service.Trade.GetView(models.BoardViewParam{BoardUid: boardUid, PostUid: created.PostUid, UserUid: user, LatestLimit: 1})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if view(stranger).Contract != nil || view(0).Contract != nil {
		t.Fatal("the buyer was revealed to other people")
	}
	if err := review(buyer, 3); err != nil {
		t.Fatal(err)
	}
	if err := review(buyer, 1); !errors.Is(err, repositories.ErrTradeReviewExists) {
		t.Fatalf("second review = %v", err)
	}
	if err := review(stranger, 1); !errors.Is(err, repositories.ErrTradeContractNotFound) {
		t.Fatalf("stranger review = %v", err)
	}
	sellerView := view(seller)
	if sellerView.Trade.Status != models.TRADE_SOLD || sellerView.Contract == nil || !sellerView.Contract.CanReview || sellerView.Contract.PartnerReview != nil {
		t.Fatalf("a one-sided review was revealed: %+v", sellerView.Contract)
	}
	reputation, err := service.Trade.GetReputation(seller)
	if err != nil || reputation.Completed != 1 || reputation.Ratings != [3]uint{} || len(reputation.Reviews) != 0 {
		t.Fatalf("one-sided reputation = %+v, %v", reputation, err)
	}
	// 판매자가 글을 지워도 거래 상대에게는 기록이 남고 후기를 쓸 수 있다.
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET status = -1 WHERE uid = ?", created.PostUid)
	mine, err := service.Trade.GetMine(seller)
	if err != nil || len(mine.Contracts) != 1 || mine.Contracts[0].BoardId != "" || mine.Contracts[0].Title != "keyboard" {
		t.Fatalf("history = %+v, %v", mine, err)
	}
	if err := review(seller, 2); err != nil {
		t.Fatal(err)
	}
	if reputation, err = service.Trade.GetReputation(seller); err != nil || reputation.Ratings != [3]uint{0, 0, 1} || len(reputation.Reviews) != 1 || reputation.Reviews[0].FromSeller {
		t.Fatalf("revealed reputation = %+v, %v", reputation, err)
	}
	testdb.Exec(t, db, prefix, "DELETE FROM {p}trade_review WHERE writer_uid = ?", seller)
	testdb.Exec(t, db, prefix, "UPDATE {p}trade_contract SET confirmed = ? WHERE uid = ?", uint64(time.Now().UnixMilli())-repositories.TradeReviewWindow, contract.Uid)
	if err := review(seller, 1); !errors.Is(err, ErrTradeReviewClosed) {
		t.Fatalf("late review = %v", err)
	}
	if reputation, _ = service.Trade.GetReputation(seller); reputation.Ratings[2] != 1 {
		t.Fatal("a review stayed hidden after the deadline")
	}
}

func TestDealAndItemMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	deals, dealCategory := testdb.Board(t, db, prefix, "deals", int(models.BOARD_DEAL))
	talk, talkCategory := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	private, privateCategory := testdb.Board(t, db, prefix, "private", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = 200, level_view = 200 WHERE uid = ?", private)
	market, marketCategory := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	member := testdb.User(t, db, prefix, "member", 3, 1)
	reader := testdb.User(t, db, prefix, "reader", 1, 1)

	if err := service.Item.SaveKind(models.ItemKind{Name: "제품", Attributes: []string{"크기", " "}}); err != nil {
		t.Fatal(err)
	}
	kinds, err := service.Item.GetKinds()
	if err != nil || len(kinds) != 1 || len(kinds[0].Attributes) != 1 {
		t.Fatalf("kinds = %+v, %v", kinds, err)
	}
	item, err := service.Item.SaveItem(models.ItemSaveParam{KindUid: kinds[0].Uid, Brand: "Acme", Name: "One & 65", OfficialUrl: "https://acme.example/one",
		Attributes: []models.ItemAttribute{{Name: "크기", Value: "65%"}, {Name: "빈칸"}}})
	if err != nil || item.Slug != "acme-one-65" || len(item.Attributes) != 1 {
		t.Fatalf("item = %+v, %v", item, err)
	}
	for _, bad := range []models.ItemSaveParam{
		{KindUid: 99, Name: "x"}, {KindUid: kinds[0].Uid}, {KindUid: kinds[0].Uid, Name: "x", OfficialUrl: "javascript:alert(1)"},
		{KindUid: kinds[0].Uid, Name: "x", Image: "http://a.example/x.png"}, {KindUid: kinds[0].Uid, Name: "One & 65", Brand: "Acme"},
	} {
		if _, err := service.Item.SaveItem(bad); err == nil {
			t.Fatalf("invalid item was saved: %+v", bad)
		}
	}
	// 회원의 요청은 승인 전까지 본인에게만 보인다.
	requested, err := service.Item.RequestItem(models.ItemSaveParam{KindUid: kinds[0].Uid, Brand: "Acme", Name: "Uno", RequestedBy: member})
	if err != nil || requested.Status != models.ITEM_REQUESTED {
		t.Fatalf("request = %+v, %v", requested, err)
	}
	if same, err := service.Item.RequestItem(models.ItemSaveParam{KindUid: kinds[0].Uid, Brand: "acme", Name: "one &  65", RequestedBy: reader}); err != nil || same.Uid != item.Uid {
		t.Fatalf("a duplicate request created another item: %+v, %v", same, err)
	}
	// 운영자가 글을 쓰다가 등록한 아이템은 승인 없이 공개된다.
	if direct, err := service.Item.RequestItem(models.ItemSaveParam{KindUid: kinds[0].Uid, Name: "Operator pick", RequestedBy: 1}); err != nil || direct.Status != models.ITEM_ACTIVE {
		t.Fatalf("operator item = %+v, %v", direct, err)
	}
	if _, err := service.Item.GetItem(requested.Slug, member); !errors.Is(err, repositories.ErrItemNotFound) {
		t.Fatalf("an unapproved item page was public: %v", err)
	}

	write := func(board, category, user uint, title string, secret bool, deal *models.DealInfo, uids ...uint) uint {
		t.Helper()
		uid, err := service.Board.WritePost(models.EditorWriteParam{Context: context.Background(), BoardUid: board, CategoryUid: category, UserUid: user,
			Title: title, Content: "<p>body</p>", IsSecret: secret, Deal: deal, ItemUids: &uids})
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}
	deal := &models.DealInfo{Url: "https://shop.example/1", Shop: "Shop", Price: 75.5, OriginalPrice: 100, Currency: "USD", Affiliate: true}
	if _, err := service.Board.WritePost(models.EditorWriteParam{Context: context.Background(), BoardUid: deals, CategoryUid: dealCategory, UserUid: member, Title: "no link"}); err == nil {
		t.Fatal("a deal without a link was saved")
	}
	dealPost := write(deals, dealCategory, member, "deal", false, deal, item.Uid, requested.Uid)
	secretDeal := write(deals, dealCategory, member, "secret deal", true, deal, item.Uid)
	review := write(talk, talkCategory, reader, "review", false, deal, item.Uid, requested.Uid)
	write(private, privateCategory, 1, "staff only", false, nil, item.Uid)
	listing := tradeWrite(market, marketCategory, reader, "used", models.TradeCommonItem{Price: 50000})
	listing.ItemUids = &[]uint{item.Uid}
	if _, err := service.Trade.WriteTradePost(listing); err != nil {
		t.Fatal(err)
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}deal WHERE post_uid = ?", review); n != 0 {
		t.Fatal("an ordinary board stored a deal")
	}

	list, err := service.Board.GetListItem(models.BoardListParam{BoardUid: deals, UserUid: reader, Page: 1, Limit: 10})
	if err != nil || len(list.Posts) != 2 || list.Posts[0].Uid != secretDeal || list.Posts[0].Deal != nil {
		t.Fatalf("secret deal in the list = %+v, %v", list.Posts, err)
	}
	if got := list.Posts[1].Deal; got == nil || got.Price != 75.5 || got.DiscountRate != 25 || got.Ended || !got.Affiliate || got.Checked == 0 {
		t.Fatalf("deal in the list = %+v", got)
	}
	view := func(board, post, user uint) models.BoardViewResult {
		t.Helper()
		result, err := service.Board.GetViewItem(models.BoardViewParam{BoardUid: board, PostUid: post, UserUid: user})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := view(deals, secretDeal, reader); got.Post.Deal != nil || got.Items != nil {
		t.Fatalf("a secret deal was revealed: %+v", got)
	}
	if got := view(deals, dealPost, reader); got.Post.Deal == nil || len(got.Items) != 1 || got.Items[0].Slug != item.Slug {
		t.Fatalf("deal view = %+v", got)
	}
	if got := view(deals, dealPost, member); len(got.Items) != 2 {
		t.Fatalf("the requester could not see the requested item: %+v", got.Items)
	}
	// 다른 회원이 요청한 아이템은 연결되지 않는다.
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post_item WHERE post_uid = ?", review); n != 1 {
		t.Fatalf("linked items = %d", n)
	}

	modify := models.EditorModifyParam{PostUid: dealPost, EditorWriteParam: models.EditorWriteParam{Context: context.Background(), BoardUid: deals, CategoryUid: dealCategory, UserUid: member, Title: "edited", Content: "x"}}
	if err := service.Board.ModifyPost(modify); err != nil {
		t.Fatal(err)
	}
	if got := view(deals, dealPost, member); got.Post.Deal == nil || len(got.Items) != 2 || got.Post.Title != "edited" {
		t.Fatalf("an older client erased the purchase information: %+v", got)
	}
	if err := service.Deal.UpdateStatus(models.DealStatusParam{BoardUid: deals, PostUid: dealPost, UserUid: reader, Closed: true}); err == nil {
		t.Fatal("another member closed the deal")
	}
	if err := service.Deal.UpdateStatus(models.DealStatusParam{BoardUid: deals, PostUid: dealPost, UserUid: member, Closed: true}); err != nil || !view(deals, dealPost, reader).Post.Deal.Ended {
		t.Fatalf("deal was not closed: %v", err)
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}deal SET closed = 0, ends = 5 WHERE post_uid = ?", dealPost)
	if !view(deals, dealPost, reader).Post.Deal.Ended {
		t.Fatal("an expired deal still looks open")
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}deal SET ends = 0 WHERE post_uid = ?", dealPost)

	page, err := service.Item.GetItem(item.Slug, reader)
	if err != nil || page.Counts[models.ITEM_SECTION_TALK] != 1 || page.Counts[models.ITEM_SECTION_TRADE] != 1 || page.Counts[models.ITEM_SECTION_DEAL] != 1 || page.Item.PostCount != 3 {
		t.Fatalf("item page counted posts the reader cannot see: %+v, %v", page, err)
	}
	if page.Used == nil || page.Used.Avg != 50000 || page.Deal == nil || page.Deal.Count != 1 || page.Deal.Min != 75.5 {
		t.Fatalf("price summary = %+v, %+v", page.Used, page.Deal)
	}
	if staff, err := service.Item.GetItem(item.Slug, 1); err != nil || staff.Counts[models.ITEM_SECTION_TALK] != 2 {
		t.Fatalf("staff item page = %+v, %v", staff, err)
	}
	posts, err := service.Item.GetPosts(models.ItemPostParam{ItemUid: item.Uid, Section: models.ITEM_SECTION_DEAL, Bunch: 10}, reader)
	if err != nil || len(posts) != 1 || posts[0].Deal == nil || posts[0].Id != "deals" {
		t.Fatalf("item deals = %+v, %v", posts, err)
	}
	testdb.Exec(t, db, prefix, "INSERT INTO {p}user_black_list (user_uid, black_uid) VALUES (?, ?)", member, reader)
	if blocked, err := service.Item.GetItem(item.Slug, reader); err != nil || blocked.Counts[models.ITEM_SECTION_DEAL] != 0 || blocked.Deal != nil {
		t.Fatalf("a blocked member's post was counted: %+v, %v", blocked, err)
	}
	testdb.Exec(t, db, prefix, "DELETE FROM {p}user_black_list")

	latest, err := service.Home.GetLatestPosts(models.HomePostParam{HomeLoadAllPostParam: models.HomeLoadAllPostParam{SinceUid: 9999, Bunch: 10}, UserUid: reader})
	if err != nil || len(latest) != 3 || latest[0].Trade == nil || latest[0].Trade.Price != 50000 || latest[2].Deal == nil {
		t.Fatalf("latest posts = %+v, %v", latest, err)
	}

	// 승인한 아이템으로 합치면 글이 한곳에 모이고 옛 주소가 이어진다.
	approved, err := service.Item.SaveItem(models.ItemSaveParam{Uid: requested.Uid, KindUid: kinds[0].Uid, Brand: "Acme", Name: "Uno"})
	if err != nil || approved.Status != models.ITEM_ACTIVE || approved.Slug != requested.Slug {
		t.Fatalf("approve = %+v, %v", approved, err)
	}
	if err := service.Item.MergeItem(models.ItemMergeParam{FromUid: approved.Uid, ToUid: approved.Uid}); err == nil {
		t.Fatal("an item was merged into itself")
	}
	if err := service.Item.MergeItem(models.ItemMergeParam{FromUid: approved.Uid, ToUid: item.Uid}); err != nil {
		t.Fatal(err)
	}
	if moved, err := service.Item.GetItem(requested.Slug, reader); err != nil || moved.Redirect != item.Slug {
		t.Fatalf("old address = %+v, %v", moved, err)
	}
	if got := view(deals, dealPost, reader); len(got.Items) != 1 {
		t.Fatalf("merged links = %+v", got.Items)
	}
	if found, err := service.Item.GetItems(models.ItemListParam{Keyword: "acme " + kinds[0].Name}); err != nil || found.Total < 1 || uint(len(found.Items)) != uint(found.Total) {
		t.Fatalf("search by kind name = %#v, %v", found, err)
	}
	if found, err := service.Item.GetItems(models.ItemListParam{Keyword: "acme 65"}); err != nil || found.Total != 1 || len(found.Items) != 1 {
		t.Fatalf("search = %+v, %v", found, err)
	}
	if err := service.Item.RemoveKind(kinds[0].Uid); !errors.Is(err, repositories.ErrItemKindInUse) {
		t.Fatalf("a kind in use was removed: %v", err)
	}
}

func TestSitemapListsOnlyPublicPagesMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	add := func(boardUid, categoryUid uint, title string, status models.Status) uint {
		result, err := db.Exec("INSERT INTO "+prefix+"post (board_uid, user_uid, category_uid, title, content, submitted, modified, hit, status) VALUES (?, ?, ?, ?, '', 100, 200, 0, ?)",
			boardUid, writer, categoryUid, title, status)
		if err != nil {
			t.Fatal(err)
		}
		uid, _ := result.LastInsertId()
		return uint(uid)
	}
	open, openCategory := testdb.Board(t, db, prefix, "smopen", int(models.BOARD_BOARD))
	closed, closedCategory := testdb.Board(t, db, prefix, "smclosed", int(models.BOARD_BOARD))
	paid, paidCategory := testdb.Board(t, db, prefix, "smpaid", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_view = 1 WHERE uid = ?", closed)
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET point_view = -5 WHERE uid = ?", paid)

	shown := []uint{add(open, openCategory, "a", models.CONTENT_NORMAL), add(open, openCategory, "b", models.CONTENT_NOTICE)}
	hidden := []uint{
		add(open, openCategory, "c", models.CONTENT_SECRET), add(open, openCategory, "d", models.CONTENT_REMOVED),
		add(closed, closedCategory, "e", models.CONTENT_NORMAL), add(paid, paidCategory, "f", models.CONTENT_NORMAL),
	}
	result, err := service.Home.GetSitemap()
	if err != nil {
		t.Fatal(err)
	}
	posts := map[uint]models.SitemapPost{}
	for _, post := range result.Posts {
		posts[post.Uid] = post
	}
	for _, uid := range shown {
		if posts[uid].BoardId != "smopen" || posts[uid].Title == "" || posts[uid].Modified != 200 {
			t.Fatalf("post %d = %+v", uid, posts[uid])
		}
	}
	for _, uid := range hidden {
		if _, ok := posts[uid]; ok {
			t.Fatalf("private post %d is listed", uid)
		}
	}
	// 새 글 몇 개만 읽어도 거기 없는 게시판의 때를 안다.
	quiet, quietCategory := testdb.Board(t, db, prefix, "smquiet", int(models.BOARD_BOARD))
	empty, _ := testdb.Board(t, db, prefix, "smempty", int(models.BOARD_BOARD))
	add(quiet, quietCategory, "q", models.CONTENT_NORMAL)
	add(open, openCategory, "z", models.CONTENT_NORMAL)
	few, err := repositories.NewNuboHomeRepository(db, nil).GetSitemap(1)
	if err != nil || len(few.Posts) != 1 || empty < 1 {
		t.Fatalf("few = %+v %v", few, err)
	}
	for _, board := range few.Boards {
		if want := map[string]uint64{"smopen": 200, "smquiet": 200}[board.Id]; board.Modified != want && strings.HasPrefix(board.Id, "sm") {
			t.Fatalf("board = %+v", board)
		}
	}
	for _, board := range result.Boards {
		if board.Id == "smopen" && (board.Name == "" || board.Modified != 200) {
			t.Fatalf("board = %+v", board)
		}
		if board.Id == "smclosed" || board.Id == "smpaid" {
			t.Fatalf("private board %s is listed", board.Id)
		}
	}
}
