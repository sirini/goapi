package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type fakeSiteSettingRepo struct {
	values map[string]string
}

func (r *fakeSiteSettingRepo) GetAll() (map[string]string, error) {
	out := make(map[string]string, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out, nil
}
func (r *fakeSiteSettingRepo) Get(key string) (string, bool, error) {
	v, ok := r.values[key]
	return v, ok, nil
}
func (r *fakeSiteSettingRepo) SetMany(values map[string]string) error {
	if r.values == nil {
		r.values = map[string]string{}
	}
	for k, v := range values {
		r.values[k] = v
	}
	return nil
}

type fakeAiRepo struct {
	monthlySummary     models.AiMonthlyUsageSummary
	dailyUsed          int
	dailyReactionCount int
	hasReactionRow     bool
	inserted           []models.AiUsageRecord
}

func (r *fakeAiRepo) InsertUsage(record models.AiUsageRecord) error {
	r.inserted = append(r.inserted, record)
	r.monthlySummary.TotalCalls++
	r.monthlySummary.TotalInputTokens += record.InputTokens
	r.monthlySummary.TotalOutputTokens += record.OutputTokens
	r.monthlySummary.TotalCostMicroUSD += record.CostMicroUSD
	r.monthlySummary.TotalCostUSD = float64(r.monthlySummary.TotalCostMicroUSD) / 1_000_000.0
	r.monthlySummary.TotalPointsSpent += record.PointsCharged
	r.dailyUsed++
	return nil
}
func (r *fakeAiRepo) GetMonthlyUsage(monthStartMs uint64) (models.AiMonthlyUsageSummary, error) {
	out := r.monthlySummary
	out.MonthStartMs = monthStartMs
	return out, nil
}
func (r *fakeAiRepo) CountUserDailyUsage(uint, uint64) (int, error) { return r.dailyUsed, nil }
func (r *fakeAiRepo) CountUserDailyReactionRewards(uint, uint64) (int, error) {
	return r.dailyReactionCount, nil
}
func (r *fakeAiRepo) HasPostReactionRow(uint, uint) bool { return r.hasReactionRow }

type fakeAiUserRepo struct {
	repositories.UserRepository
	point   int
	changes []models.UpdatePointParam
}

func (r *fakeAiUserRepo) GetUserLevelPoint(uint) (int, int) { return 3, r.point }
func (r *fakeAiUserRepo) ApplyPointChange(param models.UpdatePointParam) error {
	if param.Point < 0 && r.point < -param.Point {
		return repositories.ErrInsufficientPoint
	}
	r.point += param.Point
	r.changes = append(r.changes, param)
	return nil
}

type fakeAiBoardViewRepo struct {
	repositories.BoardViewRepository
	validBoards map[uint]bool
}

func (r *fakeAiBoardViewRepo) BoardExists(boardUid uint) bool { return r.validBoards[boardUid] }

func TestAiAssistEnforcesBudgetAndChargesPointsOnSuccess(t *testing.T) {
	old := configs.Env
	t.Cleanup(func() { configs.Env = old })
	configs.Env = configs.Config{OpenaiKey: "test-key"}

	settings := &fakeSiteSettingRepo{values: map[string]string{
		settingAiEnabled:           "true",
		settingAiModel:             "gpt-6-luna",
		settingAiMonthlyBudgetUSD:  "1.00",
		settingAiInputCostPer1M:    "0.20",
		settingAiOutputCostPer1M:   "0.80",
		settingAiDailyLimitPerUser: "5",
		settingAiPointCostReview:   "15",
	}}
	aiRepo := &fakeAiRepo{}
	userRepo := &fakeAiUserRepo{point: 20}
	boardView := &fakeAiBoardViewRepo{validBoards: map[uint]bool{1: true}}
	repos := &repositories.Repository{
		SiteSetting: settings,
		Ai:          aiRepo,
		User:        userRepo,
		BoardView:   boardView,
	}

	called := 0
	completer := func(_ context.Context, _ utils.OpenAIClientConfig, model string, req models.AiAssistRequest) (*models.AiAssistResponse, utils.AiCompletionTokens, error) {
		called++
		return &models.AiAssistResponse{
			Action: req.Action,
			Model:  model,
			Review: &models.AiReviewResult{Summary: "요약", Encouragement: "좋아요"},
		}, utils.AiCompletionTokens{
			Model:        model,
			InputTokens:  1000,
			OutputTokens: 500,
		}, nil
	}

	svc := newNuboAiService(repos, completer, func() time.Time {
		return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	})

	res, err := svc.Assist(context.Background(), 7, models.AiAssistRequest{
		BoardUid: 1,
		Action:   models.AI_ACTION_REVIEW,
		Content:  "<p>초안 본문입니다.</p>",
	})
	if err != nil {
		t.Fatalf("Assist failed: %v", err)
	}
	if called != 1 || res.PointsCharged != 15 || res.RemainingPoint != 5 || res.DailyRemaining != 4 {
		t.Fatalf("unexpected assist result: %+v (called=%d)", res, called)
	}
	if len(aiRepo.inserted) != 1 || aiRepo.inserted[0].CostMicroUSD != 600 {
		t.Fatalf("expected 600 micro-USD (1000*0.20 + 500*0.80), got %+v", aiRepo.inserted)
	}

	// Second call with only 5 points remaining must fail BEFORE calling OpenAI.
	_, err = svc.Assist(context.Background(), 7, models.AiAssistRequest{
		BoardUid: 1,
		Action:   models.AI_ACTION_REVIEW,
		Content:  "<p>두 번째 초안</p>",
	})
	if !errors.Is(err, ErrAiInsufficientPoint) {
		t.Fatalf("expected ErrAiInsufficientPoint, got %v", err)
	}
	if called != 1 {
		t.Fatalf("OpenAI should not be called when user lacks points; called=%d", called)
	}

	// Exhaust monthly budget -> must reject before calling OpenAI even with plenty of points.
	userRepo.point = 100
	aiRepo.monthlySummary.TotalCostMicroUSD = 1_000_000
	_, err = svc.Assist(context.Background(), 7, models.AiAssistRequest{
		BoardUid: 1,
		Action:   models.AI_ACTION_REVIEW,
		Content:  "<p>세 번째 초안</p>",
	})
	if !errors.Is(err, ErrAiBudgetExhausted) {
		t.Fatalf("expected ErrAiBudgetExhausted, got %v", err)
	}
	if called != 1 {
		t.Fatalf("OpenAI should not be called after budget exhaustion; called=%d", called)
	}
}

func TestAiReactionRewardPreventsSelfAndRepeatFarming(t *testing.T) {
	settings := &fakeSiteSettingRepo{values: map[string]string{
		settingAiReactionRewardPoint: "3",
		settingAiReactionDailyLimit:  "2",
	}}
	aiRepo := &fakeAiRepo{}
	userRepo := &fakeAiUserRepo{point: 10}
	svc := newNuboAiService(&repositories.Repository{
		SiteSetting: settings,
		Ai:          aiRepo,
		User:        userRepo,
	}, nil, nil)

	// Self reaction -> 0
	if got := svc.RewardPostReaction(7, 1, 7, false); got != 0 {
		t.Fatalf("self reaction should not reward points, got %d", got)
	}
	// Repeat reaction on same post -> 0
	if got := svc.RewardPostReaction(7, 1, 9, true); got != 0 {
		t.Fatalf("repeat reaction should not reward points, got %d", got)
	}
	// Genuine first reaction on another user's post -> +3
	if got := svc.RewardPostReaction(7, 1, 9, false); got != 3 || userRepo.point != 13 {
		t.Fatalf("expected +3 reward (point=13), got reward=%d point=%d", got, userRepo.point)
	}
	// Daily limit reached -> 0
	aiRepo.dailyReactionCount = 2
	if got := svc.RewardPostReaction(7, 1, 10, false); got != 0 {
		t.Fatalf("daily limit should stop reaction rewards, got %d", got)
	}
}

func TestUpdateAdminSettingsValidatesCompatibleEndpoint(t *testing.T) {
	settings := &fakeSiteSettingRepo{}
	aiRepo := &fakeAiRepo{}
	svc := newNuboAiService(&repositories.Repository{
		SiteSetting: settings,
		Ai:          aiRepo,
	}, nil, nil)

	if _, err := svc.UpdateAdminSettings(models.AdminAiSettingsUpdateParam{
		BaseURL: "ftp://invalid.local",
		Model:   "llama3",
	}); err == nil {
		t.Fatal("expected invalid base URL error")
	}

	updated, err := svc.UpdateAdminSettings(models.AdminAiSettingsUpdateParam{
		Enabled:             true,
		Provider:            "custom",
		BaseURL:             "https://llm.corp.internal/v1/",
		Model:               "internal-qwen",
		ReasoningEffort:     "medium",
		CustomHeaders:       []models.AiCustomHeader{{Key: "X-Tenant", Value: "eng"}, {Key: "X-App", Value: "nubo"}},
		InsecureSkipVerify:  true,
		MonthlyBudgetUSD:    0,
		DailyLimitPerUser:   0,
		PointCosts:          models.AiPointCostsUpdate{Outline: 0, Review: 0, Polish: 0},
		ReactionRewardPoint: 2,
		ReactionDailyLimit:  10,
	})
	if err != nil {
		t.Fatalf("valid corporate OpenAI-compatible update failed: %v", err)
	}
	if updated.Config.BaseURL != "https://llm.corp.internal/v1" || updated.Config.Model != "internal-qwen" ||
		updated.Config.ReasoningEffort != "medium" || !updated.Config.InsecureSkipVerify || len(updated.Config.CustomHeaders) != 2 {
		t.Fatalf("unexpected saved config: %+v", updated.Config)
	}

	// 구매 정보 채우기 비용을 모르는 예전 화면이 저장해도 기존 값이 남는다.
	if updated.Config.PointCosts.Deal != 15 {
		t.Fatalf("deal cost changed without being sent: %+v", updated.Config.PointCosts)
	}
	free := 0
	updated, err = svc.UpdateAdminSettings(models.AdminAiSettingsUpdateParam{Model: "internal-qwen", PointCosts: models.AiPointCostsUpdate{Deal: &free}})
	if err != nil || updated.Config.PointCosts.Deal != 0 {
		t.Fatalf("deal cost = %+v, %v", updated.Config.PointCosts, err)
	}

	// Header injection must be rejected
	if _, err := svc.UpdateAdminSettings(models.AdminAiSettingsUpdateParam{
		Model:         "gpt-6-luna",
		CustomHeaders: []models.AiCustomHeader{{Key: "X-Bad", Value: "ok\r\nEvil: 1"}},
	}); err == nil {
		t.Fatal("expected CRLF custom header injection to be rejected")
	}
}
