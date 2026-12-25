package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type UserMemoHandler interface {
	MemoListHandler(c fiber.Ctx) error
	SaveMemoHandler(c fiber.Ctx) error
}

type NuboUserMemoHandler struct{ service *services.Service }

func NewNuboUserMemoHandler(service *services.Service) *NuboUserMemoHandler {
	return &NuboUserMemoHandler{service: service}
}

// 내가 다른 회원에게 붙인 메모 전체를 가져온다.
func (h *NuboUserMemoHandler) MemoListHandler(c fiber.Ctx) error {
	memos, err := h.service.UserMemo.GetMemos(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "member memos could not be loaded", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, memos)
}

func (h *NuboUserMemoHandler) SaveMemoHandler(c fiber.Ctx) error {
	param := models.UserMemoParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	memo, err := h.service.UserMemo.SaveMemo(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param)
	switch {
	case err == nil:
		return utils.Ok(c, memo)
	case errors.Is(err, services.ErrMemoInvalid), errors.Is(err, repositories.ErrMemoTarget), errors.Is(err, repositories.ErrMemoLimit):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	default:
		return utils.Err(c, "member memo could not be saved", models.CODE_FAILED_OPERATION)
	}
}
