package services

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	settingSiteTitle          = "site.title"
	settingSiteDescription    = "site.description"
	settingForbiddenWords     = "community.forbidden_words"
	settingPostCooldownSec    = "community.post_cooldown_sec"
	settingCommentCooldownSec = "community.comment_cooldown_sec"
)

var (
	ErrForbiddenWordDetected = errors.New("content contains a forbidden word")
	ErrFloodCooldownActive   = errors.New("please wait a moment before posting again")
)

type PolicyService interface {
	GetPolicy() (models.CommunityPolicy, error)
	UpdatePolicy(param models.CommunityPolicy) (models.CommunityPolicy, error)
	CheckPostSubmission(userUid uint, userLevel int, title, content string) error
	CheckCommentSubmission(userUid uint, userLevel int, content string) error
}

type NuboPolicyService struct {
	repos           *repositories.Repository
	mu              sync.Mutex
	lastPostAt      map[uint]time.Time
	lastCommentAt   map[uint]time.Time
	nowFn           func() time.Time
}

func NewNuboPolicyService(repos *repositories.Repository) *NuboPolicyService {
	return &NuboPolicyService{
		repos:         repos,
		lastPostAt:    make(map[uint]time.Time),
		lastCommentAt: make(map[uint]time.Time),
		nowFn:         time.Now,
	}
}

func defaultLevelThresholdString() string {
	parts := make([]string, len(defaultLevelThresholds))
	for i, v := range defaultLevelThresholds {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func (s *NuboPolicyService) GetPolicy() (models.CommunityPolicy, error) {
	policy := models.CommunityPolicy{
		SiteTitle:          configs.Env.Title,
		SiteDescription:    "",
		ForbiddenWords:     "",
		PostCooldownSec:    0,
		CommentCooldownSec: 0,
		LevelThresholds:    defaultLevelThresholdString(),
		HelpfulRewardPoint: defaultHelpfulRewardPoint,
	}
	if s == nil || s.repos == nil || s.repos.SiteSetting == nil {
		return policy, nil
	}
	values, err := s.repos.SiteSetting.GetAll()
	if err != nil {
		return policy, err
	}
	if v, ok := values[settingSiteTitle]; ok && strings.TrimSpace(v) != "" {
		policy.SiteTitle = strings.TrimSpace(v)
	}
	if v, ok := values[settingSiteDescription]; ok {
		policy.SiteDescription = strings.TrimSpace(v)
	}
	if v, ok := values[settingForbiddenWords]; ok {
		policy.ForbiddenWords = strings.TrimSpace(v)
	}
	if v, ok := values[settingPostCooldownSec]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 0 && parsed <= 3600 {
			policy.PostCooldownSec = parsed
		}
	}
	if v, ok := values[settingCommentCooldownSec]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 0 && parsed <= 3600 {
			policy.CommentCooldownSec = parsed
		}
	}
	if v, ok := values[settingRewardLevelThresholds]; ok && strings.TrimSpace(v) != "" {
		policy.LevelThresholds = strings.TrimSpace(v)
	}
	if v, ok := values[settingRewardHelpfulPoint]; ok {
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 0 && parsed <= 1000 {
			policy.HelpfulRewardPoint = parsed
		}
	}
	return policy, nil
}

func validateLevelThresholds(raw string) (string, error) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) < 2 || len(parts) > maxAutoLevel {
		return "", fmt.Errorf("level thresholds must contain 2 to %d ascending numbers", maxAutoLevel)
	}
	normalized := make([]string, 0, len(parts))
	prev := -1
	for _, part := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || v < 0 || v <= prev {
			return "", fmt.Errorf("level thresholds must be strictly increasing non-negative integers")
		}
		normalized = append(normalized, strconv.Itoa(v))
		prev = v
	}
	return strings.Join(normalized, ","), nil
}

func (s *NuboPolicyService) UpdatePolicy(param models.CommunityPolicy) (models.CommunityPolicy, error) {
	if param.PostCooldownSec < 0 || param.PostCooldownSec > 3600 {
		return models.CommunityPolicy{}, fmt.Errorf("post cooldown must be between 0 and 3600 seconds")
	}
	if param.CommentCooldownSec < 0 || param.CommentCooldownSec > 3600 {
		return models.CommunityPolicy{}, fmt.Errorf("comment cooldown must be between 0 and 3600 seconds")
	}
	if param.HelpfulRewardPoint < 0 || param.HelpfulRewardPoint > 1000 {
		return models.CommunityPolicy{}, fmt.Errorf("helpful reward point must be between 0 and 1000")
	}
	thresholds, err := validateLevelThresholds(param.LevelThresholds)
	if err != nil {
		return models.CommunityPolicy{}, err
	}

	updates := map[string]string{
		settingSiteTitle:             strings.TrimSpace(param.SiteTitle),
		settingSiteDescription:       strings.TrimSpace(param.SiteDescription),
		settingForbiddenWords:        strings.TrimSpace(param.ForbiddenWords),
		settingPostCooldownSec:       strconv.Itoa(param.PostCooldownSec),
		settingCommentCooldownSec:    strconv.Itoa(param.CommentCooldownSec),
		settingRewardLevelThresholds: thresholds,
		settingRewardHelpfulPoint:    strconv.Itoa(param.HelpfulRewardPoint),
	}
	if err := s.repos.SiteSetting.SetMany(updates); err != nil {
		return models.CommunityPolicy{}, err
	}
	return s.GetPolicy()
}

func containsForbiddenWord(rawList string, texts ...string) bool {
	if strings.TrimSpace(rawList) == "" {
		return false
	}
	tokens := strings.FieldsFunc(rawList, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	if len(tokens) == 0 {
		return false
	}
	combined := strings.ToLower(strings.Join(texts, "\n"))
	for _, token := range tokens {
		word := strings.ToLower(strings.TrimSpace(token))
		if word == "" {
			continue
		}
		if strings.Contains(combined, word) {
			return true
		}
	}
	return false
}

func (s *NuboPolicyService) CheckPostSubmission(userUid uint, userLevel int, title, content string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.GetPolicy()
	if err != nil {
		return nil
	}
	if containsForbiddenWord(policy.ForbiddenWords, title, utils.StripHTMLForAI(content, 10000)) {
		return ErrForbiddenWordDetected
	}
	if policy.PostCooldownSec > 0 && userUid > 0 {
		now := s.nowFn()
		s.mu.Lock()
		defer s.mu.Unlock()
		if prev, ok := s.lastPostAt[userUid]; ok && now.Sub(prev) < time.Duration(policy.PostCooldownSec)*time.Second {
			return ErrFloodCooldownActive
		}
		s.lastPostAt[userUid] = now
	}
	return nil
}

func (s *NuboPolicyService) CheckCommentSubmission(userUid uint, userLevel int, content string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.GetPolicy()
	if err != nil {
		return nil
	}
	if containsForbiddenWord(policy.ForbiddenWords, utils.StripHTMLForAI(content, 5000)) {
		return ErrForbiddenWordDetected
	}
	if policy.CommentCooldownSec > 0 && userUid > 0 {
		now := s.nowFn()
		s.mu.Lock()
		defer s.mu.Unlock()
		if prev, ok := s.lastCommentAt[userUid]; ok && now.Sub(prev) < time.Duration(policy.CommentCooldownSec)*time.Second {
			return ErrFloodCooldownActive
		}
		s.lastCommentAt[userUid] = now
	}
	return nil
}
