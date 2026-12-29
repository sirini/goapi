package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type ScrapHandler interface {
	ScrapFolderRemoveHandler(c fiber.Ctx) error
	ScrapFolderSaveHandler(c fiber.Ctx) error
	ScrapListHandler(c fiber.Ctx) error
	ScrapSaveHandler(c fiber.Ctx) error
}

type NuboScrapHandler struct{ service *services.Service }

func NewNuboScrapHandler(service *services.Service) *NuboScrapHandler {
	return &NuboScrapHandler{service: service}
}

// 내가 스크랩한 글. folder를 보내지 않으면 모두, 0이면 묶지 않은 것이다.
func (h *NuboScrapHandler) ScrapListHandler(c fiber.Ctx) error {
	folder, err := strconv.Atoi(c.Query("folder", "-1"))
	page, pageErr := strconv.ParseUint(c.Query("page", "1"), 10, 16)
	if err != nil || pageErr != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	list, err := h.service.Scrap.GetList(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), folder, uint(page))
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, list)
}

func (h *NuboScrapHandler) ScrapSaveHandler(c fiber.Ctx) error {
	param := models.ScrapParam{}
	if err := c.Bind().Body(&param); err != nil || param.PostUid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	if err := h.service.Scrap.Save(param); err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}

// 묶음을 만들거나 이름을 바꾸고 전체 묶음을 돌려준다.
func (h *NuboScrapHandler) ScrapFolderSaveHandler(c fiber.Ctx) error {
	param := models.ScrapFolderParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	folders, err := h.service.Scrap.SaveFolder(param)
	if err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, folders)
}

func (h *NuboScrapHandler) ScrapFolderRemoveHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Query("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Scrap.RemoveFolder(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), uint(uid)); err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}
