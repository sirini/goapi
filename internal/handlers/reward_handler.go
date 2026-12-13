package handlers

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type RewardHandler interface {
	MyPointSummaryHandler(c fiber.Ctx) error
	MarkCommentHelpfulHandler(c fiber.Ctx) error
}

type NuboRewardHandler struct {
	service *services.Service
}

func NewNuboRewardHandler(service *services.Service) *NuboRewardHandler {
	return &NuboRewardHandler{service: service}
}

func (h *NuboRewardHandler) MyPointSummaryHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	limit, err := strconv.Atoi(c.Query("limit", "30"))
	if err != nil || limit <= 0 || limit > 100 {
		limit = 30
	}
	summary, err := h.service.Reward.GetUserPointSummary(uint(actionUserUid), limit)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, summary)
}

func (h *NuboRewardHandler) MarkCommentHelpfulHandler(c fiber.Ctx) error {
	actionUserUid := utils.ExtractUserUid(c.Get(models.AUTH_KEY))
	var param models.CommentHelpfulParam
	if err := c.Bind().Body(&param); err != nil || param.CommentUid < 1 {
		return utils.Err(c, "invalid commentUid", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Reward.MarkCommentHelpful(uint(actionUserUid), param.CommentUid)
	if err != nil {
		if errors.Is(err, services.ErrSelfHelpful) || errors.Is(err, services.ErrCommentMissing) {
			return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
		}
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}
