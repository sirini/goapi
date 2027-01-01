package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestPostsKeepACategoryOfTheirOwnBoardMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	_, foreign := testdb.Board(t, db, prefix, "other", int(models.BOARD_BOARD))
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

}

// 게시판의 분류를 "이름:글 수"로 이어 붙인다.
func categoriesOf(t *testing.T, service *Service, board uint) string {
	t.Helper()
	items, err := service.Admin.GetBoardCategories(board)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, 0, len(items))
	for _, item := range items {
		lines = append(lines, item.Name+":"+string(rune('0'+item.Posts)))
	}
	return strings.Join(lines, ",")
}

func strayPosts(t *testing.T, db *sql.DB, prefix string) int {
	t.Helper()
	return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post p LEFT JOIN {p}board_category c ON c.uid = p.category_uid AND c.board_uid = p.board_uid WHERE c.uid IS NULL")
}

func TestAdministratorsEditCategoriesMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	board, open := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	other, foreign := testdb.Board(t, db, prefix, "other", int(models.BOARD_BOARD))
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	group := uint(testdb.Count(t, db, prefix, "SELECT group_uid FROM {p}board WHERE uid = ?", board))
	write := func(board, category uint) uint {
		t.Helper()
		post, err := service.Board.WritePost(models.EditorWriteParam{Context: t.Context(), BoardUid: board, CategoryUid: category, UserUid: writer, Title: "title", Content: "<p>본문</p>"})
		if err != nil {
			t.Fatal(err)
		}
		return post
	}
	form := models.AdminBoardModifyParam{BoardUid: board, AdminBoardCreateParam: models.AdminBoardCreateParam{Id: "talk", Name: "talk", RowCount: 20, Width: 1000, AdminUid: 1, GroupUid: group}}
	save := func(edit models.CategoryEdit) error {
		param := form
		param.CategoryEdit = &edit
		return service.Admin.ModifyExistBoard(param)
	}
	uidOf := func(name string) uint {
		t.Helper()
		return uint(testdb.Count(t, db, prefix, "SELECT uid FROM {p}board_category WHERE board_uid = ? AND name = ?", board, name))
	}
	expect := func(step, want string) {
		t.Helper()
		if got := categoriesOf(t, service, board); got != want {
			t.Errorf("%s: %q, want %q", step, got, want)
		}
		if got := strayPosts(t, db, prefix); got != 0 {
			t.Errorf("%s: %d posts lost their category", step, got)
		}
	}
	first := write(board, open)
	write(board, open)

	// 더하고, 이름을 바꾸고, 순서를 바꾼다. 이름을 바꿔도 글은 따라온다.
	if err := save(models.CategoryEdit{Items: []models.Pair{{Name: "  새   소식 "}, {Uid: open, Name: "Q&A, 질문"}}}); err != nil {
		t.Fatal(err)
	}
	expect("rename", "새 소식:0,Q&amp;A, 질문:2")
	news := uidOf("새 소식")
	if got := service.Board.GetBoardConfig(board).Category; len(got) != 2 || got[0].Uid != news {
		t.Errorf("board categories = %v", got)
	}
	third := write(board, 0)
	expect("first category is the default", "새 소식:1,Q&amp;A, 질문:2")

	// 지운 분류의 글은 고른 분류로 간다. 같은 저장에서 새로 만든 분류여도 된다. 지운 글도 함께 옮긴다.
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET status = -1 WHERE uid = ?", first)
	astray := write(other, foreign)
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET category_uid = ? WHERE uid = ?", open, astray)
	if err := save(models.CategoryEdit{Items: []models.Pair{{Uid: news, Name: "새 소식"}, {Name: "모음"}}, Removed: []models.RemovedCategory{{Uid: open, To: 1}}}); err != nil {
		t.Fatal(err)
	}
	expect("remove", "새 소식:1,모음:1")
	all := uidOf("모음")
	if got := testdb.Count(t, db, prefix, "SELECT category_uid FROM {p}post WHERE uid = ?", first); uint(got) != all {
		t.Errorf("a trashed post moved to %d, want %d", got, all)
	}
	if got := testdb.Count(t, db, prefix, "SELECT category_uid FROM {p}post WHERE uid = ?", astray); uint(got) != foreign {
		t.Errorf("a post of another board moved to %d, want %d", got, foreign)
	}

	// 받을 수 없는 요청은 아무것도 바꾸지 않는다.
	before := categoriesOf(t, service, board)
	keep := []models.Pair{{Uid: news, Name: "새 소식"}, {Uid: all, Name: "모음"}}
	for name, step := range map[string]struct {
		edit models.CategoryEdit
		want error
	}{
		"nothing left":     {models.CategoryEdit{Removed: []models.RemovedCategory{{Uid: news}, {Uid: all}}}, repositories.ErrLastCategory},
		"empty name":       {models.CategoryEdit{Items: append([]models.Pair{{Name: " "}}, keep...)}, ErrCategoryName},
		"long name":        {models.CategoryEdit{Items: append([]models.Pair{{Name: strings.Repeat("가", 31)}}, keep...)}, ErrCategoryName},
		"same name":        {models.CategoryEdit{Items: append([]models.Pair{{Name: "모음"}}, keep...)}, ErrCategoryDuplicate},
		"unmentioned":      {models.CategoryEdit{Items: keep[:1]}, repositories.ErrCategoriesChanged},
		"kept and removed": {models.CategoryEdit{Items: keep, Removed: []models.RemovedCategory{{Uid: all}}}, repositories.ErrCategoriesChanged},
		"foreign":          {models.CategoryEdit{Items: append([]models.Pair{{Uid: foreign, Name: "x"}}, keep...)}, repositories.ErrCategoriesChanged},
		"foreign removal":  {models.CategoryEdit{Items: keep, Removed: []models.RemovedCategory{{Uid: foreign}}}, repositories.ErrCategoriesChanged},
		"bad target":       {models.CategoryEdit{Items: append([]models.Pair{{Name: "더함"}}, keep[:1]...), Removed: []models.RemovedCategory{{Uid: all, To: 2}}}, repositories.ErrCategoriesChanged},
	} {
		if err := save(step.edit); !errors.Is(err, step.want) {
			t.Errorf("%s: %v, want %v", name, err, step.want)
		}
	}
	expect("refused edits", before)

	// 이름만 보내는 예전 방식도 이름이 같은 분류와 그 글을 지킨다. 빈 목록과 받은 그대로의 목록은 아무것도 바꾸지 않는다.
	for _, step := range [][2]string{{`""`, before}, {`"모음, 잡담,잡담"`, "모음:2,잡담:0"}, {`["잡담","모음","a,b"]`, "잡담:0,모음:2,a,b:0"}, {`"잡담,모음,a,b"`, "잡담:0,모음:2,a,b:0"}} {
		param := form
		if err := json.Unmarshal([]byte(`{"categories":`+step[0]+`}`), &param); err != nil {
			t.Fatal(err)
		}
		if err := service.Admin.ModifyExistBoard(param); err != nil {
			t.Fatal(err)
		}
		expect("names "+step[0], step[1])
	}

	// 다른 게시판으로 옮긴 글은 같은 이름의 분류를 이어 가고, 없으면 첫 분류로 간다.
	testdb.Exec(t, db, prefix, "INSERT INTO {p}board_category (board_uid, name) VALUES (?, '모음')", other)
	repos := repositories.NewRepository(db)
	for _, step := range []struct {
		post uint
		want string
	}{{third, "모음"}, {write(board, uidOf("잡담")), "open"}} {
		if err := repos.BoardView.MovePost(other, step.post); err != nil {
			t.Fatal(err)
		}
		var name string
		if err := db.QueryRow(testdb.Q(prefix, "SELECT c.name FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid AND c.board_uid = p.board_uid WHERE p.uid = ?"), step.post).Scan(&name); err != nil || name != step.want {
			t.Errorf("a moved post has category %q (%v), want %q", name, err, step.want)
		}
	}

	// 분류로 찾을 때 이름이 같은 다른 게시판의 분류와 섞이지 않는다.
	for id, want := range map[uint]int{board: 1, other: 1} {
		list, err := service.Board.GetListItem(models.BoardListParam{BoardUid: id, UserUid: writer, Page: 1, Limit: 20, Option: models.SEARCH_CATEGORY, Keyword: "모음"})
		if err != nil || len(list.Posts) != want || int(list.TotalPostCount) != want {
			t.Errorf("board %d has %d posts of %d in the category (%v), want %d", id, len(list.Posts), list.TotalPostCount, err, want)
		}
	}

	// 다른 게시판의 글이 분류를 가리키고 있어도 게시판을 지울 수 있다.
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET category_uid = ? WHERE uid = ?", foreign, first)
	if _, err := repos.Admin.RemoveBoardData(other); err != nil {
		t.Fatal(err)
	}
	expect("removing another board", "잡담:0,모음:1,a,b:0")
	if got := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post WHERE uid = ?", first); got != 1 {
		t.Error("removing a board removed a post of another board")
	}
}

func TestNewBoardsGetTheirCategoriesMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	group := uint(testdb.Count(t, db, prefix, "SELECT MIN(uid) FROM {p}group"))
	for id, step := range map[string]struct {
		names models.CategoryNames
		want  string
	}{
		"short": {models.CategoryNames{"a", "b"}, "a:0,b:0"},
		"none":  {nil, "qna:0,news:0,humor:0"},
		"tidy":  {models.CategoryNames{" 일반", "", "일반", "정보 "}, "일반:0,정보:0"},
	} {
		board, err := service.Admin.CreateNewBoard(models.AdminBoardCreateParam{Id: id, Name: id, GroupUid: group, AdminUid: 1, RowCount: 20, Width: 1000, SkinKey: "nubo-minimal-board", Categories: step.names})
		if err != nil {
			t.Fatal(err)
		}
		if got := categoriesOf(t, service, board); got != step.want {
			t.Errorf("%s: %q, want %q", id, got, step.want)
		}
	}
	if _, err := service.Admin.CreateNewBoard(models.AdminBoardCreateParam{Id: "wrong", Name: "wrong", GroupUid: group, AdminUid: 1, Categories: models.CategoryNames{strings.Repeat("a", 31)}}); !errors.Is(err, ErrCategoryName) {
		t.Errorf("a long category name = %v", err)
	}
	if got := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}board WHERE id = 'wrong'"); got != 0 {
		t.Error("a board without categories was left behind")
	}
}

// 분류를 지우는 동안 그 분류로 글이 올라와도, 글이 실패하거나 분류를 잃지 않는다.
func TestWritingWhileCategoriesAreRemovedMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	service := NewService(repos)
	board, _ := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	for round := range 8 {
		items, err := service.Admin.GetBoardCategories(board)
		if err != nil {
			t.Fatal(err)
		}
		old := items[0].Uid
		var work sync.WaitGroup
		for range 6 {
			work.Go(func() {
				if _, err := service.Board.WritePost(models.EditorWriteParam{Context: t.Context(), BoardUid: board, CategoryUid: old, UserUid: writer, Title: "title", Content: "<p>본문</p>"}); err != nil {
					t.Errorf("round %d: write: %v", round, err)
				}
			})
		}
		work.Go(func() {
			if err := repos.Admin.SaveCategories(board, models.CategoryEdit{Items: []models.Pair{{Name: "next"}}, Removed: []models.RemovedCategory{{Uid: old}}}); err != nil {
				t.Errorf("round %d: save: %v", round, err)
			}
		})
		work.Wait()
	}
	if got := categoryPosts(t, db, prefix, board); got != 48 || strayPosts(t, db, prefix) != 0 {
		t.Errorf("%d of 48 posts are in the last category", got)
	}
}

func categoryPosts(t *testing.T, db *sql.DB, prefix string, board uint) int {
	t.Helper()
	return testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post p JOIN {p}board_category c ON c.uid = p.category_uid WHERE c.board_uid = ?", board)
}

func TestInstallRepairsPostCategoriesMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	board, _ := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	empty, only := testdb.Board(t, db, prefix, "empty", int(models.BOARD_BOARD))
	_, foreign := testdb.Board(t, db, prefix, "other", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "INSERT INTO {p}board_category (board_uid, name, sort) VALUES (?, 'later', 1)", board)
	kept := testdb.Count(t, db, prefix, "SELECT uid FROM {p}board_category WHERE name = 'later'")
	for _, step := range [][3]int{{int(board), int(foreign), 0}, {int(board), int(foreign), -1}, {int(board), kept, 0}, {int(empty), int(foreign), 0}} {
		testdb.Exec(t, db, prefix, "INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, modified, status) VALUES (?, 1, ?, 't', 'c', 5, 0, ?)", step[0], step[1], step[2])
	}
	testdb.Exec(t, db, prefix, "DELETE FROM {p}board_category WHERE uid = ?", only)
	testdb.Exec(t, db, prefix, "ALTER TABLE {p}board_category DROP COLUMN sort, MODIFY COLUMN name VARCHAR(30) NOT NULL DEFAULT ''")
	for range 2 {
		if err := configs.InstallSchema(db, prefix); err != nil {
			t.Fatal(err)
		}
		if got := strayPosts(t, db, prefix); got != 0 {
			t.Errorf("%d posts still have a category of another board", got)
		}
		if got := categoriesOf(t, service, board); got != "open:1,later:1" {
			t.Errorf("repaired board = %q", got)
		}
		if got := categoriesOf(t, service, empty); got != "일반:1" {
			t.Errorf("board without categories = %q", got)
		}
		if got := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}post WHERE modified <> 0"); got != 0 {
			t.Error("the repair marked posts as edited")
		}
	}
}
