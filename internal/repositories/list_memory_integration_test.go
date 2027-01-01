package repositories_test

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

// 기억하지 않는 연결로 읽은 결과와 언제나 같아야 한다. 쓰기는 기억하는 연결로 한다.
func TestRememberedListsFollowEveryKindOfWrite(t *testing.T) {
	db, prefix := testdb.Open(t)
	config, err := mysql.ParseDSN(os.Getenv("NUBO_COMMUNITY_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT DATABASE()").Scan(&config.DBName); err != nil {
		t.Fatal(err)
	}
	plain, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	saved, fresh := repositories.NewRepository(db), repositories.NewRepository(plain)

	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	other := testdb.User(t, db, prefix, "other", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	board2, cat2 := testdb.Board(t, db, prefix, "open2", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = IF(uid = ?, 3, 0), level_view = 0", board2)
	random := rand.New(rand.NewSource(3))
	write := func(status int) uint {
		return testdb.Exec(t, db, prefix, `INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, '제목', '본문', 1, ?)`, board, []uint{writer, other}[random.Intn(2)], cat, status)
	}
	posts := []uint{}
	for i := range 12 {
		posts = append(posts, write([]int{0, 0, 0, 1, 2}[i%5]))
	}
	pick := func() uint { return posts[random.Intn(len(posts))] }

	read := func(repos *repositories.Repository) []any {
		var got []any
		keep := func(value any, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, value)
		}
		for _, viewer := range []uint{0, writer, other} {
			for page := uint(1); page < 3; page++ {
				keep(repos.Board.FindPosts(models.BoardListParam{BoardUid: board, UserUid: viewer, Page: page, Limit: 6}))
			}
			keep(repos.Board.GetNoticePosts(board, viewer))
			keep(repos.Board.GetPostReactionSummaries(posts, viewer))
			keep(repos.User.GetUserBlackList(viewer), nil)
			for _, level := range []int{0, 5} {
				viewer := models.ContentViewer{UserUid: viewer, Level: level}
				keep(repos.BoardView.GetWriterLatestPost(writer, viewer, 5))
				keep(repos.BoardView.GetWriterLatestComment(writer, viewer, 5))
			}
		}
		for _, post := range posts {
			prev, next := repos.BoardView.GetNeighborPostUids(board, post)
			got = append(got, prev, next)
			for _, viewer := range []uint{0, other} {
				item, err := repos.BoardView.GetPostItem(post, viewer)
				keep(item, ignoreMissing(err))
				keep(repos.Comment.GetComments(models.CommentListParam{PostUid: post, UserUid: viewer, Page: 1, Limit: 3}))
			}
		}
		latest, err := repos.Home.GetLatestPosts(models.HomePostParam{HomeLoadAllPostParam: models.HomeLoadAllPostParam{SinceUid: 9999, Bunch: 10}})
		keep(latest, err)
		batch := repos.Home.(repositories.HomeBatchEnricher)
		keep(batch.GetBoardBasicSettingsBatch([]uint{board, board2}))
		keep(batch.GetCategoriesBatch([]uint{cat, cat2}))
		keep(batch.GetCoverImagesBatch(posts))
		keep(batch.GetCommentCountsBatch(posts))
		keep(batch.GetWritersBatch([]uint{writer, other}))
		keep(repos.FollowUp.FindSpotlightPosts(models.ContentViewer{}, 1000, 5))
		if repos == saved {
			keep(repos.Board.GetTotalCount(models.BoardListParam{BoardUid: board}), nil)
		} else {
			// 글 수는 연결과 관계없이 기억하므로 직접 센다.
			var count uint
			err := db.QueryRow(testdb.Q(prefix, "SELECT COUNT(*) FROM {p}post WHERE board_uid = ? AND status IN (0, 2)"), board).Scan(&count)
			keep(count, err)
		}
		keep(repos.Board.GetMaxUid(models.TABLE_POST), nil)
		return got
	}

	steps := []struct {
		name string
		run  func() error
	}{
		{"새 글", func() error { posts = append(posts, write(random.Intn(3))); return nil }},
		{"글 고침", func() error {
			return saved.BoardEdit.UpdatePost(models.EditorModifyParam{EditorWriteParam: models.EditorWriteParam{
				BoardUid: board, UserUid: writer, CategoryUid: cat, Title: "고친 제목", Content: "고친 본문", IsNotice: random.Intn(2) == 0}, PostUid: pick()})
		}},
		{"글 지움", func() error { return saved.BoardView.RemovePost(pick()) }},
		{"글 옮김", func() error { return saved.BoardView.MovePost([]uint{board, board2}[random.Intn(2)], pick()) }},
		{"조회 수", func() error { saved.BoardView.UpdatePostHit(pick()); return nil }},
		{"댓글 리액션", func() error {
			testdb.Exec(t, db, prefix, `INSERT IGNORE INTO {p}comment_like (board_uid, comment_uid, user_uid, liked, reaction_type, timestamp)
				SELECT board_uid, uid, ?, 1, 1, 1 FROM {p}comment ORDER BY uid DESC LIMIT 1`, other)
			return nil
		}},
		{"댓글", func() error {
			_, err := saved.Comment.InsertComment(models.CommentWriteParam{BoardUid: board, PostUid: pick(), UserUid: writer, Content: "댓글"}, 0, 0, 0,
				models.UpdatePointParam{UserUid: writer, BoardUid: board, Point: 1})
			return err
		}},
		{"댓글 지움", func() error {
			testdb.Exec(t, db, prefix, "UPDATE {p}comment SET status = -1 ORDER BY uid LIMIT 1")
			testdb.Exec(t, db, prefix, "DELETE FROM {p}comment_like WHERE comment_uid IN (SELECT uid FROM {p}comment WHERE status = -1)")
			testdb.Exec(t, db, prefix, "DELETE FROM {p}comment WHERE status = -1")
			return nil
		}},
		{"리액션", func() error {
			testdb.Exec(t, db, prefix, `INSERT INTO {p}post_like (board_uid, post_uid, user_uid, liked, reaction_type, timestamp) VALUES (?, ?, ?, 1, 1, 1)
				ON DUPLICATE KEY UPDATE liked = 0, reaction_type = 3`, board, pick(), []uint{writer, other}[random.Intn(2)])
			return nil
		}},
		{"첨부 사진", func() error {
			post := pick()
			file := testdb.Exec(t, db, prefix, "INSERT INTO {p}file (board_uid, post_uid, name, path) VALUES (?, ?, 'a', '/a')", board, post)
			testdb.Exec(t, db, prefix, "INSERT INTO {p}file_thumbnail (file_uid, post_uid, path, full_path) VALUES (?, ?, '/a.webp', '/b.webp')", file, post)
			return nil
		}},
		{"태그", func() error {
			tag := testdb.Exec(t, db, prefix, "INSERT INTO {p}hashtag (name, used, timestamp) VALUES (?, 1, 1)", fmt.Sprint("태그", random.Int()))
			testdb.Exec(t, db, prefix, "INSERT INTO {p}post_hashtag (board_uid, post_uid, hashtag_uid) VALUES (?, ?, ?)", board, pick(), tag)
			return nil
		}},
		{"이름 바꿈", func() error {
			testdb.Exec(t, db, prefix, "UPDATE {p}user SET name = CONCAT(name, 'x') WHERE uid = ?", writer)
			return nil
		}},
		{"분류 이름", func() error {
			testdb.Exec(t, db, prefix, "UPDATE {p}board_category SET name = CONCAT(name, 'y') WHERE uid = ?", cat)
			return nil
		}},
		{"차단", func() error {
			testdb.Exec(t, db, prefix, "INSERT INTO {p}user_black_list (user_uid, black_uid) VALUES (?, ?)", writer, other)
			return nil
		}},
		{"다시 소개", func() error { return saved.FollowUp.SaveSpotlight(pick(), writer, uint64(random.Intn(999)), 5000) }},
		{"소개 끝", func() error { return saved.FollowUp.RemoveSpotlight(pick(), 900) }},
	}
	for round := range 200 {
		step := steps[random.Intn(len(steps))]
		if round < len(steps) {
			step = steps[round]
		}
		read(saved) // 바꾸기 전 결과를 기억하게 한다.
		if err := step.run(); err != nil {
			t.Fatal(step.name, err)
		}
		for range 2 {
			got, want := read(saved), read(fresh)
			for i := range want {
				if !reflect.DeepEqual(got[i], want[i]) {
					t.Fatalf("%d번째 %s 뒤 %d번 결과가 다르다\n got %+v\nwant %+v", round, step.name, i, got[i], want[i])
				}
			}
		}
	}
}

// 지운 글은 읽을 수 없는 것이 맞다.
func ignoreMissing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// 여러 요청이 함께 쓰는 결과를 한 요청이 고쳐도 다른 요청에 보이면 안 된다.
func TestRememberedListsAreNotShared(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status) VALUES (?, ?, ?, '제목', '비밀 본문', 1, 2)", board, writer, cat)
	param := models.BoardListParam{BoardUid: board, Page: 1, Limit: 5}
	for range 2 {
		posts, err := repos.Board.FindPosts(param)
		if err != nil || len(posts) != 1 || posts[0].Content != "비밀 본문" || posts[0].Writer.Badges != nil {
			t.Fatalf("%+v %v", posts, err)
		}
		posts[0].Content, posts[0].Title = "", ""
		posts[0].Writer.Badges = []models.UserBadge{{}}
	}
}

// 다른 글에 댓글이 달리거나 새 글이 올라오는 것만으로 기억한 글을 버리지 않아야 한다.
func TestPostVersionIgnoresOtherPosts(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	insert := "INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, status) VALUES (?, ?, ?, 't', 'c', 1, 0)"
	first, second := testdb.Exec(t, db, prefix, insert, board, writer, cat), testdb.Exec(t, db, prefix, insert, board, writer, cat)
	tables := []models.Table{models.TABLE_POST, models.TABLE_COMMENT, models.TABLE_USER}
	version := func(post uint) uint64 {
		t.Helper()
		value, ok := models.PostVersion(db, post, tables...)
		if !ok {
			t.Fatal("writes are not tracked")
		}
		return value
	}
	comment := func(post uint) {
		t.Helper()
		if _, err := repos.Comment.InsertComment(models.CommentWriteParam{BoardUid: board, PostUid: post, UserUid: writer, Content: "c"}, 0, 0, 0,
			models.UpdatePointParam{UserUid: writer, BoardUid: board, Point: 1}); err != nil {
			t.Fatal(err)
		}
	}
	was, all := version(first), func() uint64 { value, _ := models.TablesVersion(db, tables...); return value }
	before := all()
	comment(second)
	testdb.Exec(t, db, prefix, insert, board, writer, cat)
	if version(first) != was || all() == before {
		t.Fatal("a write elsewhere must change the lists but not this post")
	}
	unchanged := all()
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET title = 'x' WHERE uid = 0")
	if all() != unchanged {
		t.Fatal("a write that changed nothing was counted")
	}
	for name, write := range map[string]func(){
		"comment": func() { comment(first) },
		"other edit": func() {
			testdb.Exec(t, db, prefix, "UPDATE {p}post SET title = CONCAT(title, 'y') WHERE uid = ?", second)
		},
		"many writes": func() {
			for i := range uint(10_001) {
				if _, err := db.ExecContext(models.OnlyPost(100+i), testdb.Q(prefix, "UPDATE {p}comment SET content = CONCAT(content, 'z') WHERE uid = 1")); err != nil {
					t.Fatal(err)
				}
				if i%200 == 0 {
					_, _ = db.Exec(testdb.Q(prefix, "UPDATE {p}comment SET content = 'c' WHERE uid = 1"))
				}
			}
		},
	} {
		if was := version(first); func() bool { write(); return version(first) <= was }() {
			t.Fatalf("%s did not reach the post", name)
		}
	}
}
