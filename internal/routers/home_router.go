package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
	"github.com/sirini/goapi/internal/securitylog"
	"time"
)

// 홈화면 및 SEO용 라우터들 등록
func RegisterHomeRouters(api fiber.Router, h *handlers.Handler) {
	home := api.Group("/home")
	home.Post("/page-visit", limiter.New(limiter.Config{Max: 120, Expiration: time.Minute, KeyGenerator: securitylog.RequestPeer}), securitylog.VisitHandler(h.CanAuthenticate, h.IsAnonymous))
	home.Get("/content-version", middlewares.ContentVersionHandler)
	home.Get("/nubo", h.Home.ShowVersionHandler)
	home.Get("/visit", h.Home.CountingVisitorHandler)
	home.Get("/latest", h.Home.LoadAllPostsHandler)
	home.Get("/latest/:id", h.Home.LoadPostsByIdHandler)
	if h.Feed != nil {
		home.Get("/feed", h.Feed.FeedListHandler)
	}
	if h.FollowUp != nil {
		home.Get("/spotlight", h.FollowUp.SpotlightListHandler)
	}
	home.Get("/sitemap", limiter.New(limiter.Config{Max: 30, Expiration: time.Minute, KeyGenerator: securitylog.RequestPeer}), h.Home.LoadSitemapHandler)
	home.Get("/imported-post", h.Home.ImportedPostHandler)
	home.Get("/sidebar/links", h.Home.LoadSidebarLinkHandler)
	if h.Site != nil {
		home.Get("/page/:slug", h.Site.PageLoadHandler)
	}

	// 알림용 라우터들
	noti := home.Group("/noti", middlewares.JWTMiddleware(h.CanAuthenticate))
	noti.Get("/load", h.Noti.LoadNotiListHandler)
	noti.Get("/setting", h.Noti.NotiSettingLoadHandler)
	noti.Put("/setting", h.Noti.NotiSettingSaveHandler)
	noti.Patch("/checked", h.Noti.CheckedAllNotiHandler)
	noti.Patch("/checked/:notiUid", h.Noti.CheckedSingleNotiHandler)
}
