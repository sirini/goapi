package models

import "mime/multipart"

// Authorization 키 값 지정
const AUTH_KEY = "Authorization"

// (공개된) 사용자 정보
type UserInfoResult struct {
	Uid       uint        `json:"uid"`
	Name      string      `json:"name"`
	Profile   string      `json:"profile"`
	Level     uint        `json:"level"`
	Signature string      `json:"signature"`
	Signup    uint64      `json:"signup"`
	Signin    uint64      `json:"signin"`
	Admin     bool        `json:"admin"`
	Blocked   bool        `json:"blocked"`
	Badges    []UserBadge `json:"badges,omitempty"`
	// 익명 게시판의 글에 함께 쓰는 이름이다. 회원이 아니다.
	Anonymous bool `json:"anonymous,omitempty"`
}

// (로그인 한) 내 정보
type MyInfoResult struct {
	UserInfoResult
	Id      string `json:"id"`
	Point   uint   `json:"point"`
	Locale  string `json:"locale"`
	Token   string `json:"token"`
	Refresh string `json:"refresh"`
	// 최고 관리자가 맡긴 관리 메뉴
	AdminMenus []string `json:"adminMenus,omitempty"`
	// 회원 그룹에만 연 게시판 가운데 이 회원의 메뉴에 보여 줄 것. 모두에게 주는 메뉴 목록에는 들어 있지 않다.
	MemberBoards []MemberBoard `json:"memberBoards,omitempty"`
}

// 내 정보와 최근 알림
type MyInfoWithNotifications struct {
	MyInfoResult
	Notifications []NotificationItem `json:"notifications"`
}

// 액션 타입 재정의
type UserAction uint8

// 액션 고유 값들
const (
	USER_ACTION_WRITE_POST UserAction = iota
	USER_ACTION_WRITE_COMMENT
	USER_ACTION_SEND_CHAT
	USER_ACTION_SEND_REPORT
)

// 액션을 막는 이용 제한 범위 반환. 신고는 권한 설정으로만 막는다.
func (a UserAction) SanctionScope() (SanctionScope, bool) {
	switch a {
	case USER_ACTION_WRITE_POST:
		return SANCTION_POST, true
	case USER_ACTION_WRITE_COMMENT:
		return SANCTION_COMMENT, true
	case USER_ACTION_SEND_CHAT:
		return SANCTION_CHAT, true
	default:
		return 0, false
	}
}

// 액션 이름 반환
func (a UserAction) String() string {
	switch a {
	case USER_ACTION_WRITE_COMMENT:
		return "write_comment"
	case USER_ACTION_SEND_CHAT:
		return "send_chat"
	case USER_ACTION_SEND_REPORT:
		return "send_report"
	default:
		return "write_post"
	}
}

// 사용자 포인트 변경 이력 타입 정의
type PointAction uint

// 포인트 변경 액션들
const (
	POINT_ACTION_VIEW PointAction = iota
	POINT_ACTION_WRITE
	POINT_ACTION_COMMENT
	POINT_ACTION_DOWNLOAD
	POINT_ACTION_REACTION
	POINT_ACTION_AI_ASSIST
	POINT_ACTION_HELPFUL
	POINT_ACTION_CHECKIN
	POINT_ACTION_STREAK
	POINT_ACTION_MISSION
	POINT_ACTION_DEAL_POPULAR
	POINT_ACTION_DEAL_REPORT
	POINT_ACTION_STICKER
	POINT_ACTION_STICKER_SALE
)

// 포인트 변경 액션 이름 반환
func (pa PointAction) String() string {
	switch pa {
	case POINT_ACTION_WRITE:
		return "write"
	case POINT_ACTION_COMMENT:
		return "comment"
	case POINT_ACTION_DOWNLOAD:
		return "download"
	case POINT_ACTION_REACTION:
		return "reaction"
	case POINT_ACTION_AI_ASSIST:
		return "ai_assist"
	case POINT_ACTION_HELPFUL:
		return "helpful"
	case POINT_ACTION_CHECKIN:
		return "checkin"
	case POINT_ACTION_STREAK:
		return "streak"
	case POINT_ACTION_MISSION:
		return "mission"
	case POINT_ACTION_DEAL_POPULAR:
		return "deal_popular"
	case POINT_ACTION_DEAL_REPORT:
		return "deal_report"
	case POINT_ACTION_STICKER:
		return "sticker"
	case POINT_ACTION_STICKER_SALE:
		return "sticker_sale"
	default:
		return "view"
	}
}

// 특정 게시판이 아니라 사이트 전체에서 받은 포인트인지 확인한다.
func (pa PointAction) IsSiteWide() bool {
	return pa == POINT_ACTION_CHECKIN || pa == POINT_ACTION_STREAK || pa == POINT_ACTION_MISSION ||
		pa == POINT_ACTION_STICKER || pa == POINT_ACTION_STICKER_SALE
}

// 포인트 변경 파라미터 정의
type UpdatePointParam struct {
	UserUid  uint
	BoardUid uint
	Action   PointAction
	Point    int
}

// 내 정보 수정하기 파라미터 정의
type UpdateUserInfoParam struct {
	UserUid    uint                  `form:"userUid"`
	Name       string                `form:"name"`
	Signature  string                `form:"signature"`
	Password   string                `form:"password"`
	Locale     string                `form:"locale"`
	HasLocale  bool                  `form:"-"`
	Profile    *multipart.FileHeader `form:"profile"`
	OldProfile string                `form:"oldProfile"`
}

// 사용자 선호 언어 변경 파라미터 정의
type UpdateUserLocaleParam struct {
	Locale string `json:"locale"`
}

// 사용자의 권한 정보들
type UserPermissionResult struct {
	WritePost       bool `json:"writePost"`
	WriteComment    bool `json:"writeComment"`
	SendChatMessage bool `json:"sendChatMessage"`
	SendReport      bool `json:"sendReport"`
}

// 사용자 권한 및 로그인, 신고 내역 정의
type UserPermissionManageParam struct {
	UserPermissionResult
	Login    bool   `json:"login"`
	UserUid  uint   `json:"userUid"`
	Response string `json:"response"`
}

// 사용자의 최소 기본 정보들
type UserBasicInfo struct {
	UserUid uint   `json:"uid"`
	Name    string `json:"name"`
	Profile string `json:"profile"`
}

// 사용자 신고하기에 필요한 파라미터 정의
type UserReportParam struct {
	ActionUserUid    uint
	TargetUserUid    uint   `json:"targetUserUid"`
	CheckedBlackList bool   `json:"checkedBlackList"`
	Content          string `json:"content"`
}

// 이미 내가 신고한 사용자인지 확인하는 파라미터 정의
type UserCheckReportedParam struct {
	ActionUserUid uint
	TargetUserUid uint `json:"targetUserUid"`
}

// 내가 신고한 사용자인지, 내 블랙리스트에 있는 사용자인지 확인한 결과들
type UserCheckReportResult struct {
	IsReported   bool `json:"isReported"`
	IsBannedByMe bool `json:"isBannedByMe"`
}

// 사용자 차단 및 해제 요청
type UserTargetParam struct {
	TargetUserUid uint `json:"targetUserUid"`
}

// 본인 계정 삭제 요청은 실수 방지를 위한 명시 문자열을 요구한다.
type UserDeleteAccountParam struct {
	Confirmation string `json:"confirmation"`
}

// 새 비밀번호 지정에 필요한 파라미터 정의
type UserChangePasswordParam struct {
	Code     string `json:"code"`
	Password string `json:"password"`
	Target   uint   `json:"target"`
}
