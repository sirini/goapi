package handlers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type BoardRuleHandler interface {
	BoardCopyHandler(c fiber.Ctx) error
	RuleLoadHandler(c fiber.Ctx) error
	RuleSaveHandler(c fiber.Ctx) error
}

type NuboBoardRuleHandler struct{ service *services.Service }

func NewNuboBoardRuleHandler(service *services.Service) *NuboBoardRuleHandler {
	return &NuboBoardRuleHandler{service: service}
}

func (h *NuboBoardRuleHandler) BoardCopyHandler(c fiber.Ctx) error {
	param := models.BoardCopyParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	boardUid, err := h.service.Rule.CopyBoard(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, boardUid)
}

func (h *NuboBoardRuleHandler) RuleLoadHandler(c fiber.Ctx) error {
	boardUid, ok := queryUid(c, "boardUid")
	if !ok {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	rule, err := h.service.Rule.GetRule(boardUid)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, rule)
}

func (h *NuboBoardRuleHandler) RuleSaveHandler(c fiber.Ctx) error {
	param := models.BoardRuleParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	saved, err := h.service.Rule.SaveRule(param)
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, saved)
}
