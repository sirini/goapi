package services

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func titlesOf(posts []models.BoardListItem) string {
	titles := make([]string, len(posts))
	for i, post := range posts {
		titles[i] = post.Title
	}
	return strings.Join(titles, " ")
}

// 분류와 순서를 고른 목록, 넓힌 검색, 글 아래 앞뒤 글이 서로 같은 권한 규칙을 지키는지 본다.
func TestBoardListChoicesMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	board, plain := testdb.Board(t, db, prefix, "talk", int(models.BOARD_BOARD))
	tips := testdb.Exec(t, db, prefix, "INSERT INTO {p}board_category (board_uid, name) VALUES (?, 'tips')", board)
	other, _ := testdb.Board(t, db, prefix, "other", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET row_count = 3 WHERE uid = ?", board)
	testdb.User(t, db, prefix, "root", 1, 1)
	writer := testdb.User(t, db, prefix, "writer", 1, 1)
	reader := testdb.User(t, db, prefix, "reader", 1, 1)
	post := func(title string, category uint, status models.Status, hit int, content string) uint {
		t.Helper()
		return testdb.Exec(t, db, prefix, "INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, hit, status) VALUES (?, ?, ?, ?, ?, 1, ?, ?)",
			board, writer, category, title, content, hit, status)
	}
	a := post("a", plain, models.CONTENT_NORMAL, 5, "<p>apple</p>")
	b := post("b", tips, models.CONTENT_NORMAL, 9, `<p>pear <img src="x.webp"></p>`)
	c := post("c", tips, models.CONTENT_SECRET, 7, "<p>hidden pear</p>")
	d := post("d", plain, models.CONTENT_NORMAL, 0, "<p>-</p>")
	post("n", tips, models.CONTENT_NOTICE, 99, "<p>-</p>")
	post("gone", tips, models.CONTENT_REMOVED, 99, "<p>pear</p>")
	e := post("pear", plain, models.CONTENT_NORMAL, 1, "<p>-</p>")
	comment := func(post uint, status models.Status, content string) uint {
		t.Helper()
		return testdb.Exec(t, db, prefix, "INSERT INTO {p}comment (board_uid, post_uid, user_uid, content, submitted, status) VALUES (?, ?, ?, ?, 1, ?)", board, post, reader, content, status)
	}
	comment(d, models.CONTENT_NORMAL, "<p>grape</p>")
	grape := comment(d, models.CONTENT_NORMAL, "<p>grape</p>")
	comment(a, models.CONTENT_SECRET, "<p>melon</p>")
	comment(b, models.CONTENT_REMOVED, "<p>grape</p>")
	comment(c, models.CONTENT_NORMAL, "<p>grape</p>")
	for _, target := range []uint{a, a, d} {
		testdb.Exec(t, db, prefix, "INSERT INTO {p}post_like (board_uid, post_uid, user_uid, liked, reaction_type) SELECT ?, ?, u.uid, 1, 1 FROM {p}user u WHERE NOT EXISTS (SELECT 1 FROM {p}post_like l WHERE l.post_uid = ? AND l.user_uid = u.uid) LIMIT 1", board, target, target)
	}
	testdb.Exec(t, db, prefix, "INSERT INTO {p}file (board_uid, post_uid, name, path) VALUES (?, ?, 'photo.jpg', '/a'), (?, ?, 'manual.pdf', '/b'), (?, ?, 'x.zip', '/c')", board, a, board, d, board, c)

	list := func(param models.BoardListParam) models.BoardListResult {
		t.Helper()
		param.BoardUid = board
		if param.Limit == 0 {
			param.Limit = 10
		}
		result, err := service.Board.GetListItem(param)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	const secret = "A Secret Post"
	for _, test := range []struct {
		name   string
		param  models.BoardListParam
		titles string
		total  uint
	}{
		{"all", models.BoardListParam{}, "pear d " + secret + " b a", 5},
		{"category", models.BoardListParam{CategoryUid: tips}, secret + " b", 2},
		{"category of nothing", models.BoardListParam{CategoryUid: 999}, "", 0},
		{"category page", models.BoardListParam{CategoryUid: plain, Limit: 2, Page: 2}, "a", 3},
		{"views", models.BoardListParam{Sort: models.BOARD_SORT_VIEWS}, "b " + secret + " a pear d", 5},
		{"views page", models.BoardListParam{Sort: models.BOARD_SORT_VIEWS, Limit: 3, Page: 2}, "pear d", 5},
		{"views in category", models.BoardListParam{Sort: models.BOARD_SORT_VIEWS, CategoryUid: plain}, "a pear d", 3},
		{"likes", models.BoardListParam{Sort: models.BOARD_SORT_LIKES}, "a d pear " + secret + " b", 5},
		{"likes page across", models.BoardListParam{Sort: models.BOARD_SORT_LIKES, Limit: 3}, "a d pear", 5},
		{"likes last page", models.BoardListParam{Sort: models.BOARD_SORT_LIKES, Limit: 3, Page: 2}, secret + " b", 5},
		{"comments", models.BoardListParam{Sort: models.BOARD_SORT_COMMENTS}, "d " + secret + " a pear b", 5},
		{"title", models.BoardListParam{Keyword: "pear", Option: models.SEARCH_TITLE}, "pear", 1},
		{"title and body", models.BoardListParam{Keyword: "pear", Option: models.SEARCH_TITLE_CONTENT}, "pear b", 2},
		{"title and body as writer", models.BoardListParam{Keyword: "pear", Option: models.SEARCH_TITLE_CONTENT, UserUid: writer}, "pear c b", 3},
		{"title and body in category", models.BoardListParam{Keyword: "pear", Option: models.SEARCH_TITLE_CONTENT, CategoryUid: tips}, "b", 1},
		{"comment", models.BoardListParam{Keyword: "grape", Option: models.SEARCH_COMMENT}, "d", 1},
		{"secret comment", models.BoardListParam{Keyword: "melon", Option: models.SEARCH_COMMENT}, "", 0},
		{"secret comment as admin", models.BoardListParam{Keyword: "melon", Option: models.SEARCH_COMMENT, UserUid: 1}, "a", 1},
		{"writer in category", models.BoardListParam{Keyword: "writer", Option: models.SEARCH_WRITER, CategoryUid: tips}, secret + " b", 2},
		{"tag of nothing in category", models.BoardListParam{Keyword: "none", Option: models.SEARCH_TAG, CategoryUid: tips}, "", 0},
	} {
		result := list(test.param)
		if got := titlesOf(result.Posts); got != test.titles || result.TotalPostCount != test.total {
			t.Errorf("%s: %q (%d), want %q (%d)", test.name, got, result.TotalPostCount, test.titles, test.total)
		}
		if notices, want := len(result.Notices), map[bool]int{true: 0, false: 1}[test.param.Narrowed()]; notices != want {
			t.Errorf("%s: %d notices, want %d", test.name, notices, want)
		}
	}

	marks := ""
	for _, item := range list(models.BoardListParam{}).Posts {
		marks += fmt.Sprintf("%s:%v:%v ", item.Title, item.HasImage, item.HasFile)
	}
	if want := "pear:false:false d:false:true " + secret + ":false:false b:true:false a:true:false "; marks != want {
		t.Errorf("marks = %q, want %q", marks, want)
	}

	// 지운 댓글로는 바로 찾지 못한다.
	if err := service.Comment.Remove(models.CommentRemoveParam{BoardUid: board, UserUid: reader, RemoveTargetUid: grape}); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}comment SET status = -1 WHERE post_uid = ?", d)
	if got := titlesOf(list(models.BoardListParam{Keyword: "grape", Option: models.SEARCH_COMMENT}).Posts); got != "" {
		t.Errorf("removed comment still finds %q", got)
	}

	view := func(target uint, user uint, nearby uint) string {
		t.Helper()
		result, err := service.Board.GetViewItem(models.BoardViewParam{BoardUid: board, PostUid: target, UserUid: user, Nearby: nearby})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range result.Nearby {
			if item.Content != "" {
				t.Errorf("nearby post %q carries its body", item.Title)
			}
		}
		return titlesOf(result.Nearby)
	}
	for _, test := range []struct {
		target, nearby uint
		want           string
	}{
		{b, 3, secret + " b a"}, {e, 3, "pear d " + secret}, {a, 3, secret + " b a"}, {b, 0, ""}, {b, 100, "pear d " + secret + " b a"},
	} {
		if got := view(test.target, 0, test.nearby); got != test.want {
			t.Errorf("nearby %d of %d = %q, want %q", test.nearby, test.target, got, test.want)
		}
	}

	// 본문을 볼 수 없는 회원에게는 본문과 댓글 검색을 막고, 목록을 볼 수 없으면 앞뒤 글을 주지 않는다.
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_view = 5 WHERE uid = ?", board)
	service = NewService(repositories.NewRepository(db))
	for _, option := range []models.Search{models.SEARCH_CONTENT, models.SEARCH_TITLE_CONTENT, models.SEARCH_COMMENT} {
		if _, err := service.Board.GetListItem(models.BoardListParam{BoardUid: board, Limit: 10, UserUid: reader, Keyword: "apple", Option: option}); err == nil {
			t.Errorf("option %d searched bodies the reader cannot open", option)
		}
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_view = 0, level_list = 5 WHERE uid = ?", board)
	if got := view(b, reader, 3); got != "" {
		t.Errorf("nearby leaked %q to a member who cannot open the list", got)
	}
	_ = other
}
