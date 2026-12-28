package models

// 매일 할 수 있는 활동
const (
	MISSION_COMMENT  = "comment"
	MISSION_REACTION = "reaction"
	MISSION_POST     = "post"
)

// 한 번만 지급하는 보상의 종류. ref에는 날짜나 글 번호를 넣는다.
const (
	REWARD_MISSION_PREFIX = "mission-"
	REWARD_DEAL_POPULAR   = "deal-popular"
	REWARD_DEAL_REPORT    = "deal-report"
)

// 레벨이 오르면 열리는 기능
const (
	PERK_AFFILIATE   = "affiliate"
	PERK_BOARD_WRITE = "board_write"
	PERK_STICKER     = "sticker"
	PERK_SPOTLIGHT   = "spotlight"
)

const (
	StreakBonusDays = 7
	MaxKeywordCount = 20
	MinKeywordRunes = 2
	MaxKeywordRunes = 30
	// 관심 키워드 알림이 하루에 이보다 많이 가지 않게 한다.
	MaxKeywordAlertsPerDay = 20
	// 품절 제보 보상을 하루에 받을 수 있는 횟수
	MaxDealReportRewardsPerDay = 5
)

// 출석 기록. 날짜는 1970-01-01부터 센 날 수다.
type Attendance struct {
	LastDay  uint
	Streak   uint
	Best     uint
	Total    uint
	GraceDay uint
}

// Next는 그날 출석한 뒤의 기록을 돌려준다. 하루를 빠뜨려도 7일에 한 번은 연속 기록을 잇는다.
func (a Attendance) Next(day uint) Attendance {
	if a.LastDay >= day {
		return a
	}
	switch gap := day - a.LastDay; {
	case a.LastDay > 0 && gap == 1:
		a.Streak++
	case a.LastDay > 0 && gap == 2 && (a.GraceDay == 0 || day-a.GraceDay >= StreakBonusDays):
		a.Streak++
		a.GraceDay = day
	default:
		a.Streak = 1
	}
	a.LastDay = day
	a.Best = max(a.Best, a.Streak)
	a.Total++
	return a
}

// 오늘 출석하면 이어지는 연속 기록. 이미 끊겼으면 0이다.
func (a Attendance) Current(day uint) uint {
	if a.LastDay >= day {
		return a.Streak
	}
	if next := a.Next(day); next.Streak > 1 {
		return a.Streak
	}
	return 0
}

type MissionProgress struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Target int    `json:"target"`
	Point  int    `json:"point"`
	Done   bool   `json:"done"`
	// 오늘 보상까지 받았다
	Rewarded bool `json:"-"`
}

type LevelPerk struct {
	Key       string `json:"key"`
	Level     int    `json:"level"`
	BoardId   string `json:"boardId"`
	BoardName string `json:"boardName"`
	// 그 레벨이 되기까지 더 모아야 하는 경험치. 이미 열렸으면 0이다.
	Remaining int `json:"remaining"`
}

// 오늘의 활동 화면에 필요한 값
type DailyStatus struct {
	Progress         UserPointSummary  `json:"progress"`
	CheckedIn        bool              `json:"checkedIn"`
	Streak           uint              `json:"streak"`
	BestStreak       uint              `json:"bestStreak"`
	TotalDays        uint              `json:"totalDays"`
	StreakBonusDays  uint              `json:"streakBonusDays"`
	CheckinPoint     int               `json:"checkinPoint"`
	StreakBonusPoint int               `json:"streakBonusPoint"`
	Missions         []MissionProgress `json:"missions"`
	// 이번 요청으로 받은 포인트
	Awarded int `json:"awarded"`
}

type RewardGrant struct {
	UserUid  uint
	BoardUid uint
	Key      string
	Ref      uint
	Action   PointAction
	Point    int
	// 0보다 크면 since 이후 같은 종류를 이 횟수까지만 지급한다.
	Limit int
	Since uint64
}

type KeywordTarget struct {
	UserUid uint
	Keyword string
}

type KeywordListParam struct {
	Keywords []string `json:"keywords"`
}

// 탈퇴한 회원의 보관 기록. 최고 관리자만 볼 수 있다.
type WithdrawnMember struct {
	Uid       uint   `json:"uid"`
	UserUid   uint   `json:"userUid"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	Signup    uint64 `json:"signup"`
	Withdrawn uint64 `json:"withdrawn"`
}

type WithdrawnMemberList struct {
	Items []WithdrawnMember `json:"items"`
	Total uint              `json:"total"`
}

type WithdrawnMemberDetail struct {
	WithdrawnMember
	// 탈퇴 시점의 기록을 종류별로 담은 JSON
	Records any `json:"records"`
}
