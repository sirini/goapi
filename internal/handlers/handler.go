package handlers

import (
	"database/sql"

	"github.com/sirini/goapi/internal/services"
)

// 모든 핸들러들을 관리
type Handler struct {
	CanAuthenticate func(uint) bool
	Admin           AdminHandler
	Ai              AiHandler
	Auth            AuthHandler
	Board           BoardHandler
	Blog            BlogHandler
	Chat            ChatHandler
	Comment         CommentHandler
	Editor          EditorHandler
	Draft           DraftHandler
	Rule            BoardRuleHandler
	Revision        RevisionHandler
	IpBlock         IpBlockHandler
	Feed            FeedHandler
	FollowUp        FollowUpHandler
	Game            GameHandler
	Home            HomeHandler
	Deal            DealHandler
	Item            ItemHandler
	Moderation      ModerationHandler
	Manage          ManageHandler
	Noti            NotiHandler
	PostExtra       PostExtraHandler
	Scrap           ScrapHandler
	OAuth2          OAuth2Handler
	Policy          PolicyHandler
	Push            PushHandler
	Reward          RewardHandler
	Status          StatusHandler
	Sticker         StickerHandler
	Trade           TradeHandler
	User            UserHandler
	UserMemo        UserMemoHandler
	Withdrawn       WithdrawnHandler
	Consent         ConsentHandler
}

// 모든 핸들러들을 생성
func NewHandler(s *services.Service, db *sql.DB) *Handler {
	return &Handler{
		CanAuthenticate: s.Auth.CanAuthenticate,
		Admin:           NewNuboAdminHandler(s),
		Ai:              NewNuboAiHandler(s),
		Auth:            NewNuboAuthHandler(s),
		Board:           NewNuboBoardHandler(s),
		Blog:            NewNuboBlogHandler(s),
		Chat:            NewNuboChatHandler(s),
		Comment:         NewNuboCommentHandler(s),
		Editor:          NewNuboEditorHandler(s),
		Draft:           NewNuboDraftHandler(s),
		Rule:            NewNuboBoardRuleHandler(s),
		Revision:        NewNuboRevisionHandler(s),
		IpBlock:         NewNuboIpBlockHandler(s),
		Feed:            NewNuboFeedHandler(s),
		FollowUp:        NewNuboFollowUpHandler(s),
		Game:            NewNuboGameHandler(s),
		Home:            NewNuboHomeHandler(s),
		Deal:            NewNuboDealHandler(s),
		Item:            NewNuboItemHandler(s),
		Moderation:      NewNuboModerationHandler(s),
		Manage:          NewNuboManageHandler(s),
		PostExtra:       NewNuboPostExtraHandler(s),
		Scrap:           NewNuboScrapHandler(s),
		Noti:            NewNuboNotiHandler(s),
		OAuth2:          NewNuboOAuth2Handler(s),
		Policy:          NewNuboPolicyHandler(s),
		Push:            NewNuboPushHandler(s),
		Reward:          NewNuboRewardHandler(s),
		Status:          NewNuboStatusHandler(db),
		Sticker:         NewNuboStickerHandler(s),
		Trade:           NewNuboTradeHandler(s),
		User:            NewNuboUserHandler(s),
		UserMemo:        NewNuboUserMemoHandler(s),
		Withdrawn:       NewNuboWithdrawnHandler(s),
		Consent:         NewNuboConsentHandler(s),
	}
}
