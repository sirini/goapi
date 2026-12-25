package handlers

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type FollowUpHandler interface {
	FollowUpStateHandler(c fiber.Ctx) error
	ReminderListHandler(c fiber.Ctx) error
	ReminderSaveHandler(c fiber.Ctx) error
	SpotlightListHandler(c fiber.Ctx) error
	SpotlightSaveHandler(c fiber.Ctx) error
}

type NuboFollowUpHandler struct{ service *services.Service }

func NewNuboFollowUpHandler(service *services.Service) *NuboFollowUpHandler {
	return &NuboFollowUpHandler{service: service}
}

func followUpResult(c fiber.Ctx, result any, err error) error {
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, services.ErrReminderTime):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	case errors.Is(err, services.ErrReminderLimit), errors.Is(err, services.ErrSpotlightDaily):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	default:
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
}

// 글에 걸어 둔 다시 알림과 첫 화면 소개 상태
func (h *NuboFollowUpHandler) FollowUpStateHandler(c fiber.Ctx) error {
	postUid, err := strconv.ParseUint(c.Query("postUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.FollowUp.GetState(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), uint(postUid))
	return followUpResult(c, result, err)
}

// 내가 걸어 둔 다시 알림 목록
func (h *NuboFollowUpHandler) ReminderListHandler(c fiber.Ctx) error {
	result, err := h.service.FollowUp.GetReminders(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	return followUpResult(c, result, err)
}

func (h *NuboFollowUpHandler) ReminderSaveHandler(c fiber.Ctx) error {
	param := models.PostReminderParam{}
	if err := c.Bind().Body(&param); err != nil || param.PostUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	return followUpResult(c, nil, h.service.FollowUp.SetReminder(param))
}

// 첫 화면에 다시 소개 중인 글 목록
func (h *NuboFollowUpHandler) SpotlightListHandler(c fiber.Ctx) error {
	result, err := h.service.FollowUp.GetSpotlightPosts(viewerUid(c, h.service))
	return followUpResult(c, result, err)
}

func (h *NuboFollowUpHandler) SpotlightSaveHandler(c fiber.Ctx) error {
	param := models.PostSpotlightParam{}
	if err := c.Bind().Body(&param); err != nil || param.PostUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.FollowUp.SetSpotlight(param)
	return followUpResult(c, result, err)
}
