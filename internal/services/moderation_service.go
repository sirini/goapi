package services

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	reportLimit        = 30
	reportLimitWindow  = time.Hour
	reportSnapshotSize = 4000
	reportDetailSize   = 500
	moderationHistory  = 50
	maxSanctionDays    = 3650
)

var (
	ErrReportNotAllowed = errors.New("you have no permission to report")
	ErrReportTarget     = errors.New("the reported content is not available")
	ErrReportLimit      = errors.New("too many reports in a short time")
	ErrReportReason     = errors.New("please describe the reason for the report")
)

type ModerationService interface {
	CreateSanctions(param models.SanctionCreateParam) error
	GetMyRestrictions(userUid uint) (models.MyRestrictionResult, error)
	GetUserModeration(userUid uint) (models.UserModerationResult, error)
	ReportContent(param models.ContentReportParam) error
	RevokeSanction(sanctionUid uint, adminUid uint) error
	SanctionedUser(sanctionUid uint) (uint, error)
}

type NuboModerationService struct {
	repos   *repositories.Repository
	policy  PolicyService
	limiter *utils.AttemptLimiter
}

func NewNuboModerationService(repos *repositories.Repository, policy PolicyService) *NuboModerationService {
	return &NuboModerationService{repos: repos, policy: policy, limiter: utils.NewAttemptLimiter(reportLimit, reportLimitWindow)}
}

// 글·댓글·쪽지·회원을 신고한다. 신고자가 볼 수 없는 내용은 신고 여부로도 존재를 알려주지 않는다.
func (s *NuboModerationService) ReportContent(param models.ContentReportParam) error {
	if param.ActionUserUid < 1 || !s.repos.Auth.CheckPermissionForAction(param.ActionUserUid, models.USER_ACTION_SEND_REPORT) {
		return ErrReportNotAllowed
	}
	detail := utils.CutString(strings.TrimSpace(param.Content), reportDetailSize)
	if !param.TargetType.Valid() || !param.Reason.Valid() ||
		(param.Reason == models.REPORT_REASON_OTHER && utf8.RuneCountInString(detail) < 2) {
		return ErrReportReason
	}
	target, err := s.repos.Moderation.FindReportTarget(param.TargetType, param.TargetUid)
	if err != nil {
		return err
	}
	if !target.Exists || target.OwnerUid == param.ActionUserUid {
		return ErrReportTarget
	}
	switch param.TargetType {
	case models.REPORT_TARGET_USER:
		if s.repos.Auth.FindMyInfoByUid(target.OwnerUid).Uid != target.OwnerUid {
			return ErrReportTarget
		}
	case models.REPORT_TARGET_POST, models.REPORT_TARGET_COMMENT:
		if checkPostAccess(s.repos, target.BoardUid, target.PostUid, param.ActionUserUid) != nil {
			return ErrReportTarget
		}
	case models.REPORT_TARGET_CHAT:
		if target.ReceiverUid != param.ActionUserUid {
			return ErrReportTarget
		}
	}
	if !s.limiter.Reserve(strconv.FormatUint(uint64(param.ActionUserUid), 10), time.Now()) {
		return ErrReportLimit
	}
	param.Content = utils.CutString(utils.Escape(detail), 1000)
	target.Content = utils.StripHTMLForAI(target.Content, reportSnapshotSize)
	_, err = s.repos.Moderation.InsertContentReport(param, target)
	return err
}

// 본인에게 적용 중인 제한과 문의처. 관리자가 권한 설정에서 끈 항목은 기한 없는 제한으로 보여준다.
func (s *NuboModerationService) GetMyRestrictions(userUid uint) (models.MyRestrictionResult, error) {
	result := models.MyRestrictionResult{Items: make([]models.MyRestriction, 0)}
	sanctions, err := s.repos.Moderation.FindActiveSanctions(userUid, uint64(time.Now().UnixMilli()))
	if err != nil {
		return result, err
	}
	for _, sanction := range sanctions {
		result.Items = append(result.Items, models.MyRestriction{
			Scope: sanction.Scope, Reason: sanction.Reason, Started: sanction.Started, Ends: sanction.Ends,
		})
	}
	permission := s.repos.User.LoadUserPermission(userUid)
	for scope, allowed := range map[models.SanctionScope]bool{
		models.SANCTION_POST: permission.WritePost, models.SANCTION_COMMENT: permission.WriteComment,
		models.SANCTION_CHAT: permission.SendChatMessage,
	} {
		if !allowed {
			result.Items = append(result.Items, models.MyRestriction{Scope: scope})
		}
	}
	slices.SortStableFunc(result.Items, func(a, b models.MyRestriction) int { return int(a.Scope) - int(b.Scope) })
	if len(result.Items) > 0 && s.policy != nil {
		if policy, err := s.policy.GetPolicy(); err == nil {
			result.Contact = policy.ModerationContact
		}
	}
	return result, nil
}

func (s *NuboModerationService) GetUserModeration(userUid uint) (models.UserModerationResult, error) {
	result := models.UserModerationResult{}
	if userUid < 1 {
		return result, fmt.Errorf("invalid user")
	}
	reports, err := s.repos.Moderation.FindReportsAboutUser(userUid, moderationHistory)
	if err != nil {
		return result, err
	}
	sanctions, err := s.repos.Moderation.FindSanctionHistory(userUid, moderationHistory)
	if err != nil {
		return result, err
	}
	return models.UserModerationResult{Reports: reports, Sanctions: sanctions}, nil
}

// 이용 제한을 등록하고 대상 회원에게 사유와 기한을 쪽지로 알린다.
func (s *NuboModerationService) CreateSanctions(param models.SanctionCreateParam) error {
	param.Reason = strings.TrimSpace(param.Reason)
	if param.UserUid < 1 || param.UserUid == superAdminUid || param.UserUid == param.AdminUid {
		return fmt.Errorf("invalid restriction target")
	}
	if len(param.Scopes) < 1 || param.Days > maxSanctionDays || utf8.RuneCountInString(param.Reason) < 2 {
		return fmt.Errorf("restriction scope, period and reason are required")
	}
	slices.Sort(param.Scopes)
	param.Scopes = slices.Compact(param.Scopes)
	labels := make([]string, 0, len(param.Scopes))
	for _, scope := range param.Scopes {
		if !scope.Valid() {
			return fmt.Errorf("invalid restriction scope")
		}
		labels = append(labels, []string{"글쓰기", "댓글", "쪽지", "거래"}[scope])
	}
	if s.repos.Auth.FindMyInfoByUid(param.UserUid).Uid != param.UserUid {
		return fmt.Errorf("user not found")
	}
	if s.repos.Anonymous != nil {
		if shared, err := s.repos.Anonymous.IsSharedWriter(param.UserUid); err != nil || shared {
			return errors.Join(ErrAnonymousWriter, err)
		}
	}
	param.Reason = utils.CutString(utils.Escape(utils.CutString(param.Reason, 300)), 500)
	now := time.Now()
	if err := s.repos.Moderation.InsertSanctions(param, uint64(now.UnixMilli())); err != nil {
		return err
	}
	period := "별도 안내 시까지"
	if param.Days > 0 {
		period = now.AddDate(0, 0, int(param.Days)).Format("2006-01-02 15:04") + "까지"
	}
	message := fmt.Sprintf("[이용 제한 안내]\n범위: %s\n기간: %s\n사유: %s", strings.Join(labels, ", "), period, param.Reason)
	if s.repos.Chat.InsertNewChat(param.AdminUid, param.UserUid, message, 0) > 0 {
		s.repos.Noti.InsertNotification(models.InsertNotificationParam{
			ActionUserUid: param.AdminUid, TargetUserUid: param.UserUid, NotiType: models.NOTI_CHAT_MESSAGE,
		})
	}
	return nil
}

func (s *NuboModerationService) RevokeSanction(sanctionUid uint, adminUid uint) error {
	return s.repos.Moderation.RevokeSanction(sanctionUid, adminUid, uint64(time.Now().UnixMilli()))
}

// 이 이용 제한을 받은 회원
func (s *NuboModerationService) SanctionedUser(sanctionUid uint) (uint, error) {
	return s.repos.Moderation.SanctionedUser(sanctionUid)
}

// 거래 이용이 제한된 회원인지 확인한다. 이미 올린 판매글의 상태 변경은 막지 않는다.
func checkTradeRestriction(repos *repositories.Repository, userUid uint) error {
	sanctions, err := repos.Moderation.FindActiveSanctions(userUid, uint64(time.Now().UnixMilli()))
	if err != nil {
		return err
	}
	for _, sanction := range sanctions {
		if sanction.Scope == models.SANCTION_TRADE {
			return fmt.Errorf("you have no permission to trade")
		}
	}
	return nil
}
