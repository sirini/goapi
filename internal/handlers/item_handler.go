package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type ItemHandler interface {
	AdminItemListHandler(c fiber.Ctx) error
	ItemKindListHandler(c fiber.Ctx) error
	ItemKindRemoveHandler(c fiber.Ctx) error
	ItemKindSaveHandler(c fiber.Ctx) error
	ItemListHandler(c fiber.Ctx) error
	ItemMergeHandler(c fiber.Ctx) error
	ItemPostListHandler(c fiber.Ctx) error
	ItemRemoveHandler(c fiber.Ctx) error
	ItemRequestHandler(c fiber.Ctx) error
	ItemSaveHandler(c fiber.Ctx) error
	ItemViewHandler(c fiber.Ctx) error
}

type NuboItemHandler struct{ service *services.Service }

func NewNuboItemHandler(service *services.Service) *NuboItemHandler {
	return &NuboItemHandler{service: service}
}

func itemResult(c fiber.Ctx, result any, err error) error {
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, repositories.ErrItemNotFound):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	case errors.Is(err, services.ErrItemRequestLimit):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	default:
		return utils.Err(c, err.Error(), models.CODE_FAILED_OPERATION)
	}
}

// 아이템 종류 목록
func (h *NuboItemHandler) ItemKindListHandler(c fiber.Ctx) error {
	result, err := h.service.Item.GetKinds()
	return itemResult(c, result, err)
}

func (h *NuboItemHandler) listItems(c fiber.Ctx, admin bool) error {
	param := models.ItemListParam{}
	if err := c.Bind().Query(&param); err != nil || param.Status > models.ITEM_REQUESTED {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if !admin {
		param.Status = models.ITEM_ACTIVE
	}
	result, err := h.service.Item.GetItems(param)
	return itemResult(c, result, err)
}

// 등록된 아이템 목록과 검색
func (h *NuboItemHandler) ItemListHandler(c fiber.Ctx) error { return h.listItems(c, false) }

// 관리 화면의 아이템 목록. 회원이 요청한 아이템도 볼 수 있다.
func (h *NuboItemHandler) AdminItemListHandler(c fiber.Ctx) error { return h.listItems(c, true) }

// 아이템 페이지
func (h *NuboItemHandler) ItemViewHandler(c fiber.Ctx) error {
	result, err := h.service.Item.GetItem(c.Query("slug"), viewerUid(c, h.service))
	return itemResult(c, result, err)
}

// 아이템에 연결된 글을 구역별로 가져오기
func (h *NuboItemHandler) ItemPostListHandler(c fiber.Ctx) error {
	param := models.ItemPostParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Item.GetPosts(param, viewerUid(c, h.service))
	return itemResult(c, result, err)
}

// 목록에 없는 아이템 등록 요청하기
func (h *NuboItemHandler) ItemRequestHandler(c fiber.Ctx) error {
	param := models.ItemSaveParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.RequestedBy = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	result, err := h.service.Item.RequestItem(param)
	return itemResult(c, result, err)
}

// 아이템 등록·수정·승인하기
func (h *NuboItemHandler) ItemSaveHandler(c fiber.Ctx) error {
	param := models.ItemSaveParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Item.SaveItem(param)
	return itemResult(c, result, err)
}

// 중복된 아이템 합치기
func (h *NuboItemHandler) ItemMergeHandler(c fiber.Ctx) error {
	param := models.ItemMergeParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	return itemResult(c, nil, h.service.Item.MergeItem(param))
}

// 아이템 지우기. 연결된 글은 남고 연결만 사라진다.
func (h *NuboItemHandler) ItemRemoveHandler(c fiber.Ctx) error {
	param := models.ItemUidParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	return itemResult(c, nil, h.service.Item.RemoveItem(param.Uid))
}

// 아이템 종류 저장하기
func (h *NuboItemHandler) ItemKindSaveHandler(c fiber.Ctx) error {
	param := models.ItemKind{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	return itemResult(c, nil, h.service.Item.SaveKind(param))
}

// 아이템 종류 지우기
func (h *NuboItemHandler) ItemKindRemoveHandler(c fiber.Ctx) error {
	param := models.ItemUidParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	return itemResult(c, nil, h.service.Item.RemoveKind(param.Uid))
}
