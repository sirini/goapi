package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
)

type stubAiService struct {
	err error
}

func (s stubAiService) GetEffectiveConfig() configs.AiWritingConfig { return configs.AiWritingConfig{} }
func (s stubAiService) GetEditorStatus(uint) (models.AiEditorStatus, error) {
	return models.AiEditorStatus{Enabled: true, Available: true}, nil
}
func (s stubAiService) Assist(context.Context, uint, models.AiAssistRequest) (models.AiAssistResponse, error) {
	if s.err != nil {
		return models.AiAssistResponse{}, s.err
	}
	return models.AiAssistResponse{Action: models.AI_ACTION_OUTLINE, PointsCharged: 10, RemainingPoint: 90}, nil
}
func (s stubAiService) GetAdminSettings() (models.AdminAiSettingsResult, error) {
	return models.AdminAiSettingsResult{}, nil
}
func (s stubAiService) UpdateAdminSettings(models.AdminAiSettingsUpdateParam) (models.AdminAiSettingsResult, error) {
	return models.AdminAiSettingsResult{}, nil
}
func (s stubAiService) TestAdminConnection(context.Context, models.AdminAiSettingsUpdateParam) models.AdminAiTestResult {
	return models.AdminAiTestResult{OK: true, Model: "gpt-6-luna", Reply: "OK"}
}
func (s stubAiService) RewardPostReaction(uint, uint, uint, bool) int { return 0 }

func TestEditorAssistHandlerMapsSemanticErrorCodes(t *testing.T) {
	cases := []struct {
		err  error
		want models.Code
	}{
		{services.ErrAiDisabled, models.CODE_AI_DISABLED},
		{services.ErrAiBudgetExhausted, models.CODE_AI_BUDGET_EXHAUSTED},
		{services.ErrAiDailyLimitReached, models.CODE_RATE_LIMITED},
		{services.ErrAiInsufficientPoint, models.CODE_INSUFFICIENT_POINT},
		{services.ErrAiInvalidRequest, models.CODE_INVALID_PARAMETER},
		{nil, models.CODE_SUCCESS},
	}

	for _, tc := range cases {
		app := fiber.New()
		h := NewNuboAiHandler(&services.Service{Ai: stubAiService{err: tc.err}})
		app.Post("/editor/ai/assist", h.EditorAssistHandler)

		req := httptest.NewRequest("POST", "/editor/ai/assist", bytes.NewBufferString(`{"boardUid":1,"action":"outline","topic":"test"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var body models.ResponseCommon
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("unmarshal response failed: %v (%s)", err, raw)
		}
		if body.Code != tc.want {
			t.Fatalf("err=%v: got code %d, want %d (%s)", tc.err, body.Code, tc.want, raw)
		}
	}
}
