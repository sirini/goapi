package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type FeedHandler interface {
	FeedListHandler(c fiber.Ctx) error
}

type NuboFeedHandler struct{ service *services.Service }

func NewNuboFeedHandler(service *services.Service) *NuboFeedHandler {
	return &NuboFeedHandler{service: service}
}

// 여러 게시판의 새 글이나 새 댓글. 로그인하지 않아도 볼 수 있는 것만 볼 수 있다.
func (h *NuboFeedHandler) FeedListHandler(c fiber.Ctx) error {
	param := models.FeedParam{Kind: models.FEED_POSTS}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	list, err := h.service.Feed.GetFeed(viewerUid(c, h.service), param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}
