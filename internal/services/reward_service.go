package services

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	settingRewardLevelThresholds = "reward.level_thresholds"
	settingRewardHelpfulPoint    = "reward.helpful_point"
	maxAutoLevel                 = 8
	defaultHelpfulRewardPoint    = 5
	trustedLevel                 = 3
)

var (
	defaultLevelThresholds = []int{0, 50, 150, 350, 700, 1200, 2000, 3200}
	mentionPattern         = regexp.MustCompile(`(?:^|[\s(>])@([\p{L}\p{N}_.-]{2,30})`)

	ErrSelfHelpful    = errors.New("cannot mark your own comment as helpful")
	ErrCommentMissing = errors.New("comment not found")
)

type RewardService interface {
	GetLevelThresholds() []int
	EvaluateAutoLevelUp(userUid uint) (int, bool)
	GetUserPointSummary(userUid uint, limit int) (models.UserPointSummary, error)
	OnPostCreated(userUid, postUid uint, hasImage bool)
	OnCommentCreated(userUid, postUid, commentUid uint, content string)
	OnPostReacted(postUid, writerUid, actorUid uint)
	MarkCommentHelpful(actorUid uint, commentUid uint) (models.CommentHelpfulResult, error)
	CheckIn(userUid uint) (models.DailyStatus, error)
	GetDailyStatus(userUid uint) (models.DailyStatus, error)
	GetKeywords(userUid uint) ([]string, error)
	OnDealEnded(boardUid, postUid uint)
	SaveKeywords(userUid uint, keywords []string) ([]string, error)
}

type NuboRewardService struct {
	repos         *repositories.Repository
	notifications *notificationPublisher
	policy        PolicyService
	nowFn         func() time.Time
}

func NewNuboRewardService(repos *repositories.Repository, notifications *notificationPublisher) *NuboRewardService {
	if notifications == nil {
		notifications = newNotificationPublisher(repos, disabledPushSender{})
	}
	return &NuboRewardService{
		repos:         repos,
		notifications: notifications,
		nowFn:         time.Now,
	}
}

func (s *NuboRewardService) GetLevelThresholds() []int {
	thresholds := append([]int(nil), defaultLevelThresholds...)
	if s == nil || s.repos == nil || s.repos.SiteSetting == nil {
		return thresholds
	}
	raw, ok, err := s.repos.SiteSetting.Get(settingRewardLevelThresholds)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return thresholds
	}
	parts := strings.Split(raw, ",")
	if len(parts) < 2 {
		return thresholds
	}
	parsed := make([]int, 0, maxAutoLevel)
	prev := -1
	for _, part := range parts {
		if len(parsed) >= maxAutoLevel {
			break
		}
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || v < 0 || v <= prev {
			return thresholds
		}
		parsed = append(parsed, v)
		prev = v
	}
	if len(parsed) < 2 {
		return thresholds
	}
	return parsed
}

func (s *NuboRewardService) getHelpfulRewardPoint() int {
	if s == nil || s.repos == nil || s.repos.SiteSetting == nil {
		return defaultHelpfulRewardPoint
	}
	raw, ok, err := s.repos.SiteSetting.Get(settingRewardHelpfulPoint)
	if err != nil || !ok {
		return defaultHelpfulRewardPoint
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < 0 || v > 1000 {
		return defaultHelpfulRewardPoint
	}
	return v
}

func levelForPoints(point int, thresholds []int) int {
	earned := 1
	for idx, required := range thresholds {
		level := idx + 1
		if level > maxAutoLevel {
			break
		}
		if point >= required {
			earned = level
		}
	}
	return earned
}

func (s *NuboRewardService) EvaluateAutoLevelUp(userUid uint) (int, bool) {
	if s == nil || s.repos == nil || s.repos.User == nil || s.repos.Reward == nil || userUid < 1 {
		return 0, false
	}
	currentLevel, currentPoint := s.repos.User.GetUserLevelPoint(userUid)
	if currentLevel < 1 || currentLevel >= 9 {
		return currentLevel, false
	}
	earned := levelForPoints(s.experience(userUid, currentPoint), s.GetLevelThresholds())
	if earned <= currentLevel {
		return currentLevel, false
	}
	updated, err := s.repos.Reward.UpdateUserLevel(userUid, earned)
	if err != nil {
		log.Printf("reward: auto level up failed for user %d: %v", userUid, err)
		return currentLevel, false
	}
	if !updated {
		return currentLevel, false
	}
	s.notifications.SaveOwn(userUid, models.NOTI_LEVEL_UP, 0)
	if earned >= trustedLevel {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_TRUSTED_MEMBER, "level", uint(earned))
	}
	return earned, true
}

func (s *NuboRewardService) GetUserPointSummary(userUid uint, limit int) (models.UserPointSummary, error) {
	if userUid < 1 || s.repos == nil || s.repos.User == nil {
		return models.UserPointSummary{}, fmt.Errorf("unauthorized")
	}
	level, point := s.repos.User.GetUserLevelPoint(userUid)
	thresholds := s.GetLevelThresholds()
	maxLv := len(thresholds)
	if maxLv > maxAutoLevel {
		maxLv = maxAutoLevel
	}

	experience := s.experience(userUid, point)
	summary := models.UserPointSummary{
		Level:        level,
		Point:        point,
		Experience:   experience,
		Perks:        s.levelPerks(level, experience, thresholds),
		MaxAutoLevel: maxLv,
		History:      []models.PointHistoryItem{},
	}

	if level >= 1 && level < maxLv {
		currReq := thresholds[level-1]
		nextReq := thresholds[level]
		summary.NextLevel = level + 1
		summary.CurrentLevelPoint = currReq
		summary.NextLevelPoint = nextReq
		if experience < nextReq {
			summary.PointsToNextLevel = nextReq - experience
		}
		span := nextReq - currReq
		if span > 0 {
			pct := int(float64(experience-currReq) / float64(span) * 100)
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			summary.ProgressPercent = pct
		}
	} else {
		summary.NextLevel = level
		summary.ProgressPercent = 100
	}

	if s.repos.Reward != nil && limit > 0 {
		history, err := s.repos.Reward.GetPointHistory(userUid, limit)
		if err != nil {
			return summary, err
		}
		summary.History = history
	}
	return summary, nil
}

func (s *NuboRewardService) OnPostCreated(userUid, postUid uint, hasImage bool) {
	if s == nil || s.repos == nil || userUid < 1 {
		return
	}
	s.rewardMissions(userUid)
	s.EvaluateAutoLevelUp(userUid)
	s.notifyKeywords(userUid, postUid)
	if hasImage {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_FIRST_PHOTO, "post", postUid)
	}
	if s.repos.Reward != nil && s.repos.Reward.CountUserPosts(userUid, 10) >= 10 {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_ACTIVE_WRITER_10, "post", postUid)
	}
}

func ExtractMentionNames(rawHTML string) []string {
	plain := utils.StripHTMLForAI(rawHTML, 4000)
	matches := mentionPattern.FindAllStringSubmatch(plain, 10)
	seen := make(map[string]struct{}, len(matches))
	names := make([]string, 0, 5)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name := strings.TrimRight(strings.TrimSpace(match[1]), ".,!?;:")
		if len([]rune(name)) < 2 {
			continue
		}
		lower := strings.ToLower(name)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		names = append(names, name)
		if len(names) >= 5 {
			break
		}
	}
	return names
}

func (s *NuboRewardService) OnCommentCreated(userUid, postUid, commentUid uint, content string) {
	if s == nil || s.repos == nil || userUid < 1 {
		return
	}
	s.rewardMissions(userUid)
	s.EvaluateAutoLevelUp(userUid)
	if s.repos.Reward != nil && s.repos.Reward.CountUserComments(userUid, 10) >= 10 {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_KIND_COMMENTER_10, "comment", commentUid)
	}

	// @닉네임 멘션 알림 발송
	if s.repos.Reward != nil && s.notifications != nil && s.repos.Noti != nil {
		mentions := ExtractMentionNames(content)
		if len(mentions) > 0 {
			targets, err := s.repos.Reward.FindUserUidsByNames(mentions)
			if err == nil {
				for _, targetUid := range targets {
					if targetUid == userUid || targetUid < 1 {
						continue
					}
					s.notifications.Save(models.InsertNotificationParam{
						ActionUserUid: userUid,
						TargetUserUid: targetUid,
						NotiType:      models.NOTI_REPLY_COMMENT,
						PostUid:       postUid,
						CommentUid:    commentUid,
					}, true)
				}
			}
		}
	}
}

func (s *NuboRewardService) OnPostReacted(postUid, writerUid, actorUid uint) {
	if s == nil || s.repos == nil || postUid < 1 {
		return
	}
	if actorUid > 0 {
		s.rewardMissions(actorUid)
		s.EvaluateAutoLevelUp(actorUid)
	}
	s.rewardPopularDeal(postUid, writerUid)
	if writerUid > 0 && s.repos.Reward != nil && s.repos.Reward.CountPostReactions(postUid) >= 5 {
		grantAchievement(s.repos.Badge, writerUid, models.BADGE_BELOVED_POST, "post", postUid)
	}
}

func (s *NuboRewardService) MarkCommentHelpful(actorUid uint, commentUid uint) (models.CommentHelpfulResult, error) {
	if actorUid < 1 || commentUid < 1 || s.repos == nil || s.repos.Reward == nil {
		return models.CommentHelpfulResult{}, ErrCommentMissing
	}
	boardUid, postUid, writerUid, err := s.repos.Reward.GetCommentMeta(commentUid)
	if err != nil || writerUid < 1 {
		return models.CommentHelpfulResult{}, ErrCommentMissing
	}
	if actorUid == writerUid {
		return models.CommentHelpfulResult{}, ErrSelfHelpful
	}
	// 읽을 수 없는 글의 댓글은 존재 여부도 알리지 않는다.
	if s.repos.Comment.GetCommentStatus(commentUid) == models.CONTENT_REMOVED ||
		refuseAnonymous(s.repos, boardUid) != nil || checkPostAccess(s.repos, boardUid, postUid, actorUid) != nil {
		return models.CommentHelpfulResult{}, ErrCommentMissing
	}
	added, err := s.repos.Reward.InsertCommentHelpful(commentUid, actorUid)
	if err != nil {
		return models.CommentHelpfulResult{}, err
	}
	awarded := 0
	if added {
		rewardPt := s.getHelpfulRewardPoint()
		if rewardPt > 0 && boardUid > 0 {
			if err := applyPointChange(s.repos.User, models.UpdatePointParam{
				UserUid:  writerUid,
				BoardUid: boardUid,
				Action:   models.POINT_ACTION_HELPFUL,
				Point:    rewardPt,
			}); err == nil {
				awarded = rewardPt
				s.EvaluateAutoLevelUp(writerUid)
			}
		}
		grantAchievement(s.repos.Badge, writerUid, models.BADGE_HELPFUL_NEIGHBOR, "comment", commentUid)
		if s.notifications != nil && s.repos.Noti != nil {
			s.notifications.Save(models.InsertNotificationParam{
				ActionUserUid: actorUid,
				TargetUserUid: writerUid,
				NotiType:      models.NOTI_LIKE_COMMENT,
				PostUid:       postUid,
				CommentUid:    commentUid,
			}, true)
		}
	}
	return models.CommentHelpfulResult{
		CommentUid:    commentUid,
		HelpfulCount:  s.repos.Reward.CountCommentHelpful(commentUid),
		Added:         added,
		PointsAwarded: awarded,
	}, nil
}
