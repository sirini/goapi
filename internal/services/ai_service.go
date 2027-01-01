package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	settingAiEnabled             = "ai.enabled"
	settingAiProvider            = "ai.provider"
	settingAiBaseURL             = "ai.base_url"
	settingAiModel               = "ai.model"
	settingAiReasoningEffort     = "ai.reasoning_effort"
	settingAiCustomHeaders       = "ai.custom_headers"
	settingAiInsecureSkipVerify  = "ai.insecure_skip_verify"
	settingAiMonthlyBudgetUSD    = "ai.monthly_budget_usd"
	settingAiInputCostPer1M      = "ai.input_cost_per_1m_usd"
	settingAiOutputCostPer1M     = "ai.output_cost_per_1m_usd"
	settingAiDailyLimitPerUser   = "ai.daily_limit_per_user"
	settingAiPointCostOutline    = "ai.point_cost.outline"
	settingAiPointCostReview     = "ai.point_cost.review"
	settingAiPointCostPolish     = "ai.point_cost.polish"
	settingAiPointCostDeal       = "ai.point_cost.deal"
	settingAiReactionRewardPoint = "ai.reaction_reward_point"
	settingAiReactionDailyLimit  = "ai.reaction_daily_limit"
)

var (
	ErrAiDisabled          = errors.New("ai writing assistant is disabled")
	ErrAiBudgetExhausted   = errors.New("monthly ai budget has been exhausted")
	ErrAiDailyLimitReached = errors.New("daily ai usage limit reached")
	ErrAiInsufficientPoint = errors.New("not enough points for ai assist")
	ErrAiInvalidRequest    = errors.New("invalid ai assist request")
	ErrAiNoProductInfo     = errors.New("no product information could be read")
	ErrAiTooManyRequests   = errors.New("too many ai requests in a short time")
)

type AiCompleter func(ctx context.Context, clientCfg utils.OpenAIClientConfig, model string, req models.AiAssistRequest) (*models.AiAssistResponse, utils.AiCompletionTokens, error)

type AiService interface {
	GetEffectiveConfig() configs.AiWritingConfig
	GetEditorStatus(userUid uint) (models.AiEditorStatus, error)
	Assist(ctx context.Context, userUid uint, req models.AiAssistRequest) (models.AiAssistResponse, error)
	GetAdminSettings() (models.AdminAiSettingsResult, error)
	UpdateAdminSettings(param models.AdminAiSettingsUpdateParam) (models.AdminAiSettingsResult, error)
	TestAdminConnection(ctx context.Context, param models.AdminAiSettingsUpdateParam) models.AdminAiTestResult
	RewardPostReaction(userUid, boardUid, writerUid uint, hadPreviousRow bool) int
}

type NuboAiService struct {
	repos    *repositories.Repository
	complete AiCompleter
	nowFn    func() time.Time
	// 구매 정보를 채울 때 판매 페이지와 공식 페이지를 읽는다.
	loadPage    func(context.Context, string) (models.LinkPage, error)
	dealLimiter *utils.AttemptLimiter
}

func NewNuboAiService(repos *repositories.Repository) *NuboAiService {
	return newNuboAiService(repos, utils.RunAiWritingAssist, time.Now)
}

func newNuboAiService(repos *repositories.Repository, complete AiCompleter, nowFn func() time.Time) *NuboAiService {
	if complete == nil {
		complete = utils.RunAiWritingAssist
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &NuboAiService{
		repos:       repos,
		complete:    complete,
		nowFn:       nowFn,
		loadPage:    utils.FetchLinkPage,
		dealLimiter: utils.NewAttemptLimiter(10, 10*time.Minute),
	}
}

func (s *NuboAiService) GetEffectiveConfig() configs.AiWritingConfig {
	cfg := configs.GetAiWritingDefaultConfig()
	if s == nil || s.repos == nil || s.repos.SiteSetting == nil {
		return cfg
	}
	values, err := s.repos.SiteSetting.GetAll()
	if err != nil || len(values) == 0 {
		return cfg
	}
	if raw, ok := values[settingAiEnabled]; ok {
		if parsed, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
			cfg.Enabled = parsed
		}
	}
	if raw, ok := values[settingAiProvider]; ok && strings.TrimSpace(raw) != "" {
		cfg.Provider = strings.ToLower(strings.TrimSpace(raw))
	}
	if raw, ok := values[settingAiBaseURL]; ok {
		cfg.BaseURL = strings.TrimSpace(raw)
	}
	if raw, ok := values[settingAiModel]; ok && strings.TrimSpace(raw) != "" {
		cfg.Model = strings.TrimSpace(raw)
	}
	if raw, ok := values[settingAiReasoningEffort]; ok {
		cfg.ReasoningEffort = strings.ToLower(strings.TrimSpace(raw))
	}
	if raw, ok := values[settingAiCustomHeaders]; ok {
		cfg.CustomHeaders = configs.ParseOpenAICustomHeaders(raw)
	}
	if raw, ok := values[settingAiInsecureSkipVerify]; ok {
		if parsed, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
			cfg.InsecureSkipVerify = parsed
		}
	}
	if raw, ok := values[settingAiMonthlyBudgetUSD]; ok {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && parsed >= 0 {
			cfg.MonthlyBudgetUSD = parsed
		}
	}
	if raw, ok := values[settingAiInputCostPer1M]; ok {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && parsed >= 0 {
			cfg.InputCostPer1MUSD = parsed
		}
	}
	if raw, ok := values[settingAiOutputCostPer1M]; ok {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && parsed >= 0 {
			cfg.OutputCostPer1MUSD = parsed
		}
	}
	if raw, ok := values[settingAiDailyLimitPerUser]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 1000 {
			cfg.DailyLimitPerUser = parsed
		}
	}
	if raw, ok := values[settingAiPointCostOutline]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 10000 {
			cfg.PointCostOutline = parsed
		}
	}
	if raw, ok := values[settingAiPointCostReview]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 10000 {
			cfg.PointCostReview = parsed
		}
	}
	if raw, ok := values[settingAiPointCostPolish]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 10000 {
			cfg.PointCostPolish = parsed
		}
	}
	if raw, ok := values[settingAiPointCostDeal]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 10000 {
			cfg.PointCostDeal = parsed
		}
	}
	if raw, ok := values[settingAiReactionRewardPoint]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 1000 {
			cfg.ReactionRewardPoint = parsed
		}
	}
	if raw, ok := values[settingAiReactionDailyLimit]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 0 && parsed <= 1000 {
			cfg.ReactionDailyLimit = parsed
		}
	}
	return cfg
}

func (s *NuboAiService) monthStartMs() uint64 {
	now := s.nowFn().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return uint64(start.UnixMilli())
}

func (s *NuboAiService) dayStartMs() uint64 {
	now := s.nowFn().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return uint64(start.UnixMilli())
}

func computeAiCostMicroUSD(inputTokens, outputTokens uint64, cfg configs.AiWritingConfig) uint64 {
	cost := float64(inputTokens)*cfg.InputCostPer1MUSD + float64(outputTokens)*cfg.OutputCostPer1MUSD
	if cost <= 0 {
		return 0
	}
	return uint64(math.Round(cost))
}

func isMonthlyBudgetExhausted(cfg configs.AiWritingConfig, spentMicroUSD uint64) bool {
	if cfg.MonthlyBudgetUSD <= 0 {
		return false
	}
	budgetMicroUSD := uint64(math.Round(cfg.MonthlyBudgetUSD * 1_000_000.0))
	return spentMicroUSD >= budgetMicroUSD
}

func pointCostForAction(cfg configs.AiWritingConfig, action string) (int, error) {
	switch action {
	case models.AI_ACTION_OUTLINE:
		return cfg.PointCostOutline, nil
	case models.AI_ACTION_REVIEW:
		return cfg.PointCostReview, nil
	case models.AI_ACTION_POLISH:
		return cfg.PointCostPolish, nil
	case models.AI_ACTION_DEAL:
		return cfg.PointCostDeal, nil
	default:
		return 0, ErrAiInvalidRequest
	}
}

func (s *NuboAiService) GetEditorStatus(userUid uint) (models.AiEditorStatus, error) {
	cfg := s.GetEffectiveConfig()
	providerReady := configs.HasOpenAIProviderConfigured(cfg.BaseURL)
	status := models.AiEditorStatus{
		Enabled:            cfg.Enabled,
		ProviderConfigured: providerReady,
		Model:              cfg.Model,
		PointCosts: models.AiPointCosts{
			Outline: cfg.PointCostOutline,
			Review:  cfg.PointCostReview,
			Polish:  cfg.PointCostPolish,
			Deal:    cfg.PointCostDeal,
		},
		DailyLimit:          cfg.DailyLimitPerUser,
		MonthlyBudgetUSD:    cfg.MonthlyBudgetUSD,
		BudgetUnlimited:     cfg.MonthlyBudgetUSD <= 0,
		ReactionRewardPoint: cfg.ReactionRewardPoint,
		ReactionDailyLimit:  cfg.ReactionDailyLimit,
	}

	if userUid > 0 && s.repos != nil && s.repos.User != nil {
		_, pt := s.repos.User.GetUserLevelPoint(userUid)
		status.UserPoint = pt
	}

	if s.repos != nil && s.repos.Ai != nil {
		monthly, err := s.repos.Ai.GetMonthlyUsage(s.monthStartMs())
		if err != nil {
			return status, err
		}
		status.MonthlySpentUSD = monthly.TotalCostUSD
		if userUid > 0 {
			used, err := s.repos.Ai.CountUserDailyUsage(userUid, s.dayStartMs())
			if err != nil {
				return status, err
			}
			status.DailyUsed = used
		}
	}

	if status.DailyLimit > 0 {
		rem := status.DailyLimit - status.DailyUsed
		if rem < 0 {
			rem = 0
		}
		status.DailyRemaining = rem
	} else {
		status.DailyRemaining = -1
	}

	switch {
	case !cfg.Enabled || !providerReady:
		status.Available = false
		status.UnavailableReason = "disabled"
	case isMonthlyBudgetExhausted(cfg, uint64(math.Round(status.MonthlySpentUSD*1_000_000.0))):
		status.Available = false
		status.UnavailableReason = "budget_exhausted"
	case status.DailyLimit > 0 && status.DailyUsed >= status.DailyLimit:
		status.Available = false
		status.UnavailableReason = "daily_limit"
	default:
		status.Available = true
	}

	return status, nil
}

func toModelHeaders(in []configs.CustomHeader) []models.AiCustomHeader {
	out := make([]models.AiCustomHeader, 0, len(in))
	for _, h := range in {
		out = append(out, models.AiCustomHeader{Key: h.Key, Value: h.Value})
	}
	return out
}

func (s *NuboAiService) Assist(ctx context.Context, userUid uint, req models.AiAssistRequest) (models.AiAssistResponse, error) {
	if userUid < 1 {
		return models.AiAssistResponse{}, ErrAiInvalidRequest
	}
	// 사용 기록에는 회원과 게시판, 시각이 함께 남는다.
	if err := refuseAnonymous(s.repos, req.BoardUid); err != nil {
		return models.AiAssistResponse{}, err
	}
	req.Action = strings.ToLower(strings.TrimSpace(req.Action))
	cfg := s.GetEffectiveConfig()
	pointCost, err := pointCostForAction(cfg, req.Action)
	if err != nil {
		return models.AiAssistResponse{}, err
	}
	if !cfg.Enabled || !configs.HasOpenAIProviderConfigured(cfg.BaseURL) {
		return models.AiAssistResponse{}, ErrAiDisabled
	}
	if pointCost > 0 {
		if req.BoardUid < 1 {
			return models.AiAssistResponse{}, ErrAiInvalidRequest
		}
		if s.repos.BoardView != nil && !s.repos.BoardView.BoardExists(req.BoardUid) {
			return models.AiAssistResponse{}, ErrAiInvalidRequest
		}
	}

	monthly, err := s.repos.Ai.GetMonthlyUsage(s.monthStartMs())
	if err != nil {
		return models.AiAssistResponse{}, err
	}
	if isMonthlyBudgetExhausted(cfg, monthly.TotalCostMicroUSD) {
		return models.AiAssistResponse{}, ErrAiBudgetExhausted
	}

	dailyUsed, err := s.repos.Ai.CountUserDailyUsage(userUid, s.dayStartMs())
	if err != nil {
		return models.AiAssistResponse{}, err
	}
	if cfg.DailyLimitPerUser > 0 && dailyUsed >= cfg.DailyLimitPerUser {
		return models.AiAssistResponse{}, ErrAiDailyLimitReached
	}

	_, currentPoint := s.repos.User.GetUserLevelPoint(userUid)
	if pointCost > 0 && currentPoint < pointCost {
		return models.AiAssistResponse{}, ErrAiInsufficientPoint
	}

	var found models.AiDealResult
	if req.Action == models.AI_ACTION_DEAL {
		if found, err = s.readDealSources(ctx, userUid, &req); err != nil {
			return models.AiAssistResponse{}, err
		}
	} else {
		req.Deal = nil
	}

	result, tokens, err := s.complete(ctx, utils.OpenAIClientConfig{
		APIKey:             configs.Env.OpenaiKey,
		BaseURL:            cfg.BaseURL,
		ReasoningEffort:    cfg.ReasoningEffort,
		CustomHeaders:      toModelHeaders(cfg.CustomHeaders),
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}, cfg.Model, req)
	if err != nil {
		return models.AiAssistResponse{}, err
	}

	if req.Action == models.AI_ACTION_DEAL {
		fillDealResult(result.Deal, found, *req.Deal, s.nowFn())
		if result.Deal.IsEmpty() {
			// 쓸 만한 내용이 없으면 포인트를 받지 않는다. 사용량은 예산과 하루 횟수에 반영한다.
			s.recordUsage(userUid, req, tokens, cfg, 0)
			return models.AiAssistResponse{}, ErrAiNoProductInfo
		}
	}

	remainingPoint := currentPoint
	charged := 0
	if pointCost > 0 {
		if err := applyPointChange(s.repos.User, models.UpdatePointParam{
			UserUid:  userUid,
			BoardUid: req.BoardUid,
			Action:   models.POINT_ACTION_AI_ASSIST,
			Point:    -pointCost,
		}); err != nil {
			if errors.Is(err, repositories.ErrInsufficientPoint) {
				return models.AiAssistResponse{}, ErrAiInsufficientPoint
			}
			return models.AiAssistResponse{}, err
		}
		charged = pointCost
		remainingPoint = currentPoint - pointCost
		if remainingPoint < 0 {
			remainingPoint = 0
		}
	}

	s.recordUsage(userUid, req, tokens, cfg, charged)

	result.PointsCharged = charged
	result.RemainingPoint = remainingPoint
	if cfg.DailyLimitPerUser > 0 {
		rem := cfg.DailyLimitPerUser - (dailyUsed + 1)
		if rem < 0 {
			rem = 0
		}
		result.DailyRemaining = rem
	} else {
		result.DailyRemaining = -1
	}

	return *result, nil
}

func (s *NuboAiService) recordUsage(userUid uint, req models.AiAssistRequest, tokens utils.AiCompletionTokens, cfg configs.AiWritingConfig, charged int) {
	if err := s.repos.Ai.InsertUsage(models.AiUsageRecord{
		UserUid:       userUid,
		BoardUid:      req.BoardUid,
		Action:        req.Action,
		Model:         tokens.Model,
		InputTokens:   tokens.InputTokens,
		OutputTokens:  tokens.OutputTokens,
		CostMicroUSD:  computeAiCostMicroUSD(tokens.InputTokens, tokens.OutputTokens, cfg),
		PointsCharged: charged,
		Created:       uint64(s.nowFn().UnixMilli()),
	}); err != nil {
		log.Printf("ai: failed to record usage log for user %d: %v", userUid, err)
	}
}

func (s *NuboAiService) GetAdminSettings() (models.AdminAiSettingsResult, error) {
	cfg := s.GetEffectiveConfig()
	monthly, err := s.repos.Ai.GetMonthlyUsage(s.monthStartMs())
	if err != nil {
		return models.AdminAiSettingsResult{}, err
	}
	headers := toModelHeaders(cfg.CustomHeaders)
	return models.AdminAiSettingsResult{
		Config: models.AdminAiSettingsConfig{
			Enabled:            cfg.Enabled,
			ApiKeyConfigured:   strings.TrimSpace(configs.Env.OpenaiKey) != "",
			Provider:           cfg.Provider,
			BaseURL:            cfg.BaseURL,
			Model:              cfg.Model,
			ReasoningEffort:    cfg.ReasoningEffort,
			CustomHeaders:      headers,
			InsecureSkipVerify: cfg.InsecureSkipVerify,
			MonthlyBudgetUSD:   cfg.MonthlyBudgetUSD,
			InputCostPer1MUSD:  cfg.InputCostPer1MUSD,
			OutputCostPer1MUSD: cfg.OutputCostPer1MUSD,
			DailyLimitPerUser:  cfg.DailyLimitPerUser,
			PointCosts: models.AiPointCosts{
				Outline: cfg.PointCostOutline,
				Review:  cfg.PointCostReview,
				Polish:  cfg.PointCostPolish,
				Deal:    cfg.PointCostDeal,
			},
			ReactionRewardPoint: cfg.ReactionRewardPoint,
			ReactionDailyLimit:  cfg.ReactionDailyLimit,
		},
		MonthlyUsage: monthly,
	}, nil
}

func sanitizeAndValidateCustomHeaders(headers []models.AiCustomHeader) ([]models.AiCustomHeader, error) {
	cleaned := make([]models.AiCustomHeader, 0, len(headers))
	for _, h := range headers {
		k := strings.TrimSpace(h.Key)
		v := strings.TrimSpace(h.Value)
		if k == "" && v == "" {
			continue
		}
		if k == "" {
			return nil, fmt.Errorf("custom header key cannot be empty")
		}
		if strings.ContainsAny(k+v, "\r\n") {
			return nil, fmt.Errorf("custom header must not contain newline characters")
		}
		lower := strings.ToLower(k)
		if lower == "host" || lower == "content-length" || lower == "transfer-encoding" {
			return nil, fmt.Errorf("forbidden custom header: %s", k)
		}
		cleaned = append(cleaned, models.AiCustomHeader{Key: k, Value: v})
		if len(cleaned) > 16 {
			return nil, fmt.Errorf("too many custom headers (max 16)")
		}
	}
	return cleaned, nil
}

func validateReasoningEffort(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "auto", "none", "minimal", "low", "medium", "high", "xhigh", "max":
		return v, nil
	default:
		return "", fmt.Errorf("invalid reasoning effort: %s", raw)
	}
}

func normalizeProvider(raw string, baseURL string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai", "openrouter", "gemini", "anthropic", "ollama", "custom":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		if strings.TrimSpace(baseURL) != "" {
			return "custom"
		}
		return "openai"
	}
}

func (s *NuboAiService) UpdateAdminSettings(param models.AdminAiSettingsUpdateParam) (models.AdminAiSettingsResult, error) {
	baseURL := strings.TrimSpace(param.BaseURL)
	if baseURL != "" {
		parsed, err := url.Parse(baseURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return models.AdminAiSettingsResult{}, fmt.Errorf("invalid base URL")
		}
		baseURL = strings.TrimRight(baseURL, "/")
	}
	model := strings.TrimSpace(param.Model)
	if model == "" {
		model = "gpt-6-luna"
	}
	effort, err := validateReasoningEffort(param.ReasoningEffort)
	if err != nil {
		return models.AdminAiSettingsResult{}, err
	}
	headers, err := sanitizeAndValidateCustomHeaders(param.CustomHeaders)
	if err != nil {
		return models.AdminAiSettingsResult{}, err
	}
	headersJSON, err := json.Marshal(headers)
	if err != nil {
		return models.AdminAiSettingsResult{}, err
	}
	provider := normalizeProvider(param.Provider, baseURL)

	if param.MonthlyBudgetUSD < 0 || param.InputCostPer1MUSD < 0 || param.OutputCostPer1MUSD < 0 {
		return models.AdminAiSettingsResult{}, fmt.Errorf("budget and token cost must be non-negative")
	}
	if param.DailyLimitPerUser < 0 || param.DailyLimitPerUser > 1000 {
		return models.AdminAiSettingsResult{}, fmt.Errorf("daily limit must be between 0 and 1000")
	}
	if param.PointCosts.Outline < 0 || param.PointCosts.Outline > 10000 ||
		param.PointCosts.Review < 0 || param.PointCosts.Review > 10000 ||
		param.PointCosts.Polish < 0 || param.PointCosts.Polish > 10000 ||
		param.PointCosts.Deal != nil && (*param.PointCosts.Deal < 0 || *param.PointCosts.Deal > 10000) {
		return models.AdminAiSettingsResult{}, fmt.Errorf("point costs must be between 0 and 10000")
	}
	if param.ReactionRewardPoint < 0 || param.ReactionRewardPoint > 1000 ||
		param.ReactionDailyLimit < 0 || param.ReactionDailyLimit > 1000 {
		return models.AdminAiSettingsResult{}, fmt.Errorf("reaction reward settings out of range")
	}

	updates := map[string]string{
		settingAiEnabled:             strconv.FormatBool(param.Enabled),
		settingAiProvider:            provider,
		settingAiBaseURL:             baseURL,
		settingAiModel:               model,
		settingAiReasoningEffort:     effort,
		settingAiCustomHeaders:       string(headersJSON),
		settingAiInsecureSkipVerify:  strconv.FormatBool(param.InsecureSkipVerify),
		settingAiMonthlyBudgetUSD:    strconv.FormatFloat(param.MonthlyBudgetUSD, 'f', 4, 64),
		settingAiInputCostPer1M:      strconv.FormatFloat(param.InputCostPer1MUSD, 'f', 4, 64),
		settingAiOutputCostPer1M:     strconv.FormatFloat(param.OutputCostPer1MUSD, 'f', 4, 64),
		settingAiDailyLimitPerUser:   strconv.Itoa(param.DailyLimitPerUser),
		settingAiPointCostOutline:    strconv.Itoa(param.PointCosts.Outline),
		settingAiPointCostReview:     strconv.Itoa(param.PointCosts.Review),
		settingAiPointCostPolish:     strconv.Itoa(param.PointCosts.Polish),
		settingAiReactionRewardPoint: strconv.Itoa(param.ReactionRewardPoint),
		settingAiReactionDailyLimit:  strconv.Itoa(param.ReactionDailyLimit),
	}
	if param.PointCosts.Deal != nil {
		updates[settingAiPointCostDeal] = strconv.Itoa(*param.PointCosts.Deal)
	}
	if err := s.repos.SiteSetting.SetMany(updates); err != nil {
		return models.AdminAiSettingsResult{}, err
	}
	return s.GetAdminSettings()
}

func (s *NuboAiService) TestAdminConnection(ctx context.Context, param models.AdminAiSettingsUpdateParam) models.AdminAiTestResult {
	baseURL := strings.TrimSpace(param.BaseURL)
	if baseURL != "" {
		parsed, err := url.Parse(baseURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return models.AdminAiTestResult{OK: false, Error: "invalid base URL"}
		}
		baseURL = strings.TrimRight(baseURL, "/")
	}
	headers, err := sanitizeAndValidateCustomHeaders(param.CustomHeaders)
	if err != nil {
		return models.AdminAiTestResult{OK: false, Error: err.Error()}
	}
	effort, err := validateReasoningEffort(param.ReasoningEffort)
	if err != nil {
		return models.AdminAiTestResult{OK: false, Error: err.Error()}
	}
	model := strings.TrimSpace(param.Model)
	if model == "" {
		model = "gpt-6-luna"
	}
	if !configs.HasOpenAIProviderConfigured(baseURL) {
		return models.AdminAiTestResult{OK: false, Model: model, Error: "OPENAI_API_KEY or Base URL is required"}
	}
	return utils.TestAiConnection(ctx, utils.OpenAIClientConfig{
		APIKey:             configs.Env.OpenaiKey,
		BaseURL:            baseURL,
		ReasoningEffort:    effort,
		CustomHeaders:      headers,
		InsecureSkipVerify: param.InsecureSkipVerify,
	}, model)
}

// RewardPostReaction는 타인의 게시글에 최초로 리액션을 남긴 사용자에게 일일 한도 내에서 포인트를 적립한다.
func (s *NuboAiService) RewardPostReaction(userUid, boardUid, writerUid uint, hadPreviousRow bool) int {
	if s == nil || s.repos == nil || s.repos.User == nil || s.repos.Ai == nil {
		return 0
	}
	if userUid < 1 || boardUid < 1 || userUid == writerUid || hadPreviousRow {
		return 0
	}
	cfg := s.GetEffectiveConfig()
	if cfg.ReactionRewardPoint <= 0 {
		return 0
	}
	if cfg.ReactionDailyLimit > 0 {
		count, err := s.repos.Ai.CountUserDailyReactionRewards(userUid, s.dayStartMs())
		if err != nil || count >= cfg.ReactionDailyLimit {
			return 0
		}
	}
	if err := applyPointChange(s.repos.User, models.UpdatePointParam{
		UserUid:  userUid,
		BoardUid: boardUid,
		Action:   models.POINT_ACTION_REACTION,
		Point:    cfg.ReactionRewardPoint,
	}); err != nil {
		log.Printf("ai: failed to grant reaction reward point to user %d: %v", userUid, err)
		return 0
	}
	return cfg.ReactionRewardPoint
}
