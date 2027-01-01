package services

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/linkurl"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	settingSiteTitle          = "site.title"
	settingSiteDescription    = "site.description"
	settingForbiddenWords     = "community.forbidden_words"
	settingForbiddenNames     = "community.forbidden_names"
	settingNameChangeDays     = "community.name_change_days"
	settingPostCooldownSec    = "community.post_cooldown_sec"
	settingCommentCooldownSec = "community.comment_cooldown_sec"
	settingNewMemberDays      = "community.new_member_days"
	settingNewMemberLinks     = "community.new_member_max_links"
	settingNewMemberPartners  = "community.new_member_chat_partners"
	settingNewMemberTrades    = "community.new_member_trade_posts"
	settingModerationContact  = "community.moderation_contact"
	settingAffiliateMinLevel  = "community.affiliate_min_level"
	settingCheckinPoint       = "reward.checkin_point"
	settingStreakBonusPoint   = "reward.streak_bonus_point"
	settingMissionPoint       = "reward.mission_point"
	settingDealRewardCount    = "reward.deal_popular_count"
	settingDealRewardPoint    = "reward.deal_popular_point"
	settingDealReportCount    = "community.deal_report_count"
	settingDealReportPoint    = "reward.deal_report_point"
	settingStickerMinLevel    = "community.sticker_min_level"
	settingStickerPrice       = "reward.sticker_price"
	settingStickerCreator     = "reward.sticker_creator_point"
	settingSpotlightMinLevel  = "community.spotlight_min_level"

	// 사람이 직접 보내는 속도보다 넉넉한 쪽지 한도. 같은 글을 뿌리는 자동 발송만 걸러낸다.
	chatFloodMax    = 20
	chatFloodWindow = time.Minute

	oneDayMillis = uint64(24 * 60 * 60 * 1000)
)

var (
	ErrForbiddenWordDetected = errors.New("content contains a forbidden word")
	ErrForbiddenName         = errors.New("this name cannot be used")
	ErrFloodCooldownActive   = errors.New("please wait a moment before posting again")
	ErrChatFlood             = errors.New("too many messages in a short time")
	ErrNewMemberLinks        = errors.New("new members cannot add this many external links")
	ErrNewMemberChat         = errors.New("new members cannot start more conversations today")
	ErrNewMemberTrade        = errors.New("new members cannot add more listings today")
	ErrAffiliateLevel        = errors.New("affiliate links require a higher level")

	externalLinkPattern = regexp.MustCompile(`(?i)(?:https?:)?//[^\s"'<>()]+|\bwww\.[^\s"'<>()]+`)
)

type PolicyService interface {
	CheckName(name string) error
	CheckRename(name string, previous string, renamed uint64) error
	GetPolicy() (models.CommunityPolicy, error)
	UpdatePolicy(param models.CommunityPolicyParam) (models.CommunityPolicy, error)
	CheckPostSubmission(userUid uint, userLevel int, title, content string) error
	CheckPostModification(userUid uint, userLevel int, title, content string) error
	CheckCommentSubmission(userUid uint, userLevel int, content string) error
	CheckCommentModification(userUid uint, userLevel int, content string) error
	CheckChatSubmission(userUid uint, targetUserUid uint, userLevel int, message string) error
	CheckTradeSubmission(userUid uint, userLevel int) error
	CheckAffiliateLinks(userLevel int, marked bool, previous string, texts ...string) error
}

type NuboPolicyService struct {
	repos         *repositories.Repository
	mu            sync.Mutex
	lastPostAt    map[uint]time.Time
	lastCommentAt map[uint]time.Time
	chatLimiter   *utils.AttemptLimiter
	nowFn         func() time.Time
}

func NewNuboPolicyService(repos *repositories.Repository) *NuboPolicyService {
	return &NuboPolicyService{
		repos:         repos,
		lastPostAt:    make(map[uint]time.Time),
		lastCommentAt: make(map[uint]time.Time),
		chatLimiter:   utils.NewAttemptLimiter(chatFloodMax, chatFloodWindow),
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
		NewMemberPolicy: models.NewMemberPolicy{
			NewMemberMaxLinks: 1, NewMemberChatPartners: 5, NewMemberTradePosts: 3,
		},
		RewardPolicy: defaultRewardPolicy,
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
	for key, spec := range numberSettings(&policy) {
		if parsed, err := strconv.Atoi(strings.TrimSpace(values[key])); err == nil && parsed >= 0 && parsed <= spec.max {
			*spec.value = parsed
		}
	}
	policy.ModerationContact = strings.TrimSpace(values[settingModerationContact])
	policy.ForbiddenNames = strings.TrimSpace(values[settingForbiddenNames])
	return policy, nil
}

type numberSetting struct {
	value *int
	max   int
}

// 나중에 추가한 숫자 설정. 이 값을 모르는 이전 관리 화면이 저장해도 그대로 남는다.
func numberSettings(policy *models.CommunityPolicy) map[string]numberSetting {
	return map[string]numberSetting{
		settingNameChangeDays:    {&policy.NameChangeDays, 365},
		settingNewMemberDays:     {&policy.NewMemberDays, 365},
		settingNewMemberLinks:    {&policy.NewMemberMaxLinks, 100},
		settingNewMemberPartners: {&policy.NewMemberChatPartners, 1000},
		settingNewMemberTrades:   {&policy.NewMemberTradePosts, 1000},
		settingAffiliateMinLevel: {&policy.AffiliateMinLevel, 9},
		settingCheckinPoint:      {&policy.CheckinPoint, 1000},
		settingStreakBonusPoint:  {&policy.StreakBonusPoint, 1000},
		settingMissionPoint:      {&policy.MissionPoint, 1000},
		settingDealRewardCount:   {&policy.DealRewardCount, 1000},
		settingDealRewardPoint:   {&policy.DealRewardPoint, 1000},
		settingDealReportCount:   {&policy.DealReportCount, 100},
		settingDealReportPoint:   {&policy.DealReportPoint, 1000},
		settingStickerMinLevel:   {&policy.StickerMinLevel, 9},
		settingStickerPrice:      {&policy.StickerPrice, 1000},
		settingStickerCreator:    {&policy.StickerCreatorPoint, 1000},
		settingSpotlightMinLevel: {&policy.SpotlightMinLevel, 9},
	}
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

func (s *NuboPolicyService) UpdatePolicy(param models.CommunityPolicyParam) (models.CommunityPolicy, error) {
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
	limits := models.CommunityPolicy{}
	provided := map[string]*int{
		settingNameChangeDays:    param.NameChangeDays,
		settingNewMemberDays:     param.NewMemberDays,
		settingNewMemberLinks:    param.NewMemberMaxLinks,
		settingNewMemberPartners: param.NewMemberChatPartners,
		settingNewMemberTrades:   param.NewMemberTradePosts,
		settingAffiliateMinLevel: param.AffiliateMinLevel,
		settingCheckinPoint:      param.CheckinPoint,
		settingStreakBonusPoint:  param.StreakBonusPoint,
		settingMissionPoint:      param.MissionPoint,
		settingDealRewardCount:   param.DealRewardCount,
		settingDealRewardPoint:   param.DealRewardPoint,
		settingDealReportCount:   param.DealReportCount,
		settingDealReportPoint:   param.DealReportPoint,
		settingStickerMinLevel:   param.StickerMinLevel,
		settingStickerPrice:      param.StickerPrice,
		settingStickerCreator:    param.StickerCreatorPoint,
		settingSpotlightMinLevel: param.SpotlightMinLevel,
	}
	for key, spec := range numberSettings(&limits) {
		value := provided[key]
		if value == nil {
			continue
		}
		if *value < 0 || *value > spec.max {
			return models.CommunityPolicy{}, fmt.Errorf("policy value must be between 0 and %d", spec.max)
		}
		updates[key] = strconv.Itoa(*value)
	}
	if param.ModerationContact != nil {
		updates[settingModerationContact] = utils.CutString(strings.TrimSpace(*param.ModerationContact), 200)
	}
	if param.ForbiddenNames != nil {
		updates[settingForbiddenNames] = strings.TrimSpace(*param.ForbiddenNames)
	}
	if err := s.repos.SiteSetting.SetMany(updates); err != nil {
		return models.CommunityPolicy{}, err
	}
	return s.GetPolicy()
}

// 띄어쓰기나 기호를 섞어 피하지 못하도록 글자와 숫자만 견준다. "운영자"를 정하면 "운.영 자"와 "운영자입니다"도 쓸 수 없다.
func (s *NuboPolicyService) CheckName(name string) error {
	if s == nil {
		return nil
	}
	policy, err := s.GetPolicy()
	if err != nil {
		return nil
	}
	name = utils.Purify(utils.Unescape(name))
	for _, word := range strings.FieldsFunc(policy.ForbiddenNames, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		if word = utils.Purify(word); word != "" && strings.Contains(name, word) {
			return ErrForbiddenName
		}
	}
	return nil
}

// 이름이 그대로면 나중에 정한 규칙에 걸려도 나머지 정보를 고칠 수 있다. 한 번도 바꾸지 않은 회원은 기다리지 않는다.
func (s *NuboPolicyService) CheckRename(name string, previous string, renamed uint64) error {
	if s == nil || name == previous {
		return nil
	}
	if err := s.CheckName(name); err != nil {
		return err
	}
	policy, err := s.GetPolicy()
	if err != nil || policy.NameChangeDays < 1 || renamed == 0 {
		return nil
	}
	now, next := uint64(s.nowFn().UnixMilli()), renamed+uint64(policy.NameChangeDays)*oneDayMillis
	if now >= next {
		return nil
	}
	return fmt.Errorf("the name can be changed again in %d days", (next-now+oneDayMillis-1)/oneDayMillis)
}

var defaultRewardPolicy = models.RewardPolicy{
	AffiliateMinLevel: 3, CheckinPoint: 5, StreakBonusPoint: 20, MissionPoint: 5,
	DealRewardCount: 3, DealRewardPoint: 30, DealReportCount: 3, DealReportPoint: 3,
	StickerMinLevel: 2, StickerPrice: 50, StickerCreatorPoint: 20, SpotlightMinLevel: 5,
}

func affiliateLinks(text string) map[string]bool {
	found := make(map[string]bool)
	for _, link := range externalLinkPattern.FindAllString(utils.Unescape(text), -1) {
		if strings.HasPrefix(strings.ToLower(link), "www.") {
			link = "//" + link
		}
		if linkurl.IsAffiliate(link) {
			found[link] = true
		}
	}
	return found
}

// 제휴 링크는 정한 레벨부터 올릴 수 있다. marked는 작성자가 이번에 제휴 링크라고 새로 표시했다는 뜻이다.
// 이미 올라가 있던 링크는 막지 않으므로, 기준을 올려도 예전 글을 고칠 수 있다.
func (s *NuboPolicyService) CheckAffiliateLinks(userLevel int, marked bool, previous string, texts ...string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.GetPolicy()
	if err != nil || userLevel >= policy.AffiliateMinLevel {
		return nil
	}
	if marked {
		return ErrAffiliateLevel
	}
	known := affiliateLinks(previous)
	for link := range affiliateLinks(strings.Join(texts, "\n")) {
		if !known[link] {
			return ErrAffiliateLevel
		}
	}
	return nil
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

// 외부 주소의 가짓수를 센다. 같은 주소를 글자와 링크로 함께 적은 것은 하나로 보고, 우리 사이트 주소는 세지 않는다.
func countExternalLinks(texts ...string) int {
	site := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(siteURL()), "https:"), "http:")
	found := make(map[string]struct{})
	for _, text := range texts {
		for _, link := range externalLinkPattern.FindAllString(utils.Unescape(text), -1) {
			link = strings.ToLower(link)
			link = strings.TrimPrefix(strings.TrimPrefix(link, "https:"), "http:")
			if site != "" && (link == site || strings.HasPrefix(link, site+"/") || strings.HasPrefix(link, site+"?")) {
				continue
			}
			link = strings.TrimRight(strings.TrimPrefix(link, "//"), "/.,!?")
			if link != "" {
				found[link] = struct{}{}
			}
		}
	}
	return len(found)
}

// 신규 회원 제한 대상인지 확인한다. 가입 시각을 알 수 없는 계정은 기존 회원으로 본다.
func (s *NuboPolicyService) isNewMember(policy models.CommunityPolicy, userUid uint) bool {
	if policy.NewMemberDays < 1 || userUid < 1 || s.repos.Moderation == nil {
		return false
	}
	signup, err := s.repos.Moderation.GetSignup(userUid)
	return err == nil && signup > 0 && signup+uint64(policy.NewMemberDays)*oneDayMillis > uint64(s.nowFn().UnixMilli())
}

func (s *NuboPolicyService) checkText(userUid uint, maxRunes int, title, content string) (models.CommunityPolicy, error) {
	policy, err := s.GetPolicy()
	if err != nil {
		return policy, nil
	}
	if containsForbiddenWord(policy.ForbiddenWords, title, utils.StripHTMLForAI(content, maxRunes)) {
		return policy, ErrForbiddenWordDetected
	}
	if s.isNewMember(policy, userUid) && countExternalLinks(title, content) > policy.NewMemberMaxLinks {
		return policy, ErrNewMemberLinks
	}
	return policy, nil
}

func (s *NuboPolicyService) checkCooldown(last map[uint]time.Time, userUid uint, seconds int) error {
	if seconds < 1 || userUid < 1 {
		return nil
	}
	now := s.nowFn()
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := last[userUid]; ok && now.Sub(prev) < time.Duration(seconds)*time.Second {
		return ErrFloodCooldownActive
	}
	last[userUid] = now
	return nil
}

func (s *NuboPolicyService) CheckPostSubmission(userUid uint, userLevel int, title, content string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.checkText(userUid, 0, title, content)
	if err != nil {
		return err
	}
	return s.checkCooldown(s.lastPostAt, userUid, policy.PostCooldownSec)
}

// 수정에는 도배 대기 시간을 적용하지 않는다. 나중에 금지어나 링크를 넣는 우회만 막는다.
func (s *NuboPolicyService) CheckPostModification(userUid uint, userLevel int, title, content string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	_, err := s.checkText(userUid, 0, title, content)
	return err
}

func (s *NuboPolicyService) CheckCommentSubmission(userUid uint, userLevel int, content string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.checkText(userUid, 0, "", content)
	if err != nil {
		return err
	}
	return s.checkCooldown(s.lastCommentAt, userUid, policy.CommentCooldownSec)
}

func (s *NuboPolicyService) CheckCommentModification(userUid uint, userLevel int, content string) error {
	return s.CheckPostModification(userUid, userLevel, "", content)
}

func (s *NuboPolicyService) CheckChatSubmission(userUid uint, targetUserUid uint, userLevel int, message string) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.checkText(userUid, 0, "", utils.Escape(message))
	if err != nil {
		return err
	}
	if s.isNewMember(policy, userUid) {
		known, err := s.repos.Moderation.HasChatHistory(userUid, targetUserUid)
		if err != nil {
			return err
		}
		if !known {
			started, err := s.repos.Moderation.CountRecentChatPartners(userUid, uint64(s.nowFn().UnixMilli())-oneDayMillis)
			if err != nil {
				return err
			}
			if started >= uint(policy.NewMemberChatPartners) {
				return ErrNewMemberChat
			}
		}
	}
	if !s.chatLimiter.Reserve(strconv.FormatUint(uint64(userUid), 10), s.nowFn()) {
		return ErrChatFlood
	}
	return nil
}

func (s *NuboPolicyService) CheckTradeSubmission(userUid uint, userLevel int) error {
	if s == nil || userLevel >= 9 {
		return nil
	}
	policy, err := s.GetPolicy()
	if err != nil || !s.isNewMember(policy, userUid) {
		return nil
	}
	count, err := s.repos.Moderation.CountRecentTradePosts(userUid, uint64(s.nowFn().UnixMilli())-oneDayMillis)
	if err != nil {
		return err
	}
	if count >= uint(policy.NewMemberTradePosts) {
		return ErrNewMemberTrade
	}
	return nil
}
