package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type AiHandler interface {
	EditorStatusHandler(c fiber.Ctx) error
	EditorAssistHandler(c fiber.Ctx) error
	AdminSettingsLoadHandler(c fiber.Ctx) error
	AdminSettingsUpdateHandler(c fiber.Ctx) error
	AdminTestConnectionHandler(c fiber.Ctx) error
}

type NuboAiHandler struct {
	service *services.Service
}

func NewNuboAiHandler(service *services.Service) *NuboAiHandler {
	return &NuboAiHandler{service: service}
}

// 에디터에서 AI 글쓰기 어시스턴트 가용 여부, 비용, 일일 잔여 횟수를 조회한다.
func (h *NuboAiHandler) EditorStatusHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	status, err := h.service.Ai.GetEditorStatus(uint(actionUserUid))
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, status)
}

// 에디터에서 아웃라인/초안 검토/문장 다듬기 AI 요청을 처리한다.
func (h *NuboAiHandler) EditorAssistHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	var req models.AiAssistRequest
	if err := c.Bind().Body(&req); err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	res, err := h.service.Ai.Assist(c.Context(), uint(actionUserUid), req)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrAiInvalidRequest), errors.Is(err, services.ErrAiNoProductInfo):
			return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
		case errors.Is(err, services.ErrAiDisabled):
			return utils.Err(c, err.Error(), models.CODE_AI_DISABLED)
		case errors.Is(err, services.ErrAiBudgetExhausted):
			return utils.Err(c, err.Error(), models.CODE_AI_BUDGET_EXHAUSTED)
		case errors.Is(err, services.ErrAiDailyLimitReached):
			return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
		case errors.Is(err, services.ErrAiTooManyRequests):
			return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
		case errors.Is(err, services.ErrAiInsufficientPoint):
			return utils.Err(c, err.Error(), models.CODE_INSUFFICIENT_POINT)
		default:
			return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
		}
	}
	return utils.Ok(c, res)
}

// 관리자 화면에서 AI 정책 및 이번 달 예산·토큰 사용 현황을 조회한다.
func (h *NuboAiHandler) AdminSettingsLoadHandler(c fiber.Ctx) error {
	result, err := h.service.Ai.GetAdminSettings()
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

// 관리자 화면에서 AI 모델/엔드포인트/월 예산/포인트 비용/리액션 보상 설정을 저장한다.
func (h *NuboAiHandler) AdminSettingsUpdateHandler(c fiber.Ctx) error {
	var param models.AdminAiSettingsUpdateParam
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Ai.UpdateAdminSettings(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, result)
}

// 관리자 화면에서 현재 AI 제공자·헤더·SSL·모델 연결 상태를 즉시 테스트한다.
func (h *NuboAiHandler) AdminTestConnectionHandler(c fiber.Ctx) error {
	var param models.AdminAiSettingsUpdateParam
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	result := h.service.Ai.TestAdminConnection(c.Context(), param)
	return utils.Ok(c, result)
}
