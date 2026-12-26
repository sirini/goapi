package models

// 신고 대상 종류
type ReportTarget uint8

const (
	REPORT_TARGET_USER ReportTarget = iota
	REPORT_TARGET_POST
	REPORT_TARGET_COMMENT
	REPORT_TARGET_CHAT
	REPORT_TARGET_STICKER
	REPORT_TARGET_ITEM_REVIEW
)

func (t ReportTarget) Valid() bool { return t <= REPORT_TARGET_ITEM_REVIEW }

// 신고 사유
type ReportReason uint8

const (
	REPORT_REASON_OTHER ReportReason = iota
	REPORT_REASON_SPAM
	REPORT_REASON_FRAUD
	REPORT_REASON_ABUSE
	REPORT_REASON_SEXUAL
	REPORT_REASON_PRIVACY
	REPORT_REASON_ILLEGAL
	REPORT_REASON_FALSE_INFO
)

func (r ReportReason) Valid() bool { return r <= REPORT_REASON_FALSE_INFO }

// 신고 처리 결과
type ReportResolution uint8

const (
	REPORT_RESOLUTION_NONE ReportResolution = iota
	REPORT_RESOLUTION_DISMISSED
	REPORT_RESOLUTION_WARNED
	REPORT_RESOLUTION_REMOVED
	REPORT_RESOLUTION_RESTRICTED
)

func (r ReportResolution) Valid() bool { return r <= REPORT_RESOLUTION_RESTRICTED }

// 글·댓글·쪽지 신고 요청
type ContentReportParam struct {
	ActionUserUid uint         `json:"-"`
	TargetType    ReportTarget `json:"targetType"`
	TargetUid     uint         `json:"targetUid"`
	Reason        ReportReason `json:"reason"`
	Content       string       `json:"content"`
}

// 신고 대상의 현재 상태. 신고할 때는 원문 보존에, 관리 화면에서는 원문 이동에 쓴다.
type ReportTargetInfo struct {
	Type        ReportTarget `json:"type"`
	Uid         uint         `json:"uid"`
	OwnerUid    uint         `json:"ownerUid"`
	ReceiverUid uint         `json:"-"`
	BoardUid    uint         `json:"-"`
	BoardId     string       `json:"boardId"`
	PostUid     uint         `json:"postUid"`
	Content     string       `json:"-"`
	Status      Status       `json:"status"`
	Exists      bool         `json:"exists"`
}

// 이용 제한 범위
type SanctionScope uint8

const (
	SANCTION_POST SanctionScope = iota
	SANCTION_COMMENT
	SANCTION_CHAT
	SANCTION_TRADE
)

func (s SanctionScope) Valid() bool { return s <= SANCTION_TRADE }

// 이용 제한 기록. Ends가 0이면 관리자가 해제할 때까지 유지된다.
type UserSanction struct {
	Uid       uint          `json:"uid"`
	UserUid   uint          `json:"userUid"`
	AdminUid  uint          `json:"adminUid"`
	AdminName string        `json:"adminName"`
	ReportUid uint          `json:"reportUid"`
	Scope     SanctionScope `json:"scope"`
	Reason    string        `json:"reason"`
	Started   uint64        `json:"started"`
	Ends      uint64        `json:"ends"`
	Revoked   uint64        `json:"revoked"`
	Active    bool          `json:"active"`
}

// 회원 본인에게 보여주는 이용 제한. 처리한 관리자는 알리지 않는다.
type MyRestriction struct {
	Scope   SanctionScope `json:"scope"`
	Reason  string        `json:"reason"`
	Started uint64        `json:"started"`
	Ends    uint64        `json:"ends"`
}

type MyRestrictionResult struct {
	Items   []MyRestriction `json:"items"`
	Contact string          `json:"contact"`
}

// 이용 제한 등록 요청. Days가 0이면 기한 없이 적용한다.
type SanctionCreateParam struct {
	AdminUid  uint            `json:"-"`
	UserUid   uint            `json:"userUid"`
	ReportUid uint            `json:"reportUid"`
	Scopes    []SanctionScope `json:"scopes"`
	Days      uint            `json:"days"`
	Reason    string          `json:"reason"`
}

type SanctionRevokeParam struct {
	SanctionUid uint `json:"sanctionUid"`
}

// 신고 처리 화면에서 한 회원의 이력을 함께 보기 위한 묶음
type UserModerationResult struct {
	Reports   []AdminReportItem `json:"reports"`
	Sanctions []UserSanction    `json:"sanctions"`
}
