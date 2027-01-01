package repositories

import "database/sql"

// 모든 리포지토리들을 관리
type Repository struct {
	Activity      ActivityRepository
	Admin         AdminRepository
	Ai            AiRepository
	Auth          AuthRepository
	Badge         BadgeRepository
	Board         BoardRepository
	BoardEdit     BoardEditRepository
	BoardView     BoardViewRepository
	Chat          ChatRepository
	Comment       CommentRepository
	Deal          DealRepository
	Draft         DraftRepository
	Photo         PhotoRepository
	Rule          BoardRuleRepository
	Revision      RevisionRepository
	IpBlock       IpBlockRepository
	Site          SiteRepository
	Suggestion    SuggestionRepository
	MemberGroup   MemberGroupRepository
	Anonymous     AnonymousRepository
	Feed          FeedRepository
	FollowUp      FollowUpRepository
	Game          GameRepository
	Home          HomeRepository
	Item          ItemRepository
	ItemReview    ItemReviewRepository
	MailCampaign  MailCampaignRepository
	MailDelivery  MailDeliveryRepository
	Moderation    ModerationRepository
	SignupInvite  SignupInviteRepository
	SiteSetting   SiteSettingRepository
	Manage        ManageRepository
	Noti          NotiRepository
	NotiMute      NotiMuteRepository
	OAuthIdentity OAuthIdentityRepository
	PostExtra     PostExtraRepository
	Push          PushRepository
	Reward        RewardRepository
	Scrap         ScrapRepository
	Sticker       StickerRepository
	Trade         TradeRepository
	User          UserRepository
	UserMemo      UserMemoRepository
	Withdrawn     WithdrawnRepository
	Consent       ConsentRepository
}

// 모든 리포지토리를 생성
func NewRepository(db *sql.DB) *Repository {
	board := NewNuboBoardRepository(db)
	return &Repository{
		Activity:      NewNuboActivityRepository(db),
		Admin:         NewNuboAdminRepository(db),
		Ai:            NewNuboAiRepository(db),
		Auth:          NewNuboAuthRepository(db),
		Badge:         NewNuboBadgeRepository(db),
		Board:         board,
		BoardEdit:     NewNuboBoardEditRepository(db, board),
		BoardView:     NewNuboBoardViewRepository(db, board),
		Chat:          NewNuboChatRepository(db),
		Comment:       NewNuboCommentRepository(db, board),
		Deal:          NewNuboDealRepository(db),
		Draft:         NewNuboDraftRepository(db),
		Photo:         NewNuboPhotoRepository(db),
		Rule:          NewNuboBoardRuleRepository(db),
		Revision:      NewNuboRevisionRepository(db),
		Site:          NewNuboSiteRepository(db),
		Suggestion:    NewNuboSuggestionRepository(db),
		MemberGroup:   NewNuboMemberGroupRepository(db),
		Anonymous:     NewNuboAnonymousRepository(db),
		IpBlock:       NewNuboIpBlockRepository(db),
		Feed:          NewNuboFeedRepository(db),
		FollowUp:      NewNuboFollowUpRepository(db),
		Game:          NewNuboGameRepository(db),
		Home:          NewNuboHomeRepository(db, board),
		Item:          NewNuboItemRepository(db),
		ItemReview:    NewNuboItemReviewRepository(db),
		MailCampaign:  NewNuboMailCampaignRepository(db),
		MailDelivery:  NewNuboMailDeliveryRepository(db),
		Moderation:    NewNuboModerationRepository(db),
		SignupInvite:  NewNuboSignupInviteRepository(db),
		SiteSetting:   NewNuboSiteSettingRepository(db),
		Manage:        NewNuboManageRepository(db),
		NotiMute:      NewNuboNotiMuteRepository(db),
		PostExtra:     NewNuboPostExtraRepository(db),
		Scrap:         NewNuboScrapRepository(db),
		Noti:          NewNuboNotiRepository(db),
		OAuthIdentity: NewNuboOAuthIdentityRepository(db),
		Push:          NewNuboPushRepository(db),
		Reward:        NewNuboRewardRepository(db),
		Sticker:       NewNuboStickerRepository(db),
		Trade:         NewNuboTradeRepository(db),
		User:          NewNuboUserRepository(db),
		UserMemo:      NewNuboUserMemoRepository(db),
		Withdrawn:     NewNuboWithdrawnRepository(db),
		Consent:       NewNuboConsentRepository(db),
	}
}
