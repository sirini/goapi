package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

var (
	ErrGameInvalid     = errors.New("invalid game record")
	ErrGameImplausible = errors.New("this game record is not possible")
)

type GameService interface {
	GetMine(userUid uint, param models.GameBoardParam) (models.GameMine, error)
	GetRanking(param models.GameBoardParam) (models.GameRanking, error)
	SaveScore(userUid uint, param models.GameScoreParam) (models.GameScoreResult, error)
}

type NuboGameService struct {
	repos *repositories.Repository
	now   func() time.Time
}

func NewNuboGameService(repos *repositories.Repository) *NuboGameService {
	return &NuboGameService{repos: repos, now: time.Now}
}

var gameSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

// 그 주 월요일의 날짜를 20261221 같은 숫자로 돌려준다. 서버의 시간대를 따른다.
func gameWeek(at time.Time) uint {
	monday := at.AddDate(0, 0, -(int(at.Weekday())+6)%7)
	return uint(monday.Year()*10000 + int(monday.Month())*100 + monday.Day())
}

func validGameBoard(game string, mode string) bool {
	if !gameSlug.MatchString(game) || !gameSlug.MatchString(mode) {
		return false
	}
	rule, known := gameRules[game]
	return !known || rule.modes[mode] != nil
}

func (s *NuboGameService) GetRanking(param models.GameBoardParam) (models.GameRanking, error) {
	if !validGameBoard(param.Game, param.Mode) || (param.Period != "" && param.Period != models.GAME_PERIOD_ALL && param.Period != models.GAME_PERIOD_WEEK) {
		return models.GameRanking{Entries: []models.GameRankEntry{}}, ErrGameInvalid
	}
	limit := param.Limit
	if limit < 1 {
		limit = models.GameRankingDefault
	}
	week := uint(0)
	if param.Period == models.GAME_PERIOD_WEEK {
		week = gameWeek(s.now())
	}
	return s.repos.Game.GetRanking(param.Game, param.Mode, week, min(limit, models.GameRankingMax))
}

func (s *NuboGameService) GetMine(userUid uint, param models.GameBoardParam) (models.GameMine, error) {
	mine := models.GameMine{}
	if userUid < 1 || !validGameBoard(param.Game, param.Mode) {
		return mine, ErrGameInvalid
	}
	var err error
	if mine.All, mine.Plays, err = s.repos.Game.GetStanding(param.Game, param.Mode, 0, userUid); err != nil {
		return mine, err
	}
	mine.Week, _, err = s.repos.Game.GetStanding(param.Game, param.Mode, gameWeek(s.now()), userUid)
	return mine, err
}

// 점수는 브라우저가 계산해 보내므로 완전히 믿을 수는 없다. 형식과 한도를 확인하고,
// 규칙이 등록된 게임은 그 게임에서 나올 수 없는 기록을 거절한다.
func (s *NuboGameService) SaveScore(userUid uint, param models.GameScoreParam) (models.GameScoreResult, error) {
	result := models.GameScoreResult{}
	detail := bytes.TrimSpace(param.Detail)
	if len(detail) == 0 {
		detail = []byte("{}")
	}
	values := map[string]any{}
	if userUid < 1 || !validGameBoard(param.Game, param.Mode) || param.Score < 1 || param.Score > models.MaxGameScore ||
		param.PlayMs < models.MinGamePlayMs || param.PlayMs > models.MaxGamePlayMs ||
		len(detail) > models.MaxGameDetailLength || json.Unmarshal(detail, &values) != nil || values == nil {
		return result, ErrGameInvalid
	}
	if rule, known := gameRules[param.Game]; known && !rule.modes[param.Mode](param, values) {
		return result, ErrGameImplausible
	}
	now := s.now()
	var err error
	result.Improved, result.WeekImproved, err = s.repos.Game.SaveScore(models.GameScoreRecord{
		Game: param.Game, Mode: param.Mode, UserUid: userUid, Score: param.Score, PlayMs: param.PlayMs, Detail: string(detail),
		Week: gameWeek(now), KeepFrom: gameWeek(now.AddDate(0, 0, -7*models.GameWeekKeep)), Now: uint64(now.UnixMilli()),
	})
	if err != nil {
		return result, err
	}
	result.GameMine, err = s.GetMine(userUid, models.GameBoardParam{Game: param.Game, Mode: param.Mode})
	return result, err
}
