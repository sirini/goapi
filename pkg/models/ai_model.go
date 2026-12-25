package models

const (
	AI_ACTION_OUTLINE = "outline"
	AI_ACTION_REVIEW  = "review"
	AI_ACTION_POLISH  = "polish"
)

const (
	AI_TONE_WARM        = "warm"
	AI_TONE_ESSAY       = "essay"
	AI_TONE_INFORMATIVE = "informative"
	AI_TONE_CONCISE     = "concise"
)

type AiPointCosts struct {
	Outline int `json:"outline"`
	Review  int `json:"review"`
	Polish  int `json:"polish"`
	Deal    int `json:"deal"`
}

type AiEditorStatus struct {
	Enabled             bool         `json:"enabled"`
	ProviderConfigured  bool         `json:"providerConfigured"`
	Available           bool         `json:"available"`
	UnavailableReason   string       `json:"unavailableReason"`
	Model               string       `json:"model"`
	UserPoint           int          `json:"userPoint"`
	PointCosts          AiPointCosts `json:"pointCosts"`
	DailyLimit          int          `json:"dailyLimit"`
	DailyUsed           int          `json:"dailyUsed"`
	DailyRemaining      int          `json:"dailyRemaining"`
	MonthlyBudgetUSD    float64      `json:"monthlyBudgetUsd"`
	MonthlySpentUSD     float64      `json:"monthlySpentUsd"`
	BudgetUnlimited     bool         `json:"budgetUnlimited"`
	ReactionRewardPoint int          `json:"reactionRewardPoint"`
	ReactionDailyLimit  int          `json:"reactionDailyLimit"`
}

type AiAssistRequest struct {
	BoardUid     uint     `json:"boardUid"`
	Action       string   `json:"action"`
	Locale       string   `json:"locale"`
	BoardType    string   `json:"boardType"`
	Topic        string   `json:"topic"`
	Memo         string   `json:"memo"`
	Title        string   `json:"title"`
	Content      string   `json:"content"`
	Tags         []string `json:"tags"`
	SelectedText string   `json:"selectedText"`
	Tone         string   `json:"tone"`
	// 구매 정보 채우기(action=deal)에서만 쓴다.
	Deal *AiDealInput `json:"deal,omitempty"`
}

type AiOutlineSection struct {
	Heading string `json:"heading"`
	Hint    string `json:"hint"`
}

type AiOutlineResult struct {
	Titles       []string           `json:"titles"`
	Outline      []AiOutlineSection `json:"outline"`
	OpeningIdeas []string           `json:"openingIdeas"`
}

type AiSpellingFix struct {
	Original   string `json:"original"`
	Suggestion string `json:"suggestion"`
	Reason     string `json:"reason"`
}

type AiReviewResult struct {
	Summary          string          `json:"summary"`
	Encouragement    string          `json:"encouragement"`
	SpellingFixes    []AiSpellingFix `json:"spellingFixes"`
	StructureTips    []string        `json:"structureTips"`
	TitleSuggestions []string        `json:"titleSuggestions"`
	TagSuggestions   []string        `json:"tagSuggestions"`
}

type AiPolishResult struct {
	Polished string `json:"polished"`
	Note     string `json:"note"`
}

type AiAssistResponse struct {
	Action         string           `json:"action"`
	Model          string           `json:"model"`
	Outline        *AiOutlineResult `json:"outline,omitempty"`
	Review         *AiReviewResult  `json:"review,omitempty"`
	Polish         *AiPolishResult  `json:"polish,omitempty"`
	Deal           *AiDealResult    `json:"deal,omitempty"`
	PointsCharged  int              `json:"pointsCharged"`
	RemainingPoint int              `json:"remainingPoint"`
	DailyRemaining int              `json:"dailyRemaining"`
}

type AiUsageRecord struct {
	UserUid       uint
	BoardUid      uint
	Action        string
	Model         string
	InputTokens   uint64
	OutputTokens  uint64
	CostMicroUSD  uint64
	PointsCharged int
	Created       uint64
}

type AiMonthlyUsageSummary struct {
	MonthStartMs      uint64  `json:"monthStartMs"`
	TotalCalls        int     `json:"totalCalls"`
	TotalInputTokens  uint64  `json:"totalInputTokens"`
	TotalOutputTokens uint64  `json:"totalOutputTokens"`
	TotalCostMicroUSD uint64  `json:"totalCostMicroUsd"`
	TotalCostUSD      float64 `json:"totalCostUsd"`
	TotalPointsSpent  int     `json:"totalPointsSpent"`
}

type AiCustomHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type AdminAiSettingsConfig struct {
	Enabled             bool             `json:"enabled"`
	ApiKeyConfigured    bool             `json:"apiKeyConfigured"`
	Provider            string           `json:"provider"`
	BaseURL             string           `json:"baseUrl"`
	Model               string           `json:"model"`
	ReasoningEffort     string           `json:"reasoningEffort"`
	CustomHeaders       []AiCustomHeader `json:"customHeaders"`
	InsecureSkipVerify  bool             `json:"insecureSkipVerify"`
	MonthlyBudgetUSD    float64          `json:"monthlyBudgetUsd"`
	InputCostPer1MUSD   float64          `json:"inputCostPer1mUsd"`
	OutputCostPer1MUSD  float64          `json:"outputCostPer1mUsd"`
	DailyLimitPerUser   int              `json:"dailyLimitPerUser"`
	PointCosts          AiPointCosts     `json:"pointCosts"`
	ReactionRewardPoint int              `json:"reactionRewardPoint"`
	ReactionDailyLimit  int              `json:"reactionDailyLimit"`
}

type AdminAiSettingsResult struct {
	Config       AdminAiSettingsConfig `json:"config"`
	MonthlyUsage AiMonthlyUsageSummary `json:"monthlyUsage"`
}

// 구매 정보 채우기 비용은 나중에 생긴 항목이다. 이 값을 모르는 예전 화면이 저장하면 기존 값을 유지한다.
type AiPointCostsUpdate struct {
	Outline int  `json:"outline"`
	Review  int  `json:"review"`
	Polish  int  `json:"polish"`
	Deal    *int `json:"deal"`
}

type AdminAiSettingsUpdateParam struct {
	Enabled             bool               `json:"enabled"`
	Provider            string             `json:"provider"`
	BaseURL             string             `json:"baseUrl"`
	Model               string             `json:"model"`
	ReasoningEffort     string             `json:"reasoningEffort"`
	CustomHeaders       []AiCustomHeader   `json:"customHeaders"`
	InsecureSkipVerify  bool               `json:"insecureSkipVerify"`
	MonthlyBudgetUSD    float64            `json:"monthlyBudgetUsd"`
	InputCostPer1MUSD   float64            `json:"inputCostPer1mUsd"`
	OutputCostPer1MUSD  float64            `json:"outputCostPer1mUsd"`
	DailyLimitPerUser   int                `json:"dailyLimitPerUser"`
	PointCosts          AiPointCostsUpdate `json:"pointCosts"`
	ReactionRewardPoint int                `json:"reactionRewardPoint"`
	ReactionDailyLimit  int                `json:"reactionDailyLimit"`
}

type AdminAiTestResult struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model"`
	LatencyMs int64  `json:"latencyMs"`
	Reply     string `json:"reply"`
	Error     string `json:"error"`
}
