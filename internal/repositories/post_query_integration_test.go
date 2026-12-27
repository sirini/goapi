package repositories_test

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

// 색인만으로 고르는 새 질의가 전체를 훑어 정렬한 결과와 똑같은지 확인한다.
func TestPostListsMatchFullScan(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	other := testdb.User(t, db, prefix, "other", 1, 0)
	open1, cat1 := testdb.Board(t, db, prefix, "open1", int(models.BOARD_BOARD))
	open2, cat2 := testdb.Board(t, db, prefix, "open2", int(models.BOARD_BOARD))
	hidden, cat3 := testdb.Board(t, db, prefix, "hidden", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = 0, level_view = 0, row_count = 7")
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = 5, level_view = 5 WHERE uid = ?", hidden)

	random := rand.New(rand.NewSource(1))
	boards, cats := []uint{open1, open2, hidden}, []uint{cat1, cat2, cat3}
	statuses := []int{0, 0, 0, 0, 0, 1, 2, -1}
	for i := 0; i < 400; i++ {
		b := random.Intn(3)
		who := []uint{writer, other}[random.Intn(2)]
		testdb.Exec(t, db, prefix, `INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, 't', 'c', ?, ?)`, boards[b], who, cats[b], i, statuses[random.Intn(len(statuses))])
	}
	testdb.Exec(t, db, prefix, `INSERT INTO {p}comment (reply_uid, board_uid, post_uid, user_uid, content, submitted, status)
		SELECT 0, board_uid, uid, ?, 'c', 1, IF(uid % 5 = 0, -1, 0) FROM {p}post`, writer)
	testdb.Exec(t, db, prefix, `INSERT INTO {p}comment_like (board_uid, comment_uid, user_uid, liked, reaction_type, timestamp)
		SELECT board_uid, uid, ?, 1, 1, 1 FROM {p}comment WHERE uid % 2 = 0`, other)

	uids := func(query string, args ...any) []uint {
		t.Helper()
		rows, err := db.Query(testdb.Q(prefix, query), args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		result := []uint{}
		for rows.Next() {
			var uid uint
			if err := rows.Scan(&uid); err != nil {
				t.Fatal(err)
			}
			result = append(result, uid)
		}
		return result
	}
	same := func(name string, got, want []uint) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
	}
	checkBoards := func(name string) {
		t.Helper()
		for _, board := range boards {
			want := uids("SELECT uid FROM {p}post WHERE board_uid = ? AND status IN (0, 2) ORDER BY uid DESC", board)
			if got := repos.Board.GetTotalCount(models.BoardListParam{BoardUid: board}); got != uint(len(want)) {
				t.Fatalf("%s: board %d count = %d, want %d", name, board, got, len(want))
			}
			for _, page := range []uint{1, 2, uint(len(want))/7 + 1, uint(len(want))/7 + 3} {
				posts, err := repos.Board.FindPosts(models.BoardListParam{BoardUid: board, Page: page, Limit: 7})
				if err != nil {
					t.Fatal(err)
				}
				got := []uint{}
				for _, post := range posts {
					got = append(got, post.Uid)
				}
				start := min(int(page-1)*7, len(want))
				same(name, got, want[start:min(start+7, len(want))])
			}
		}
	}

	defer repositories.SetFarPageOffset(repositories.SetFarPageOffset(1))
	checkBoards("처음")

	// 새 글, 삭제, 게시판 이동, 공지 전환 뒤에도 개수와 쪽이 맞아야 한다.
	testdb.Exec(t, db, prefix, `INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status) VALUES (?, ?, ?, 'n', 'n', 1, 0)`, open1, writer, cat1)
	checkBoards("새 글")
	first := uids("SELECT uid FROM {p}post WHERE board_uid = ? AND status = 0 ORDER BY uid LIMIT 3", open1)
	if err := repos.BoardView.RemovePost(first[0]); err != nil {
		t.Fatal(err)
	}
	checkBoards("삭제")
	if err := repos.BoardView.MovePost(open2, first[1]); err != nil {
		t.Fatal(err)
	}
	checkBoards("이동")
	if err := repos.BoardEdit.UpdatePost(models.EditorModifyParam{EditorWriteParam: models.EditorWriteParam{
		BoardUid: open1, UserUid: writer, CategoryUid: cat1, Title: "t", Content: "c", IsNotice: true}, PostUid: first[2]}); err != nil {
		t.Fatal(err)
	}
	checkBoards("공지 전환")

	for _, viewer := range []models.ContentViewer{{}, {UserUid: writer, Level: 1}, {UserUid: other, Level: 9}} {
		latest, err := repos.Home.GetLatestPosts(models.HomePostParam{ViewerLevel: viewer.Level,
			HomeLoadAllPostParam: models.HomeLoadAllPostParam{SinceUid: 350, Bunch: 20}})
		if err != nil {
			t.Fatal(err)
		}
		got := []uint{}
		for _, post := range latest {
			got = append(got, post.Uid)
		}
		same("첫 화면", got, uids(`SELECT p.uid FROM {p}post p JOIN {p}board b ON b.uid = p.board_uid
			WHERE p.status = 0 AND b.level_list <= ? AND p.uid < 350 ORDER BY p.uid DESC LIMIT 20`, viewer.Level))

		posts, err := repos.BoardView.GetWriterLatestPost(writer, viewer, 9)
		if err != nil {
			t.Fatal(err)
		}
		got = []uint{}
		for _, post := range posts {
			got = append(got, post.PostUid)
			if post.Board.Id == "" {
				t.Fatalf("board info is missing: %+v", post)
			}
		}
		same("작성자 최근 글", got, uids(`SELECT p.uid FROM {p}post p JOIN {p}board b ON b.uid = p.board_uid
			WHERE p.user_uid = ? AND b.level_list <= ? AND (p.status IN (0, 1) OR (p.status = 2 AND p.user_uid = ?))
			ORDER BY p.uid DESC LIMIT 9`, writer, viewer.Level, viewer.UserUid))

		comments, err := repos.BoardView.GetWriterLatestComment(writer, viewer, 9)
		if err != nil {
			t.Fatal(err)
		}
		got, likes := []uint{}, uint(0)
		for _, comment := range comments {
			got = append(got, comment.PostUid)
			likes += comment.Like
		}
		same("작성자 최근 댓글", got, uids(`SELECT c.post_uid FROM {p}comment c JOIN {p}post p ON p.uid = c.post_uid JOIN {p}board b ON b.uid = p.board_uid
			WHERE c.user_uid = ? AND c.status != -1 AND b.level_view <= ? AND (p.status IN (0, 1) OR (p.status = 2 AND p.user_uid = ?))
			ORDER BY c.uid DESC LIMIT 9`, writer, viewer.Level, viewer.UserUid))
		if likes == 0 {
			t.Fatal("comment likes must be counted by comment")
		}
	}
}
