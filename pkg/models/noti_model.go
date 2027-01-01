package models

// 새 알림 추가 파라미터 정의
type InsertNotificationParam struct {
	ActionUserUid uint
	TargetUserUid uint
	NotiType      Noti
	PostUid       uint
	CommentUid    uint
}

// 알림내용 조회 항목 정의
type NotificationItem struct {
	Uid       uint          `json:"uid"`
	FromUser  UserBasicInfo `json:"fromUser"`
	Type      Noti          `json:"type"`
	Id        string        `json:"id"`
	BoardType Board         `json:"boardType"`
	PostUid   uint          `json:"postUid"`
	// 알림을 일으킨 댓글. 댓글과 관계없으면 0이다.
	CommentUid uint   `json:"commentUid"`
	Checked    bool   `json:"checked"`
	Timestamp  uint64 `json:"timestamp"`
}

// 알림 타입 재정의
type Noti uint8

// 알림 타입 고유값들
const (
	NOTI_LIKE_POST Noti = iota
	NOTI_LIKE_COMMENT
	NOTI_LEAVE_COMMENT
	NOTI_REPLY_COMMENT
	NOTI_CHAT_MESSAGE
	NOTI_TRADE_PRICE
	NOTI_TRADE_STATUS
	NOTI_TRADE_REQUEST
	NOTI_TRADE_CONFIRMED
	NOTI_TRADE_REVIEW
	NOTI_DEAL_REPORT
	NOTI_DEAL_CLOSED
	NOTI_DEAL_POPULAR
	NOTI_KEYWORD
	NOTI_LEVEL_UP
	NOTI_REMINDER
	NOTI_SPOTLIGHT
	NOTI_STICKER_REVIEWED
	NOTI_SUGGESTION_NEW
	NOTI_SUGGESTION_REVIEWED
	// 예약한 글이 올라갔을 때와 올리지 못했을 때
	NOTI_POST_PUBLISHED
	NOTI_PUBLISH_FAILED
	// 알림 종류의 수. 새 종류는 이 위에 더한다.
	NOTI_KINDS
)

// 회원이 받지 않기로 한 알림 종류
type NotiSetting struct {
	Muted []uint `json:"muted"`
}
