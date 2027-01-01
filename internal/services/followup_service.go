package services

import (
	"errors"
	"log"
	"slices"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

const reminderBatch = 200

var (
	ErrReminderTime     = errors.New("choose a reminder time within a year")
	ErrReminderLimit    = errors.New("too many post reminders")
	ErrSpotlightDenied  = errors.New("you cannot introduce this post again")
	ErrSpotlightDaily   = errors.New("you can introduce one post a day")
	ErrSpotlightRecent  = errors.New("this post was introduced recently")
	ErrSpotlightTooSoon = errors.New("only posts older than 3 days can be introduced again")
)

type FollowUpService interface {
	DeliverReminders() error
	GetReminders(userUid uint) ([]models.PostReminder, error)
	GetSpotlightPosts(userUid uint) ([]models.BoardHomePostItem, error)
	GetState(userUid uint, postUid uint) (models.PostFollowUp, error)
	SetReminder(param models.PostReminderParam) error
	SetSpotlight(param models.PostSpotlightParam) (models.PostFollowUp, error)
}

type NuboFollowUpService struct {
	repos         *repositories.Repository
	home          *NuboHomeService
	policy        PolicyService
	notifications *notificationPublisher
	nowFn         func() time.Time
}

func NewNuboFollowUpService(repos *repositories.Repository, home *NuboHomeService, policy PolicyService, notifications *notificationPublisher) *NuboFollowUpService {
	return &NuboFollowUpService{repos: repos, home: home, policy: policy, notifications: notifications, nowFn: time.Now}
}

func (s *NuboFollowUpService) now() uint64 { return uint64(s.nowFn().UnixMilli()) }

func (s *NuboFollowUpService) access(userUid uint, postUid uint) (uint, error) {
	boardUid := s.repos.Noti.FindBoardUidByPostUid(postUid)
	if err := refuseAnonymous(s.repos, boardUid); err != nil {
		return boardUid, err
	}
	return boardUid, checkPostAccess(s.repos, boardUid, postUid, userUid)
}

func (s *NuboFollowUpService) GetReminders(userUid uint) ([]models.PostReminder, error) {
	items, err := s.repos.FollowUp.ListReminders(userUid)
	if len(boardGates(s.repos)) > 0 {
		items = slices.DeleteFunc(items, func(item models.PostReminder) bool {
			return checkGate(s.repos, s.repos.Board.GetBoardUidById(item.BoardId), userUid, models.BOARD_ACTION_VIEW) != nil
		})
	}
	return items, err
}

func (s *NuboFollowUpService) SetReminder(param models.PostReminderParam) error {
	if param.RemindAt == 0 {
		return s.repos.FollowUp.SaveReminder(param)
	}
	now := s.now()
	if param.RemindAt <= now || param.RemindAt > now+366*oneDayMillis {
		return ErrReminderTime
	}
	if _, err := s.access(param.UserUid, param.PostUid); err != nil {
		return err
	}
	current, err := s.repos.FollowUp.GetReminder(param.UserUid, param.PostUid)
	if err != nil {
		return err
	}
	if current == 0 {
		count, err := s.repos.FollowUp.CountReminders(param.UserUid)
		if err != nil {
			return err
		}
		if count >= models.MaxReminders {
			return ErrReminderLimit
		}
	}
	return s.repos.FollowUp.SaveReminder(param)
}

// 시간이 된 알림을 보낸다. 그사이 지워졌거나 더는 볼 수 없는 글은 알리지 않는다.
func (s *NuboFollowUpService) DeliverReminders() error {
	due, err := s.repos.FollowUp.TakeDueReminders(s.now(), reminderBatch)
	for _, item := range due {
		if _, denied := s.access(item.UserUid, item.PostUid); denied == nil {
			s.notifications.SaveOwn(item.UserUid, models.NOTI_REMINDER, item.PostUid)
		}
	}
	return err
}

// RunReminders는 서버가 켜져 있는 동안 1분마다 시간이 된 알림을 보낸다. 같은 오류는 한 번만 기록한다.
func RunReminders(service FollowUpService) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	previous := ""
	for range ticker.C {
		message := ""
		if err := service.DeliverReminders(); err != nil {
			message = err.Error()
		}
		if message != "" && message != previous {
			log.Printf("reminder: failed to deliver: %s", message)
		}
		previous = message
	}
}

func (s *NuboFollowUpService) spotlightLevel() int {
	if s.policy != nil {
		if policy, err := s.policy.GetPolicy(); err == nil {
			return policy.SpotlightMinLevel
		}
	}
	return defaultRewardPolicy.SpotlightMinLevel
}

// 관리자가 아닌 회원은 정한 레벨부터, 남이 쓴 지난 글만 소개할 수 있다.
func (s *NuboFollowUpService) checkSpotlight(userUid uint, boardUid uint, postUid uint) (bool, error) {
	manager := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
	writerUid, submitted, status, err := s.repos.FollowUp.GetPostOrigin(postUid)
	if err != nil {
		return manager, err
	}
	if status != models.CONTENT_NORMAL {
		return manager, ErrSpotlightDenied
	}
	if manager {
		return manager, nil
	}
	level, _ := s.repos.User.GetUserLevelPoint(userUid)
	if need := s.spotlightLevel(); need < 1 || level < need || writerUid == userUid ||
		!s.repos.Auth.CheckPermissionForAction(userUid, models.USER_ACTION_WRITE_POST) {
		return manager, ErrSpotlightDenied
	}
	if submitted+models.SpotlightMinAgeDays*oneDayMillis > s.now() {
		return manager, ErrSpotlightTooSoon
	}
	return manager, nil
}

func (s *NuboFollowUpService) GetState(userUid uint, postUid uint) (models.PostFollowUp, error) {
	state := models.PostFollowUp{}
	boardUid, err := s.access(userUid, postUid)
	if err != nil {
		return state, err
	}
	if state.RemindAt, err = s.repos.FollowUp.GetReminder(userUid, postUid); err != nil {
		return state, err
	}
	created, ends, err := s.repos.FollowUp.GetSpotlight(postUid)
	if err != nil {
		return state, err
	}
	now := s.now()
	if ends > now {
		state.SpotlightEnds = ends
	}
	manager, denied := s.checkSpotlight(userUid, boardUid, postUid)
	state.CanManage = manager
	state.CanSpotlight = denied == nil && state.SpotlightEnds == 0 && (manager || created+models.SpotlightRestDays*oneDayMillis <= now)
	return state, nil
}

func (s *NuboFollowUpService) SetSpotlight(param models.PostSpotlightParam) (models.PostFollowUp, error) {
	boardUid, err := s.access(param.UserUid, param.PostUid)
	if err != nil {
		return models.PostFollowUp{}, err
	}
	manager, err := s.checkSpotlight(param.UserUid, boardUid, param.PostUid)
	now := s.now()
	if !param.On {
		if !manager {
			return models.PostFollowUp{}, ErrSpotlightDenied
		}
		if err := s.repos.FollowUp.RemoveSpotlight(param.PostUid, now); err != nil {
			return models.PostFollowUp{}, err
		}
		return s.GetState(param.UserUid, param.PostUid)
	}
	if err != nil {
		return models.PostFollowUp{}, err
	}
	created, ends, err := s.repos.FollowUp.GetSpotlight(param.PostUid)
	if err != nil {
		return models.PostFollowUp{}, err
	}
	if ends > now || (!manager && created > 0 && created+models.SpotlightRestDays*oneDayMillis > now) {
		return models.PostFollowUp{}, ErrSpotlightRecent
	}
	if !manager {
		count, err := s.repos.FollowUp.CountSpotlights(param.UserUid, now-oneDayMillis)
		if err != nil {
			return models.PostFollowUp{}, err
		}
		if count > 0 {
			return models.PostFollowUp{}, ErrSpotlightDaily
		}
	}
	if err := s.repos.FollowUp.SaveSpotlight(param.PostUid, param.UserUid, now, now+models.SpotlightDays*oneDayMillis); err != nil {
		return models.PostFollowUp{}, err
	}
	if writerUid, _, _, err := s.repos.FollowUp.GetPostOrigin(param.PostUid); err == nil && writerUid != param.UserUid {
		s.notifications.SaveOwn(writerUid, models.NOTI_SPOTLIGHT, param.PostUid)
	}
	return s.GetState(param.UserUid, param.PostUid)
}

// 첫 화면에 다시 소개 중인 글
func (s *NuboFollowUpService) GetSpotlightPosts(userUid uint) ([]models.BoardHomePostItem, error) {
	viewer := contentViewer(s.repos, userUid)
	posts, err := s.repos.FollowUp.FindSpotlightPosts(viewer, s.now(), models.MaxSpotlightPosts)
	if err != nil {
		return []models.BoardHomePostItem{}, err
	}
	return s.home.enrichPosts(posts, viewer), nil
}
