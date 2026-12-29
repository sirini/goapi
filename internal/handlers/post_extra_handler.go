package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type PostExtraHandler interface {
	BoardFieldsLoadHandler(c fiber.Ctx) error
	BoardFieldsSaveHandler(c fiber.Ctx) error
	PollVoteHandler(c fiber.Ctx) error
}

type NuboPostExtraHandler struct{ service *services.Service }

func NewNuboPostExtraHandler(service *services.Service) *NuboPostExtraHandler {
	return &NuboPostExtraHandler{service: service}
}

func (h *NuboPostExtraHandler) BoardFieldsLoadHandler(c fiber.Ctx) error {
	boardUid, err := strconv.ParseUint(c.Query("boardUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	fields, err := h.service.PostExtra.GetBoardFields(uint(boardUid))
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, fields)
}

func (h *NuboPostExtraHandler) BoardFieldsSaveHandler(c fiber.Ctx) error {
	param := models.BoardFieldsParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	fields, err := h.service.PostExtra.SaveBoardFields(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, fields)
}

// 투표에 참여하거나 고른 것을 바꾼다.
func (h *NuboPostExtraHandler) PollVoteHandler(c fiber.Ctx) error {
	param := models.PollVoteParam{}
	if err := c.Bind().Body(&param); err != nil || param.PostUid < 1 || len(param.Choices) > models.MaxPollChoices {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	poll, boardUid, err := h.service.PostExtra.Vote(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	changedPost(c, h.service, boardUid, param.PostUid)
	return utils.Ok(c, poll)
}
