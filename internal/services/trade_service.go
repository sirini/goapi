package services

import (
	"errors"
	"fmt"
	"mime/multipart"
	"path/filepath"
	"strings"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type TradeService interface {
	GetList(param models.BoardListParam) (models.TradeListResult, error)
	GetView(param models.BoardViewParam) (models.TradeViewResult, error)
	LoadPost(boardUid uint, postUid uint, userUid uint) (models.TradeLoadPostResult, error)
	ModifyTradePost(param models.TradeModifyParam) error
	GetMine(userUid uint) (models.TradeMineResult, error)
	GetPartners(param models.TradePostParam) ([]models.TradePartner, error)
	GetReputation(userUid uint) (models.TradeReputation, error)
	ReplyContract(param models.TradeContractReplyParam) error
	RequestContract(param models.TradeContractParam) error
	SetWatch(param models.TradeWatchParam) (models.TradeWatchState, error)
	WriteReview(param models.TradeReviewParam) error
	UpdateTradeStatus(param models.TradeStatusParam) error
	WriteTradePost(param models.TradeWriteParam) (models.TradeWriteResult, error)
}

type NuboTradeService struct {
	managers      *managerMail
	repos         *repositories.Repository
	board         BoardService
	home          *NuboHomeService
	policy        PolicyService
	reward        RewardService
	notifications *notificationPublisher
}

func NewNuboTradeService(repos *repositories.Repository, board BoardService) *NuboTradeService {
	return &NuboTradeService{repos: repos, board: board, home: NewNuboHomeService(repos), notifications: newNotificationPublisher(repos, disabledPushSender{})}
}

func (s *NuboTradeService) requireTradeBoard(boardUid uint) (models.BoardConfig, error) {
	config := s.repos.Board.GetBoardConfig(boardUid)
	if config.Uid < 1 || config.Type != models.BOARD_TRADE {
		return config, fmt.Errorf("board is not a trade board")
	}
	return config, nil
}

func mergeTradeItems(posts []models.BoardListItem, tradeByPost map[uint]models.TradeResult, userUid uint, isAdmin bool) ([]models.TradeListItem, error) {
	items := make([]models.TradeListItem, 0, len(posts))
	for _, post := range posts {
		trade, ok := tradeByPost[post.Uid]
		if !ok {
			return nil, fmt.Errorf("trade metadata not found for post %d", post.Uid)
		}
		if !canReadSecret(post, userUid, isAdmin) {
			// 비밀글의 가격·브랜드·거래 지역도 게시글 본문과 같이 보호한다.
			trade = models.TradeResult{}
		}
		items = append(items, models.TradeListItem{Post: post, Trade: trade})
	}
	return items, nil
}

func (s *NuboTradeService) GetList(param models.BoardListParam) (models.TradeListResult, error) {
	result := models.TradeListResult{}
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return result, err
	}
	boardResult, err := s.board.GetListItem(param)
	if err != nil {
		return result, err
	}
	postUids := make([]uint, 0, len(boardResult.Notices)+len(boardResult.Posts))
	for _, post := range boardResult.Notices {
		postUids = append(postUids, post.Uid)
	}
	for _, post := range boardResult.Posts {
		postUids = append(postUids, post.Uid)
	}
	tradeByPost, err := s.repos.Trade.GetTradeItems(postUids)
	if err != nil {
		return result, err
	}
	notices, err := mergeTradeItems(boardResult.Notices, tradeByPost, param.UserUid, boardResult.IsAdmin)
	if err != nil {
		return result, err
	}
	posts, err := mergeTradeItems(boardResult.Posts, tradeByPost, param.UserUid, boardResult.IsAdmin)
	if err != nil {
		return result, err
	}
	return models.TradeListResult{
		TotalPostCount: boardResult.TotalPostCount,
		IsSearching:    boardResult.IsSearching,
		Config:         boardResult.Config,
		Notices:        notices,
		Posts:          posts,
		BlackList:      boardResult.BlackList,
		IsAdmin:        boardResult.IsAdmin,
	}, nil
}

func (s *NuboTradeService) GetView(param models.BoardViewParam) (models.TradeViewResult, error) {
	result := models.TradeViewResult{}
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return result, err
	}
	boardResult, err := s.board.GetViewItem(param)
	if err != nil {
		return result, err
	}
	if !canReadSecret(boardResult.Post, param.UserUid, boardResult.IsAdmin) {
		result.BoardViewResult = boardResult
		return result, nil
	}
	trade, err := s.repos.Trade.GetTradeItem(param.PostUid)
	if err != nil {
		return result, err
	}
	result.BoardViewResult = boardResult
	result.Trade = trade
	return result, s.attachTradeActivity(&result, param.UserUid)
}

func (s *NuboTradeService) LoadPost(boardUid uint, postUid uint, userUid uint) (models.TradeLoadPostResult, error) {
	result := models.TradeLoadPostResult{}
	if _, err := s.requireTradeBoard(boardUid); err != nil {
		return result, err
	}
	boardResult, err := s.board.LoadPost(boardUid, postUid, userUid, "")
	if err != nil {
		return result, err
	}
	trade, err := s.repos.Trade.GetTradeItem(postUid)
	if err != nil {
		return result, err
	}
	result.Board = boardResult
	result.Trade = trade
	return result, nil
}

// 금지어와 외부 링크 검사는 제목뿐 아니라 브랜드와 거래 지역에도 적용한다.
func tradeSearchText(post models.EditorWriteParam, trade models.TradeCommonItem) string {
	return strings.Join([]string{post.Title, trade.Brand, trade.Location}, "\n")
}

func hasProductImage(content string, files []*multipart.FileHeader) bool {
	if strings.Contains(strings.ToLower(content), "<img") {
		return true
	}
	for _, file := range files {
		if strings.HasPrefix(strings.ToLower(file.Header.Get("Content-Type")), "image/") {
			return true
		}
		switch strings.ToLower(filepath.Ext(file.Filename)) {
		case ".avif", ".gif", ".heic", ".jpeg", ".jpg", ".png", ".webp":
			return true
		}
	}
	return false
}

func (s *NuboTradeService) WriteTradePost(param models.TradeWriteParam) (models.TradeWriteResult, error) {
	result := models.TradeWriteResult{}
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return result, err
	}
	if !hasProductImage(param.Content, param.Files) {
		return result, fmt.Errorf("at least one product image is required")
	}
	if !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST) {
		return result, fmt.Errorf("you have no permission to write a new trade post")
	}
	userLv, userPt, needPt, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE)
	if err != nil {
		return result, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return result, fmt.Errorf("not enough point")
	}
	if err := applyBoardRule(s.repos, &param.EditorWriteParam, 0); err != nil {
		return result, err
	}
	if err := checkPostExtras(s.repos, &param.EditorWriteParam); err != nil {
		return result, err
	}
	if err := checkTradeRestriction(s.repos, param.UserUid); err != nil {
		return result, err
	}
	if s.policy != nil {
		if err := s.policy.CheckTradeSubmission(param.UserUid, userLv); err != nil {
			return result, err
		}
		if err := s.policy.CheckAffiliateLinks(userLv, false, "", param.Title, param.Content); err != nil {
			return result, err
		}
		if err := s.policy.CheckPostSubmission(param.UserUid, userLv, tradeSearchText(param.EditorWriteParam, param.TradeCommonItem), param.Content); err != nil {
			return result, err
		}
	}
	if param.IsNotice && !s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid) {
		param.IsNotice = false
	}
	postUid, err := s.repos.Trade.InsertTradePost(param, models.UpdatePointParam{
		UserUid: param.UserUid, BoardUid: param.BoardUid, Action: models.POINT_ACTION_WRITE, Point: needPt,
	})
	if err != nil {
		return result, err
	}
	if err := s.board.SaveTags(param.BoardUid, postUid, param.Tags); err != nil {
		return result, err
	}
	if err := s.board.SaveAttachments(models.EditorSaveAttachedParam{
		Context: param.Context, BoardUid: param.BoardUid, PostUid: postUid, Files: param.Files,
	}); err != nil {
		return result, err
	}
	grantAchievement(s.repos.Badge, param.UserUid, models.BADGE_FIRST_POST, "post", postUid)
	if s.reward != nil {
		s.reward.OnPostCreated(param.UserUid, postUid, true)
	}
	s.managers.OnPostCreated(param.EditorWriteParam, postUid)
	result.PostUid = postUid
	return result, nil
}

func (s *NuboTradeService) ModifyTradePost(param models.TradeModifyParam) error {
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return err
	}
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor := s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid)
	if !isAdmin && !isAuthor {
		return fmt.Errorf("only the author can edit this trade post")
	}
	if err := checkGate(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE); err != nil {
		return err
	}
	if err := checkPostLock(s.repos, param.BoardUid, param.PostUid, isAdmin); err != nil {
		return err
	}
	if err := applyBoardRule(s.repos, &param.EditorWriteParam, param.PostUid); err != nil {
		return err
	}
	if err := checkPostExtras(s.repos, &param.EditorWriteParam); err != nil {
		return err
	}
	if !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST) {
		return fmt.Errorf("you have no permission to edit post")
	}
	if err := checkTradeRestriction(s.repos, param.UserUid); err != nil {
		return err
	}
	if s.policy != nil {
		userLv, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		if err := s.policy.CheckAffiliateLinks(userLv, false, storedText(s.repos, models.TABLE_POST, param.PostUid), param.Title, param.Content); err != nil {
			return err
		}
		if err := s.policy.CheckPostModification(param.UserUid, userLv, tradeSearchText(param.EditorWriteParam, param.TradeCommonItem), param.Content); err != nil {
			return err
		}
	}
	existingImages, err := s.repos.BoardView.GetAttachedImages(param.PostUid)
	if err != nil {
		return err
	}
	if !hasProductImage(param.Content, param.Files) && len(existingImages) == 0 {
		return fmt.Errorf("at least one product image is required")
	}
	if param.IsNotice && !isAdmin {
		param.IsNotice = false
	}
	previous, err := s.repos.Trade.GetTradeItem(param.PostUid)
	if err != nil {
		return err
	}
	if err := s.repos.Trade.UpdateTradePost(param); err != nil {
		return err
	}
	if previous.Price != param.Price || previous.PriceType != param.PriceType || previous.Currency != param.Currency {
		s.notifyWatchers(param.PostUid, param.UserUid, models.NOTI_TRADE_PRICE)
	}
	s.repos.BoardView.RemovePostTags(param.PostUid)
	if err := s.board.SaveTags(param.BoardUid, param.PostUid, param.Tags); err != nil {
		return err
	}
	return s.board.SaveAttachments(models.EditorSaveAttachedParam{
		Context: param.Context, BoardUid: param.BoardUid, PostUid: param.PostUid, Files: param.Files,
	})
}

func (s *NuboTradeService) UpdateTradeStatus(param models.TradeStatusParam) error {
	if !param.Status.Valid() {
		return fmt.Errorf("invalid trade status")
	}
	if _, err := s.requireTradeBoard(param.BoardUid); err != nil {
		return err
	}
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor := s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid)
	if !isAdmin && !isAuthor {
		return fmt.Errorf("only the author or board administrator can change the transaction status")
	}
	contract, err := s.repos.Trade.FindContract("post_uid", param.PostUid)
	if err != nil && !errors.Is(err, repositories.ErrTradeContractNotFound) {
		return err
	}
	if err == nil && contract.Status == models.TRADE_CONTRACT_CONFIRMED && param.Status != models.TRADE_SOLD {
		return fmt.Errorf("a confirmed trade cannot be reopened")
	}
	previous, err := s.repos.Trade.GetTradeItem(param.PostUid)
	if err != nil {
		return err
	}
	if previous.Status == param.Status {
		return nil
	}
	if err := s.repos.Trade.UpdateStatus(param.PostUid, param.Status); err != nil {
		return err
	}
	s.notifyWatchers(param.PostUid, param.UserUid, models.NOTI_TRADE_STATUS)
	return nil
}
