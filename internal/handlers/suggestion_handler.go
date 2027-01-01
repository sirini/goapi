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

type SuggestionHandler interface {
	SuggestionBoardHandler(c fiber.Ctx) error
	SuggestionListHandler(c fiber.Ctx) error
	SuggestionMineHandler(c fiber.Ctx) error
	SuggestionRemoveHandler(c fiber.Ctx) error
	SuggestionReviewHandler(c fiber.Ctx) error
	SuggestionSaveHandler(c fiber.Ctx) error
	SuggestionSettingLoadHandler(c fiber.Ctx) error
	SuggestionSettingSaveHandler(c fiber.Ctx) error
}

type NuboSuggestionHandler struct{ service *services.Service }

func NewNuboSuggestionHandler(service *services.Service) *NuboSuggestionHandler {
	return &NuboSuggestionHandler{service: service}
}

func suggestionFailure(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrSuggestionLimit):
		return utils.Fail(c, err, models.CODE_RATE_LIMITED)
	case errors.Is(err, services.ErrSuggestionForbidden), errors.Is(err, services.ErrSuggestionsOff):
		return utils.Fail(c, err, models.CODE_NO_PERMISSION)
	case errors.Is(err, services.ErrSuggestionInvalid), errors.Is(err, services.ErrSuggestionShort),
		errors.Is(err, services.ErrSuggestionSource), errors.Is(err, services.ErrSuggestionAnswer), errors.Is(err, repositories.ErrSuggestionNotFound):
		return utils.Fail(c, err, models.CODE_INVALID_PARAMETER)
	default:
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
}

// 한 화면에 보여 줄 제안. 누구나 볼 수 있다.
func (h *NuboSuggestionHandler) SuggestionBoardHandler(c fiber.Ctx) error {
	board, err := h.service.Suggestion.GetBoard(c.Query("target"))
	if err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, board)
}

func (h *NuboSuggestionHandler) SuggestionMineHandler(c fiber.Ctx) error {
	items, err := h.service.Suggestion.GetMine(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))))
	if err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, items)
}

func (h *NuboSuggestionHandler) SuggestionSaveHandler(c fiber.Ctx) error {
	param := models.SuggestionParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.UserUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	item, err := h.service.Suggestion.Save(param)
	if err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, item)
}

func (h *NuboSuggestionHandler) SuggestionRemoveHandler(c fiber.Ctx) error {
	uid, err := strconv.ParseUint(c.Query("uid"), 10, 32)
	if err != nil || uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Suggestion.Remove(uint(uid), uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))); err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, nil)
}

func (h *NuboSuggestionHandler) SuggestionListHandler(c fiber.Ctx) error {
	status, err := strconv.ParseUint(c.Query("status", "0"), 10, 8)
	page, pageErr := strconv.ParseUint(c.Query("page", "1"), 10, 16)
	if err != nil || pageErr != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	list, err := h.service.Suggestion.GetList(models.SuggestionStatus(status), uint(page))
	if err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, list)
}

func (h *NuboSuggestionHandler) SuggestionReviewHandler(c fiber.Ctx) error {
	param := models.SuggestionReviewParam{}
	if err := c.Bind().Body(&param); err != nil || param.Uid < 1 {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	param.AdminUid = uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY)))
	if err := h.service.Suggestion.Review(param); err != nil {
		return suggestionFailure(c, err)
	}
	return utils.Ok(c, nil)
}

func (h *NuboSuggestionHandler) SuggestionSettingLoadHandler(c fiber.Ctx) error {
	return utils.Ok(c, models.SuggestionSetting{Enabled: h.service.Suggestion.Enabled()})
}

func (h *NuboSuggestionHandler) SuggestionSettingSaveHandler(c fiber.Ctx) error {
	param := models.SuggestionSetting{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	if err := h.service.Suggestion.SetEnabled(param.Enabled); err != nil {
		return utils.Fail(c, err, models.CODE_FAILED_OPERATION)
	}
	return utils.Ok(c, param)
}
