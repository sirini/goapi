package handlers

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type ModerationHandler interface {
	CreateSanctionHandler(c fiber.Ctx) error
	MyRestrictionHandler(c fiber.Ctx) error
	ReportContentHandler(c fiber.Ctx) error
	RevokeSanctionHandler(c fiber.Ctx) error
	UserModerationHandler(c fiber.Ctx) error
}

type NuboModerationHandler struct{ service *services.Service }

func NewNuboModerationHandler(service *services.Service) *NuboModerationHandler {
	return &NuboModerationHandler{service: service}
}

// 글·댓글·쪽지·회원 신고하기
func (h *NuboModerationHandler) ReportContentHandler(c fiber.Ctx) error {
	param := models.ContentReportParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.ActionUserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	err := h.service.Moderation.ReportContent(param)
	switch {
	case err == nil:
		return utils.Ok(c, nil)
	case errors.Is(err, repositories.ErrDuplicatedReport):
		return utils.Fail(c, err, models.CODE_DUPLICATED_VALUE)
	case errors.Is(err, services.ErrReportNotAllowed):
		return utils.Fail(c, err, models.CODE_NO_PERMISSION)
	case errors.Is(err, services.ErrReportLimit):
		return utils.Fail(c, err, models.CODE_RATE_LIMITED)
	case errors.Is(err, services.ErrReportReason):
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	default:
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
}

// 나에게 적용 중인 이용 제한 보기
func (h *NuboModerationHandler) MyRestrictionHandler(c fiber.Ctx) error {
	result, err := h.service.Moderation.GetMyRestrictions(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

// 한 회원이 받은 신고와 이용 제한 이력 보기
func (h *NuboModerationHandler) UserModerationHandler(c fiber.Ctx) error {
	userUid, err := strconv.ParseUint(c.Query("userUid"), 10, 32)
	if err != nil {
		return utils.Err(c, "invalid user uid", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Moderation.GetUserModeration(uint(userUid))
	if err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, result)
}

// 기간제 이용 제한 등록하기
func (h *NuboModerationHandler) CreateSanctionHandler(c fiber.Ctx) error {
	param := models.SanctionCreateParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.AdminUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	if err := h.service.Staff.CanManage(param.AdminUid, param.UserUid); err != nil {
		return utils.Fail(c, err, models.CODE_NO_PERMISSION)
	}
	if err := h.service.Moderation.CreateSanctions(param); err != nil {
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	}
	return utils.Ok(c, nil)
}

// 이용 제한 해제하기. 기록은 지우지 않고 해제 시각과 관리자를 남긴다.
func (h *NuboModerationHandler) RevokeSanctionHandler(c fiber.Ctx) error {
	param := models.SanctionRevokeParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	adminUid := uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	if target, err := h.service.Moderation.SanctionedUser(param.SanctionUid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	} else if err := h.service.Staff.CanManage(adminUid, target); err != nil {
		return utils.Fail(c, err, models.CODE_NO_PERMISSION)
	}
	if err := h.service.Moderation.RevokeSanction(param.SanctionUid, adminUid); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, nil)
}
