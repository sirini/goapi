package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type DealHandler interface {
	DealDuplicateHandler(c fiber.Ctx) error
	DealReportHandler(c fiber.Ctx) error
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

// 같은 상품 링크로 올라온 글 찾기
func (h *NuboDealHandler) DealDuplicateHandler(c fiber.Ctx) error {
	param := models.DealDuplicateParam{}
	if err := c.Bind().Body(&param); err != nil || len(param.Url) > 2000 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Deal.FindDuplicates(param)
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, services.ErrLinkPreviewLimit):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	default:
		return utils.Err(c, "shared links could not be checked", models.CODE_FAILED_OPERATION)
	}
}

// 품절·종료를 작성자에게 알리기
func (h *NuboDealHandler) DealReportHandler(c fiber.Ctx) error {
	param := models.DealReportParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Deal.ReportEnded(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}
