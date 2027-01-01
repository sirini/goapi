package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
)

// 라우터들 등록하기
func RegisterRouters(api fiber.Router, h *handlers.Handler) {
	api.Get("/privacy/status", h.Status.PrivacyStatusHandler)
	api.Get("/health", h.Status.HealthHandler)
	api.Get("/ready", h.Status.ReadyHandler)
	api.Get("/version", h.Status.VersionHandler)
	RegisterAdminRouters(api, h)
	RegisterAuthRouters(api, h)
	RegisterBoardRouters(api, h)
	RegisterBlogRouters(api, h)
	RegisterChatRouters(api, h)
	RegisterCommentRouters(api, h)
	RegisterEditorRouters(api, h)
	RegisterHomeRouters(api, h)
	RegisterPushRouters(api, h)
	RegisterTradeRouters(api, h)
	RegisterItemRouters(api, h)
	RegisterGameRouters(api, h)
	if h.Suggestion != nil {
		RegisterSuggestionRouters(api, h)
	}
	if h.Sticker != nil {
		RegisterStickerRouters(api, h)
	}
}
