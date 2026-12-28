package services

import (
	"errors"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var ErrKeywordInvalid = errors.New("invalid interest keywords")

// 하루가 바뀌는 기준. 관리 화면의 날짜와 같은 한국 시간을 쓴다.
var activityZone = time.FixedZone("Asia/Seoul", 9*60*60)

var dailyMissions = []struct {
	key    string
	target int
}{
	{models.MISSION_COMMENT, 2},
	{models.MISSION_REACTION, 3},
	{models.MISSION_POST, 1},
}

// 오늘이 며칠째인지와 오늘이 시작된 시각을 구한다.
func (s *NuboRewardService) today() (uint, uint64) {
	now := s.nowFn().In(activityZone)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, activityZone).UnixMilli()
	_, offset := now.Zone()
	return uint((start + int64(offset)*1000) / int64(oneDayMillis)), uint64(start)
}

func (s *NuboRewardService) rewardPolicy() models.RewardPolicy {
	if s.policy != nil {
		if policy, err := s.policy.GetPolicy(); err == nil {
			return policy.RewardPolicy
		}
	}
	return defaultRewardPolicy
}

// 모은 포인트로 레벨을 정한다. 보유 포인트로 정하면 포인트를 쓸 때마다 다음 레벨이 멀어져 쓰기를 망설이게 된다.
func (s *NuboRewardService) experience(userUid uint, point int) int {
	if s.repos.Activity == nil {
		return point
	}
	spent, err := s.repos.Activity.GetSpentPoint(userUid)
	if err != nil {
		log.Printf("reward: failed to load spent points of user %d: %v", userUid, err)
	}
	return point + spent
}

// 레벨이 오르면 실제로 달라지는 것만 보여준다.
func (s *NuboRewardService) levelPerks(level int, experience int, thresholds []int) []models.LevelPerk {
	perks := make([]models.LevelPerk, 0)
	if s.repos.Activity == nil {
		return perks
	}
	if need := s.rewardPolicy().AffiliateMinLevel; need > 1 && need <= len(thresholds) {
		perks = append(perks, models.LevelPerk{Key: models.PERK_AFFILIATE, Level: need})
	}
	if need := s.rewardPolicy().StickerMinLevel; need > 1 && need <= len(thresholds) {
		perks = append(perks, models.LevelPerk{Key: models.PERK_STICKER, Level: need})
	}
	if need := s.rewardPolicy().SpotlightMinLevel; need > 1 && need <= len(thresholds) {
		perks = append(perks, models.LevelPerk{Key: models.PERK_SPOTLIGHT, Level: need})
	}
	boards, err := s.repos.Activity.GetWriteLevelBoards(level, len(thresholds))
	if err != nil {
		log.Printf("reward: failed to load boards with a write level: %v", err)
	}
	perks = append(perks, boards...)
	slices.SortStableFunc(perks, func(a, b models.LevelPerk) int { return a.Level - b.Level })
	for i := range perks {
		if level < perks[i].Level {
			perks[i].Remaining = max(thresholds[perks[i].Level-1]-experience, 0)
		}
	}
	return perks
}

func (s *NuboRewardService) GetDailyStatus(userUid uint) (models.DailyStatus, error) {
	status := models.DailyStatus{Missions: []models.MissionProgress{}}
	progress, err := s.GetUserPointSummary(userUid, 0)
	if err != nil {
		return status, err
	}
	policy := s.rewardPolicy()
	day, since := s.today()
	record, err := s.repos.Activity.GetAttendance(userUid)
	if err != nil {
		return status, err
	}
	status = models.DailyStatus{
		Progress: progress, CheckedIn: record.LastDay >= day, Streak: record.Current(day), BestStreak: record.Best, TotalDays: record.Total,
		StreakBonusDays: models.StreakBonusDays, CheckinPoint: policy.CheckinPoint, StreakBonusPoint: policy.StreakBonusPoint,
	}
	status.Missions, err = s.loadMissions(userUid, policy.MissionPoint, day, since)
	return status, err
}

func (s *NuboRewardService) loadMissions(userUid uint, point int, day uint, since uint64) ([]models.MissionProgress, error) {
	missions := make([]models.MissionProgress, 0, len(dailyMissions))
	granted, err := s.repos.Activity.FindGranted(userUid, day)
	if err != nil {
		return missions, err
	}
	// 이미 보상을 받은 활동은 셀 필요가 없다.
	remaining := make([]string, 0, len(dailyMissions))
	for _, mission := range dailyMissions {
		if !granted[models.REWARD_MISSION_PREFIX+mission.key] {
			remaining = append(remaining, mission.key)
		}
	}
	counts, err := s.repos.Activity.CountActivities(userUid, since, remaining)
	if err != nil {
		return missions, err
	}
	for _, mission := range dailyMissions {
		count := min(counts[mission.key], mission.target)
		done := granted[models.REWARD_MISSION_PREFIX+mission.key]
		if done {
			// 보상을 받은 뒤 글을 지워도 오늘은 다시 하지 않아도 된다.
			count = mission.target
		}
		missions = append(missions, models.MissionProgress{Key: mission.key, Count: count, Target: mission.target, Point: point,
			Done: done || count >= mission.target, Rewarded: done})
	}
	return missions, nil
}

// 글·댓글·반응을 남길 때마다 오늘의 활동을 확인해 채운 것만 하루 한 번 보상한다.
func (s *NuboRewardService) rewardMissions(userUid uint) {
	if s.repos.Activity == nil || userUid < 1 {
		return
	}
	point := s.rewardPolicy().MissionPoint
	if point < 1 {
		return
	}
	day, since := s.today()
	missions, err := s.loadMissions(userUid, point, day, since)
	if err != nil {
		log.Printf("reward: failed to check daily activity of user %d: %v", userUid, err)
		return
	}
	for _, mission := range missions {
		if !mission.Done || mission.Rewarded {
			continue
		}
		if _, err := s.repos.Activity.Grant(models.RewardGrant{UserUid: userUid, Key: models.REWARD_MISSION_PREFIX + mission.Key, Ref: day,
			Action: models.POINT_ACTION_MISSION, Point: point}); err != nil {
			log.Printf("reward: failed to reward %s of user %d: %v", mission.Key, userUid, err)
		}
	}
}

func (s *NuboRewardService) CheckIn(userUid uint) (models.DailyStatus, error) {
	policy := s.rewardPolicy()
	day, _ := s.today()
	record, awarded, err := s.repos.Activity.CheckIn(userUid, day, policy.CheckinPoint, policy.StreakBonusPoint)
	if err != nil {
		return models.DailyStatus{Missions: []models.MissionProgress{}}, err
	}
	if record.Streak >= 7 {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_STREAK_7, "attendance", record.Streak)
	}
	if record.Streak >= 30 {
		grantAchievement(s.repos.Badge, userUid, models.BADGE_STREAK_30, "attendance", record.Streak)
	}
	s.EvaluateAutoLevelUp(userUid)
	status, err := s.GetDailyStatus(userUid)
	status.Awarded = awarded
	return status, err
}

// 여러 회원이 추천한 구매 정보의 작성자에게 한 번만 포인트를 준다.
func (s *NuboRewardService) rewardPopularDeal(postUid, writerUid uint) {
	policy := s.rewardPolicy()
	if s.repos.Activity == nil || writerUid < 1 || policy.DealRewardPoint < 1 {
		return
	}
	boardUid, count, err := s.repos.Activity.CountDealFans(postUid, writerUid, uint64(s.nowFn().UnixMilli())-oneDayMillis)
	if err != nil {
		log.Printf("reward: failed to count recommendations of post %d: %v", postUid, err)
		return
	}
	if boardUid < 1 || count < max(policy.DealRewardCount, 1) {
		return
	}
	granted, err := s.repos.Activity.Grant(models.RewardGrant{UserUid: writerUid, BoardUid: boardUid, Key: models.REWARD_DEAL_POPULAR, Ref: postUid,
		Action: models.POINT_ACTION_DEAL_POPULAR, Point: policy.DealRewardPoint})
	if err != nil {
		log.Printf("reward: failed to reward deal %d: %v", postUid, err)
	}
	if granted {
		s.notifications.SaveOwn(writerUid, models.NOTI_DEAL_POPULAR, postUid)
		grantAchievement(s.repos.Badge, writerUid, models.BADGE_DEAL_SCOUT, "post", postUid)
		s.EvaluateAutoLevelUp(writerUid)
	}
}

// 끝난 것이 확인된 구매 정보를 먼저 알려 준 회원에게 보상한다.
func (s *NuboRewardService) OnDealEnded(boardUid, postUid uint) {
	policy := s.rewardPolicy()
	if s.repos.Activity == nil || s.repos.Deal == nil || policy.DealReportPoint < 1 {
		return
	}
	reporters, err := s.repos.Deal.FindReporters(postUid)
	if err != nil {
		log.Printf("reward: failed to load reporters of deal %d: %v", postUid, err)
		return
	}
	_, since := s.today()
	for _, userUid := range reporters {
		if _, err := s.repos.Activity.Grant(models.RewardGrant{UserUid: userUid, BoardUid: boardUid, Key: models.REWARD_DEAL_REPORT, Ref: postUid,
			Action: models.POINT_ACTION_DEAL_REPORT, Point: policy.DealReportPoint, Limit: models.MaxDealReportRewardsPerDay, Since: since}); err != nil {
			log.Printf("reward: failed to reward reporter %d: %v", userUid, err)
		}
		s.EvaluateAutoLevelUp(userUid)
	}
}

func (s *NuboRewardService) GetKeywords(userUid uint) ([]string, error) {
	return s.repos.Activity.GetKeywords(userUid)
}

func (s *NuboRewardService) SaveKeywords(userUid uint, keywords []string) ([]string, error) {
	cleaned := make([]string, 0, len(keywords))
	seen := make(map[string]bool, len(keywords))
	for _, keyword := range keywords {
		keyword = strings.Join(strings.Fields(keyword), " ")
		length := utf8.RuneCountInString(keyword)
		if length < models.MinKeywordRunes || length > models.MaxKeywordRunes {
			return cleaned, ErrKeywordInvalid
		}
		if lower := strings.ToLower(keyword); !seen[lower] {
			seen[lower] = true
			cleaned = append(cleaned, utils.Escape(keyword))
		}
	}
	if userUid < 1 || len(cleaned) > models.MaxKeywordCount {
		return cleaned, ErrKeywordInvalid
	}
	if err := s.repos.Activity.SaveKeywords(userUid, cleaned); err != nil {
		return cleaned, err
	}
	return s.repos.Activity.GetKeywords(userUid)
}

// 새 글에 관심 키워드가 들어 있으면 그 글을 읽을 수 있는 회원에게만 알린다.
func (s *NuboRewardService) notifyKeywords(writerUid, postUid uint) {
	if s.repos.Activity == nil {
		return
	}
	_, since := s.today()
	boardUid, targets, err := s.repos.Activity.FindKeywordTargets(postUid, writerUid, since)
	if err != nil {
		log.Printf("reward: failed to match keywords of post %d: %v", postUid, err)
		return
	}
	for _, target := range targets {
		if checkPostAccess(s.repos, boardUid, postUid, target.UserUid) == nil {
			s.notifications.Save(models.InsertNotificationParam{
				ActionUserUid: writerUid, TargetUserUid: target.UserUid, NotiType: models.NOTI_KEYWORD, PostUid: postUid,
			}, true)
		}
	}
}
