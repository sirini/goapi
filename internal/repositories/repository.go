package repositories

import "database/sql"

// 모든 리포지토리들을 관리
type Repository struct {
	Admin         AdminRepository
	Ai            AiRepository
	Auth          AuthRepository
	Badge         BadgeRepository
	Board         BoardRepository
	BoardEdit     BoardEditRepository
	BoardView     BoardViewRepository
	Chat          ChatRepository
	Comment       CommentRepository
	Home          HomeRepository
	MailCampaign  MailCampaignRepository
	MailDelivery  MailDeliveryRepository
	SignupInvite  SignupInviteRepository
	SiteSetting   SiteSettingRepository
	Noti          NotiRepository
	OAuthIdentity OAuthIdentityRepository
	Push          PushRepository
	Reward        RewardRepository
	Sync          SyncRepository
	Trade         TradeRepository
	User          UserRepository
}

// 모든 리포지토리를 생성
func NewRepository(db *sql.DB) *Repository {
	board := NewNuboBoardRepository(db)
	return &Repository{
		Admin:         NewNuboAdminRepository(db),
		Ai:            NewNuboAiRepository(db),
		Auth:          NewNuboAuthRepository(db),
		Badge:         NewNuboBadgeRepository(db),
		Board:         board,
		BoardEdit:     NewNuboBoardEditRepository(db, board),
		BoardView:     NewNuboBoardViewRepository(db, board),
		Chat:          NewNuboChatRepository(db),
		Comment:       NewNuboCommentRepository(db, board),
		Home:          NewNuboHomeRepository(db, board),
		MailCampaign:  NewNuboMailCampaignRepository(db),
		MailDelivery:  NewNuboMailDeliveryRepository(db),
		SignupInvite:  NewNuboSignupInviteRepository(db),
		SiteSetting:   NewNuboSiteSettingRepository(db),
		Noti:          NewNuboNotiRepository(db),
		OAuthIdentity: NewNuboOAuthIdentityRepository(db),
		Push:          NewNuboPushRepository(db),
		Reward:        NewNuboRewardRepository(db),
		Sync:          NewNuboSyncRepository(db),
		Trade:         NewNuboTradeRepository(db),
		User:          NewNuboUserRepository(db),
	}
}
