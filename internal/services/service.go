package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

// 모든 서비스들을 관리
type Service struct {
	Admin      AdminService
	Ai         AiService
	Auth       AuthService
	Board      BoardService
	Blog       BlogService
	Chat       ChatService
	Comment    CommentService
	Draft      DraftService
	Publish    PublishService
	Photo      PhotoService
	Rule       BoardRuleService
	Revision   RevisionService
	IpBlock    IpBlockService
	Site       SiteService
	Suggestion SuggestionService
	Groups     MemberGroupService
	Anonymous  AnonymousService
	Staff      StaffService
	Feed       FeedService
	FollowUp   FollowUpService
	Game       GameService
	Home       HomeService
	Deal       DealService
	Item       ItemService
	Moderation ModerationService
	Manage     ManageService
	Noti       NotiService
	PostExtra  PostExtraService
	Scrap      ScrapService
	OAuth      OAuthService
	Policy     PolicyService
	Push       PushService
	Reward     RewardService
	Sticker    StickerService
	Trade      TradeService
	User       UserService
	UserMemo   UserMemoService
	Withdrawn  WithdrawnService
	Consent    ConsentService
	repos      *repositories.Repository
}

// ExportMembers는 회원 목록을 엑셀 파일로 쓴다.
func (s *Service) ExportMembers(out io.Writer) error { return WriteMemberWorkbook(out, s.repos.Site) }

func applyPointChange(repo repositories.UserRepository, param models.UpdatePointParam) error {
	if err := repo.ApplyPointChange(param); err != nil {
		if errors.Is(err, repositories.ErrInsufficientPoint) {
			return repositories.ErrInsufficientPoint
		}
		return fmt.Errorf("failed to update point balance")
	}
	return nil
}

// 모든 서비스들을 생성
func NewService(repos *repositories.Repository) *Service {
	user := NewNuboUserService(repos)
	board := NewNuboBoardService(repos)
	chat := NewNuboChatService(repos)
	mailer := utils.NewResendMailer()
	transactionalMailer := newTrackedMailer(mailer, repos.MailDelivery)
	comment := newNuboCommentService(repos, transactionalMailer)
	consent := newNuboConsentService(repos, transactionalMailer, mailer)
	comment.consent = consent
	auth := newNuboAuthService(repos, transactionalMailer)
	auth.consent = consent
	pushSender, err := newFirebasePushSender(
		context.Background(),
		configs.Env.FirebaseProjectID,
		configs.Env.FirebaseCredentialsFile,
	)
	if err != nil {
		log.Printf("push: Firebase sender disabled: %v", err)
	}
	notifications := newNotificationPublisher(repos, pushSender)
	ai := NewNuboAiService(repos)
	reward := NewNuboRewardService(repos, notifications)
	policy := NewNuboPolicyService(repos)
	reward.policy = policy
	auth.policy = policy
	staff := NewNuboStaffService(repos)
	auth.staff = staff
	user.staff = staff
	managers := newManagerMail(repos, transactionalMailer, consent)
	board.managers = managers
	user.policy = policy
	board.notifications = notifications
	board.ai = ai
	board.reward = reward
	board.policy = policy
	chat.notifications = notifications
	chat.policy = policy
	home := NewNuboHomeService(repos)
	trade := NewNuboTradeService(repos, board)
	trade.home = home
	trade.managers = managers
	trade.policy = policy
	trade.reward = reward
	trade.notifications = notifications
	comment.notifications = notifications
	comment.reward = reward
	comment.policy = policy
	deal := NewNuboDealService(repos)
	deal.policy = policy
	deal.reward = reward
	deal.notifications = notifications
	return &Service{
		Admin:      newNuboAdminService(repos, user, mailer, mailer),
		Ai:         ai,
		Auth:       auth,
		Board:      board,
		Blog:       NewNuboBlogService(repos),
		Chat:       chat,
		Comment:    comment,
		Draft:      NewNuboDraftService(repos),
		Publish:    NewNuboPublishService(repos, board, notifications),
		Photo:      NewNuboPhotoService(repos),
		Rule:       NewNuboBoardRuleService(repos),
		Revision:   NewNuboRevisionService(repos, policy),
		IpBlock:    NewNuboIpBlockService(repos),
		Site:       NewNuboSiteService(repos),
		Suggestion: NewNuboSuggestionService(repos, policy, notifications),
		Groups:     NewNuboMemberGroupService(repos),
		Anonymous:  NewNuboAnonymousService(repos),
		Staff:      staff,
		repos:      repos,
		Feed:       NewNuboFeedService(repos),
		FollowUp:   NewNuboFollowUpService(repos, home, policy, notifications),
		Game:       NewNuboGameService(repos),
		Home:       home,
		Deal:       deal,
		Item:       NewNuboItemService(repos, home, policy),
		Moderation: NewNuboModerationService(repos, policy),
		Manage:     NewNuboManageService(repos, board),
		PostExtra:  NewNuboPostExtraService(repos),
		Scrap:      NewNuboScrapService(repos),
		Noti:       &NuboNotiService{repos: repos, publisher: notifications},
		OAuth:      NewNuboOAuthService(repos),
		Policy:     policy,
		Push:       NewNuboPushService(repos.Push),
		Reward:     reward,
		Sticker:    NewNuboStickerService(repos, policy, notifications),
		Trade:      trade,
		User:       user,
		UserMemo:   NewNuboUserMemoService(repos),
		Withdrawn:  NewNuboWithdrawnService(repos),
		Consent:    consent,
	}
}
