package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type GameHandler interface {
	GameMineHandler(c fiber.Ctx) error
	GameRankingHandler(c fiber.Ctx) error
	GameScoreHandler(c fiber.Ctx) error
}

type NuboGameHandler struct{ service *services.Service }

func NewNuboGameHandler(service *services.Service) *NuboGameHandler {
	return &NuboGameHandler{service: service}
}

func gameResult(c fiber.Ctx, result any, err error) error {
	switch {
	case err == nil:
		return utils.Ok(c, result)
	case errors.Is(err, services.ErrGameInvalid), errors.Is(err, services.ErrGameImplausible), errors.Is(err, repositories.ErrGameLimit):
		return utils.Err(c, err.Error(), models.CODE_INVALID_PARAMETER)
	case errors.Is(err, repositories.ErrGameTooFast):
		return utils.Err(c, err.Error(), models.CODE_RATE_LIMITED)
	default:
		return utils.Err(c, "game record could not be handled", models.CODE_FAILED_OPERATION)
	}
}

// 게임 한 모드의 순위표. 회원마다 최고 기록 하나가 오른다.
func (h *NuboGameHandler) GameRankingHandler(c fiber.Ctx) error {
	param := models.GameBoardParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Game.GetRanking(param)
	return gameResult(c, result, err)
}

// 내 최고 기록과 등수
func (h *NuboGameHandler) GameMineHandler(c fiber.Ctx) error {
	param := models.GameBoardParam{}
	if err := c.Bind().Query(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Game.GetMine(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param)
	return gameResult(c, result, err)
}

// 한 판의 기록을 남긴다.
func (h *NuboGameHandler) GameScoreHandler(c fiber.Ctx) error {
	param := models.GameScoreParam{}
	if err := c.Bind().Body(&param); err != nil {
		return utils.Err(c, "invalid parameters", models.CODE_INVALID_PARAMETER)
	}
	result, err := h.service.Game.SaveScore(uint(utils.ExtractUserUid(c.Get(models.AUTH_KEY))), param)
	return gameResult(c, result, err)
}
