package services

import (
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestPostsKeepACategoryOfTheirOwnBoardMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	other, foreign := testdb.Board(t, db, prefix, "other", int(models.BOARD_BOARD))
	board, first := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	second := testdb.Exec(t, db, prefix, "INSERT INTO {p}board_category (board_uid, name) VALUES (?, 'tips')", board)
	market, goods := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	category := func(post uint) uint {
		t.Helper()
		return uint(testdb.Count(t, db, prefix, "SELECT category_uid FROM {p}post WHERE uid = ?", post))
	}
	form := func(category uint) models.EditorWriteParam {
		return models.EditorWriteParam{Context: t.Context(), BoardUid: board, CategoryUid: category, UserUid: writer, Title: "title", Content: "<p>본문</p>"}
	}
	write := func(category uint) uint {
		t.Helper()
		post, err := service.Board.WritePost(form(category))
		if err != nil {
			t.Fatal(err)
		}
		return post
	}

	for chosen, want := range map[uint]uint{0: first, 999999: first, foreign: first, first: first, second: second} {
		if got := category(write(chosen)); got != want {
			t.Errorf("category %d was saved as %d, want %d", chosen, got, want)
		}
	}
	post := write(second)
	for _, step := range [][2]uint{{foreign, second}, {0, second}, {first, first}, {second, second}} {
		if err := service.Board.ModifyPost(models.EditorModifyParam{EditorWriteParam: form(step[0]), PostUid: post}); err != nil {
			t.Fatal(err)
		}
		if got := category(post); got != step[1] {
			t.Errorf("editing with category %d saved %d, want %d", step[0], got, step[1])
		}
	}

	listing := models.TradeWriteParam{EditorWriteParam: form(foreign), TradeCommonItem: models.TradeCommonItem{Brand: "b", Price: 10, Currency: "KRW", Location: "서울"}}
	listing.BoardUid = market
	trades := repositories.NewRepository(db).Trade
	sold, err := trades.InsertTradePost(listing, models.UpdatePointParam{UserUid: writer, BoardUid: market, Action: models.POINT_ACTION_WRITE})
	if err != nil {
		t.Fatal(err)
	}
	if got := category(sold); got != goods {
		t.Errorf("trade category = %d, want %d", got, goods)
	}
	if err := trades.UpdateTradePost(models.TradeModifyParam{TradeCommonItem: listing.TradeCommonItem,
		EditorModifyParam: models.EditorModifyParam{EditorWriteParam: listing.EditorWriteParam, PostUid: sold}}); err != nil {
		t.Fatal(err)
	}
	if got := category(sold); got != goods {
		t.Errorf("edited trade category = %d, want %d", got, goods)
	}

	// 예전 웹이 다른 게시판의 분류로 저장한 글이 있어도 그 분류를 지울 수 있다.
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET category_uid = ? WHERE uid = ?", foreign, post)
	if err := service.Admin.RemoveBoardCategory(other, foreign); err == nil || !strings.Contains(err.Error(), "at least one category") {
		t.Errorf("removing the last category = %v", err)
	}
	testdb.Exec(t, db, prefix, "INSERT INTO {p}board_category (board_uid, name) VALUES (?, 'spare')", other)
	if err := service.Admin.RemoveBoardCategory(other, foreign); err != nil {
		t.Fatal(err)
	}
	if got := category(post); got != first {
		t.Errorf("a post moved to category %d, want %d", got, first)
	}

	// 게시판 설정에서 이름을 모두 바꿔도 글이 남는다. 이름의 일부가 같은 분류도 따로 본다.
	config := models.AdminBoardModifyParam{BoardUid: board, AdminBoardCreateParam: models.AdminBoardCreateParam{Id: "talk", Name: "talk", RowCount: 20, Width: 1000, AdminUid: 1,
		GroupUid: uint(testdb.Count(t, db, prefix, "SELECT group_uid FROM {p}board WHERE uid = ?", board))}}
	posts := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post WHERE board_uid = ?", board)
	for _, step := range [][2]string{{"open day, news,news", "news,open day"}, {"", "news,open day"}, {"news", "news"}} {
		config.Categories = step[0]
		if err := service.Admin.ModifyExistBoard(config); err != nil {
			t.Fatal(err)
		}
		var names string
		if err := db.QueryRow(testdb.Q(prefix, "SELECT GROUP_CONCAT(name ORDER BY name) FROM {p}board_category WHERE board_uid = ?"), board).Scan(&names); err != nil {
			t.Fatal(err)
		}
		if names != step[1] {
			t.Errorf("categories after %q = %q, want %q", step[0], names, step[1])
		}
	}
	if got := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid AND c.board_uid = p.board_uid WHERE p.board_uid = ?", board); got != posts {
		t.Errorf("%d of %d posts have a category of the board", got, posts)
	}

	// 다른 게시판의 글이 분류를 가리키고 있어도 게시판을 지울 수 있다.
	spare := uint(testdb.Count(t, db, prefix, "SELECT MIN(uid) FROM {p}board_category WHERE board_uid = ?", other))
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET category_uid = ? WHERE uid = ?", spare, post)
	if err := repositories.NewRepository(db).Admin.RemoveBoardData(other); err != nil {
		t.Fatal(err)
	}
	if got := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post WHERE uid = ?", post); got != 1 {
		t.Error("removing a board removed a post of another board")
	}
}
