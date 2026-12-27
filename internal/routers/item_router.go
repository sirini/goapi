package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 아이템 페이지에 필요한 라우터들 등록
func RegisterItemRouters(api fiber.Router, h *handlers.Handler) {
	item := api.Group("/item", h.Item.ItemSwitchGuard)
	item.Get("/kinds", h.Item.ItemKindListHandler)
	item.Get("/list", h.Item.ItemListHandler)
	item.Get("/view", h.Item.ItemViewHandler)
	item.Get("/posts", h.Item.ItemPostListHandler)
	item.Get("/reviews", h.Item.ItemReviewListHandler)
	item.Get("/reviews/brief", h.Item.ItemReviewBriefHandler)
	item.Get("/review", middlewares.JWTMiddleware(h.CanAuthenticate), h.Item.ItemOwnReviewHandler)
	item.Put("/review", middlewares.JWTMiddleware(h.CanAuthenticate), h.Item.ItemReviewSaveHandler)
	item.Delete("/review", middlewares.JWTMiddleware(h.CanAuthenticate), h.Item.ItemReviewRemoveHandler)
	item.Post("/request", middlewares.JWTMiddleware(h.CanAuthenticate), h.Item.ItemRequestHandler)
}
