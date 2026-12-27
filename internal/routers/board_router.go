package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 게시판과 상호작용에 필요한 라우터들 등록
func RegisterBoardRouters(api fiber.Router, h *handlers.Handler) {
	board := api.Group("/board")
	board.Get("/list", h.Board.BoardListHandler)
	board.Get("/view", h.Board.BoardViewHandler)
	board.Post("/hit", h.Board.BoardHitHandler)
	board.Get("/original", h.Board.OriginalImageHandler)
	board.Get("/original/transfer", h.Board.OriginalImageTransferHandler)
	board.Get("/tag/recent", h.Board.BoardRecentTagListHandler)
	board.Get("/user/latest", h.Board.LatestUserContentHandler)
	board.Get("/user/summary", h.Board.PublicUserSummaryHandler)
	board.Get("/transfer", h.Board.TransferHandler)

	protected := board.Group("/", middlewares.JWTMiddleware(h.CanAuthenticate))
	protected.Get("/download", h.Board.DownloadHandler)
	protected.Get("/my/studio", h.Board.MyStudioHandler)
	protected.Get("/move/list", h.Board.ListForMoveHandler)
	protected.Patch("/like", h.Board.LikePostHandler)
	protected.Patch("/reaction", h.Board.SetReactionHandler)
	protected.Post("/move/apply", h.Board.MovePostHandler)
	if h.FollowUp != nil {
		protected.Get("/followup", h.FollowUp.FollowUpStateHandler)
		protected.Get("/reminder/list", h.FollowUp.ReminderListHandler)
		protected.Put("/reminder", h.FollowUp.ReminderSaveHandler)
		protected.Put("/spotlight", h.FollowUp.SpotlightSaveHandler)
	}
	protected.Delete("/remove/post", h.Board.RemovePostHandler)
}
