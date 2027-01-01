package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type PhotoHandler interface {
	PhotoListHandler(c fiber.Ctx) error
	PhotoTextHandler(c fiber.Ctx) error
	PhotoUsageHandler(c fiber.Ctx) error
}

type NuboPhotoHandler struct{ service *services.Service }

func NewNuboPhotoHandler(service *services.Service) *NuboPhotoHandler {
	return &NuboPhotoHandler{service: service}
}

func (h *NuboPhotoHandler) PhotoListHandler(c fiber.Ctx) error {
	before, _ := strconv.ParseUint(c.Query("before"), 10, 32)
	limit, _ := strconv.ParseUint(c.Query("limit", "24"), 10, 32)
	list, err := h.service.Photo.GetPhotos(models.PhotoListParam{
		UserUid: signedInUid(c), Before: uint(before), Limit: uint(limit), Keyword: c.Query("keyword"),
	})
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}

func (h *NuboPhotoHandler) PhotoUsageHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	usage, err := h.service.Photo.GetUsage(signedInUid(c), uid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, usage)
}

func (h *NuboPhotoHandler) PhotoTextHandler(c fiber.Ctx) error {
	param := models.PhotoTextParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = signedInUid(c)
	if err := h.service.Photo.SaveText(param); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}
