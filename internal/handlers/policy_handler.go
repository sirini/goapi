package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type PolicyHandler interface {
	LoadPolicyHandler(c fiber.Ctx) error
	UpdatePolicyHandler(c fiber.Ctx) error
}

type NuboPolicyHandler struct {
	service *services.Service
}

func NewNuboPolicyHandler(service *services.Service) *NuboPolicyHandler {
	return &NuboPolicyHandler{service: service}
}

func (h *NuboPolicyHandler) LoadPolicyHandler(c fiber.Ctx) error {
	policy, err := h.service.Policy.GetPolicy()
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, policy)
}

func (h *NuboPolicyHandler) UpdatePolicyHandler(c fiber.Ctx) error {
	var param models.CommunityPolicyParam
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	policy, err := h.service.Policy.UpdatePolicy(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, policy)
}
