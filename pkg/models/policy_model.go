package models

type CommunityPolicy struct {
	SiteTitle          string `json:"siteTitle"`
	SiteDescription    string `json:"siteDescription"`
	ForbiddenWords     string `json:"forbiddenWords"`
	PostCooldownSec    int    `json:"postCooldownSec"`
	CommentCooldownSec int    `json:"commentCooldownSec"`
	LevelThresholds    string `json:"levelThresholds"`
	HelpfulRewardPoint int    `json:"helpfulRewardPoint"`
	NamePolicy
	NewMemberPolicy
	RewardPolicy
	// 이용 제한을 받은 회원에게 보여줄 문의처. 비어 있으면 표시하지 않는다.
	ModerationContact string `json:"moderationContact"`
}

// 별명 규칙. ForbiddenNames는 쉼표나 줄바꿈으로 나눈 낱말이고, NameChangeDays가 0이면 언제든 바꿀 수 있다.
type NamePolicy struct {
	ForbiddenNames string `json:"forbiddenNames"`
	NameChangeDays int    `json:"nameChangeDays"`
}

// 신규 회원 제한. NewMemberDays가 0이면 나머지 값과 관계없이 모두 꺼진다.
type NewMemberPolicy struct {
	NewMemberDays         int `json:"newMemberDays"`
	NewMemberMaxLinks     int `json:"newMemberMaxLinks"`
	NewMemberChatPartners int `json:"newMemberChatPartners"`
	NewMemberTradePosts   int `json:"newMemberTradePosts"`
}

// 활동 보상과 레벨에 따른 권한. 포인트를 0으로 두면 그 보상만 꺼진다.
type RewardPolicy struct {
	AffiliateMinLevel int `json:"affiliateMinLevel"`
	CheckinPoint      int `json:"checkinPoint"`
	StreakBonusPoint  int `json:"streakBonusPoint"`
	MissionPoint      int `json:"missionPoint"`
	DealRewardCount   int `json:"dealRewardCount"`
	DealRewardPoint   int `json:"dealRewardPoint"`
	DealReportCount   int `json:"dealReportCount"`
	DealReportPoint   int `json:"dealReportPoint"`
	// 이모티콘을 올릴 수 있는 레벨. 0이면 이모티콘을 쓰지 않는 사이트다.
	StickerMinLevel     int `json:"stickerMinLevel"`
	StickerPrice        int `json:"stickerPrice"`
	StickerCreatorPoint int `json:"stickerCreatorPoint"`
	// 묻힌 글을 첫 화면에 다시 소개할 수 있는 레벨. 0이면 관리자만 할 수 있다.
	SpotlightMinLevel int `json:"spotlightMinLevel"`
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
	ForbiddenNames        *string `json:"forbiddenNames"`
	NameChangeDays        *int    `json:"nameChangeDays"`
	NewMemberDays         *int    `json:"newMemberDays"`
	NewMemberMaxLinks     *int    `json:"newMemberMaxLinks"`
	NewMemberChatPartners *int    `json:"newMemberChatPartners"`
	NewMemberTradePosts   *int    `json:"newMemberTradePosts"`
	ModerationContact     *string `json:"moderationContact"`
	AffiliateMinLevel     *int    `json:"affiliateMinLevel"`
	CheckinPoint          *int    `json:"checkinPoint"`
	StreakBonusPoint      *int    `json:"streakBonusPoint"`
	MissionPoint          *int    `json:"missionPoint"`
	DealRewardCount       *int    `json:"dealRewardCount"`
	DealRewardPoint       *int    `json:"dealRewardPoint"`
	DealReportCount       *int    `json:"dealReportCount"`
	DealReportPoint       *int    `json:"dealReportPoint"`
	StickerMinLevel       *int    `json:"stickerMinLevel"`
	StickerPrice          *int    `json:"stickerPrice"`
	StickerCreatorPoint   *int    `json:"stickerCreatorPoint"`
	SpotlightMinLevel     *int    `json:"spotlightMinLevel"`
}
