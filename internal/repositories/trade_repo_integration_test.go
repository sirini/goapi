package repositories

import (
	"testing"

	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

// MySQL은 값이 그대로인 UPDATE를 0행 변경으로 보고한다. 제목만 고쳐도 저장돼야 한다.
func TestUpdateTradePostMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	seller := testdb.User(t, db, prefix, "seller", 1, 1)
	boardUid, categoryUid := testdb.Board(t, db, prefix, "market", int(models.BOARD_TRADE))
	repo := NewNuboTradeRepository(db)

	write := models.TradeWriteParam{
		EditorWriteParam: models.EditorWriteParam{BoardUid: boardUid, UserUid: seller, CategoryUid: categoryUid, Title: "first", Content: "<p>body</p>"},
		TradeCommonItem:  models.TradeCommonItem{Brand: "b", Price: 1000, Currency: "KRW"},
	}
	postUid, err := repo.InsertTradePost(write, models.UpdatePointParam{UserUid: seller, BoardUid: boardUid, Action: models.POINT_ACTION_WRITE})
	if err != nil {
		t.Fatal(err)
	}
	modify := models.TradeModifyParam{
		EditorModifyParam: models.EditorModifyParam{EditorWriteParam: write.EditorWriteParam, PostUid: postUid},
		TradeCommonItem:   write.TradeCommonItem,
	}

	modify.Title = "title only"
	if err := repo.UpdateTradePost(modify); err != nil {
		t.Fatalf("title-only edit failed: %v", err)
	}
	modify.Price = 900
	if err := repo.UpdateTradePost(modify); err != nil {
		t.Fatalf("price-only edit failed: %v", err)
	}
	for range 3 {
		if err := repo.UpdateTradePost(modify); err != nil {
			t.Fatalf("unchanged save failed: %v", err)
		}
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post p JOIN {p}trade t ON t.post_uid = p.uid WHERE p.title = 'title only' AND t.price = 900"); n != 1 {
		t.Fatal("edited values were not stored")
	}

	wrongBoard := modify
	wrongBoard.BoardUid = boardUid + 100
	if err := repo.UpdateTradePost(wrongBoard); err == nil {
		t.Fatal("a post of another board was edited")
	}
	testdb.Exec(t, db, prefix, "DELETE FROM {p}trade WHERE post_uid = ?", postUid)
	modify.Title = "must roll back"
	if err := repo.UpdateTradePost(modify); err == nil {
		t.Fatal("missing trade metadata was accepted")
	}
	if n := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post WHERE title = 'must roll back'"); n != 0 {
		t.Fatal("post change was not rolled back")
	}
}
