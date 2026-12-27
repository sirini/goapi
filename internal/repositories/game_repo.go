package repositories

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrGameTooFast = errors.New("game score submitted too soon")
	ErrGameLimit   = errors.New("too many game boards for one member")
)

type GameRepository interface {
	GetRanking(game string, mode string, week uint, limit uint) (models.GameRanking, error)
	GetStanding(game string, mode string, week uint, userUid uint) (models.GameStanding, uint, error)
	SaveScore(record models.GameScoreRecord) (bool, bool, error)
}

type NuboGameRepository struct{ db *sql.DB }

func NewNuboGameRepository(db *sql.DB) *NuboGameRepository {
	return &NuboGameRepository{db: db}
}

func gameTables() (string, string) {
	return configs.Env.Prefix + string(models.TABLE_GAME_SCORE), configs.Env.Prefix + string(models.TABLE_USER)
}

// 이용이 막힌 회원과 탈퇴한 회원은 순위에서 뺀다.
const gameRanked = "s.game = ? AND s.mode = ? AND s.week = ? AND s.score > 0 AND u.blocked = 0"

// week가 0이면 전체 기간, 아니면 그 주의 순위다.
func (r *NuboGameRepository) GetRanking(game string, mode string, week uint, limit uint) (models.GameRanking, error) {
	ranking := models.GameRanking{Entries: make([]models.GameRankEntry, 0)}
	scores, users := gameTables()
	from := fmt.Sprintf("FROM %s s JOIN %s u ON u.uid = s.user_uid WHERE %s", scores, users, gameRanked)
	if err := r.db.QueryRow("SELECT COUNT(*) "+from, game, mode, week).Scan(&ranking.Total); err != nil {
		return ranking, err
	}
	rows, err := r.db.Query("SELECT u.uid, u.name, u.profile, s.score, s.play_ms, s.detail, s.achieved "+from+
		" ORDER BY s.score DESC, s.achieved ASC, s.user_uid ASC LIMIT ?", game, mode, week, limit)
	if err != nil {
		return ranking, err
	}
	defer rows.Close()
	for rows.Next() {
		entry, detail := models.GameRankEntry{}, ""
		if err := rows.Scan(&entry.Player.UserUid, &entry.Player.Name, &entry.Player.Profile, &entry.Score, &entry.PlayMs, &detail, &entry.Achieved); err != nil {
			return ranking, err
		}
		entry.Detail = json.RawMessage("{}")
		if json.Valid([]byte(detail)) {
			entry.Detail = json.RawMessage(detail)
		}
		entry.Rank = uint(len(ranking.Entries) + 1)
		if last := len(ranking.Entries) - 1; last >= 0 && ranking.Entries[last].Score == entry.Score {
			entry.Rank = ranking.Entries[last].Rank
		}
		ranking.Entries = append(ranking.Entries, entry)
	}
	return ranking, rows.Err()
}

// 한 회원의 점수, 등수, 바로 위 회원과 지금까지 한 판 수를 돌려준다.
func (r *NuboGameRepository) GetStanding(game string, mode string, week uint, userUid uint) (models.GameStanding, uint, error) {
	standing, plays := models.GameStanding{}, uint(0)
	scores, users := gameTables()
	from := fmt.Sprintf("FROM %s s JOIN %s u ON u.uid = s.user_uid WHERE %s", scores, users, gameRanked)
	if err := r.db.QueryRow("SELECT COUNT(*) "+from, game, mode, week).Scan(&standing.Total); err != nil {
		return standing, plays, err
	}
	err := r.db.QueryRow("SELECT s.score, s.plays "+from+" AND s.user_uid = ?", game, mode, week, userUid).Scan(&standing.Score, &plays)
	if errors.Is(err, sql.ErrNoRows) {
		return standing, plays, nil
	}
	if err != nil {
		return standing, plays, err
	}
	var higher uint
	if err := r.db.QueryRow("SELECT COUNT(*) "+from+" AND s.score > ?", game, mode, week, standing.Score).Scan(&higher); err != nil {
		return standing, plays, err
	}
	standing.Rank = higher + 1
	if higher > 0 {
		rival := models.GameRival{}
		if err := r.db.QueryRow("SELECT u.name, s.score "+from+" AND s.score > ? ORDER BY s.score ASC, s.achieved DESC LIMIT 1",
			game, mode, week, standing.Score).Scan(&rival.Name, &rival.Score); err != nil {
			return standing, plays, err
		}
		standing.Above = &rival
	}
	return standing, plays, nil
}

// 한 판을 전체 기간과 이번 주 기록에 반영한다. 더 좋은 점수일 때만 점수가 바뀌고, 판 수는 늘 오른다.
// 전체 최고 기록과 주간 최고 기록이 각각 바뀌었는지 돌려준다.
func (r *NuboGameRepository) SaveScore(record models.GameScoreRecord) (bool, bool, error) {
	scores, _ := gameTables()
	tx, err := r.db.Begin()
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	previous := map[uint]uint{}
	var played uint64
	rows, err := tx.Query("SELECT week, score, played FROM "+scores+" WHERE game = ? AND mode = ? AND user_uid = ? AND week IN (0, ?) FOR UPDATE",
		record.Game, record.Mode, record.UserUid, record.Week)
	if err != nil {
		return false, false, err
	}
	for rows.Next() {
		var week, score uint
		var at uint64
		if err := rows.Scan(&week, &score, &at); err != nil {
			rows.Close()
			return false, false, err
		}
		previous[week] = score
		played = max(played, at)
	}
	if err := rows.Close(); err != nil {
		return false, false, err
	}
	// 직전 제출보다 한 판에 걸린 시간만큼 지나지 않았다면 실제로 한 판을 했을 수 없다.
	if played > 0 && record.Now < played+uint64(max(models.MinGameSubmitGapMs, record.PlayMs/2)) {
		return false, false, ErrGameTooFast
	}
	if _, known := previous[0]; !known {
		var boards int
		if err := tx.QueryRow("SELECT COUNT(*) FROM "+scores+" WHERE user_uid = ? AND week = 0", record.UserUid).Scan(&boards); err != nil {
			return false, false, err
		}
		if boards >= models.MaxGameBoardsPerUser {
			return false, false, ErrGameLimit
		}
	}
	// 점수는 맨 마지막에 바꿔야 앞의 비교가 이전 점수를 본다.
	for _, week := range []uint{0, record.Week} {
		if _, err := tx.Exec("INSERT INTO "+scores+` (game, mode, week, user_uid, score, play_ms, detail, plays, achieved, played)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
			ON DUPLICATE KEY UPDATE
				play_ms = IF(VALUES(score) > score, VALUES(play_ms), play_ms),
				detail = IF(VALUES(score) > score, VALUES(detail), detail),
				achieved = IF(VALUES(score) > score, VALUES(achieved), achieved),
				plays = plays + 1,
				played = VALUES(played),
				score = GREATEST(score, VALUES(score))`,
			record.Game, record.Mode, week, record.UserUid, record.Score, record.PlayMs, record.Detail, record.Now, record.Now); err != nil {
			return false, false, err
		}
	}
	if _, err := tx.Exec("DELETE FROM "+scores+" WHERE user_uid = ? AND week > 0 AND week < ?", record.UserUid, record.KeepFrom); err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return record.Score > previous[0], record.Score > previous[record.Week], nil
}
