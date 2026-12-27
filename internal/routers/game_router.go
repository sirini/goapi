package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 스킨 화면의 작은 게임이 쓰는 기록판 라우터들 등록
func RegisterGameRouters(api fiber.Router, h *handlers.Handler) {
	game := api.Group("/game")
	game.Get("/ranking", h.Game.GameRankingHandler)
	game.Get("/mine", middlewares.JWTMiddleware(h.CanAuthenticate), h.Game.GameMineHandler)
	game.Post("/score", middlewares.JWTMiddleware(h.CanAuthenticate), h.Game.GameScoreHandler)
}
