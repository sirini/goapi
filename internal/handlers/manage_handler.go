package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type ManageHandler interface {
	ManagePostsHandler(c fiber.Ctx) error
	TrashListHandler(c fiber.Ctx) error
}

type NuboManageHandler struct{ service *services.Service }

func NewNuboManageHandler(service *services.Service) *NuboManageHandler {
	return &NuboManageHandler{service: service}
}

// 게시판 관리자가 여러 글을 한꺼번에 옮기거나 지우거나 되살린다.
func (h *NuboManageHandler) ManagePostsHandler(c fiber.Ctx) error {
	param := models.ManagePostsParam{}
	if err := c.Bind().Body(&param); err != nil || param.BoardUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Manage.Manage(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

func (h *NuboManageHandler) TrashListHandler(c fiber.Ctx) error {
	boardUid, err := strconv.ParseUint(c.Query("boardUid"), 10, 32)
	page, pageErr := strconv.ParseUint(c.Query("page", "1"), 10, 16)
	if err != nil || pageErr != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	list, err := h.service.Manage.GetTrash(uint(boardUid), uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), uint(page))
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}
