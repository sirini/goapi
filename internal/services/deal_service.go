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

var ErrLinkPreviewLimit = errors.New("too many page lookups in a short time")

type DealService interface {
	LoadPreview(ctx context.Context, userUid uint, address string) (models.LinkPreview, error)
	UpdateStatus(param models.DealStatusParam) error
}

type NuboDealService struct {
	repos   *repositories.Repository
	limiter *utils.AttemptLimiter
	fetch   func(context.Context, string) (models.LinkPreview, error)
}

func NewNuboDealService(repos *repositories.Repository) *NuboDealService {
	return &NuboDealService{repos: repos, limiter: utils.NewAttemptLimiter(20, 10*time.Minute), fetch: utils.FetchLinkPreview}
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
	return s.repos.Deal.SetClosed(param.PostUid, param.Closed)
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
