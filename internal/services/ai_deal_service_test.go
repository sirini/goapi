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

type fakeAiBoardRepo struct{ repositories.BoardRepository }

func (r *fakeAiBoardRepo) GetBoardConfig(boardUid uint) models.BoardConfig {
	if boardUid == 1 {
		return models.BoardConfig{Uid: 1, Type: models.BOARD_DEAL}
	}
	return models.BoardConfig{Uid: boardUid}
}

type fakeAiAuthRepo struct {
	repositories.AuthRepository
	allowed bool
}

func (r *fakeAiAuthRepo) CheckPermissionForAction(uint, models.UserAction) bool { return r.allowed }

func TestAiDealFillsFromPagesAndChargesOnlyForUsefulResults(t *testing.T) {
	old := configs.Env
	t.Cleanup(func() { configs.Env = old })
	configs.Env = configs.Config{OpenaiKey: "test-key"}
	aiRepo, userRepo, auth := &fakeAiRepo{}, &fakeAiUserRepo{point: 100}, &fakeAiAuthRepo{allowed: true}
	repos := &repositories.Repository{Ai: aiRepo, User: userRepo, Auth: auth, Board: &fakeAiBoardRepo{},
		SiteSetting: &fakeSiteSettingRepo{values: map[string]string{settingAiEnabled: "true", settingAiPointCostDeal: "15"}},
		BoardView:   &fakeAiBoardViewRepo{validBoards: map[uint]bool{1: true, 2: true}}}
	answer := models.AiDealResult{ProductName: "One", Price: 999}
	calls := 0
	service := newNuboAiService(repos, func(_ context.Context, _ utils.OpenAIClientConfig, model string, req models.AiAssistRequest) (*models.AiAssistResponse, utils.AiCompletionTokens, error) {
		calls++
		deal := answer
		return &models.AiAssistResponse{Action: req.Action, Deal: &deal}, utils.AiCompletionTokens{Model: model, InputTokens: 10}, nil
	}, func() time.Time { return time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) })
	service.loadPage = func(_ context.Context, address string) (models.LinkPage, error) {
		switch address {
		case "https://shop.example/1":
			return models.LinkPage{Preview: models.LinkPreview{Url: address, Title: "One", Price: 80, OriginalPrice: 100, Currency: "USD", Image: "https://shop.example/a.jpg"}}, nil
		case "https://maker.example/one":
			return models.LinkPage{Preview: models.LinkPreview{Url: address, Title: "One", Image: "https://maker.example/a.jpg"}}, nil
		}
		return models.LinkPage{}, utils.ErrPreviewNotFound
	}
	ask := func(board uint, deal *models.AiDealInput) (models.AiAssistResponse, error) {
		return service.Assist(context.Background(), 7, models.AiAssistRequest{BoardUid: board, Action: models.AI_ACTION_DEAL, Deal: deal})
	}

	got, err := ask(1, &models.AiDealInput{Url: "https://shop.example/1", OfficialUrl: "https://maker.example/one"})
	if err != nil || got.PointsCharged != 15 || got.RemainingPoint != 85 {
		t.Fatalf("result = %+v, %v", got, err)
	}
	// AI가 지어낸 999 대신 페이지에서 읽은 가격을 쓴다.
	if d := got.Deal; d.Price != 80 || d.OriginalPrice != 100 || d.Currency != "USD" || d.PreviewImage != "https://maker.example/a.jpg" || !d.ShopRead || !d.OfficialRead {
		t.Fatalf("deal = %+v", d)
	}

	for name, run := range map[string]func() error{
		"other board": func() error { _, err := ask(2, &models.AiDealInput{Note: "a"}); return err },
		"no input":    func() error { _, err := ask(1, nil); return err },
		"bad image":   func() error { _, err := ask(1, &models.AiDealInput{Image: "https://example.com/a.png"}); return err },
	} {
		if err := run(); !errors.Is(err, ErrAiInvalidRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ask(1, &models.AiDealInput{Url: "https://blocked.example/1"}); !errors.Is(err, ErrAiNoProductInfo) || calls != 1 {
		t.Fatalf("an unreadable page reached the AI: %v, calls=%d", err, calls)
	}
	answer = models.AiDealResult{}
	if _, err := ask(1, &models.AiDealInput{Note: "안녕하세요"}); !errors.Is(err, ErrAiNoProductInfo) || userRepo.point != 85 {
		t.Fatalf("points were charged for an empty result: %v, point=%d", err, userRepo.point)
	}
	if len(aiRepo.inserted) != 2 || aiRepo.inserted[1].PointsCharged != 0 {
		t.Fatalf("usage = %+v", aiRepo.inserted)
	}
	auth.allowed = false
	if _, err := ask(1, &models.AiDealInput{Note: "a"}); !errors.Is(err, ErrAiInvalidRequest) {
		t.Fatalf("a member without permission used it: %v", err)
	}
	auth.allowed = true
	for range 10 {
		_, err = ask(1, &models.AiDealInput{Note: "a"})
	}
	if !errors.Is(err, ErrAiTooManyRequests) {
		t.Fatalf("no rate limit: %v", err)
	}
}
