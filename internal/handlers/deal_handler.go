package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type DealHandler interface {
	DealStatusHandler(c fiber.Ctx) error
	LinkPreviewHandler(c fiber.Ctx) error
}

type NuboDealHandler struct{ service *services.Service }

func NewNuboDealHandler(service *services.Service) *NuboDealHandler {
	return &NuboDealHandler{service: service}
}

// 제품 소개 페이지에서 제목·설명·대표 이미지·가격 후보 가져오기
func (h *NuboDealHandler) LinkPreviewHandler(c fiber.Ctx) error {
	param := struct {
		Url string `json:"url"`
	}{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Deal.LoadPreview(c.Context(), uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param.Url)
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, services.ErrLinkPreviewLimit):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	case errors.Is(err, utils.ErrUnsafeURL):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	default:
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
}

// 품절·조기 종료 표시 바꾸기
func (h *NuboDealHandler) DealStatusHandler(c fiber.Ctx) error {
	param := models.DealStatusParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	if err := h.service.Deal.UpdateStatus(param); err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}
