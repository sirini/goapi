package repositories_test

import (
	"testing"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

// 메모리에 둔 게시판 설정과 권한이 변경 요청 중에도, 끝난 뒤에도 옛 값을 내지 않는지 확인한다.
func TestBoardSettingsFollowChanges(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	board, _ := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	manager := testdb.User(t, db, prefix, "manager", 1, 0)
	changes.EnableSettings()
	t.Cleanup(changes.DisableSettings)

	check := func(when string, wantLevel int, wantName string, wantAdmin uint) {
		t.Helper()
		config := repos.Board.GetBoardConfig(board)
		level, _ := repos.BoardView.GetNeededLevelPoint(board, models.BOARD_ACTION_VIEW)
		if config.Level.View != wantLevel || level != wantLevel || config.Name != wantName {
			t.Fatalf("%s: config=%d/%s need=%d, want %d/%s", when, config.Level.View, config.Name, level, wantLevel, wantName)
		}
		if got := repos.Auth.GetAdminUid(board).Board; got != wantAdmin {
			t.Fatalf("%s: admin=%d, want %d", when, got, wantAdmin)
		}
		if repos.Board.GetBoardUidById("open") != board {
			t.Fatalf("%s: board id not found", when)
		}
	}
	set := func(level int, name string, admin uint) {
		testdb.Exec(t, db, prefix, "UPDATE {p}board SET level_view = ?, name = ?, admin_uid = ? WHERE uid = ?", level, name, admin, board)
	}

	set(0, "a", 1)
	check("처음", 0, "a", 1)
	changes.Begin()
	set(9, "b", manager)
	check("변경 요청 처리 중", 9, "b", manager)
	changes.End(changes.Change{})
	check("변경 요청이 끝난 뒤", 9, "b", manager)

	// 없는 게시판은 저장하지 않는다. 만들어지면 바로 보여야 한다.
	if repos.Board.GetBoardUidById("later") != 0 {
		t.Fatal("없는 게시판을 찾았다")
	}
	later, _ := testdb.Board(t, db, prefix, "later", int(models.BOARD_BOARD))
	if got := repos.Board.GetBoardUidById("later"); got != later {
		t.Fatalf("got %d, want %d", got, later)
	}

	// 받은 분류 목록을 고쳐도 다음 요청에 섞이지 않는다.
	config := repos.Board.GetBoardConfig(board)
	want := config.Category[0].Name
	config.Category[0].Name = "바뀜"
	if got := repos.Board.GetBoardConfig(board).Category[0].Name; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestHitBufferKeepsEveryView(t *testing.T) {
	db, prefix := testdb.Open(t)
	repos := repositories.NewRepository(db)
	writer := testdb.User(t, db, prefix, "writer", 1, 0)
	board, category := testdb.Board(t, db, prefix, "open", int(models.BOARD_BOARD))
	post := func() uint {
		return testdb.Exec(t, db, prefix, `INSERT INTO {p}post (board_uid, user_uid, category_uid, title, content, submitted, hit)
			VALUES (?, ?, ?, 't', 'c', 1, 5)`, board, writer, category)
	}
	first, second, untouched := post(), post(), post()
	stop := repositories.StartHitBuffer(db)
	for range 3 {
		repos.BoardView.UpdatePostHit(first)
	}
	repos.BoardView.UpdatePostHit(second)
	stop()
	stop()
	repos.BoardView.UpdatePostHit(second) // 멈춘 뒤에는 바로 쓴다.
	for uid, want := range map[uint]uint{first: 8, second: 7, untouched: 5} {
		var hit uint
		if err := db.QueryRow(testdb.Q(prefix, "SELECT hit FROM {p}post WHERE uid = ?"), uid).Scan(&hit); err != nil || hit != want {
			t.Fatalf("post %d: hit=%d err=%v, want %d", uid, hit, err, want)
		}
	}
}
