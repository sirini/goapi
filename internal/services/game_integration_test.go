package services

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestGameWeekStartsOnMonday(t *testing.T) {
	for day, want := range map[string]uint{
		"2026-12-21": 20261221, // 월요일
		"2026-12-27": 20261221, // 일요일
		"2026-12-28": 20261228,
		"2027-01-01": 20261228, // 해가 바뀌어도 같은 주
	} {
		at, _ := time.Parse("2006-01-02", day)
		if got := gameWeek(at); got != want {
			t.Errorf("gameWeek(%s) = %d, want %d", day, got, want)
		}
	}
}

func TestTypingRulesRejectImpossibleRecords(t *testing.T) {
	check := func(mode string, score uint, playMs uint, detail string) bool {
		values := map[string]any{}
		if err := json.Unmarshal([]byte(detail), &values); err != nil {
			t.Fatal(err)
		}
		return gameRules["typing"].modes[mode](models.GameScoreParam{Score: score, PlayMs: playMs}, values)
	}
	for name, test := range map[string]struct {
		mode   string
		score  uint
		playMs uint
		detail string
		want   bool
	}{
		"steady text":             {"text-ko", 412, 60_000, `{"keys": 420}`, true},
		"score above typed keys":  {"text-ko", 900, 60_000, `{"keys": 420}`, false},
		"faster than any person":  {"code-c", 2400, 30_000, `{"keys": 1200}`, false},
		"short code at speed":     {"code-c", 610, 9_400, `{"keys": 96}`, true},
		"text with too few keys":  {"text-en", 300, 5_000, `{"keys": 25}`, false},
		"no keys reported":        {"text-en", 300, 60_000, `{}`, false},
		"keys sent as text":       {"text-en", 300, 60_000, `{"keys": "300"}`, false},
		"long drop game":          {"drop-ko", 21_500, 180_000, `{"keys": 900}`, true},
		"drop points beyond keys": {"drop-en", 90_000, 180_000, `{"keys": 900}`, false},
		"drop over in a moment":   {"drop-en", 500, 8_000, `{"keys": 60}`, false},
	} {
		if got := check(test.mode, test.score, test.playMs, test.detail); got != test.want {
			t.Errorf("%s: plausible = %v, want %v", name, got, test.want)
		}
	}
}

func TestCleaningScoresMustMatchTheClock(t *testing.T) {
	for name, test := range map[string]struct {
		mode   string
		score  uint
		playMs uint
		detail map[string]any
		want   bool
	}{
		"steady cleaning":        {"65", 3_600_000 - 180_500, 180_500, map[string]any{"misses": 0.0}, true},
		"misses cost three secs": {"65", 3_600_000 - 186_500, 180_500, map[string]any{"misses": 2.0}, true},
		"misses left out":        {"65", 3_600_000 - 180_500, 180_500, map[string]any{"misses": 2.0}, false},
		"score above the clock":  {"tkl", 3_590_000, 180_500, map[string]any{"misses": 0.0}, false},
		"faster than any hand":   {"full", 3_600_000 - 30_000, 30_000, map[string]any{"misses": 0.0}, false},
		"small pad is quick":     {"pad", 3_600_000 - 24_000, 24_000, map[string]any{"misses": 0.0}, true},
		"no misses reported":     {"pad", 3_600_000 - 24_000, 24_000, map[string]any{}, false},
		"negative misses":        {"pad", 3_600_000 - 24_000, 24_000, map[string]any{"misses": -1.0}, false},
	} {
		if got := gameRules["clean"].modes[test.mode](models.GameScoreParam{Score: test.score, PlayMs: test.playMs}, test.detail); got != test.want {
			t.Errorf("%s: plausible = %v, want %v", name, got, test.want)
		}
	}
}

func TestGameScoresMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewNuboGameService(repositories.NewRepository(db))
	clock := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	service.now = func() time.Time { return clock }
	fast := testdb.User(t, db, prefix, "fast", 1, 1)
	slow := testdb.User(t, db, prefix, "slow", 1, 1)
	banned := testdb.User(t, db, prefix, "banned", 1, 1)
	board := models.GameBoardParam{Game: "typing", Mode: "text-ko"}
	play := func(user uint, score uint) (models.GameScoreResult, error) {
		clock = clock.Add(2 * time.Minute)
		return service.SaveScore(user, models.GameScoreParam{Game: board.Game, Mode: board.Mode, Score: score, PlayMs: 60_000,
			Detail: json.RawMessage(`{"keys": 700, "accuracy": 98}`)})
	}

	first, err := play(slow, 300)
	if err != nil || !first.Improved || !first.WeekImproved || first.All.Rank != 1 || first.All.Total != 1 || first.All.Above != nil || first.Plays != 1 {
		t.Fatalf("first record = %+v, %v", first, err)
	}
	if _, err := play(fast, 520); err != nil {
		t.Fatal(err)
	}
	if _, err := play(banned, 690); err != nil {
		t.Fatal(err)
	}
	// 더 낮은 점수는 판 수만 올리고 최고 기록은 그대로 둔다.
	lower, err := play(slow, 250)
	if err != nil || lower.Improved || lower.WeekImproved || lower.All.Score != 300 || lower.Plays != 2 {
		t.Fatalf("lower record = %+v, %v", lower, err)
	}
	if lower.All.Rank != 3 || lower.All.Total != 3 || lower.All.Above == nil || *lower.All.Above != (models.GameRival{Name: "fast", Score: 520}) {
		t.Fatalf("standing = %+v above %+v", lower.All, lower.All.Above)
	}

	// 이용이 막힌 회원은 순위와 등수 계산에서 빠진다.
	testdb.Exec(t, db, prefix, "UPDATE {p}user SET blocked = 1 WHERE uid = ?", banned)
	ranking, err := service.GetRanking(board)
	if err != nil || ranking.Total != 2 || len(ranking.Entries) != 2 || ranking.Entries[0].Player.Name != "fast" || ranking.Entries[0].Rank != 1 ||
		ranking.Entries[1].Score != 300 || ranking.Entries[1].Rank != 2 || string(ranking.Entries[0].Detail) != `{"keys": 700, "accuracy": 98}` {
		t.Fatalf("ranking = %+v, %v", ranking, err)
	}
	if mine, err := service.GetMine(slow, board); err != nil || mine.All.Rank != 2 || mine.Week.Rank != 2 || mine.Plays != 2 {
		t.Fatalf("mine = %+v, %v", mine, err)
	}
	if mine, err := service.GetMine(banned, board); err != nil || mine.All.Rank != 0 || mine.All.Total != 2 {
		t.Fatalf("a blocked member still has a rank: %+v, %v", mine, err)
	}

	// 다음 주에는 주간 순위가 비고, 전체 순위는 남는다.
	clock = clock.AddDate(0, 0, 7)
	week := models.GameBoardParam{Game: board.Game, Mode: board.Mode, Period: models.GAME_PERIOD_WEEK}
	if ranking, err := service.GetRanking(week); err != nil || ranking.Total != 0 {
		t.Fatalf("next week ranking = %+v, %v", ranking, err)
	}
	next, err := play(slow, 280)
	if err != nil || next.Improved || !next.WeekImproved || next.Week.Rank != 1 || next.All.Score != 300 {
		t.Fatalf("next week record = %+v, %v", next, err)
	}
	// 같은 점수는 같은 등수이고, 먼저 낸 사람이 위에 나온다.
	if _, err := play(fast, 280); err != nil {
		t.Fatal(err)
	}
	if ranking, _ := service.GetRanking(week); len(ranking.Entries) != 2 || ranking.Entries[0].Player.Name != "slow" || ranking.Entries[1].Rank != 1 {
		t.Fatalf("tied ranking = %+v", ranking.Entries)
	}

	// 오래된 주간 기록은 지운다.
	clock = clock.AddDate(0, 0, 7*(models.GameWeekKeep+1))
	if _, err := play(slow, 100); err != nil {
		t.Fatal(err)
	}
	if rows := testdb.Count(t, db, prefix, "SELECT COUNT(*) FROM {p}game_score WHERE user_uid = ?", slow); rows != 2 {
		t.Fatalf("rows kept for one member = %d, want the all-time and the current week", rows)
	}

	// 한 판을 할 시간이 지나지 않은 제출은 받지 않는다.
	if _, err := service.SaveScore(slow, models.GameScoreParam{Game: board.Game, Mode: board.Mode, Score: 310, PlayMs: 60_000,
		Detail: json.RawMessage(`{"keys": 700}`)}); !errors.Is(err, repositories.ErrGameTooFast) {
		t.Fatalf("a record sent right after another = %v", err)
	}

	for name, param := range map[string]models.GameScoreParam{
		"unknown mode":   {Game: "typing", Mode: "text-xx", Score: 10, PlayMs: 60_000},
		"bad slug":       {Game: "Typing!", Mode: "text-ko", Score: 10, PlayMs: 60_000},
		"no score":       {Game: "puzzle", Mode: "easy", Score: 0, PlayMs: 60_000},
		"too short":      {Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 100},
		"detail array":   {Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 60_000, Detail: json.RawMessage(`[1]`)},
		"detail null":    {Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 60_000, Detail: json.RawMessage(`null`)},
		"detail too big": {Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 60_000, Detail: json.RawMessage(`{"a":"` + strings.Repeat("a", 600) + `"}`)},
	} {
		if _, err := service.SaveScore(fast, param); !errors.Is(err, ErrGameInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := service.SaveScore(0, models.GameScoreParam{Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 60_000}); !errors.Is(err, ErrGameInvalid) {
		t.Errorf("guest record = %v", err)
	}
	if _, err := service.SaveScore(fast, models.GameScoreParam{Game: "typing", Mode: "text-ko", Score: 5000, PlayMs: 60_000,
		Detail: json.RawMessage(`{"keys": 700}`)}); !errors.Is(err, ErrGameImplausible) {
		t.Errorf("impossible typing record = %v", err)
	}

	// 규칙이 없는 게임도 공통 한도 안에서 기록하되, 한 회원이 만들 수 있는 기록판 수는 정해져 있다.
	other, err := service.SaveScore(fast, models.GameScoreParam{Game: "puzzle", Mode: "easy", Score: 10, PlayMs: 60_000})
	if err != nil || other.All.Rank != 1 {
		t.Fatalf("game without rules = %+v, %v", other, err)
	}
	for i := 0; i < models.MaxGameBoardsPerUser; i++ {
		testdb.Exec(t, db, prefix, "INSERT IGNORE INTO {p}game_score (game, mode, week, user_uid, score) VALUES ('filler', ?, 0, ?, 1)",
			"m"+string(rune('a'+i%26))+string(rune('a'+i/26)), fast)
	}
	if _, err := service.SaveScore(fast, models.GameScoreParam{Game: "puzzle", Mode: "hard", Score: 10, PlayMs: 60_000}); !errors.Is(err, repositories.ErrGameLimit) {
		t.Errorf("record on one board too many = %v", err)
	}
}
