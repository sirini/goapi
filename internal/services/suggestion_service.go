package services

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	// 회원 제안을 받는지. 운영자가 켜기 전에는 받지 않는다.
	settingSuggestionEnabled = "community.suggestion_enabled"
	suggestionsPerDay        = 10
	suggestionTitleLimit     = 100
	suggestionContentLimit   = 1000
	suggestionAnswerLimit    = 300
	suggestionsPerPage       = 20
)

var (
	ErrSuggestionsOff      = errors.New("suggestions are turned off on this site")
	ErrSuggestionInvalid   = errors.New("invalid suggestion")
	ErrSuggestionShort     = errors.New("the suggestion is too short or too long")
	ErrSuggestionSource    = errors.New("invalid source address")
	ErrSuggestionLimit     = errors.New("too many suggestions in a short time")
	ErrSuggestionForbidden = errors.New("you have no permission to send a suggestion")
	ErrSuggestionAnswer    = errors.New("please tell the member why")

	// 이 사이트 안의 주소만 받는다. 빗금이 이어지면 다른 사이트로 가는 주소가 될 수 있다.
	suggestionTarget = regexp.MustCompile(`^(/[\p{L}\p{N}_%.~-]+)+$`)
)

type SuggestionService interface {
	Enabled() bool
	GetBoard(target string) (models.SuggestionBoard, error)
	GetList(status models.SuggestionStatus, page uint) (models.SuggestionList, error)
	GetMine(userUid uint) ([]models.Suggestion, error)
	Remove(uid uint, userUid uint) error
	Review(param models.SuggestionReviewParam) error
	Save(param models.SuggestionParam) (models.Suggestion, error)
	SetEnabled(enabled bool) error
}

type NuboSuggestionService struct {
	repos         *repositories.Repository
	policy        PolicyService
	notifications *notificationPublisher
}

func NewNuboSuggestionService(repos *repositories.Repository, policy PolicyService, notifications *notificationPublisher) *NuboSuggestionService {
	return &NuboSuggestionService{repos: repos, policy: policy, notifications: notifications}
}

func (s *NuboSuggestionService) Enabled() bool {
	value, ok, err := s.repos.SiteSetting.Get(settingSuggestionEnabled)
	return err == nil && ok && value == "1"
}

// 꺼도 받은 제안은 지우지 않고 화면에서만 감춘다.
func (s *NuboSuggestionService) SetEnabled(enabled bool) error {
	value := "0"
	if enabled {
		value = "1"
	}
	return s.repos.SiteSetting.SetMany(map[string]string{settingSuggestionEnabled: value})
}

func checkSuggestionTarget(raw string) (string, error) {
	target := strings.TrimRight(strings.TrimSpace(raw), "/")
	if utf8.RuneCountInString(target) > 190 || !suggestionTarget.MatchString(target) {
		return "", ErrSuggestionInvalid
	}
	return target, nil
}

func (s *NuboSuggestionService) GetBoard(rawTarget string) (models.SuggestionBoard, error) {
	board := models.SuggestionBoard{Items: make([]models.Suggestion, 0), Helpers: make([]models.UserBasicInfo, 0)}
	target, err := checkSuggestionTarget(rawTarget)
	if err != nil || !s.Enabled() {
		return board, err
	}
	board.Enabled = true
	if board.Items, err = s.repos.Suggestion.FindByTarget(target, 100); err != nil {
		return board, err
	}
	for i := range board.Items {
		board.Items[i].Answer = ""
	}
	board.Helpers, err = s.repos.Suggestion.FindHelpers(target)
	return board, err
}

func (s *NuboSuggestionService) GetMine(userUid uint) ([]models.Suggestion, error) {
	return s.repos.Suggestion.FindByUser(userUid, 100)
}

func (s *NuboSuggestionService) GetList(status models.SuggestionStatus, page uint) (models.SuggestionList, error) {
	if status >= models.SUGGESTION_STATUSES {
		return models.SuggestionList{}, ErrSuggestionInvalid
	}
	return s.repos.Suggestion.FindByStatus(status, page, suggestionsPerPage)
}

func (s *NuboSuggestionService) Save(param models.SuggestionParam) (models.Suggestion, error) {
	empty := models.Suggestion{}
	if !s.Enabled() {
		return empty, ErrSuggestionsOff
	}
	if param.UserUid < 1 || !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT) {
		return empty, ErrSuggestionForbidden
	}
	target, err := checkSuggestionTarget(param.Target)
	if err != nil {
		return empty, err
	}
	title, ok := utils.CleanLine(param.Title, suggestionTitleLimit)
	if !ok || title == "" || param.Kind >= models.SUGGESTION_KINDS {
		return empty, ErrSuggestionInvalid
	}
	content := strings.TrimSpace(strings.ReplaceAll(param.Content, "\r\n", "\n"))
	if length := utf8.RuneCountInString(content); length < 5 || length > suggestionContentLimit {
		return empty, ErrSuggestionShort
	}
	source := strings.TrimSpace(param.Source)
	if source != "" {
		parsed, err := url.Parse(source)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || len(source) > 500 {
			return empty, ErrSuggestionSource
		}
		source = parsed.String()
	}
	if s.policy != nil && param.UserUid != siteAdminUid {
		level, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		if err := s.policy.CheckPostModification(param.UserUid, level, utils.Unescape(title), content+"\n"+source); err != nil {
			return empty, err
		}
	}
	now := uint64(time.Now().UnixMilli())
	if param.UserUid != siteAdminUid {
		count, err := s.repos.Suggestion.CountSince(param.UserUid, now-oneDayMillis)
		if err != nil {
			return empty, err
		}
		if count >= suggestionsPerDay {
			return empty, ErrSuggestionLimit
		}
	}
	uid, err := s.repos.Suggestion.Insert(models.Suggestion{User: models.UserBasicInfo{UserUid: param.UserUid}, Target: target, Title: title,
		Kind: param.Kind, Content: utils.Escape(content), Source: utils.Escape(source), Status: models.SUGGESTION_PENDING, Created: now})
	if err != nil {
		return empty, err
	}
	s.notifications.Save(models.InsertNotificationParam{ActionUserUid: param.UserUid, TargetUserUid: siteAdminUid, NotiType: models.NOTI_SUGGESTION_NEW}, false)
	return s.repos.Suggestion.FindByUid(uid)
}

func (s *NuboSuggestionService) Remove(uid uint, userUid uint) error {
	return s.repos.Suggestion.Remove(uid, userUid)
}

// 운영자는 회원이 쓴 말을 고칠 수 없다. 그대로 보이거나, 본문에 반영하거나, 까닭을 적어 돌려보낸다.
func (s *NuboSuggestionService) Review(param models.SuggestionReviewParam) error {
	answer := strings.TrimSpace(param.Answer)
	if param.Status >= models.SUGGESTION_STATUSES || utf8.RuneCountInString(answer) > suggestionAnswerLimit {
		return ErrSuggestionInvalid
	}
	if param.Status == models.SUGGESTION_DECLINED && utf8.RuneCountInString(answer) < 2 {
		return ErrSuggestionAnswer
	}
	item, err := s.repos.Suggestion.FindByUid(param.Uid)
	if err != nil {
		return err
	}
	param.Answer = utils.Escape(answer)
	if err := s.repos.Suggestion.Review(param, uint64(time.Now().UnixMilli())); err != nil {
		return err
	}
	if item.Status != param.Status && param.Status != models.SUGGESTION_PENDING && item.User.UserUid != param.AdminUid {
		s.notifications.SaveOwn(item.User.UserUid, models.NOTI_SUGGESTION_REVIEWED, 0)
	}
	return nil
}
