package services

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	tradePartnerLimit = 50
	tradeHistoryLimit = 100
	tradeWatcherLimit = 500
	tradeReviewLimit  = 50
)

var (
	ErrTradeNotAllowed   = errors.New("only the people in this trade can do this")
	ErrTradeReviewClosed = errors.New("the review period for this trade is over")
)

func (s *NuboTradeService) requireTradePost(param models.TradePostParam) error {
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return err
	}
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	return nil
}

// 관심 거래에 넣거나 뺀다. 볼 수 없는 글은 넣을 수 없고, 빼는 것은 언제나 할 수 있다.
func (s *NuboTradeService) SetWatch(param models.TradeWatchParam) (models.TradeWatchState, error) {
	if param.UserUid < 1 {
		return models.TradeWatchState{}, ErrTradeNotAllowed
	}
	if param.Watching {
		if err := s.requireTradePost(param.TradePostParam); err != nil {
			return models.TradeWatchState{}, err
		}
		if err := checkPostAccess(s.repos, param.BoardUid, param.PostUid, param.UserUid); err != nil {
			return models.TradeWatchState{}, err
		}
		if s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid) {
			return models.TradeWatchState{}, fmt.Errorf("you cannot watch your own listing")
		}
	}
	if err := s.repos.Trade.SetWatch(param.PostUid, param.UserUid, param.Watching); err != nil {
		return models.TradeWatchState{}, err
	}
	return s.repos.Trade.GetWatch(param.PostUid, param.UserUid)
}

func (s *NuboTradeService) notifyWatchers(postUid uint, actionUserUid uint, kind models.Noti) {
	watchers, err := s.repos.Trade.FindWatchers(postUid, tradeWatcherLimit)
	if err != nil {
		return
	}
	for _, watcher := range watchers {
		s.notifications.Save(models.InsertNotificationParam{
			ActionUserUid: actionUserUid, TargetUserUid: watcher, NotiType: kind, PostUid: postUid,
		}, false)
	}
}

// 판매자가 구매자로 고를 수 있는, 쪽지로 문의한 회원들
func (s *NuboTradeService) GetPartners(param models.TradePostParam) ([]models.TradePartner, error) {
	if err := s.requireTradePost(param); err != nil {
		return nil, err
	}
	if !s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid) {
		return nil, ErrTradeNotAllowed
	}
	return s.repos.Trade.FindPartners(param.PostUid, param.UserUid, tradePartnerLimit)
}

// 판매자가 구매자를 고른다. 연락한 적 없는 회원을 임의로 골라 거래 기록을 만들 수는 없다.
func (s *NuboTradeService) RequestContract(param models.TradeContractParam) error {
	partners, err := s.GetPartners(param.TradePostParam)
	if err != nil {
		return err
	}
	if err := checkTradeRestriction(s.repos, param.UserUid); err != nil {
		return err
	}
	trade, err := s.repos.Trade.GetTradeItem(param.PostUid)
	if err != nil {
		return err
	}
	if trade.Status == models.TRADE_WITHDRAWN {
		return fmt.Errorf("this listing has been withdrawn")
	}
	for _, partner := range partners {
		if partner.User.UserUid != param.BuyerUid {
			continue
		}
		if err := s.repos.Trade.InsertContract(param.PostUid, param.UserUid, param.BuyerUid); err != nil {
			return err
		}
		s.notifications.Save(models.InsertNotificationParam{
			ActionUserUid: param.UserUid, TargetUserUid: param.BuyerUid, NotiType: models.NOTI_TRADE_REQUEST, PostUid: param.PostUid,
		}, false)
		return nil
	}
	return fmt.Errorf("select a member who has messaged you")
}

// 구매자는 확인하거나 거절하고, 판매자는 구매자가 확인하기 전까지 취소할 수 있다.
func (s *NuboTradeService) ReplyContract(param models.TradeContractReplyParam) error {
	contract, err := s.repos.Trade.FindContract("uid", param.ContractUid)
	if err != nil {
		return err
	}
	isBuyer := param.UserUid > 0 && contract.BuyerUid == param.UserUid
	isSeller := param.UserUid > 0 && contract.SellerUid == param.UserUid
	if !isBuyer && !isSeller {
		return repositories.ErrTradeContractNotFound
	}
	if param.Accept && !isBuyer {
		return ErrTradeNotAllowed
	}
	if err := s.repos.Trade.FinishContract(contract, param.Accept); err != nil {
		return err
	}
	if param.Accept {
		s.notifications.Save(models.InsertNotificationParam{
			ActionUserUid: param.UserUid, TargetUserUid: contract.SellerUid, NotiType: models.NOTI_TRADE_CONFIRMED, PostUid: contract.PostUid,
		}, false)
	}
	return nil
}

// 확인된 거래에 한 번만 후기를 남긴다. 상대의 후기를 보고 맞대응하지 못하도록 서로 쓰거나 기한이 지난 뒤 함께 공개한다.
func (s *NuboTradeService) WriteReview(param models.TradeReviewParam) error {
	contract, err := s.repos.Trade.FindContract("uid", param.ContractUid)
	if err != nil {
		return err
	}
	if param.UserUid < 1 || (contract.BuyerUid != param.UserUid && contract.SellerUid != param.UserUid) {
		return repositories.ErrTradeContractNotFound
	}
	if contract.Status != models.TRADE_CONTRACT_CONFIRMED {
		return fmt.Errorf("the buyer has not confirmed this trade yet")
	}
	if contract.Confirmed+repositories.TradeReviewWindow <= uint64(time.Now().UnixMilli()) {
		return ErrTradeReviewClosed
	}
	if !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT) {
		return fmt.Errorf("you have no permission to write a review")
	}
	content := strings.TrimSpace(param.Content)
	if param.Rating < 1 || param.Rating > 3 || len([]rune(content)) > 300 {
		return fmt.Errorf("invalid review")
	}
	param.Content = utils.Escape(content)
	if s.policy != nil {
		level, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		if err := s.policy.CheckCommentModification(param.UserUid, level, param.Content); err != nil {
			return err
		}
	}
	if err := s.repos.Trade.InsertReview(contract, param); err != nil {
		return err
	}
	target := contract.SellerUid
	if param.UserUid == contract.SellerUid {
		target = contract.BuyerUid
	}
	s.notifications.Save(models.InsertNotificationParam{
		ActionUserUid: param.UserUid, TargetUserUid: target, NotiType: models.NOTI_TRADE_REVIEW, PostUid: contract.PostUid,
	}, false)
	return nil
}

func (s *NuboTradeService) GetReputation(userUid uint) (models.TradeReputation, error) {
	if userUid < 1 {
		return models.TradeReputation{}, fmt.Errorf("invalid user")
	}
	return s.repos.Trade.GetReputation(userUid, uint64(time.Now().UnixMilli()), tradeReviewLimit)
}

func (s *NuboTradeService) contractView(contract models.TradeContract, userUid uint) (models.TradeContractView, error) {
	view := models.TradeContractView{TradeContract: contract}
	partner := contract.SellerUid
	if userUid == contract.SellerUid {
		partner = contract.BuyerUid
	}
	view.Partner = s.repos.Board.GetWriterInfo(partner)
	var err error
	if view.Title, view.BoardId, err = s.repos.Trade.GetContractPost(contract.PostUid); err != nil {
		return view, err
	}
	if contract.Status != models.TRADE_CONTRACT_CONFIRMED {
		return view, nil
	}
	view.ReviewDeadline = contract.Confirmed + repositories.TradeReviewWindow
	reviews, err := s.repos.Trade.FindContractReviews(contract.Uid)
	if err != nil {
		return view, err
	}
	closed := view.ReviewDeadline <= uint64(time.Now().UnixMilli())
	for _, review := range reviews {
		if review.Writer.UserUid == userUid {
			view.MyReview = &review
		} else if closed || len(reviews) > 1 {
			view.PartnerReview = &review
		}
	}
	view.CanReview = !closed && view.MyReview == nil
	return view, nil
}

// 내 거래 기록과 관심 거래. 판매자가 글을 지워도 거래 상대는 확인과 후기를 이어갈 수 있다.
func (s *NuboTradeService) GetMine(userUid uint) (models.TradeMineResult, error) {
	result := models.TradeMineResult{Contracts: make([]models.TradeContractView, 0), Watching: make([]models.BoardHomePostItem, 0)}
	contracts, err := s.repos.Trade.FindContractsByUser(userUid, tradeHistoryLimit)
	if err != nil {
		return result, err
	}
	for _, contract := range contracts {
		view, err := s.contractView(contract, userUid)
		if err != nil {
			return result, err
		}
		result.Contracts = append(result.Contracts, view)
	}
	viewer := contentViewer(s.repos, userUid)
	posts, err := s.repos.Trade.FindWatchedPosts(viewer, tradeHistoryLimit)
	if err != nil {
		return result, err
	}
	result.Watching = s.home.enrichPosts(posts, viewer)
	return result, nil
}

// 거래글 보기에 관심 수, 판매자 거래 기록, 당사자용 진행 상태를 붙인다.
func (s *NuboTradeService) attachTradeActivity(result *models.TradeViewResult, userUid uint) error {
	var err error
	postUid := result.Post.Uid
	if result.Watch, err = s.repos.Trade.GetWatch(postUid, userUid); err != nil {
		return err
	}
	if result.Seller, err = s.repos.Trade.GetReputation(result.Post.Writer.UserUid, uint64(time.Now().UnixMilli()), 0); err != nil {
		return err
	}
	contract, err := s.repos.Trade.FindContract("post_uid", postUid)
	if errors.Is(err, repositories.ErrTradeContractNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if userUid > 0 && (contract.SellerUid == userUid || contract.BuyerUid == userUid) {
		view, err := s.contractView(contract, userUid)
		if err != nil {
			return err
		}
		result.Contract = &view
	}
	return nil
}
