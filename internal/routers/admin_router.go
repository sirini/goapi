package routers

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/middlewares"
	"github.com/sirini/goapi/internal/securitylog"
)

// 관리화면과 상호작용에 필요한 라우터들 등록
func RegisterAdminRouters(api fiber.Router, h *handlers.Handler) {
	api.Get("/skin/settings", h.Admin.SkinSettingsLoadHandler)
	admin := api.Group("/admin", middlewares.AdminMiddleware(h.CanAuthenticate, h.StaffCanOpen), securitylog.AuditMiddleware)
	board := admin.Group("/board")
	dashboard := admin.Group("/dashboard")
	group := admin.Group("/group")
	latest := admin.Group("/latest")
	mail := admin.Group("/mail")
	report := admin.Group("/report")
	badge := admin.Group("/badge")
	user := admin.Group("/user")
	skin := admin.Group("/skin")
	system := admin.Group("/system")
	ai := admin.Group("/ai")
	if h.Ai != nil {
		ai.Get("/settings", h.Ai.AdminSettingsLoadHandler)
		ai.Put("/settings", h.Ai.AdminSettingsUpdateHandler)
		ai.Post("/test", h.Ai.AdminTestConnectionHandler)
	}
	skin.Put("/setting", h.Admin.SkinSettingModifyHandler)
	system.Post("/audit/review", securitylog.AuditReviewHandler)
	system.Get("/audit", securitylog.AuditReadHandler)
	system.Get("/logs", securitylog.ReadHandler)
	system.Get("/visits", securitylog.VisitsReadHandler)
	system.Get("/visit-statistics", securitylog.VisitStatisticsHandler)
	system.Get("/mail", h.Admin.MailStatusHandler)
	if h.Policy != nil {
		system.Get("/policy", h.Policy.LoadPolicyHandler)
		system.Put("/policy", h.Policy.UpdatePolicyHandler)
	}
	if h.IpBlock != nil {
		system.Get("/ip-block", h.IpBlock.IpBlockListHandler)
		system.Put("/ip-block", h.IpBlock.IpBlockSaveHandler)
		system.Delete("/ip-block", h.IpBlock.IpBlockRemoveHandler)
	}
	if h.Site != nil {
		site := admin.Group("/site")
		site.Get("/pages", h.Site.AdminPageListHandler)
		site.Get("/page", h.Site.AdminPageLoadHandler)
		site.Put("/page", h.Site.AdminPageSaveHandler)
		site.Delete("/page", h.Site.AdminPageRemoveHandler)
		site.Post("/image", h.Site.AdminImageUploadHandler)
		site.Get("/popups", h.Site.PopupListHandler)
		site.Put("/popups", h.Site.PopupSaveHandler)
		site.Put("/menu", h.Site.MenuSaveHandler)
		admin.Get("/staff", h.Site.StaffListHandler)
		admin.Put("/staff", h.Site.StaffSaveHandler)
		user.Get("/export", h.Site.MemberExportHandler)
	}
	if h.Suggestion != nil {
		suggestion := admin.Group("/suggestion")
		suggestion.Get("/list", h.Suggestion.SuggestionListHandler)
		suggestion.Put("/review", h.Suggestion.SuggestionReviewHandler)
		suggestion.Get("/setting", h.Suggestion.SuggestionSettingLoadHandler)
		suggestion.Put("/setting", h.Suggestion.SuggestionSettingSaveHandler)
	}
	if h.Groups != nil {
		groups := admin.Group("/member-group")
		groups.Get("/list", h.Groups.GroupListHandler)
		groups.Put("/save", h.Groups.GroupSaveHandler)
		groups.Delete("/remove", h.Groups.GroupRemoveHandler)
		groups.Get("/users", h.Groups.GroupUserListHandler)
		groups.Put("/users", h.Groups.GroupUserSaveHandler)
		groups.Get("/user", h.Groups.UserGroupListHandler)
		groups.Put("/user", h.Groups.UserGroupSaveHandler)
		board.Get("/gate", h.Groups.BoardGateLoadHandler)
		board.Put("/gate", h.Groups.BoardGateSaveHandler)
	}
	if h.Anonymous != nil {
		board.Get("/anonymous", h.Anonymous.AnonymousLoadHandler)
		board.Put("/anonymous", h.Anonymous.AnonymousEnableHandler)
	}
	if h.Consent != nil {
		system.Get("/notice", h.Consent.LoadNoticeSettingsHandler)
		system.Put("/notice", h.Consent.SaveNoticeSettingsHandler)
		system.Put("/legal", h.Consent.SaveLegalScheduleHandler)
		user.Get("/consent/:uid", h.Consent.AdminConsentHandler)
	}
	mail.Get("/deliveries", h.Admin.MailDeliveryListHandler)
	mail.Get("/campaigns", h.Admin.MailCampaignListHandler)
	mail.Get("/campaign/:uid", h.Admin.MailCampaignLoadHandler)
	mail.Post("/preview", h.Admin.MailCampaignPreviewHandler)
	mail.Post("/campaign", h.Admin.MailCampaignSaveHandler)
	mail.Post("/campaign/:uid/test", h.Admin.MailCampaignTestHandler)
	mail.Post("/campaign/:uid/prepare", h.Admin.MailCampaignPrepareHandler)
	mail.Post("/campaign/:uid/send", h.Admin.MailCampaignSendHandler)

	board.Get("/load", h.Admin.BoardGeneralLoadHandler)
	board.Post("/create", h.Admin.CreateBoardHandler)
	board.Post("/modify", h.Admin.ModifyBoardHandler)
	board.Delete("/remove", h.Admin.RemoveBoardHandler)
	if h.PostExtra != nil {
		board.Get("/fields", h.PostExtra.BoardFieldsLoadHandler)
		board.Put("/fields", h.PostExtra.BoardFieldsSaveHandler)
	}
	if h.Draft != nil {
		board.Get("/template", h.Draft.TemplateLoadHandler)
		board.Put("/template", h.Draft.TemplateSaveHandler)
	}
	if h.Rule != nil {
		board.Get("/rule", h.Rule.RuleLoadHandler)
		board.Put("/rule", h.Rule.RuleSaveHandler)
		board.Post("/copy", h.Rule.BoardCopyHandler)
	}
	board.Get("/candidates", h.Admin.GetAdminCandidatesHandler)

	dashboard.Get("/usage", h.Admin.DashboardUploadUsageHandler)
	dashboard.Get("/item", h.Admin.DashboardItemLoadHandler)
	dashboard.Get("/statistic", h.Admin.DashboardStatisticLoadHandler)

	group.Get("/load", h.Admin.GroupGeneralLoadHandler)
	group.Get("/candidates", h.Admin.GetAdminCandidatesHandler)
	group.Get("/boardids", h.Admin.ShowSimilarBoardIdHandler)
	group.Get("/list", h.Admin.GroupListLoadHandler)
	group.Get("/groupids", h.Admin.ShowSimilarGroupIdHandler)
	group.Post("/create", h.Admin.CreateGroupHandler)
	group.Delete("/remove", h.Admin.RemoveGroupHandler)
	group.Post("/update", h.Admin.ChangeGroupIdHandler)
	group.Post("/admin", h.Admin.ChangeGroupAdminHandler)

	latest.Delete("/comment", h.Admin.RemoveCommentHandler)
	latest.Delete("/post", h.Admin.RemovePostHandler)
	latest.Get("/comments", h.Admin.LatestCommentSearchHandler)
	latest.Get("/posts", h.Admin.LatestPostSearchHandler)

	report.Get("/reports", h.Admin.ReportListSearchHandler)
	report.Put("/resolve", h.Admin.ReportResolveHandler)
	if h.Moderation != nil {
		report.Get("/user", h.Moderation.UserModerationHandler)
		report.Post("/sanction", h.Moderation.CreateSanctionHandler)
		report.Patch("/sanction/revoke", h.Moderation.RevokeSanctionHandler)
	}
	if h.Item != nil {
		item := admin.Group("/item")
		item.Get("/list", h.Item.AdminItemListHandler)
		item.Get("/kinds", h.Item.AdminItemKindListHandler)
		item.Get("/setting", h.Item.ItemSettingLoadHandler)
		item.Put("/setting", h.Item.ItemSettingSaveHandler)
		item.Post("/save", h.Item.ItemSaveHandler)
		item.Post("/merge", h.Item.ItemMergeHandler)
		item.Delete("/remove", h.Item.ItemRemoveHandler)
		item.Post("/kind", h.Item.ItemKindSaveHandler)
		item.Delete("/kind", h.Item.ItemKindRemoveHandler)
	}

	if h.Sticker != nil {
		admin.Get("/sticker/list", h.Sticker.StickerReviewListHandler)
		admin.Patch("/sticker/review", h.Sticker.StickerReviewHandler)
	}

	badge.Get("/definitions", h.Admin.BadgeDefinitionListHandler)
	badge.Post("/definition", h.Admin.BadgeDefinitionCreateHandler)
	badge.Put("/definition", h.Admin.BadgeDefinitionModifyHandler)
	badge.Get("/user", h.Admin.UserBadgeListHandler)
	badge.Post("/grant", h.Admin.BadgeGrantHandler)

	user.Post("/create", h.Admin.CreateUserHandler)
	user.Get("/list", h.Admin.UserListLoadHandler)
	user.Get("/load", h.Admin.UserInfoLoadHandler)
	user.Post("/modify", h.Admin.UserInfoModifyHandler)
	user.Delete("/remove", h.Admin.RemoveUserHandler)
	if h.Withdrawn != nil {
		user.Get("/withdrawn", h.Withdrawn.WithdrawnListHandler)
		user.Get("/withdrawn/:uid", h.Withdrawn.WithdrawnLoadHandler)
		user.Delete("/withdrawn/:uid", h.Withdrawn.WithdrawnRemoveHandler)
	}
	user.Get("/invites", h.Admin.SignupInviteListHandler)
	user.Post("/invite", h.Admin.SignupInviteCreateHandler)
	user.Delete("/invite/:uid", h.Admin.SignupInviteRevokeHandler)
}
