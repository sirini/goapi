package handlers

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
)

// 회원 그룹은 최고 관리자만 다룬다. 운영자가 스스로를 그룹에 넣어 닫힌 게시판에 들어가지 못하게 staffRoutes에 적지 않는다.
type MemberGroupHandler interface {
	GroupListHandler(c fiber.Ctx) error
	GroupSaveHandler(c fiber.Ctx) error
	GroupRemoveHandler(c fiber.Ctx) error
	GroupUserListHandler(c fiber.Ctx) error
	GroupUserSaveHandler(c fiber.Ctx) error
	UserGroupListHandler(c fiber.Ctx) error
	UserGroupSaveHandler(c fiber.Ctx) error
	BoardGateLoadHandler(c fiber.Ctx) error
	BoardGateSaveHandler(c fiber.Ctx) error
}

type NuboMemberGroupHandler struct{ service *services.Service }

func NewNuboMemberGroupHandler(service *services.Service) *NuboMemberGroupHandler {
	return &NuboMemberGroupHandler{service: service}
}

func (h *NuboMemberGroupHandler) GroupListHandler(c fiber.Ctx) error {
	groups, err := h.service.Groups.GetGroups()
	return answer(c, groups, err)
}

func (h *NuboMemberGroupHandler) GroupSaveHandler(c fiber.Ctx) error {
	group := models.MemberGroup{}
	if err := c.Bind().Body(&group); err != nil {
		return badParameter(c)
	}
	groups, err := h.service.Groups.SaveGroup(group)
	return answer(c, groups, err)
}

func (h *NuboMemberGroupHandler) GroupRemoveHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	if !ok {
		return badParameter(c)
	}
	groups, err := h.service.Groups.RemoveGroup(uid)
	return answer(c, groups, err)
}

func (h *NuboMemberGroupHandler) GroupUserListHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "uid")
	page, err := strconv.ParseUint(c.Query("page", "1"), 10, 24)
	if !ok || err != nil {
		return badParameter(c)
	}
	users, err := h.service.Groups.GetUsers(uid, c.Query("keyword"), uint(page))
	return answer(c, users, err)
}

func (h *NuboMemberGroupHandler) GroupUserSaveHandler(c fiber.Ctx) error {
	param := models.MemberGroupUserParam{}
	if err := c.Bind().Body(&param); err != nil {
		return badParameter(c)
	}
	return answer[any](c, nil, h.service.Groups.SetUsers(param))
}

func (h *NuboMemberGroupHandler) UserGroupListHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "userUid")
	if !ok {
		return badParameter(c)
	}
	groups, err := h.service.Groups.GetUserGroups(uid)
	return answer(c, groups, err)
}

func (h *NuboMemberGroupHandler) UserGroupSaveHandler(c fiber.Ctx) error {
	param := models.UserMemberGroupParam{}
	if err := c.Bind().Body(&param); err != nil {
		return badParameter(c)
	}
	groups, err := h.service.Groups.SetUserGroups(param)
	return answer(c, groups, err)
}

func (h *NuboMemberGroupHandler) BoardGateLoadHandler(c fiber.Ctx) error {
	uid, ok := queryUid(c, "boardUid")
	if !ok {
		return badParameter(c)
	}
	gate, err := h.service.Groups.GetGate(uid)
	return answer(c, gate, err)
}

func (h *NuboMemberGroupHandler) BoardGateSaveHandler(c fiber.Ctx) error {
	gate := models.BoardGate{}
	if err := c.Bind().Body(&gate); err != nil {
		return badParameter(c)
	}
	gate, err := h.service.Groups.SaveGate(gate)
	return answer(c, gate, err)
}
