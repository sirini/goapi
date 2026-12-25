package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 물품 거래 게시판과 상호작용에 필요한 라우터들 등록
func RegisterTradeRouters(api fiber.Router, h *handlers.Handler) {
	trade := api.Group("/trade")
	trade.Get("/list", h.Trade.TradeListHandler)
	trade.Get("/view", h.Trade.TradeViewHandler)
	trade.Get("/reputation", h.Trade.TradeReputationHandler)

	protected := trade.Group("/", middlewares.JWTMiddleware(h.CanAuthenticate))
	protected.Get("/load", h.Trade.TradeLoadPostHandler)
	protected.Patch("/modify", h.Trade.TradeModifyHandler)
	protected.Post("/write", h.Trade.TradeWriteHandler)
	protected.Patch("/status", h.Trade.UpdateStatusHandler)
	protected.Patch("/watch", h.Trade.TradeWatchHandler)
	protected.Get("/mine", h.Trade.TradeMineHandler)
	protected.Get("/partners", h.Trade.TradePartnersHandler)
	protected.Post("/contract", h.Trade.TradeContractRequestHandler)
	protected.Patch("/contract", h.Trade.TradeContractReplyHandler)
	protected.Post("/review", h.Trade.TradeReviewHandler)
}
