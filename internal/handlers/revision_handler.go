package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type RevisionHandler interface {
	RevisionListHandler(c fiber.Ctx) error
	RevisionLoadHandler(c fiber.Ctx) error
	RevisionRemoveHandler(c fiber.Ctx) error
	RevisionRestoreHandler(c fiber.Ctx) error
}

type NuboRevisionHandler struct{ service *services.Service }

func NewNuboRevisionHandler(service *services.Service) *NuboRevisionHandler {
	return &NuboRevisionHandler{service: service}
}

func revisionParam(c fiber.Ctx, needRevision bool) (models.PostRevisionParam, bool) {
	boardUid, hasBoard := queryUid(c, "boardUid")
	postUid, hasPost := queryUid(c, "postUid")
	revisionUid, hasRevision := queryUid(c, "revisionUid")
	return models.PostRevisionParam{UserUid: signedInUid(c), BoardUid: boardUid, PostUid: postUid, RevisionUid: revisionUid},
		hasBoard && hasPost && (hasRevision || !needRevision)
}

func (h *NuboRevisionHandler) RevisionListHandler(c fiber.Ctx) error {
	param, ok := revisionParam(c, false)
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	items, err := h.service.Revision.GetRevisions(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, items)
}

func (h *NuboRevisionHandler) RevisionLoadHandler(c fiber.Ctx) error {
	param, ok := revisionParam(c, true)
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	item, err := h.service.Revision.GetRevision(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, item)
}

func (h *NuboRevisionHandler) RevisionRemoveHandler(c fiber.Ctx) error {
	param, ok := revisionParam(c, true)
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Revision.Remove(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

func (h *NuboRevisionHandler) RevisionRestoreHandler(c fiber.Ctx) error {
	param := models.PostRevisionParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 || param.PostUid < 1 || param.RevisionUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = signedInUid(c)
	if err := h.service.Revision.Restore(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	changedPost(c, h.service, param.BoardUid, param.PostUid)
	return utils.Ok(c, nil)
}
