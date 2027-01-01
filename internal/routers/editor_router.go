package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 글작성 에디터와 상호작용할 때 필요한 라우터들 등록
func RegisterEditorRouters(api fiber.Router, h *handlers.Handler) {
	editor := api.Group("/editor")
	editor.Get("/config", h.Editor.GetEditorConfigHandler)

	if h.Anonymous != nil {
		editor.Use(h.Anonymous.HideAnonymousHandler)
	}
	protected := editor.Group("/", middlewares.JWTMiddleware(h.CanAuthenticate))
	protected.Get("/load/thumbnail", h.Editor.LoadThumbnailImageHandler)
	protected.Get("/load/images", h.Editor.LoadInsertImageHandler)
	protected.Get("/load/post", h.Editor.LoadPostHandler)
	protected.Patch("/modify", h.Editor.ModifyPostHandler)
	protected.Delete("/remove/attached", h.Editor.RemoveAttachedFileHandler)
	protected.Delete("/remove/image", h.Editor.RemoveInsertImageHandler)
	protected.Get("/suggestion/title", h.Editor.SuggestionTitleHandler)
	protected.Get("/suggestion/tag", h.Editor.SuggestionHashtagHandler)
	protected.Post("/upload/images", h.Editor.UploadInsertImageHandler)
	protected.Post("/write", h.Editor.WritePostHandler)
	protected.Post("/link/preview", h.Deal.LinkPreviewHandler)
	protected.Patch("/deal/status", h.Deal.DealStatusHandler)
	protected.Post("/deal/duplicate", h.Deal.DealDuplicateHandler)
	protected.Post("/deal/report", h.Deal.DealReportHandler)
	if h.Draft != nil {
		protected.Get("/drafts", h.Draft.DraftListHandler)
		protected.Get("/draft", h.Draft.DraftLoadHandler)
		protected.Put("/draft", h.Draft.DraftSaveHandler)
		protected.Delete("/draft", h.Draft.DraftRemoveHandler)
		protected.Put("/draft/publish", h.Draft.DraftPublishHandler)
	}
	if h.Photo != nil {
		protected.Get("/photos", h.Photo.PhotoListHandler)
		protected.Get("/photo/usage", h.Photo.PhotoUsageHandler)
		protected.Patch("/photo", h.Photo.PhotoTextHandler)
	}
	if h.Ai != nil {
		protected.Get("/ai/status", h.Ai.EditorStatusHandler)
		protected.Post("/ai/assist", h.Ai.EditorAssistHandler)
	}
}
