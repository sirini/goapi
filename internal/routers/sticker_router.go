package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 댓글 이모티콘에 필요한 라우터들 등록
func RegisterStickerRouters(api fiber.Router, h *handlers.Handler) {
	sticker := api.Group("/sticker")
	sticker.Get("/list", h.Sticker.StickerListHandler)

	protected := sticker.Group("/", middlewares.JWTMiddleware(h.CanAuthenticate))
	protected.Get("/mine", h.Sticker.StickerMineHandler)
	protected.Post("/acquire", h.Sticker.StickerAcquireHandler)
	protected.Post("/submit", h.Sticker.StickerSubmitHandler)
	protected.Delete("/cancel", h.Sticker.StickerCancelHandler)
}
