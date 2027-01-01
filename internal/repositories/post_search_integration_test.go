package repositories_test

import (
	"database/sql"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

// 나누어 훑는 검색이 전체를 LIKE로 찾은 결과와 똑같아야 한다. 남의 비밀글은 개수에도 넣지 않는다.
func TestTextSearchMatchesFullScan(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	other := testdb.User(t, db, prefix, "other", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	board2, cat2 := testdb.Board(t, db, prefix, "open2", int(models.BOARD_BOARD))
	testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_list = 0, level_view = IF(uid = ?, 3, 0)", board2)
	defer repositories.SetSearchCountPatience(repositories.SetSearchCountPatience(time.Minute))

	random := rand.New(rand.NewSource(1))
	words := []string{"카메라", "Camera", "100%", "a_b", "감사합니다", "렌즈"}
	insert := func(boardUid, catUid, uid uint, status int) {
		word := func() string { return words[random.Intn(len(words))] }
		testdb.Exec(t, db, prefix, `INSERT INTO {p}post (uid, board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?)`, uid, boardUid, []uint{writer, other}[random.Intn(2)], catUid,
			word()+" "+word(), "<p>"+word()+"</p>", status)
	}
	// 번호 사이가 많이 비어 있어도 빠뜨리지 않아야 한다.
	next := uint(1)
	for i := 0; i < 400; i++ {
		next += uint(1 + random.Intn(60))
		if i%3 == 0 {
			insert(board2, cat2, next, 0)
		} else {
			insert(board, cat, next, []int{0, 0, 0, 1, 2, 2, -1}[random.Intn(7)])
		}
	}

	check := func(name string) {
		t.Helper()
		for _, option := range []models.Search{models.SEARCH_TITLE, models.SEARCH_CONTENT} {
			for _, keyword := range append(words, "camera", "메라", "없는말", "라 카", "%", "_") {
				for _, viewer := range []models.BoardListParam{{}, {UserUid: writer}, {UserUid: other}, {UserUid: other, SearchAllSecrets: true}} {
					status, args := "(status = 0 OR (status = 2 AND user_uid = ?))", []any{board, viewer.UserUid, "%" + keyword + "%"}
					if viewer.SearchAllSecrets {
						status, args = "status IN (0, 2)", []any{board, "%" + keyword + "%"}
					}
					want := queryUids(t, db, prefix, fmt.Sprintf("SELECT uid FROM {p}post WHERE board_uid = ? AND %s AND %s LIKE ? ORDER BY uid DESC", status, option.String()), args...)
					param := viewer
					param.BoardUid, param.Option, param.Keyword, param.Limit = board, option, keyword, 7
					label := fmt.Sprintf("%s %s %q user=%d all=%v", name, option.String(), keyword, viewer.UserUid, viewer.SearchAllSecrets)
					for _, page := range []uint{1, 2, uint(len(want))/7 + 1, uint(len(want))/7 + 3} {
						param.Page = page
						posts, err := repos.Board.FindPosts(param)
						if err != nil {
							t.Fatal(label, err)
						}
						got := []uint{}
						for _, post := range posts {
							got = append(got, post.Uid)
						}
						start := min(int(page-1)*7, len(want))
						if !slices.Equal(got, want[start:min(start+7, len(want))]) {
							t.Fatalf("%s page %d: got %v, want %v", label, page, got, want[start:min(start+7, len(want))])
						}
					}
					if got := repos.Board.GetTotalCount(param); got != uint(len(want)) {
						t.Fatalf("%s: count = %d, want %d", label, got, len(want))
					}
				}
			}
			for _, keyword := range append(words, "없는말", "%") {
				for _, level := range []int{0, 5} {
					hidden := board2
					if level > 0 || option == models.SEARCH_TITLE {
						hidden = 0
					}
					all := queryUids(t, db, prefix, fmt.Sprintf("SELECT uid FROM {p}post WHERE status = 0 AND board_uid <> ? AND %s LIKE ? ORDER BY uid DESC", option.String()), hidden, "%"+keyword+"%")
					// 끝까지 '더 보기'를 눌러 가며 모두 나오는지 본다.
					for since, step := uint(1<<31), 0; ; step++ {
						label := fmt.Sprintf("%s home %s %q level=%d step=%d", name, option.String(), keyword, level, step)
						posts, more, err := repos.Home.FindLatestPostsByTitleContent(models.HomePostParam{Viewer: models.ContentViewer{Level: level},
							HomeLoadAllPostParam: models.HomeLoadAllPostParam{Option: option, Keyword: keyword, SinceUid: since, Bunch: 20}})
						if err != nil || more {
							t.Fatal(label, more, err)
						}
						got := []uint{}
						for _, post := range posts {
							got = append(got, post.Uid)
						}
						if want := all[:min(20, len(all))]; !slices.Equal(got, want) {
							t.Fatalf("%s: got %v, want %v", label, got, want)
						}
						if all = all[len(got):]; len(got) == 0 {
							break
						}
						since = got[len(got)-1]
					}
				}
			}
		}
	}
	check("처음")
	insert(board, cat, next+5, 0)
	insert(board, cat, next+90, 2)
	check("새 글")

	all := queryUids(t, db, prefix, "SELECT uid FROM {p}post WHERE board_uid = ? AND status = 0 ORDER BY uid", board)
	if err := repos.BoardView.RemovePost(all[len(all)-1]); err != nil {
		t.Fatal(err)
	}
	check("삭제")
	if err := repos.BoardView.MovePost(board2, all[3]); err != nil {
		t.Fatal(err)
	}
	check("이동")
	if err := repos.BoardEdit.UpdatePost(models.EditorModifyParam{EditorWriteParam: models.EditorWriteParam{
		BoardUid: board, UserUid: writer, CategoryUid: cat, Title: "렌즈 없는말", Content: "없는말", IsSecret: true}, PostUid: all[5]}); err != nil {
		t.Fatal(err)
	}
	check("고침")

	// 저장한 검색 결과가 모르는 사이에 상태가 바뀐 글도 내보내지 않는다.
	param := models.BoardListParam{BoardUid: board, Option: models.SEARCH_TITLE, Keyword: "카메라", Limit: 7, Page: 1}
	before, err := repos.Board.FindPosts(param)
	if err != nil || len(before) == 0 {
		t.Fatal(before, err)
	}
	testdb.Exec(t, db, prefix, "UPDATE {p}post SET status = 2 WHERE uid = ?", before[0].Uid)
	after, err := repos.Board.FindPosts(param)
	if err != nil || slices.ContainsFunc(after, func(post models.BoardListItem) bool { return post.Uid == before[0].Uid }) {
		t.Fatal("a post that became secret stayed in the search result", err)
	}
}

// 기다리는 시간 안에 다 세지 못하면 어림한 값을 주고, 뒤에서 마저 세면 정확해진다.
func TestTextSearchCountSettles(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	defer repositories.SetSearchCountPatience(repositories.SetSearchCountPatience(0))
	// 최신 글이 모인 앞쪽에만 맞는 글이 있어 처음 어림은 크게 틀린다.
	for i := 1; i <= 300; i++ {
		title := "평범한 글"
		if i > 200 {
			title = "카메라"
		}
		testdb.Exec(t, db, prefix, `INSERT INTO {p}post (uid, board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, ?, ?, 'c', 1, 0)`, i*100, board, writer, cat, title)
	}
	param := models.BoardListParam{BoardUid: board, Option: models.SEARCH_TITLE, Keyword: "카메라", Limit: 10, Page: 1}
	if got := repos.Board.GetTotalCount(param); got <= 100 {
		t.Fatalf("first estimate = %d, want more than 100", got)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if got := repos.Board.GetTotalCount(param); got == 100 {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("count stayed at %d", got)
		}
	}
}

// 시간이 모자라면 찾은 만큼 답하고, 다시 물으면 이어서 찾아 끝내 모두 찾는다.
func TestTextSearchContinuesWhereItStopped(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	board, cat := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	defer repositories.SetSearchFindPatience(repositories.SetSearchFindPatience(0))
	want := []uint{}
	for i := 60; i > 0; i-- {
		content := "평범한 글"
		if i%20 == 1 {
			content = "드문말"
			want = append(want, uint(i*1000))
		}
		testdb.Exec(t, db, prefix, `INSERT INTO {p}post (uid, board_uid, user_uid, category_uid, title, content, submitted, status)
			VALUES (?, ?, ?, ?, 't', ?, 1, 0)`, i*1000, board, writer, cat, content)
	}
	param := models.BoardListParam{BoardUid: board, Option: models.SEARCH_CONTENT, Keyword: "드문말", Limit: 10, Page: 1}
	for rounds := 1; ; rounds++ {
		posts, more, err := repos.Board.FindPostsSoFar(param)
		if err != nil {
			t.Fatal(err)
		}
		got := []uint{}
		for _, post := range posts {
			got = append(got, post.Uid)
		}
		if !slices.Equal(got, want[:len(got)]) {
			t.Fatalf("round %d: got %v, want the first of %v", rounds, got, want)
		}
		if rounds == 1 && !more {
			t.Fatal("the first answer claims to be complete")
		}
		if !more {
			if len(got) != len(want) {
				t.Fatalf("finished with %v, want %v", got, want)
			}
			break
		}
		if rounds > 200 {
			t.Fatal("the search never finished")
		}
	}
	// 통합 검색도 이어서 찾는다. 새 번호를 물어도 앞에서 찾은 것을 쓴다.
	for rounds := 1; ; rounds++ {
		posts, more, err := repos.Home.FindLatestPostsByTitleContent(models.HomePostParam{Viewer: models.ContentViewer{Level: 9},
			HomeLoadAllPostParam: models.HomeLoadAllPostParam{Option: models.SEARCH_CONTENT, Keyword: "드문말", SinceUid: want[0], Bunch: 20}})
		if err != nil || rounds > 200 {
			t.Fatal(rounds, err)
		}
		if !more {
			if len(posts) != 2 || posts[0].Uid != want[1] || posts[1].Uid != want[2] || rounds < 2 {
				t.Fatalf("%d rounds: %+v", rounds, posts)
			}
			break
		}
	}
	// 한 쪽을 채웠으면 더 찾지 않아도 끝난 것이다.
	param.Keyword, param.Limit = "평범", 1
	repositories.SetSearchFindPatience(time.Minute)
	if posts, more, err := repos.Board.FindPostsSoFar(param); err != nil || more || len(posts) != 1 {
		t.Fatal(posts, more, err)
	}
}

func queryUids(t *testing.T, db *sql.DB, prefix string, query string, args ...any) []uint {
	t.Helper()
	rows, err := db.Query(testdb.Q(prefix, query), args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	uids := []uint{}
	for rows.Next() {
		var uid uint
		if err := rows.Scan(&uid); err != nil {
			t.Fatal(err)
		}
		uids = append(uids, uid)
	}
	return uids
}
