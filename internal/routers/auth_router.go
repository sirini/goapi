package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
)

// 사용자 인증 관련 라우터들 등록
func RegisterAuthRouters(api fiber.Router, h *handlers.Handler) {
	auth := api.Group("/auth")
	auth.Post("/signin", h.Auth.SigninHandler)
	auth.Post("/signup", h.Auth.SignupHandler)
	auth.Get("/signup/status", h.Auth.SignupStatusHandler)
	auth.Post("/reset-password", h.Auth.RequestResetPasswordHandler)
	auth.Post("/refresh", h.Auth.RefreshAccessTokenHandler)
	auth.Post("/android/refresh", h.Auth.MobileRefreshAccessTokenHandler)
	auth.Post("/checkemail", h.Auth.CheckEmailHandler)
	auth.Post("/checkname", h.Auth.CheckNameHandler)
	auth.Post("/verify", h.Auth.VerifyCodeHandler)
	auth.Post("/logout", h.Auth.LogoutHandler)

	auth.Get("/load", middlewares.JWTMiddleware(h.CanAuthenticate), h.Auth.LoadMyInfoHandler)
	auth.Patch("/update", middlewares.JWTMiddleware(h.CanAuthenticate), h.Auth.UpdateMyInfoHandler)
	auth.Patch("/locale", middlewares.JWTMiddleware(h.CanAuthenticate), h.Auth.UpdateMyLocaleHandler)
	auth.Delete("/account", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.DeleteAccountHandler)

	// OAuth용 라우터들
	auth.Get("/google/request", h.OAuth2.GoogleOAuthRequestHandler)
	auth.Get("/google/callback", h.OAuth2.GoogleOAuthCallbackHandler)
	auth.Get("/naver/request", h.OAuth2.NaverOAuthRequestHandler)
	auth.Get("/naver/callback", h.OAuth2.NaverOAuthCallbackHandler)
	auth.Get("/naver/status", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.NaverStatusHandler)
	auth.Post("/naver/link", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.NaverLinkHandler)
	auth.Delete("/naver/link", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.NaverUnlinkHandler)
	auth.Get("/kakao/request", h.OAuth2.KakaoOAuthRequestHandler)
	auth.Get("/kakao/callback", h.OAuth2.KakaoOAuthCallbackHandler)

	// 배포된 Android와 새 iOS가 공유하는 기존 모바일 OAuth 라우터
	auth.Post("/android/google", h.OAuth2.AndroidGoogleOAuthHandler)
	auth.Post("/apple/nonce", h.OAuth2.AppleNonceHandler)
	auth.Post("/apple", h.OAuth2.AppleSignInHandler)
	auth.Post("/apple/link/nonce", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.AppleLinkNonceHandler)
	auth.Post("/apple/link", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.AppleLinkHandler)
	auth.Get("/apple/status", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.AppleStatusHandler)
	auth.Post("/apple/delete/nonce", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.AppleDeleteNonceHandler)
	auth.Delete("/apple/account", middlewares.JWTMiddleware(h.CanAuthenticate), h.OAuth2.AppleDeleteAccountHandler)

	// 사용자 관련 라우터들
	user := auth.Group("/user")
	user.Get("/info", h.User.LoadUserInfoHandler)
	user.Get("/achievements", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.LoadUnannouncedAchievementsHandler)
	user.Patch("/achievements", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.AcknowledgeAchievementsHandler)
	user.Post("/change-password", h.User.ChangePasswordHandler)
	user.Post("/report", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.ReportUserHandler)
	user.Get("/report", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.CheckReportedUserHandler)
	user.Post("/report/content", middlewares.JWTMiddleware(h.CanAuthenticate), h.Moderation.ReportContentHandler)
	user.Get("/restriction", middlewares.JWTMiddleware(h.CanAuthenticate), h.Moderation.MyRestrictionHandler)
	user.Get("/permission", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.LoadUserPermissionHandler)
	user.Post("/manage", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.ManageUserPermissionHandler)
	user.Put("/block", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.BlockUserHandler)
	user.Delete("/block", middlewares.JWTMiddleware(h.CanAuthenticate), h.User.UnblockUserHandler)
	if h.Consent != nil {
		user.Get("/consent", middlewares.JWTMiddleware(h.CanAuthenticate), h.Consent.LoadConsentHandler)
		user.Post("/consent", middlewares.JWTMiddleware(h.CanAuthenticate), h.Consent.SaveConsentHandler)
		user.Post("/contact", middlewares.JWTMiddleware(h.CanAuthenticate), h.Consent.RequestContactHandler)
		user.Post("/contact/verify", middlewares.JWTMiddleware(h.CanAuthenticate), h.Consent.VerifyContactHandler)
		user.Delete("/contact", middlewares.JWTMiddleware(h.CanAuthenticate), h.Consent.RemoveContactHandler)
		// 메일 속 링크로 들어온 사람은 로그인하지 않았을 수 있다. 서명한 값으로만 회원을 알아본다.
		auth.Get("/newsletter", h.Consent.LoadNewsletterTokenHandler)
		auth.Post("/newsletter", h.Consent.SaveNewsletterTokenHandler)
	}
	user.Get("/sessions", middlewares.JWTMiddleware(h.CanAuthenticate), h.Auth.SessionListHandler)
	user.Delete("/session", middlewares.JWTMiddleware(h.CanAuthenticate), h.Auth.SessionRemoveHandler)
	user.Get("/memos", middlewares.JWTMiddleware(h.CanAuthenticate), h.UserMemo.MemoListHandler)
	user.Put("/memo", middlewares.JWTMiddleware(h.CanAuthenticate), h.UserMemo.SaveMemoHandler)
	if h.Reward != nil {
		user.Get("/points", middlewares.JWTMiddleware(h.CanAuthenticate), h.Reward.MyPointSummaryHandler)
		user.Get("/daily", middlewares.JWTMiddleware(h.CanAuthenticate), h.Reward.DailyStatusHandler)
		user.Post("/checkin", middlewares.JWTMiddleware(h.CanAuthenticate), h.Reward.CheckInHandler)
		user.Get("/keywords", middlewares.JWTMiddleware(h.CanAuthenticate), h.Reward.KeywordListHandler)
		user.Put("/keywords", middlewares.JWTMiddleware(h.CanAuthenticate), h.Reward.SaveKeywordsHandler)
	}
}
