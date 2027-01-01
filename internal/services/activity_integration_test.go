package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func dealWrite(boardUid, categoryUid, userUid uint, title string, address string) models.EditorWriteParam {
	return models.EditorWriteParam{Context: context.Background(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: userUid, Title: title, Content: "<p>본문</p>",
		Deal: &models.DealInfo{Url: address, Price: 1000, Currency: "KRW"}}
}

func TestDealReportsAndRewardsMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "deal", int(models.BOARD_DEAL))
	writer := testdb.User(t, db, prefix, "writer", 3, 1)
	members := make([]uint, 0)
	for _, name := range []string{"aa", "bb", "cc", "dd"} {
		members = append(members, testdb.User(t, db, prefix, name, 1, 1))
	}
	rookie := testdb.User(t, db, prefix, "rookie", 1, uint64(time.Now().UnixMilli()))
	points := func(user uint) int {
		return testdb.Count(t, db, prefix, "SELECT point FROM {p}user WHERE uid = ?", user)
	}
	notis := func(user uint, noti models.Noti) int {
		return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", user, noti)
	}
	if _, err := service.Policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: "0,50,150", MissionPoint: ptr(0)}); err != nil {
		t.Fatal(err)
	}
	post, err := service.Board.WritePost(dealWrite(boardUid, categoryUid, writer, "keyboard", "https://www.coupang.com/vp/products/1?itemId=2"))
	if err != nil {
		t.Fatal(err)
	}

	// 추천: 새로 가입한 계정·부정적인 반응·작성자 본인은 세지 않고 세 번째 추천에서 한 번만 지급한다.
	react := func(user uint, reaction models.Reaction) {
		t.Helper()
		if _, err := service.Board.SetPostReaction(models.BoardReactionParam{BoardUid: boardUid, PostUid: post, UserUid: user, Reaction: reaction}); err != nil {
			t.Fatal(err)
		}
	}
	before := points(writer)
	react(members[0], "like")
	react(members[1], "love")
	react(members[2], "sad")
	react(rookie, "like")
	react(writer, "like")
	if points(writer) != before {
		t.Fatalf("rewarded too early: %d", points(writer)-before)
	}
	react(members[2], "like")
	react(members[3], "like")
	if points(writer) != before+30 || notis(writer, models.NOTI_DEAL_POPULAR) != 1 {
		t.Fatalf("popular deal reward = %d, notifications = %d", points(writer)-before, notis(writer, models.NOTI_DEAL_POPULAR))
	}

	report := func(user uint) (models.DealReportResult, error) {
		return service.Deal.ReportEnded(models.DealReportParam{BoardUid: boardUid, PostUid: post, UserUid: user})
	}
	if _, err := report(writer); !errors.Is(err, ErrOwnDealReport) {
		t.Fatalf("own report = %v", err)
	}
	if _, err := report(rookie); !errors.Is(err, ErrDealReportDenied) {
		t.Fatalf("new account report = %v", err)
	}
	if _, err := report(0); err == nil {
		t.Fatal("a guest reported a deal")
	}
	for range 2 {
		if got, err := report(members[0]); err != nil || got.Reports != 1 || got.Closed {
			t.Fatalf("first report = %+v, %v", got, err)
		}
	}
	if notis(writer, models.NOTI_DEAL_REPORT) != 1 {
		t.Fatal("the author was not told about the first report")
	}
	view, err := service.Board.GetViewItem(models.BoardViewParam{BoardUid: boardUid, PostUid: post, UserUid: members[0], LatestLimit: 5})
	if err != nil || view.Post.Deal == nil || view.Post.Deal.Reports != 1 || !view.Post.Deal.Reported {
		t.Fatalf("reported deal = %+v, %v", view.Post.Deal, err)
	}
	// 작성자가 다시 열면 앞선 제보는 세지 않고 보상도 없다.
	if err := service.Deal.UpdateStatus(models.DealStatusParam{BoardUid: boardUid, PostUid: post, UserUid: writer}); err != nil {
		t.Fatal(err)
	}
	start := points(members[1])
	for i, user := range []uint{members[1], members[2]} {
		if got, err := report(user); err != nil || got.Closed || got.Reports != uint(i+1) {
			t.Fatalf("report %d = %+v, %v", i, got, err)
		}
	}
	got, err := report(members[3])
	if err != nil || !got.Closed || notis(writer, models.NOTI_DEAL_CLOSED) != 1 {
		t.Fatalf("closing report = %+v, %v", got, err)
	}
	if points(members[1]) != start+3 {
		t.Fatalf("reporter reward = %d", points(members[1])-start)
	}
	if _, err := report(members[0]); !errors.Is(err, ErrDealAlreadyEnded) {
		t.Fatalf("report on an ended deal = %v", err)
	}
	// 다시 열고 닫아도 같은 글로는 한 번만 보상한다.
	for _, closed := range []bool{false, true} {
		if err := service.Deal.UpdateStatus(models.DealStatusParam{BoardUid: boardUid, PostUid: post, UserUid: writer, Closed: closed}); err != nil {
			t.Fatal(err)
		}
	}
	if points(members[1]) != start+3 {
		t.Fatal("the same report was rewarded twice")
	}
}

func TestDealDuplicatesAndAffiliateLevelMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "deal", int(models.BOARD_DEAL))
	talkUid, talkCategory := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	newbie := testdb.User(t, db, prefix, "newbie", 1, 1)
	regular := testdb.User(t, db, prefix, "regular", 3, 1)
	first, err := service.Board.WritePost(dealWrite(boardUid, categoryUid, regular, "first", "https://www.coupang.com/vp/products/1?itemId=2"))
	if err != nil {
		t.Fatal(err)
	}
	secret := dealWrite(boardUid, categoryUid, regular, "secret", "https://www.coupang.com/vp/products/1")
	secret.IsSecret = true
	if _, err := service.Board.WritePost(secret); err != nil {
		t.Fatal(err)
	}
	find := func(address string, except uint) []models.DealDuplicate {
		t.Helper()
		found, err := service.Deal.FindDuplicates(models.DealDuplicateParam{Url: address, PostUid: except, UserUid: newbie})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if found := find("https://m.coupang.com/vm/products/1?src=share", 0); len(found) != 1 || found[0].PostUid != first || found[0].BoardId != "deal" || found[0].Ended {
		t.Fatalf("duplicates = %+v", found)
	}
	if len(find("https://www.coupang.com/vp/products/1", first)) != 0 || len(find("https://www.coupang.com/vp/products/2", 0)) != 0 || len(find("", 0)) != 0 {
		t.Fatal("unrelated posts were reported as duplicates")
	}
	if _, err := service.Deal.FindDuplicates(models.DealDuplicateParam{Url: "https://www.coupang.com/vp/products/1"}); err == nil {
		t.Fatal("a guest looked up links")
	}

	const affiliate = "https://link.coupang.com/a/b"
	denied := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrAffiliateLevel) {
			t.Fatalf("%s = %v", name, err)
		}
	}
	_, err = service.Board.WritePost(dealWrite(boardUid, categoryUid, newbie, "ad", affiliate))
	denied("affiliate deal", err)
	marked := dealWrite(boardUid, categoryUid, newbie, "ad", "https://shop.example/1?partner=me")
	marked.Deal.Affiliate = true
	_, err = service.Board.WritePost(marked)
	denied("marked deal", err)
	talk := models.EditorWriteParam{Context: context.Background(), BoardUid: talkUid, CategoryUid: talkCategory, UserUid: newbie, Title: "hi", Content: `<a href="` + affiliate + `">x</a>`}
	_, err = service.Board.WritePost(talk)
	denied("affiliate link in a post", err)
	_, err = service.Comment.Write(models.CommentWriteParam{BoardUid: boardUid, PostUid: first, UserUid: newbie, Content: "여기 " + affiliate})
	denied("affiliate link in a comment", err)

	marked.UserUid = regular
	post, err := service.Board.WritePost(marked)
	if err != nil {
		t.Fatalf("a regular member was denied: %v", err)
	}
	// 레벨 기준이 올라가도 이미 올린 제휴 글은 고칠 수 있고, 새 제휴 링크만 막는다.
	if _, err := service.Policy.UpdatePolicy(models.CommunityPolicyParam{LevelThresholds: "0,50,150", AffiliateMinLevel: ptr(8)}); err != nil {
		t.Fatal(err)
	}
	marked.Title = "ad 2"
	if err := service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: marked, PostUid: post}); err != nil {
		t.Fatalf("editing an existing affiliate post = %v", err)
	}
	marked.Content = affiliate
	denied("adding another link", service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: marked, PostUid: post}))
	if config := service.Board.GetEditorConfig(boardUid, newbie); config.AffiliateMinLevel != 8 {
		t.Fatalf("editor config = %+v", config)
	}
}

func TestDailyActivityMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	reward := service.Reward.(*NuboRewardService)
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, activityZone)
	reward.nowFn = func() time.Time { return now }
	boardUid, categoryUid := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_write = 4 WHERE id = 'photo'")
	user := testdb.User(t, db, prefix, "daily", 1, 1)
	other := testdb.User(t, db, prefix, "other", 1, 1)
	testdb.Exec(t, db, prefix, "UPDATE {p}user SET point = 40 WHERE uid = ?", user)

	status, err := service.Reward.GetDailyStatus(user)
	if err != nil || status.CheckedIn || status.Streak != 0 || len(status.Missions) != 3 || len(status.Progress.Perks) != 4 {
		t.Fatalf("first status = %+v, %v", status, err)
	}
	if perk := status.Progress.Perks[1]; perk.Key != models.PERK_AFFILIATE || perk.Level != 3 || perk.Remaining != 110 {
		t.Fatalf("perk = %+v", perk)
	}
	if status, err = service.Reward.CheckIn(user); err != nil || status.Awarded != 5 || !status.CheckedIn || status.Streak != 1 {
		t.Fatalf("check in = %+v, %v", status, err)
	}
	if status, err = service.Reward.CheckIn(user); err != nil || status.Awarded != 0 || status.TotalDays != 1 {
		t.Fatalf("second check in = %+v, %v", status, err)
	}
	// 자정이 지나면 다음 날이고, 하루를 빠뜨려도 한 번은 이어진다.
	total := 0
	for _, days := range []int{1, 2, 1, 1, 1, 1} {
		now = now.AddDate(0, 0, days)
		if status, err = service.Reward.CheckIn(user); err != nil {
			t.Fatal(err)
		}
		total += status.Awarded
	}
	if status.Streak != 7 || total != 6*5+20 {
		t.Fatalf("streak = %d, points = %d", status.Streak, total)
	}
	if testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}user_badge WHERE user_uid = ? AND badge_key = 'streak-7'", user) != 1 {
		t.Fatal("no streak badge")
	}
	if status.Progress.Level != 2 || testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", user, models.NOTI_LEVEL_UP) != 1 {
		t.Fatalf("level = %+v", status.Progress)
	}
	// 포인트를 써도 경험치는 줄지 않는다.
	before := status.Progress
	if err := repos.User.ApplyPointChange(models.UpdatePointParam{UserUid: user, BoardUid: boardUid, Action: models.POINT_ACTION_AI_ASSIST, Point: -30}); err != nil {
		t.Fatal(err)
	}
	summary, err := service.Reward.GetUserPointSummary(user, 20)
	if err != nil || summary.Experience != before.Experience || summary.Point != before.Point-30 || summary.PointsToNextLevel != before.PointsToNextLevel {
		t.Fatalf("after spending = %+v, %v", summary, err)
	}
	if last := summary.History[len(summary.History)-1]; last.Action != "checkin" || last.BoardUid != 0 || last.BoardName != "" {
		t.Fatalf("check-in history = %+v", last)
	}
	now = now.AddDate(0, 0, 3)
	if status, err = service.Reward.GetDailyStatus(user); err != nil || status.Streak != 0 || status.BestStreak != 7 {
		t.Fatalf("broken streak = %+v, %v", status, err)
	}

	// 글·댓글 시각은 실제 시계로 기록된다.
	now = time.Now()
	write := func(writer uint, title string) uint {
		t.Helper()
		uid, err := service.Board.WritePost(models.EditorWriteParam{Context: context.Background(), BoardUid: boardUid, CategoryUid: categoryUid, UserUid: writer, Title: title, Content: "<p>a</p>"})
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}
	missionPoints := func() int {
		return testdb.Count(t, db, prefix, "SELECT COALESCE(SUM(point), 0) FROM {p}point_history WHERE user_uid = ? AND action = ?", user, models.POINT_ACTION_MISSION)
	}
	comment := func(post uint) {
		t.Helper()
		if _, err := service.Comment.Write(models.CommentWriteParam{BoardUid: boardUid, PostUid: post, UserUid: user, Content: "좋은 글이네요"}); err != nil {
			t.Fatal(err)
		}
	}
	mine := write(user, "mine")
	if missionPoints() != 5 {
		t.Fatalf("post mission = %d", missionPoints())
	}
	a, b := write(other, "a"), write(other, "b")
	comment(mine)
	comment(a)
	comment(a)
	if missionPoints() != 5 {
		t.Fatal("own posts and repeated comments counted")
	}
	comment(b)
	comment(b)
	write(user, "again")
	if missionPoints() != 10 {
		t.Fatalf("missions = %d", missionPoints())
	}
	if err := service.Board.RemovePost(boardUid, mine, user, ""); err != nil {
		t.Fatal(err)
	}
	if status, err = service.Reward.GetDailyStatus(user); err != nil || !status.Missions[0].Done || status.Missions[1].Done || !status.Missions[2].Done {
		t.Fatalf("missions = %+v, %v", status.Missions, err)
	}
}

func TestKeywordAlertsMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	boardUid, categoryUid := testdb.Board(t, db, prefix, "deal", int(models.BOARD_DEAL))
	hiddenUid, hiddenCategory := testdb.Board(t, db, prefix, "staff", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_view = 5 WHERE uid = ?", hiddenUid)
	writer := testdb.User(t, db, prefix, "writer", 5, 1)
	fan := testdb.User(t, db, prefix, "fan", 1, 1)
	blocker := testdb.User(t, db, prefix, "blocker", 1, 1)
	testdb.Exec(t, db, prefix, "INSERT INTO {p}user_black_list (user_uid, black_uid) VALUES (?, ?)", blocker, writer)
	saved, err := service.Reward.SaveKeywords(fan, []string{" 기계식  키보드", "ATK", "atk", "100%"})
	if err != nil || len(saved) != 3 || saved[0] != "기계식 키보드" {
		t.Fatalf("keywords = %v, %v", saved, err)
	}
	for _, user := range []uint{writer, blocker} {
		if _, err := service.Reward.SaveKeywords(user, []string{"키보드"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range [][]string{{"a"}, {string(make([]rune, 31))}, make([]string, 1)} {
		if _, err := service.Reward.SaveKeywords(fan, invalid); !errors.Is(err, ErrKeywordInvalid) {
			t.Errorf("SaveKeywords(%q) = %v", invalid, err)
		}
	}
	alerts := func(user uint) int {
		return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}notification WHERE to_uid = ? AND type = ?", user, models.NOTI_KEYWORD)
	}
	write := func(param models.EditorWriteParam, want int) {
		t.Helper()
		if _, err := service.Board.WritePost(param); err != nil {
			t.Fatal(err)
		}
		if got := alerts(fan); got != want {
			t.Fatalf("%q: alerts = %d, want %d", param.Title, got, want)
		}
	}
	write(dealWrite(boardUid, categoryUid, writer, "기계식 키보드 특가", "https://shop.example/1"), 1)
	product := dealWrite(boardUid, categoryUid, writer, "마우스", "https://shop.example/2")
	product.Deal.PreviewTitle = "atk RS7"
	write(product, 2)
	tagged := dealWrite(boardUid, categoryUid, writer, "마우스", "https://shop.example/3")
	tagged.Tags = []string{"ATK"}
	write(tagged, 3)
	write(dealWrite(boardUid, categoryUid, writer, "100원", "https://shop.example/4"), 3)
	secret := dealWrite(boardUid, categoryUid, writer, "ATK", "https://shop.example/5")
	secret.IsSecret = true
	write(secret, 3)
	write(models.EditorWriteParam{Context: context.Background(), BoardUid: hiddenUid, CategoryUid: hiddenCategory, UserUid: writer, Title: "ATK", Content: "a"}, 3)
	if alerts(writer) != 0 || alerts(blocker) != 0 {
		t.Fatal("the author or a member who blocked the author was notified")
	}
	if left, err := service.Reward.SaveKeywords(fan, nil); err != nil || len(left) != 0 {
		t.Fatalf("clearing keywords = %v, %v", left, err)
	}
}
