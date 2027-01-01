package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type DraftHandler interface {
	DraftListHandler(c fiber.Ctx) error
	DraftLoadHandler(c fiber.Ctx) error
	DraftRemoveHandler(c fiber.Ctx) error
	DraftPublishHandler(c fiber.Ctx) error
	DraftSaveHandler(c fiber.Ctx) error
	TemplateLoadHandler(c fiber.Ctx) error
	TemplateSaveHandler(c fiber.Ctx) error
	ReactorListHandler(c fiber.Ctx) error
}

type NuboDraftHandler struct{ service *services.Service }

func NewNuboDraftHandler(service *services.Service) *NuboDraftHandler {
	return &NuboDraftHandler{service: service}
}

func signedInUid(c fiber.Ctx) uint {
	return uint(max(utils.ExtractUserUid(c.Get(models.AUTH_KEY)), 0))
}

func queryUid(c fiber.Ctx, name string) (uint, bool) {
	uid, err := strconv.ParseUint(c.Query(name), 10, 32)
	return uint(uid), err == nil && uid > 0
}

func (h *NuboDraftHandler) DraftListHandler(c fiber.Ctx) error {
	drafts, err := h.service.Draft.GetDrafts(signedInUid(c))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, drafts)
}

func (h *NuboDraftHandler) DraftLoadHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	draft, err := h.service.Draft.GetDraft(signedInUid(c), uid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, draft)
}

func (h *NuboDraftHandler) DraftSaveHandler(c fiber.Ctx) error {
	param := models.PostDraftParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = signedInUid(c)
	draft, err := h.service.Draft.SaveDraft(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, draft)
}

// 쓰다 만 글을 올릴 시각을 정하거나 취소한다.
func (h *NuboDraftHandler) DraftPublishHandler(c fiber.Ctx) error {
	param := models.PublishDraftParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = signedInUid(c)
	if err := h.service.Publish.Schedule(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboDraftHandler) DraftRemoveHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Draft.RemoveDraft(signedInUid(c), uid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboDraftHandler) TemplateLoadHandler(c fiber.Ctx) error {
	boardUid, ok := queryUid(c, "boardUid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	content, err := h.service.Draft.GetTemplate(boardUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, content)
}

func (h *NuboDraftHandler) TemplateSaveHandler(c fiber.Ctx) error {
	param := models.BoardTemplateParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	content, err := h.service.Draft.SaveTemplate(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, content)
}

func (h *NuboDraftHandler) ReactorListHandler(c fiber.Ctx) error {
	boardUid, boardOk := queryUid(c, "boardUid")
	postUid, postOk := queryUid(c, "postUid")
	if !boardOk || !postOk {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	list, err := h.service.Draft.GetReactors(boardUid, postUid, signedInUid(c))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}
