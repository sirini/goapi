package models

const (
	// 한 회원이 걸어 둘 수 있는 다시 알림
	MaxReminders = 50
	// 다시 소개한 글을 첫 화면에 두는 날 수
	SpotlightDays = 2
	// 회원이 다시 소개할 수 있는 글은 이만큼 지난 글이다.
	SpotlightMinAgeDays = 3
	// 한 번 소개한 글은 이 기간 동안 다시 소개하지 않는다.
	SpotlightRestDays = 30
	MaxSpotlightPosts = 4
)

type PostReminder struct {
	UserUid  uint   `json:"-"`
	PostUid  uint   `json:"postUid"`
	BoardId  string `json:"boardId"`
	Title    string `json:"title"`
	RemindAt uint64 `json:"remindAt"`
}

// RemindAt이 0이면 걸어 둔 알림을 지운다.
type PostReminderParam struct {
	UserUid  uint   `json:"-"`
	PostUid  uint   `json:"postUid"`
	RemindAt uint64 `json:"remindAt"`
}

type PostSpotlightParam struct {
	UserUid uint `json:"-"`
	PostUid uint `json:"postUid"`
	On      bool `json:"on"`
}

// 글에서 다시 알림과 다시 소개 메뉴를 열 때 필요한 값
type PostFollowUp struct {
	RemindAt uint64 `json:"remindAt"`
	// 첫 화면 소개가 끝나는 시각. 소개 중이 아니면 0이다.
	SpotlightEnds uint64 `json:"spotlightEnds"`
	CanSpotlight  bool   `json:"canSpotlight"`
	// 소개 중인 글을 내릴 수 있는 관리자인지
	CanManage bool `json:"canManage"`
}
