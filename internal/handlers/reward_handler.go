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
	CheckInHandler(c fiber.Ctx) error
	DailyStatusHandler(c fiber.Ctx) error
	KeywordListHandler(c fiber.Ctx) error
	SaveKeywordsHandler(c fiber.Ctx) error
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

// 출석·오늘의 활동·다음 레벨 현황
func (h *NuboRewardHandler) DailyStatusHandler(c fiber.Ctx) error {
	status, err := h.service.Reward.GetDailyStatus(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "daily activity could not be loaded", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, status)
}

func (h *NuboRewardHandler) CheckInHandler(c fiber.Ctx) error {
	status, err := h.service.Reward.CheckIn(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "attendance could not be saved", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, status)
}

func (h *NuboRewardHandler) KeywordListHandler(c fiber.Ctx) error {
	keywords, err := h.service.Reward.GetKeywords(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Err(c, "interest keywords could not be loaded", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, keywords)
}

func (h *NuboRewardHandler) SaveKeywordsHandler(c fiber.Ctx) error {
	param := models.KeywordListParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	keywords, err := h.service.Reward.SaveKeywords(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param.Keywords)
	if errors.Is(err, services.ErrKeywordInvalid) {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	if err != nil {
		return utils.Err(c, "interest keywords could not be saved", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, keywords)
}
