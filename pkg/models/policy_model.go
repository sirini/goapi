package models

type CommunityPolicy struct {
	SiteTitle          string `json:"siteTitle"`
	SiteDescription    string `json:"siteDescription"`
	ForbiddenWords     string `json:"forbiddenWords"`
	PostCooldownSec    int    `json:"postCooldownSec"`
	CommentCooldownSec int    `json:"commentCooldownSec"`
	LevelThresholds    string `json:"levelThresholds"`
	HelpfulRewardPoint int    `json:"helpfulRewardPoint"`
	NewMemberPolicy
	// 이용 제한을 받은 회원에게 보여줄 문의처. 비어 있으면 표시하지 않는다.
	ModerationContact string `json:"moderationContact"`
}

// 신규 회원 제한. NewMemberDays가 0이면 나머지 값과 관계없이 모두 꺼진다.
type NewMemberPolicy struct {
	NewMemberDays         int `json:"newMemberDays"`
	NewMemberMaxLinks     int `json:"newMemberMaxLinks"`
	NewMemberChatPartners int `json:"newMemberChatPartners"`
	NewMemberTradePosts   int `json:"newMemberTradePosts"`
}

// 정책 저장 요청. 신규 회원 제한과 문의처는 나중에 추가됐으므로, 값을 보내지 않는 이전 관리 화면이
// 저장해도 기존 설정이 지워지지 않게 생략을 구분한다.
type CommunityPolicyParam struct {
	SiteTitle             string  `json:"siteTitle"`
	SiteDescription       string  `json:"siteDescription"`
	ForbiddenWords        string  `json:"forbiddenWords"`
	PostCooldownSec       int     `json:"postCooldownSec"`
	CommentCooldownSec    int     `json:"commentCooldownSec"`
	LevelThresholds       string  `json:"levelThresholds"`
	HelpfulRewardPoint    int     `json:"helpfulRewardPoint"`
	NewMemberDays         *int    `json:"newMemberDays"`
	NewMemberMaxLinks     *int    `json:"newMemberMaxLinks"`
	NewMemberChatPartners *int    `json:"newMemberChatPartners"`
	NewMemberTradePosts   *int    `json:"newMemberTradePosts"`
	ModerationContact     *string `json:"moderationContact"`
}
