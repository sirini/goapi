package handlers

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 아이템 기능을 끈 사이트에서는 공개 API가 종류를 비워 돌려주고 나머지 요청은 거절한다.
// 웹은 종류가 없으면 메뉴, 글쓰기의 아이템 고르기, 프로필의 써 본 아이템을 모두 숨긴다.
func (h *NuboItemHandler) ItemSwitchGuard(c fiber.Ctx) error {
	if h.service.Item.Enabled() {
		return c.Next()
	}
	if strings.HasSuffix(c.Path(), "/kinds") {
		return utils.Ok(c, []models.ItemKind{})
	}
	return utils.Err(c, services.ErrItemsOff.Error(), models.CODE_INVALID_PARAMETER)
}

// 관리 화면은 기능을 꺼 둔 동안에도 종류를 본다.
func (h *NuboItemHandler) AdminItemKindListHandler(c fiber.Ctx) error {
	result, err := h.service.Item.GetKinds()
	return itemResult(c, result, err)
}

func (h *NuboItemHandler) ItemSettingLoadHandler(c fiber.Ctx) error {
	return utils.Ok(c, models.ItemSetting{Enabled: h.service.Item.Enabled()})
}

func (h *NuboItemHandler) ItemSettingSaveHandler(c fiber.Ctx) error {
	param := models.ItemSetting{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Item.SetEnabled(param.Enabled); err != nil {
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, models.ItemSetting{Enabled: h.service.Item.Enabled()})
}
