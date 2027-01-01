package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 회원 제안에 필요한 라우터들 등록
func RegisterSuggestionRouters(api fiber.Router, h *handlers.Handler) {
	suggestion := api.Group("/suggestion")
	suggestion.Get("/list", h.Suggestion.SuggestionBoardHandler)
	suggestion.Get("/mine", middlewares.JWTMiddleware(h.CanAuthenticate), h.Suggestion.SuggestionMineHandler)
	suggestion.Post("/save", middlewares.JWTMiddleware(h.CanAuthenticate), h.Suggestion.SuggestionSaveHandler)
	suggestion.Delete("/remove", middlewares.JWTMiddleware(h.CanAuthenticate), h.Suggestion.SuggestionRemoveHandler)
}
