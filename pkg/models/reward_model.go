package models

type PointHistoryItem struct {
	Uid       uint   `json:"uid"`
	BoardUid  uint   `json:"boardUid"`
	BoardId   string `json:"boardId"`
	BoardName string `json:"boardName"`
	Action    string `json:"action"`
	Point     int    `json:"point"`
	Created   uint64 `json:"created"`
}

type UserPointSummary struct {
	Level             int                `json:"level"`
	Point             int                `json:"point"`
	MaxAutoLevel      int                `json:"maxAutoLevel"`
	NextLevel         int                `json:"nextLevel"`
	CurrentLevelPoint int                `json:"currentLevelPoint"`
	NextLevelPoint    int                `json:"nextLevelPoint"`
	PointsToNextLevel int                `json:"pointsToNextLevel"`
	ProgressPercent   int                `json:"progressPercent"`
	History           []PointHistoryItem `json:"history"`
}

type CommentHelpfulParam struct {
	CommentUid uint `json:"commentUid"`
}

type CommentHelpfulResult struct {
	CommentUid    uint `json:"commentUid"`
	HelpfulCount  int  `json:"helpfulCount"`
	Added         bool `json:"added"`
	PointsAwarded int  `json:"pointsAwarded"`
}
