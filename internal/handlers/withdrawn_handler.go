package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type WithdrawnHandler interface {
	WithdrawnListHandler(c fiber.Ctx) error
	WithdrawnLoadHandler(c fiber.Ctx) error
	WithdrawnRemoveHandler(c fiber.Ctx) error
}

type NuboWithdrawnHandler struct{ service *services.Service }

func NewNuboWithdrawnHandler(service *services.Service) *NuboWithdrawnHandler {
	return &NuboWithdrawnHandler{service: service}
}

func (h *NuboWithdrawnHandler) WithdrawnListHandler(c fiber.Ctx) error {
	page, _ := strconv.ParseUint(c.Query("page", "1"), 10, 32)
	result, err := h.service.Withdrawn.List(c.Query("keyword"), uint(page))
	if err != nil {
		return utils.Err(c, "withdrawn members could not be loaded", models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboWithdrawnHandler) WithdrawnLoadHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Withdrawn.Get(uint(uid))
	if err != nil {
		return utils.Err(c, services.ErrWithdrawnMissing.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboWithdrawnHandler) WithdrawnRemoveHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Params("uid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Withdrawn.Remove(uint(uid)); err != nil {
		return utils.Err(c, services.ErrWithdrawnMissing.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}
