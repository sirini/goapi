package models

type CommunityPolicy struct {
	SiteTitle          string `json:"siteTitle"`
	SiteDescription    string `json:"siteDescription"`
	ForbiddenWords     string `json:"forbiddenWords"`
	PostCooldownSec    int    `json:"postCooldownSec"`
	CommentCooldownSec int    `json:"commentCooldownSec"`
	LevelThresholds    string `json:"levelThresholds"`
	HelpfulRewardPoint int    `json:"helpfulRewardPoint"`
}
