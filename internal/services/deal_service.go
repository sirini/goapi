package services

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrLinkPreviewLimit = errors.New("too many page lookups in a short time")
	ErrOwnDealReport    = errors.New("you can close your own deal instead of reporting it")
	ErrDealReportDenied = errors.New("this account cannot report an ended deal yet")
	ErrDealAlreadyEnded = errors.New("this deal has already ended")
)

type DealService interface {
	LoadPreview(ctx context.Context, userUid uint, address string) (models.LinkPreview, error)
	UpdateStatus(param models.DealStatusParam) error
	FindDuplicates(param models.DealDuplicateParam) ([]models.DealDuplicate, error)
	ReportEnded(param models.DealReportParam) (models.DealReportResult, error)
}

type NuboDealService struct {
	repos   *repositories.Repository
	limiter *utils.AttemptLimiter
	fetch   func(context.Context, string) (models.LinkPreview, error)
	// 같은 링크를 찾는 요청도 짧은 시간에 되풀이하지 못하게 한다.
	lookup        *utils.AttemptLimiter
	policy        PolicyService
	reward        RewardService
	notifications *notificationPublisher
}

func NewNuboDealService(repos *repositories.Repository) *NuboDealService {
	return &NuboDealService{repos: repos, limiter: utils.NewAttemptLimiter(20, 10*time.Minute), fetch: utils.FetchLinkPreview,
		lookup: utils.NewAttemptLimiter(60, 10*time.Minute)}
}

// 글을 쓸 수 있는 회원이 입력한 주소 하나만 읽는다. 결과는 저장하지 않는다.
func (s *NuboDealService) LoadPreview(ctx context.Context, userUid uint, address string) (models.LinkPreview, error) {
	if userUid < 1 || !s.repos.Auth.CheckPermissionForAction(userUid, models.USER_ACTION_WRITE_POST) {
		return models.LinkPreview{}, fmt.Errorf("you have no permission to write a new post")
	}
	if !s.limiter.Reserve(strconv.FormatUint(uint64(userUid), 10), time.Now()) {
		return models.LinkPreview{}, ErrLinkPreviewLimit
	}
	return s.fetch(ctx, address)
}

// 품절이나 조기 종료를 표시한다. 종료일이 지난 글은 따로 처리하지 않아도 종료로 보인다.
func (s *NuboDealService) UpdateStatus(param models.DealStatusParam) error {
	if s.repos.Board.GetBoardConfig(param.BoardUid).Type != models.BOARD_DEAL ||
		!s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	if !s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid) &&
		!s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid) {
		return fmt.Errorf("only the author or board administrator can change this deal")
	}
	if err := s.repos.Deal.SetClosed(param.PostUid, param.Closed); err != nil {
		return err
	}
	// 작성자가 끝났다고 확인하면 먼저 알려 준 회원에게 보상하고, 다시 열면 그동안의 제보는 더 세지 않는다.
	if !param.Closed {
		return s.repos.Deal.DismissReports(param.PostUid)
	}
	if s.reward != nil {
		s.reward.OnDealEnded(param.BoardUid, param.PostUid)
	}
	return nil
}

// 회원이 품절이나 종료를 알린다. 정한 인원이 알리면 종료로 바꾸고, 작성자는 언제든 다시 열 수 있다.
func (s *NuboDealService) ReportEnded(param models.DealReportParam) (models.DealReportResult, error) {
	result := models.DealReportResult{}
	if s.repos.Board.GetBoardConfig(param.BoardUid).Type != models.BOARD_DEAL ||
		!s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return result, fmt.Errorf("post does not belong to this board")
	}
	if err := checkPostAccess(s.repos, param.BoardUid, param.PostUid, param.UserUid); err != nil {
		return result, err
	}
	if s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid) {
		return result, ErrOwnDealReport
	}
	signup, err := s.repos.Moderation.GetSignup(param.UserUid)
	if err != nil || signup+oneDayMillis > uint64(time.Now().UnixMilli()) ||
		!s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT) {
		return result, ErrDealReportDenied
	}
	deals, err := s.repos.Deal.GetDeals([]uint{param.PostUid})
	if err != nil {
		return result, err
	}
	deal, ok := deals[param.PostUid]
	if !ok || deal.Ended {
		return result, ErrDealAlreadyEnded
	}
	added, err := s.repos.Deal.InsertReport(param.PostUid, param.UserUid)
	if err != nil {
		return result, err
	}
	reporters, err := s.repos.Deal.FindReporters(param.PostUid)
	if err != nil {
		return result, err
	}
	result.Reports = uint(len(reporters))
	if !added {
		return result, nil
	}
	policy, err := s.policy.GetPolicy()
	if err != nil {
		return result, err
	}
	writerUid := s.repos.Comment.GetPostWriterUid(param.PostUid)
	if policy.DealReportCount > 0 && len(reporters) >= policy.DealReportCount {
		if err := s.repos.Deal.SetClosed(param.PostUid, true); err != nil {
			return result, err
		}
		result.Closed = true
		s.reward.OnDealEnded(param.BoardUid, param.PostUid)
		s.notifications.SaveOwn(writerUid, models.NOTI_DEAL_CLOSED, param.PostUid)
	} else if len(reporters) == 1 {
		s.notifications.Save(models.InsertNotificationParam{
			ActionUserUid: param.UserUid, TargetUserUid: writerUid, NotiType: models.NOTI_DEAL_REPORT, PostUid: param.PostUid,
		}, true)
	}
	return result, nil
}

// 최근 석 달 안에 같은 상품 링크로 올라온 글을 찾는다. 등록을 막지 않고 알려 주기만 한다.
func (s *NuboDealService) FindDuplicates(param models.DealDuplicateParam) ([]models.DealDuplicate, error) {
	result := make([]models.DealDuplicate, 0)
	if param.UserUid < 1 || !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST) {
		return result, fmt.Errorf("you have no permission to write a new post")
	}
	if !s.lookup.Reserve(strconv.FormatUint(uint64(param.UserUid), 10), time.Now()) {
		return result, ErrLinkPreviewLimit
	}
	found, err := s.repos.Deal.FindByLink(param.Url, param.PostUid, uint64(time.Now().UnixMilli())-90*oneDayMillis)
	if err != nil {
		return result, err
	}
	for _, item := range found {
		if len(result) < 3 && checkPostAccess(s.repos, item.BoardUid, item.PostUid, param.UserUid) == nil {
			result = append(result, item)
		}
	}
	return result, nil
}

// 고치기 전의 글자. 읽지 못하면 새로 쓴 것으로 보고 검사한다.
func storedText(repos *repositories.Repository, table models.Table, uid uint) string {
	if repos.Deal == nil {
		return ""
	}
	text, err := repos.Deal.GetStoredText(table, uid)
	if err != nil {
		return ""
	}
	return text
}

// 제휴 링크가 아니던 구매 글을 이번에 제휴 링크로 바꾸는지 확인한다.
func (s *NuboBoardService) isNewAffiliate(param models.EditorModifyParam) bool {
	if param.Deal == nil || !param.Deal.Affiliate {
		return false
	}
	deals, err := s.repos.Deal.GetDeals([]uint{param.PostUid})
	return err != nil || !deals[param.PostUid].Affiliate || deals[param.PostUid].Url != param.Deal.Url
}

// 금지어 검사와 신규 회원 링크 제한은 구매 정보에 적은 글자와 주소에도 적용한다.
func submissionText(param models.EditorWriteParam) (string, string) {
	if param.Deal == nil {
		return param.Title, param.Content
	}
	deal := param.Deal
	return strings.Join([]string{param.Title, deal.Shop, deal.Coupon, deal.PreviewTitle, deal.PreviewDescription}, "\n"),
		strings.Join([]string{param.Content, deal.Url, deal.OfficialUrl}, "\n")
}

// 구매 정보 게시판의 목록에 가격과 링크를 붙인다. 본문을 읽을 수 없는 글은 비워 둔다.
func (s *NuboBoardService) attachDeals(boardType models.Board, userUid uint, isAdmin bool, canReadBody bool, lists ...[]models.BoardListItem) error {
	if boardType != models.BOARD_DEAL || s.repos.Deal == nil {
		return nil
	}
	uids := make([]uint, 0)
	for _, items := range lists {
		for _, item := range items {
			uids = append(uids, item.Uid)
		}
	}
	deals, err := s.repos.Deal.GetDeals(uids)
	if err != nil {
		return err
	}
	if err := s.repos.Deal.MarkReported(userUid, deals); err != nil {
		return err
	}
	for _, items := range lists {
		for i := range items {
			isWriter := userUid > 0 && items[i].Writer.UserUid == userUid
			if deal, ok := deals[items[i].Uid]; ok && canReadSecret(items[i], userUid, isAdmin) && (canReadBody || isAdmin || isWriter) {
				items[i].Deal = &deal
			}
		}
	}
	return nil
}

// 여러 게시판의 글이 섞인 목록에 거래 정보와 구매 정보를 붙인다.
func attachPurchaseInfo(repos *repositories.Repository, items []models.BoardHomePostItem, readable map[uint]bool) {
	trades, deals := make([]uint, 0), make([]uint, 0)
	for _, item := range items {
		if !readable[item.Uid] {
			continue
		}
		switch item.Type {
		case models.BOARD_TRADE:
			trades = append(trades, item.Uid)
		case models.BOARD_DEAL:
			deals = append(deals, item.Uid)
		}
	}
	var tradeByPost map[uint]models.TradeResult
	var dealByPost map[uint]models.DealResult
	if len(trades) > 0 && repos.Trade != nil {
		tradeByPost, _ = repos.Trade.GetTradeItems(trades)
	}
	if len(deals) > 0 && repos.Deal != nil {
		dealByPost, _ = repos.Deal.GetDeals(deals)
	}
	for i := range items {
		if trade, ok := tradeByPost[items[i].Uid]; ok {
			items[i].Trade = &trade
		}
		if deal, ok := dealByPost[items[i].Uid]; ok {
			items[i].Deal = &deal
		}
	}
}
