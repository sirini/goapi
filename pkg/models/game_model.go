package models

import "encoding/json"

const (
	MaxGameDetailLength  = 500
	MaxGameScore         = 100_000_000
	MinGamePlayMs        = 3_000
	MaxGamePlayMs        = 6 * 60 * 60 * 1000
	MinGameSubmitGapMs   = 3_000
	MaxGameBoardsPerUser = 60
	GameRankingDefault   = 20
	GameRankingMax       = 100
	// 주간 기록은 이만큼 지나면 지운다.
	GameWeekKeep = 5
)

type GamePeriod string

const (
	GAME_PERIOD_ALL  GamePeriod = "all"
	GAME_PERIOD_WEEK GamePeriod = "week"
)

// 스킨 화면의 작은 게임이 보내는 한 판의 기록. 게임과 모드는 스킨이 정한 짧은 이름이다.
// 예: game "typing", mode "code-c"
type GameScoreParam struct {
	Game  string `json:"game"`
	Mode  string `json:"mode"`
	Score uint   `json:"score"`
	// 한 판에 걸린 시간
	PlayMs uint `json:"playMs"`
	// 순위표에 함께 보일 값. 500바이트 이하의 JSON 객체. 예: {"keys": 812, "accuracy": 97}
	Detail json.RawMessage `json:"detail"`
}

type GameBoardParam struct {
	Game   string     `query:"game"`
	Mode   string     `query:"mode"`
	Period GamePeriod `query:"period"`
	Limit  uint       `query:"limit"`
}

type GamePlayer struct {
	UserUid uint   `json:"uid"`
	Name    string `json:"name"`
	Profile string `json:"profile"`
}

// 순위표의 한 줄. 회원마다 가장 좋은 기록 하나만 오른다.
type GameRankEntry struct {
	// 점수가 같으면 같은 등수다.
	Rank     uint            `json:"rank"`
	Player   GamePlayer      `json:"player"`
	Score    uint            `json:"score"`
	PlayMs   uint            `json:"playMs"`
	Detail   json.RawMessage `json:"detail"`
	Achieved uint64          `json:"achieved"`
}

type GameRanking struct {
	// 순위에 오른 회원 수
	Total   uint            `json:"total"`
	Entries []GameRankEntry `json:"entries"`
}

type GameRival struct {
	Name  string `json:"name"`
	Score uint   `json:"score"`
}

// 한 회원의 자리. 기록이 없으면 Score와 Rank가 0이다.
type GameStanding struct {
	Score uint `json:"score"`
	Rank  uint `json:"rank"`
	Total uint `json:"total"`
	// 바로 위 등수의 회원. 1등이거나 기록이 없으면 null이다.
	Above *GameRival `json:"above"`
}

type GameMine struct {
	All   GameStanding `json:"all"`
	Week  GameStanding `json:"week"`
	Plays uint         `json:"plays"`
}

type GameScoreResult struct {
	GameMine
	// 이번 기록이 지금까지의 최고 기록을 넘었다.
	Improved bool `json:"improved"`
	// 이번 기록이 이번 주 최고 기록을 넘었다.
	WeekImproved bool `json:"weekImproved"`
}

// 저장할 한 판. Week는 그 주 월요일의 날짜(예: 20261221)다.
type GameScoreRecord struct {
	Game    string
	Mode    string
	UserUid uint
	Score   uint
	PlayMs  uint
	Detail  string
	Week    uint
	// 이보다 오래된 주간 기록은 지운다.
	KeepFrom uint
	Now      uint64
}
