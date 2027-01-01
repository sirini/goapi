package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

func containsImage(files []*multipart.FileHeader) bool {
	for _, file := range files {
		if file != nil && utils.IsImage(file.Filename) {
			return true
		}
	}
	return false
}

type BoardService interface {
	Download(boardUid uint, fileUid uint, userUid uint) (models.BoardViewDownloadResult, error)
	GetOriginalImage(boardUid uint, fileUid uint, userUid uint) (models.BoardOriginalImageResult, error)
	GetBoardConfig(boardUid uint) models.BoardConfig
	GetBoardList(boardUid uint, userUid uint) ([]models.BoardItem, error)
	GetBoardUid(id string) uint
	GetEditorConfig(boardUid uint, userUid uint) models.EditorConfigResult
	GetInsertedImages(param models.EditorInsertImageParam) (models.EditorInsertImageResult, error)
	GetLatestUserContents(userUid uint, viewerUid uint, limit uint) models.BoardWriterLatestContent
	GetListItem(param models.BoardListParam) (models.BoardListResult, error)
	GetMaxUid() uint
	GetRecentTags(boardUid uint, viewerUid uint, limit uint) ([]models.BoardTag, error)
	GetStudio(param models.BoardStudioParam) (models.BoardStudioResult, error)
	GetSuggestionTags(input string, bunch uint) []models.EditorTagItem
	GetSuggestionTitles(input string, viewerUid uint, bunch uint) []string
	GetThumbnailImage(fileUid uint, userUid uint) (string, error)
	GetViewItem(param models.BoardViewParam) (models.BoardViewResult, error)
	RecordView(boardUid uint, postUid uint, userUid uint) error
	LikeThisPost(param models.BoardViewLikeParam) error
	SetPostReaction(param models.BoardReactionParam) (models.ReactionState, error)
	LoadPost(boardUid uint, postUid uint, userUid uint, key string) (models.EditorLoadPostResult, error)
	ModifyPost(param models.EditorModifyParam) error
	MovePost(param models.BoardMovePostParam) error
	RemoveAttachedFile(param models.EditorRemoveAttachedParam) error
	RemoveInsertedImage(imageUid uint, userUid uint)
	RemovePost(boardUid uint, postUid uint, userUid uint, key string) error
	SaveAttachments(param models.EditorSaveAttachedParam) error
	SaveTags(boardUid uint, postUid uint, tags []string) error
	SaveThumbnail(fileUid uint, postUid uint, path string) models.BoardThumbnail
	UploadInsertImage(boardUid uint, userUid uint, images []*multipart.FileHeader) ([]string, error)
	WritePost(param models.EditorWriteParam) (uint, error)
}

// 원본 이미지는 첨부 다운로드 권한이 아니라 게시물 보기 권한을 따른다.
// 실제 저장 경로는 핸들러 밖으로 노출하지 않고 토큰 기반 스트리밍에만 사용한다.
func (s *NuboBoardService) GetOriginalImage(boardUid uint, fileUid uint, userUid uint) (models.BoardOriginalImageResult, error) {
	result := models.BoardOriginalImageResult{}
	if !s.repos.BoardView.IsFileInBoard(fileUid, boardUid) {
		return result, fmt.Errorf("file does not belong to this board")
	}
	postUid := s.repos.BoardView.GetFilePostUid(fileUid, boardUid)
	status := s.repos.Comment.GetPostStatus(postUid)
	if postUid < 1 || status == models.CONTENT_REMOVED {
		return result, fmt.Errorf("image is not available")
	}
	if s.repos.BoardView.CheckBannedByWriter(postUid, userUid) {
		return result, fmt.Errorf("you have been blocked by writer")
	}

	_, userPt, needPt, err := checkBoardAction(s.repos, boardUid, userUid, models.BOARD_ACTION_VIEW)
	if err != nil {
		return result, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return result, fmt.Errorf("not enough point")
	}

	if status == models.CONTENT_SECRET {
		isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
		isWriter := s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid)
		if !isAdmin && !isWriter {
			return result, fmt.Errorf("you have no permission to view this image")
		}
	}

	file := s.repos.BoardView.GetDownloadInfo(fileUid)
	if !utils.IsImage(file.Path) {
		return result, fmt.Errorf("file is not an image")
	}
	if utils.GetFileSize(file.Path) < 1 {
		return result, fmt.Errorf("image not found")
	}
	result.Path = file.Path
	return result, nil
}

type NuboBoardService struct {
	managers               *managerMail
	repos                  *repositories.Repository
	notifications          *notificationPublisher
	ai                     AiService
	reward                 RewardService
	policy                 PolicyService
	imageDescriptionConfig configs.ImageDescriptionConfig
	imageDescriptionSlots  chan struct{}
	describeImage          func(context.Context, string, string) (utils.ImageDescriptionResult, error)
}

// 리포지토리 묶음 주입받기
func NewNuboBoardService(repos *repositories.Repository) *NuboBoardService {
	return newNuboBoardService(repos, configs.GetImageDescriptionConfig(), utils.AskImageDescription)
}

func newNuboBoardService(
	repos *repositories.Repository,
	config configs.ImageDescriptionConfig,
	describeImage func(context.Context, string, string) (utils.ImageDescriptionResult, error),
) *NuboBoardService {
	return &NuboBoardService{
		repos:                  repos,
		notifications:          newNotificationPublisher(repos, disabledPushSender{}),
		imageDescriptionConfig: config,
		imageDescriptionSlots:  make(chan struct{}, config.MaxConcurrent),
		describeImage:          describeImage,
	}
}

func (s *NuboBoardService) imageDescriptionCandidates(files []*multipart.FileHeader) map[*multipart.FileHeader]struct{} {
	candidates := make(map[*multipart.FileHeader]struct{})
	if !s.imageDescriptionConfig.Enabled || s.imageDescriptionConfig.MaxPerPost < 1 {
		return candidates
	}
	for _, file := range files {
		if utils.IsImage(file.Filename) {
			candidates[file] = struct{}{}
			if len(candidates) == s.imageDescriptionConfig.MaxPerPost {
				break
			}
		}
	}
	return candidates
}

func (s *NuboBoardService) requestImageDescription(ctx context.Context, path string) (utils.ImageDescriptionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case s.imageDescriptionSlots <- struct{}{}:
		defer func() { <-s.imageDescriptionSlots }()
	case <-ctx.Done():
		return utils.ImageDescriptionResult{}, ctx.Err()
	}
	return s.describeImage(ctx, path, s.imageDescriptionConfig.Model)
}

// 다운로드에 필요한 정보 반환
func (s *NuboBoardService) Download(boardUid uint, fileUid uint, userUid uint) (models.BoardViewDownloadResult, error) {
	var result models.BoardViewDownloadResult
	if !s.repos.BoardView.IsFileInBoard(fileUid, boardUid) {
		return result, fmt.Errorf("file does not belong to this board")
	}
	postUid := s.repos.BoardView.GetFilePostUid(fileUid, boardUid)
	if err := checkPostAccess(s.repos, boardUid, postUid, userUid); err != nil {
		return result, err
	}
	_, userPt, needPt, err := checkBoardAction(s.repos, boardUid, userUid, models.BOARD_ACTION_DOWNLOAD)
	if err != nil {
		return result, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return result, fmt.Errorf("not enough point")
	}

	result = s.repos.BoardView.GetDownloadInfo(fileUid)
	fileSize := utils.GetFileSize(result.Path)
	if fileSize < 1 {
		return result, fmt.Errorf("file not found")
	}

	if err := applyPointChange(s.repos.User, models.UpdatePointParam{
		UserUid:  userUid,
		BoardUid: boardUid,
		Action:   models.POINT_ACTION_DOWNLOAD,
		Point:    needPt,
	}); err != nil {
		return result, err
	}
	if !s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid) {
		s.repos.BoardView.CountDownload(fileUid)
	}
	return result, nil
}

// 게시판 고유 번호 가져오기
func (s *NuboBoardService) GetBoardUid(id string) uint {
	return s.repos.Board.GetBoardUidById(id)
}

// 게시글 최대 고유번호 반환
func (s *NuboBoardService) GetMaxUid() uint {
	return s.repos.Board.GetMaxUid(models.TABLE_POST)
}

// 게시판 설정값 가져오기
func (s *NuboBoardService) GetBoardConfig(boardUid uint) models.BoardConfig {
	return s.repos.Board.GetBoardConfig(boardUid)
}

// 게시글 이동할 대상 게시판 목록 가져오기
func (s *NuboBoardService) GetBoardList(boardUid uint, userUid uint) ([]models.BoardItem, error) {
	if !s.repos.Auth.CheckPermissionByUid(userUid, boardUid) {
		return nil, fmt.Errorf("unauthorized access")
	}
	if s.repos.Board.GetBoardConfig(boardUid).Type.HasPostDetail() {
		return nil, fmt.Errorf("trade and deal posts cannot be moved through the generic board endpoint")
	}

	targets := make([]models.BoardItem, 0)
	for _, board := range s.repos.BoardView.GetAllBoards() {
		if board.Uid == boardUid || board.Type.HasPostDetail() {
			continue
		}
		if s.repos.Auth.CheckPermissionByUid(userUid, board.Uid) {
			targets = append(targets, board)
		}
	}
	return targets, nil
}

// 게시판 설정 및 카테고리, 관리자 여부 반환
func (s *NuboBoardService) GetEditorConfig(boardUid uint, userUid uint) models.EditorConfigResult {
	if checkGate(s.repos, boardUid, userUid, models.BOARD_ACTION_LIST) != nil {
		// 그룹 회원이 아니면 게시판의 이름과 안내 글도 알려 주지 않는다.
		return models.EditorConfigResult{Categories: []models.Pair{}, WriteDenied: ErrGroupOnly.Error()}
	}
	result := models.EditorConfigResult{
		Config:     s.repos.Board.GetBoardConfig(boardUid),
		IsAdmin:    s.repos.Auth.CheckPermissionByUid(userUid, boardUid),
		Categories: s.repos.Board.GetBoardCategories(boardUid),
	}
	if _, _, _, err := checkBoardAction(s.repos, boardUid, userUid, models.BOARD_ACTION_WRITE); err != nil {
		result.WriteDenied = err.Error()
	}
	if s.repos.PostExtra != nil {
		// 읽지 못하면 항목 없이 쓴다.
		result.Fields, _ = s.repos.PostExtra.GetBoardFields(boardUid)
	}
	if s.repos.Draft != nil {
		result.Template, _ = s.repos.Draft.GetTemplate(boardUid)
	}
	if s.policy != nil {
		if policy, err := s.policy.GetPolicy(); err == nil {
			result.AffiliateMinLevel = policy.AffiliateMinLevel
		}
	}
	return result
}

// 게시글에 내가 삽입한 이미지 목록들 가져오기
func (s *NuboBoardService) GetInsertedImages(param models.EditorInsertImageParam) (models.EditorInsertImageResult, error) {
	result := models.EditorInsertImageResult{}
	if _, _, _, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE); err != nil {
		return result, err
	}

	images, err := s.repos.BoardEdit.GetInsertedImages(param)
	if err != nil {
		return result, err
	}

	maxImageUid, err := s.repos.BoardEdit.GetMaxImageUid(param.BoardUid, param.UserUid)
	if err != nil {
		return result, err
	}
	totalImageCount, err := s.repos.BoardEdit.GetTotalImageCount(param.BoardUid, param.UserUid)
	if err != nil {
		return result, err
	}
	result = models.EditorInsertImageResult{
		Images:          images,
		MaxImageUid:     maxImageUid,
		TotalImageCount: totalImageCount,
	}
	return result, nil
}

// 사용자의 최근 활동(글, 댓글) 가져오기
func (s *NuboBoardService) GetLatestUserContents(userUid uint, viewerUid uint, limit uint) models.BoardWriterLatestContent {
	viewer := contentViewer(s.repos, viewerUid)
	limit = min(limit, maxPublicBunch)
	posts, _ := s.repos.BoardView.GetWriterLatestPost(userUid, viewer, limit)
	comments, _ := s.repos.BoardView.GetWriterLatestComment(userUid, viewer, limit)
	return models.BoardWriterLatestContent{
		Posts:    posts,
		Comments: comments,
	}
}

// 게시판 목록글들 가져오기
func (s *NuboBoardService) GetListItem(param models.BoardListParam) (models.BoardListResult, error) {
	result := models.BoardListResult{}
	if param.BoardUid < 1 {
		return result, fmt.Errorf("board does not exist")
	}
	param.Page = max(param.Page, 1)

	// 데이터를 조회하기 전에 게시판 목록 보기 자격을 먼저 확인한다.
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	if _, _, _, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_LIST); err != nil && !isAdmin {
		return result, err
	}
	_, _, needViewPt, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_VIEW)
	canView := isAdmin || err == nil
	if !canView && len(param.Keyword) > 0 && param.Option.NeedsReading() {
		// 읽을 수 없는 본문을 검색 결과 유무로 추측하지 못하게 한다.
		return result, fmt.Errorf("level restriction")
	}
	param.SearchAllSecrets = isAdmin
	param.OwnOnly = !isAdmin && s.repos.Board.GetBoardConfig(param.BoardUid).Rule.OwnOnly

	// 거래 필터를 쓰거나 분류·순서를 고르면 조건에 맞는 글만 보여주도록 공지를 섞지 않는다.
	notices := make([]models.BoardListItem, 0)
	if !param.Trade.Active() && !param.Narrowed() {
		var err error
		if notices, err = s.repos.Board.GetNoticePosts(param.BoardUid, param.UserUid); err != nil {
			return result, err
		}
	}

	param.NoticeCount = uint(len(notices))
	var (
		posts          []models.BoardListItem
		totalPostCount uint
		boardConfig    models.BoardConfig
		blackList      []uint
		searching      bool
		findErr        error
		wg             sync.WaitGroup
	)
	// 제목·본문 검색은 글을 찾으며 센 만큼 개수를 이어서 세므로 찾은 다음에 센다.
	countAfterFind := len(param.Keyword) > 0 && param.Option.LooksThroughText()
	wg.Add(4)
	go func() {
		defer wg.Done()
		if !countAfterFind {
			totalPostCount = s.repos.Board.GetTotalCount(param)
		}
	}()
	go func() {
		defer wg.Done()
		posts, searching, findErr = s.repos.Board.FindPostsSoFar(param)
		if countAfterFind && findErr == nil {
			totalPostCount = s.repos.Board.GetTotalCount(param)
		}
	}()
	go func() {
		defer wg.Done()
		boardConfig = s.repos.Board.GetBoardConfig(param.BoardUid)
	}()
	go func() {
		defer wg.Done()
		blackList = s.repos.User.GetUserBlackList(param.UserUid)
	}()
	wg.Wait()
	if findErr != nil {
		return result, findErr
	}
	// 포인트가 필요한 본문은 상세 보기에서 차감한 뒤에만 전달한다.
	canReadBody := canView && needViewPt >= 0
	protectListItems(notices, param.UserUid, isAdmin, canReadBody)
	protectListItems(posts, param.UserUid, isAdmin, canReadBody)
	s.attachFeaturedBadges(notices, posts)
	if err := s.attachDeals(boardConfig.Type, param.UserUid, isAdmin, canReadBody, notices, posts); err != nil {
		return result, err
	}

	return models.BoardListResult{
		TotalPostCount: totalPostCount,
		Config:         boardConfig,
		Notices:        notices,
		Posts:          posts,
		BlackList:      blackList,
		IsAdmin:        isAdmin,
		IsSearching:    searching,
	}, nil
}

// 최근 사용된 해시태그 가져오기
func (s *NuboBoardService) GetRecentTags(boardUid uint, viewerUid uint, limit uint) ([]models.BoardTag, error) {
	return s.repos.Board.GetRecentTags(boardUid, contentViewer(s.repos, viewerUid), min(limit, maxPublicBunch))
}

// 사용자와 게시판으로 범위를 명시한 작품 스튜디오를 반환한다.
func (s *NuboBoardService) GetStudio(param models.BoardStudioParam) (models.BoardStudioResult, error) {
	return s.repos.Board.GetStudio(param)
}

// 유사 제목들 가져오기
func (s *NuboBoardService) GetSuggestionTitles(input string, viewerUid uint, bunch uint) []string {
	titles, _ := s.repos.BoardEdit.GetSuggestionTitles(input, contentViewer(s.repos, viewerUid), min(bunch, maxPublicBunch))
	return titles
}

// 추천할 태그 목록들 가져오기
func (s *NuboBoardService) GetSuggestionTags(input string, bunch uint) []models.EditorTagItem {
	tags, _ := s.repos.BoardEdit.GetSuggestionTags(input, min(bunch, maxPublicBunch))
	return tags
}

// 글 수정 화면에서 기존에 첨부한 이미지의 썸네일 가져오기

func (s *NuboBoardService) GetThumbnailImage(fileUid uint, userUid uint) (string, error) {
	boardUid, postUid := s.repos.BoardView.GetFileOwnership(fileUid)
	if boardUid < 1 || postUid < 1 {
		return "", fmt.Errorf("file not found")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
	isWriter := s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid)
	if !isAdmin && !isWriter {
		return "", fmt.Errorf("you have no permission to preview this file")
	}
	return s.repos.BoardEdit.FindAttachedThumbnailImageByUid(fileUid)
}

// 게시글 가져오기
func (s *NuboBoardService) GetViewItem(param models.BoardViewParam) (models.BoardViewResult, error) {
	result := models.BoardViewResult{}
	post, err := s.repos.BoardView.GetPostItem(param.PostUid, param.UserUid)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && post.BoardUid != param.BoardUid) {
		// 지운 글과 다른 게시판의 글도 없는 글과 똑같이 알린다.
		return result, fmt.Errorf("post does not belong to this board")
	}
	if err != nil {
		return result, err
	}
	if s.repos.BoardView.AreUsersBlocked(post.Writer.UserUid, param.UserUid) {
		return result, fmt.Errorf("you have been blocked by writer")
	}

	userLv, userPt, needPt, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_VIEW)
	if err != nil {
		return result, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return result, fmt.Errorf("not enough point")
	}

	postItems := []models.BoardListItem{post}
	s.attachFeaturedBadges(postItems)
	post = postItems[0]

	config := s.repos.Board.GetBoardConfig(param.BoardUid)
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	result.Config = config
	result.IsAdmin = isAdmin
	result.Post = post
	result.Files = make([]models.BoardAttachment, 0)
	result.Images = make([]models.BoardAttachedImage, 0)

	locked := !canReadSecret(post, param.UserUid, isAdmin)
	// 내 글만 보이는 게시판에서는 남의 글이 있다는 것도 알리지 않는다.
	ownOnly := config.Rule.OwnOnly && !isAdmin
	if ownOnly && post.Status != models.CONTENT_NOTICE && (param.UserUid < 1 || post.Writer.UserUid != param.UserUid) {
		return models.BoardViewResult{}, ErrOwnPostsOnly
	}
	if locked {
		maskSecretPost(&result.Post)
	} else {
		if err := s.attachDeals(config.Type, param.UserUid, isAdmin, true, postItems); err != nil {
			return result, err
		}
		result.Post.Deal = postItems[0].Deal
		if s.repos.Item != nil && !post.Lacks.Items && itemsEnabled(s.repos) {
			if result.Items, err = s.repos.Item.GetPostItems(param.PostUid, param.UserUid); err != nil {
				return result, err
			}
		}
	}

	var (
		files     []models.BoardAttachment
		filesErr  error
		images    []models.BoardAttachedImage
		imagesErr error
		mediaWg   sync.WaitGroup
	)
	if !locked && !post.Lacks.Files && checkLevel(s.repos, param.BoardUid, param.UserUid, userLv, config.Level.Download) == nil {
		mediaWg.Add(1)
		go func() {
			defer mediaWg.Done()
			files, filesErr = s.repos.BoardView.GetAttachments(param.PostUid)
		}()
	}
	if !locked && !post.Lacks.Files {
		mediaWg.Add(1)
		go func() {
			defer mediaWg.Done()
			images, imagesErr = s.repos.BoardView.GetAttachedImages(param.PostUid)
		}()
	}
	if !locked && s.repos.PostExtra != nil {
		if !post.Lacks.Fields {
			if result.Fields, err = s.repos.PostExtra.GetPostFields(param.PostUid); err != nil {
				return result, err
			}
		}
		if !post.Lacks.Poll {
			if result.Poll, err = s.repos.PostExtra.GetPoll(param.PostUid, param.UserUid); err != nil {
				return result, err
			}
		}
	}
	viewer := contentViewer(s.repos, param.UserUid)
	latestLimit := min(param.LatestLimit, maxPublicBunch)
	result.Tags = make([]models.Pair, 0)
	var metaWg sync.WaitGroup
	metaWg.Go(func() {
		if ownOnly {
			return
		}
		result.PrevPostUid, result.NextPostUid = s.repos.BoardView.GetNeighborPostUids(param.BoardUid, param.PostUid)
	})
	if param.Nearby > 0 && !ownOnly && (isAdmin || checkLevel(s.repos, param.BoardUid, param.UserUid, userLv, config.Level.List) == nil) {
		// 읽지 못하면 비워 둔다. 화면은 글만 보여 준다.
		metaWg.Go(func() { result.Nearby = s.nearbyPosts(param, isAdmin) })
	}
	if s.repos.Scrap != nil && param.UserUid > 0 {
		metaWg.Go(func() { result.Scrapped = s.repos.Scrap.IsScrapped(param.UserUid, param.PostUid) })
	}
	metaWg.Go(func() {
		if config.Anonymous {
			result.WriterPosts = []models.BoardWriterLatestPost{}
			return
		}
		// 지금 보는 글은 빼고 보여 주므로 하나 더 찾는다.
		posts, _ := s.repos.BoardView.GetWriterLatestPost(post.Writer.UserUid, viewer, latestLimit+1)
		posts = slices.DeleteFunc(posts, func(other models.BoardWriterLatestPost) bool { return other.PostUid == post.Uid })
		result.WriterPosts = posts[:min(len(posts), int(latestLimit))]
	})
	metaWg.Go(func() {
		if config.Anonymous {
			result.WriterComments = []models.BoardWriterLatestComment{}
			return
		}
		result.WriterComments, _ = s.repos.BoardView.GetWriterLatestComment(post.Writer.UserUid, viewer, latestLimit)
	})
	if !locked && !post.Lacks.Tags {
		metaWg.Go(func() { result.Tags = s.repos.BoardView.GetTags(param.PostUid) })
	}
	if !locked && param.Comments > 0 {
		metaWg.Go(func() {
			// 함께 주지 못하면 비워 둔다. 화면은 댓글 목록을 따로 조회한다.
			result.Comments, _ = s.firstComments(param, post.Comment)
		})
	}
	metaWg.Wait()
	if config.Type == models.BOARD_BLOG && !locked && !ownOnly && !config.Anonymous && len(result.Tags) > 0 &&
		(isAdmin || checkLevel(s.repos, param.BoardUid, param.UserUid, userLv, config.Level.List) == nil) {
		tagUids := make([]uint, 0, len(result.Tags))
		for _, tag := range result.Tags[:min(len(result.Tags), 10)] {
			tagUids = append(tagUids, tag.Uid)
		}
		// 읽지 못하면 비워 둔다. 화면은 글만 보여 준다.
		result.Similar, _ = s.repos.BoardView.FindSimilarPosts(param.BoardUid, param.PostUid, tagUids, models.MaxSimilarPosts)
	}
	mediaWg.Wait()
	if filesErr != nil {
		return result, filesErr
	}
	if imagesErr != nil {
		return result, imagesErr
	}
	if files != nil {
		result.Files = files
	}
	if images != nil {
		result.Images = images
	}

	// 읽지 못한 비밀글은 조회수와 포인트에 반영하지 않는다.
	if param.NeedUpdateHit && !locked {
		s.repos.BoardView.UpdatePostHit(param.PostUid)
	}

	if locked {
		return result, nil
	}
	if err := applyPointChange(s.repos.User, models.UpdatePointParam{
		UserUid:  param.UserUid,
		BoardUid: param.BoardUid,
		Action:   models.POINT_ACTION_VIEW,
		Point:    needPt,
	}); err != nil {
		return models.BoardViewResult{}, err
	}
	return result, nil
}

// 글과 함께 주는 첫 댓글들. 글을 읽을 수 있는지는 GetViewItem이 이미 확인했다.
func (s *NuboBoardService) firstComments(param models.BoardViewParam, total uint) (*models.CommentListResult, error) {
	result := &models.CommentListResult{BoardUid: param.BoardUid, TotalCommentCount: total, Comments: make([]models.CommentItem, 0)}
	if total < 1 {
		return result, nil
	}
	comments, err := s.repos.Comment.GetComments(models.CommentListParam{
		BoardUid: param.BoardUid, PostUid: param.PostUid, UserUid: param.UserUid, Page: 1, Limit: min(param.Comments, maxPublicBunch),
	})
	if err != nil {
		return nil, err
	}
	hideSecretComments(s.repos, comments, param.BoardUid, param.PostUid, param.UserUid)
	nameAnonymousComments(s.repos, param.BoardUid, param.PostUid, comments)
	attachFeaturedBadgesToComments(s.repos.Badge, comments)
	result.Comments = comments
	return result, nil
}

// 글 아래에 보여 줄 앞뒤 글. 제목만 쓰므로 본문은 보내지 않는다.
func (s *NuboBoardService) nearbyPosts(param models.BoardViewParam, isAdmin bool) []models.BoardListItem {
	posts, err := s.repos.Board.GetNearbyPosts(param.BoardUid, param.PostUid, min(param.Nearby, maxNearbyPosts))
	if err != nil {
		return nil
	}
	protectListItems(posts, param.UserUid, isAdmin, false)
	blocked := s.repos.User.GetUserBlackList(param.UserUid)
	posts = slices.DeleteFunc(posts, func(post models.BoardListItem) bool {
		return post.Uid != param.PostUid && slices.Contains(blocked, post.Writer.UserUid)
	})
	for i := range posts {
		posts[i].Content = ""
	}
	return posts
}

// 조회 수만 올린다. 글을 보여 줄 때 이미 처리한 포인트는 다시 건드리지 않는다.
func (s *NuboBoardService) RecordView(boardUid uint, postUid uint, userUid uint) error {
	if !s.repos.BoardView.IsPostInBoard(postUid, boardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	if err := s.checkPostReadable(postUid, boardUid, userUid); err != nil {
		return err
	}
	s.repos.BoardView.UpdatePostHit(postUid)
	return nil
}

// 글 작성자에게 차단당했는지 확인
func (s *NuboBoardService) IsBannedByWriter(postUid uint, viewerUid uint) bool {
	return s.repos.BoardView.CheckBannedByWriter(postUid, viewerUid)
}

// 게시글에 좋아요 클릭
func (s *NuboBoardService) LikeThisPost(param models.BoardViewLikeParam) error {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	// liked:false가 접근 검사 전에 조기 성공하지 않도록 자격을 먼저 확인한다.
	if err := s.checkPostReactionAccess(param.PostUid, param.BoardUid, param.UserUid); err != nil {
		return err
	}
	current := s.repos.BoardView.GetPostUserReaction(param.PostUid, param.UserUid)
	reaction := ""
	if param.Liked {
		if current == models.REACTION_LIKE {
			return nil
		}
		reaction = models.REACTIONS.LIKE
	} else {
		if current != models.REACTION_LIKE {
			return nil
		}
	}
	_, err := s.SetPostReaction(models.BoardReactionParam{
		BoardUid: param.BoardUid, PostUid: param.PostUid, UserUid: param.UserUid,
		Reaction: reaction, ReactionIsNull: !param.Liked,
	})
	return err
}

// 게시글에 다중 리액션 남기기
func (s *NuboBoardService) SetPostReaction(param models.BoardReactionParam) (models.ReactionState, error) {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return models.ReactionState{}, fmt.Errorf("post does not belong to this board")
	}
	if err := s.checkPostReactionAccess(param.PostUid, param.BoardUid, param.UserUid); err != nil {
		return models.ReactionState{}, err
	}
	code := models.REACTION_NONE
	if param.ReactionIsNull {
		// 취소(null)는 활성 행을 0으로 바꾼다. 취소할 상태가 없으면 무변경으로 성공한다.
		if s.repos.BoardView.GetPostUserReaction(param.PostUid, param.UserUid) == models.REACTION_NONE {
			state, err := s.repos.BoardView.GetPostReactionState(param.PostUid, param.UserUid)
			if err != nil {
				return models.ReactionState{}, err
			}
			return state, nil
		}
	} else {
		var err error
		code, err = models.ParseReaction(param.Reaction)
		if err != nil {
			return models.ReactionState{}, err
		}
	}
	param.ReactionCode = code
	var writerUid uint
	if s.repos.Comment != nil && (param.ReactionCode == models.REACTION_LIKE || (s.ai != nil && !param.ReactionIsNull)) {
		writerUid = s.repos.Comment.GetPostWriterUid(param.PostUid)
	}
	if param.ReactionCode == models.REACTION_LIKE {
		param.TargetUserUid = writerUid
		param.Notify = param.UserUid != writerUid
	}
	hadPreviousRow := false
	if s.ai != nil && s.repos.Ai != nil && !param.ReactionIsNull {
		hadPreviousRow = s.repos.Ai.HasPostReactionRow(param.PostUid, param.UserUid)
	}
	changed, err := s.repos.BoardView.SetPostReaction(param)
	if err != nil {
		return models.ReactionState{}, err
	}
	state, err := s.repos.BoardView.GetPostReactionState(param.PostUid, param.UserUid)
	if err != nil {
		return models.ReactionState{}, err
	}
	if changed && !param.ReactionIsNull && s.ai != nil {
		s.ai.RewardPostReaction(param.UserUid, param.BoardUid, writerUid, hadPreviousRow)
	}
	if changed && !param.ReactionIsNull && s.reward != nil {
		s.reward.OnPostReacted(param.PostUid, writerUid, param.UserUid)
	}
	if changed && param.ReactionCode == models.REACTION_LIKE && param.Notify {
		s.notifications.Save(models.InsertNotificationParam{
			ActionUserUid: param.UserUid,
			TargetUserUid: param.TargetUserUid,
			NotiType:      models.NOTI_LIKE_POST,
			PostUid:       param.PostUid,
		}, true)
	}
	return state, nil
}

// 리액션 쓰기는 삭제된 글, 작성자 차단 관계, 열람 권한이 없는 비밀글, 게시판 열람 자격을 거부한다.
// 포인트는 차감하지 않고 열람 가능 여부만 확인한다.
func (s *NuboBoardService) checkPostReactionAccess(postUid uint, boardUid uint, userUid uint) error {
	if err := refuseAnonymous(s.repos, boardUid); err != nil {
		return err
	}
	if err := s.checkPostReadable(postUid, boardUid, userUid); err != nil {
		return err
	}
	_, needPt := s.repos.BoardView.GetNeededLevelPoint(boardUid, models.BOARD_ACTION_VIEW)
	if needPt < 0 {
		if _, userPt := s.repos.User.GetUserLevelPoint(userUid); userPt < utils.Abs(needPt) {
			return fmt.Errorf("not enough point")
		}
	}
	return nil
}

// 삭제된 글, 작성자 차단 관계, 게시판 열람 레벨, 비밀글 권한을 확인한다. 포인트는 보지 않는다.
func (s *NuboBoardService) checkPostReadable(postUid uint, boardUid uint, userUid uint) error {
	status := s.repos.Comment.GetPostStatus(postUid)
	if postUid < 1 || status == models.CONTENT_REMOVED {
		return fmt.Errorf("post is not available")
	}
	if isBanned := s.repos.BoardView.CheckBannedByWriter(postUid, userUid); isBanned {
		return fmt.Errorf("you have been blocked by writer")
	}
	if _, _, _, err := checkBoardAction(s.repos, boardUid, userUid, models.BOARD_ACTION_VIEW); err != nil {
		return err
	}
	if status == models.CONTENT_SECRET {
		isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
		isWriter := s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid)
		if !isAdmin && !isWriter {
			return fmt.Errorf("you have no permission to read this post")
		}
	}
	return nil
}

// 게시글 수정 시 기존 정보들 가져오기
func (s *NuboBoardService) LoadPost(boardUid uint, postUid uint, userUid uint, key string) (models.EditorLoadPostResult, error) {
	result := models.EditorLoadPostResult{}
	if !s.repos.BoardView.IsPostInBoard(postUid, boardUid) {
		return result, fmt.Errorf("post does not belong to this board")
	}
	post, err := s.repos.BoardView.GetPostItem(postUid, userUid)
	if err != nil {
		return result, err
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, boardUid, models.TABLE_POST, postUid, userUid, key)
	if err != nil {
		return result, err
	}
	// 관리자도 남의 익명 글은 지울 수만 있고 고칠 수는 없다.
	if anonymous && !isAuthor {
		return result, ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return result, fmt.Errorf("you have no permission to edit this post")
	}
	if err := checkGate(s.repos, boardUid, userUid, models.BOARD_ACTION_WRITE); err != nil {
		return result, err
	}
	if err := checkPostLock(s.repos, boardUid, postUid, isAdmin); err != nil {
		return result, err
	}

	files, err := s.repos.BoardView.GetAttachments(postUid)
	if err != nil {
		return result, err
	}
	tags := s.repos.BoardView.GetTags(postUid)
	postItems := []models.BoardListItem{post}
	if err := s.attachDeals(s.repos.Board.GetBoardConfig(boardUid).Type, userUid, isAdmin, true, postItems); err != nil {
		return result, err
	}
	post = postItems[0]
	if s.repos.Item != nil && itemsEnabled(s.repos) {
		if result.Items, err = s.repos.Item.GetPostItems(postUid, post.Writer.UserUid); err != nil {
			return result, err
		}
	}

	if s.repos.PostExtra != nil {
		if result.Fields, err = s.repos.PostExtra.GetPostFields(postUid); err != nil {
			return result, err
		}
		if result.Poll, err = s.repos.PostExtra.GetPoll(postUid, userUid); err != nil {
			return result, err
		}
	}

	result.Post = post
	result.Files = files
	result.Tags = tags
	return result, nil
}

// 게시글 이동하기
func (s *NuboBoardService) MovePost(param models.BoardMovePostParam) error {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	if param.TargetBoardUid == param.BoardUid {
		return nil
	}
	if err := s.checkBoardChange(param.UserUid, param.BoardUid, param.TargetBoardUid); err != nil {
		return err
	}
	return s.repos.BoardView.MovePost(param.TargetBoardUid, param.PostUid)
}

// 글을 다른 게시판으로 옮기거나 복사할 수 있는지 확인한다. 두 게시판을 모두 관리해야 한다.
func (s *NuboBoardService) checkBoardChange(userUid uint, boardUid uint, targetBoardUid uint) error {
	sourceConfig := s.repos.Board.GetBoardConfig(boardUid)
	targetConfig := s.repos.Board.GetBoardConfig(targetBoardUid)
	if sourceConfig.Anonymous || targetConfig.Anonymous {
		return ErrAnonymousOff
	}
	if sourceConfig.Type.HasPostDetail() || targetConfig.Type.HasPostDetail() {
		return fmt.Errorf("trade and deal posts cannot be moved through the generic board endpoint")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
	if !isAdmin {
		return fmt.Errorf("unauthorized access")
	}
	if !s.repos.BoardView.BoardExists(targetBoardUid) {
		return fmt.Errorf("target board does not exist")
	}
	if !s.repos.Auth.CheckPermissionByUid(userUid, targetBoardUid) {
		return fmt.Errorf("you have no permission to move posts into the target board")
	}
	return nil
}

// 게시글 수정하기
func (s *NuboBoardService) ModifyPost(param models.EditorModifyParam) error {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	boardType := s.repos.Board.GetBoardConfig(param.BoardUid).Type
	if boardType == models.BOARD_TRADE {
		return fmt.Errorf("trade posts must be modified through the trade endpoint")
	}
	if boardType != models.BOARD_DEAL {
		param.Deal = nil
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, param.BoardUid, models.TABLE_POST, param.PostUid, param.UserUid, param.AnonymousKey)
	if err != nil {
		return err
	}
	if anonymous && !isAuthor {
		return ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return fmt.Errorf("only the author can edit this post")
	}
	onAnonymousBoard := s.repos.Board.GetBoardConfig(param.BoardUid).Anonymous
	if anonymous {
		if err := prepareAnonymousPost(&param.EditorWriteParam); err != nil {
			return err
		}
	} else if onAnonymousBoard {
		// 이름을 걸고 쓴 공지를 보통 글로 내리면 혼자 이름이 드러난 글이 된다.
		param.IsNotice, param.Poll = true, nil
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
	// 지운 글을 고치면 다시 나타나므로 막는다. 휴지통에 든 글은 관리자가 되살린 뒤에 고친다.
	if s.repos.Comment != nil && s.repos.Comment.GetPostStatus(param.PostUid) == models.CONTENT_REMOVED {
		return fmt.Errorf("post is not available")
	}
	if err := checkPostExtras(s.repos, &param.EditorWriteParam); err != nil {
		return err
	}

	if hasPerm := s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST); !hasPerm {
		return fmt.Errorf("you have no permission to edit post")
	}
	if s.policy != nil {
		userLv, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		title, content := submissionText(param.EditorWriteParam)
		if err := s.policy.CheckPostModification(param.UserUid, userLv, title, content); err != nil {
			return err
		}
		if err := s.policy.CheckAffiliateLinks(userLv, s.isNewAffiliate(param), storedText(s.repos, models.TABLE_POST, param.PostUid), content); err != nil {
			return err
		}
	}

	if param.IsNotice {
		if isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid); !isAdmin {
			param.IsNotice = false
		}
	}
	s.repos.BoardView.RemovePostTags(param.PostUid)
	err = s.repos.BoardEdit.UpdatePost(param)
	if err != nil {
		return err
	}

	err = s.SaveTags(param.BoardUid, param.PostUid, param.Tags)
	if err != nil {
		return err
	}

	return s.SaveAttachments(models.EditorSaveAttachedParam{
		Context:  param.Context,
		BoardUid: param.BoardUid,
		PostUid:  param.PostUid,
		Files:    param.Files,

		Anonymous: onAnonymousBoard,
	})
}

// 게시글 수정 시 첨부했던 파일 삭제하기
func (s *NuboBoardService) RemoveAttachedFile(param models.EditorRemoveAttachedParam) error {
	if !s.repos.BoardView.IsFileInPost(param.FileUid, param.PostUid, param.BoardUid) {
		return fmt.Errorf("file does not belong to this post")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, param.BoardUid, models.TABLE_POST, param.PostUid, param.UserUid, param.AnonymousKey)
	if err != nil {
		return err
	}
	if anonymous && !isAuthor {
		return ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return fmt.Errorf("you have no permission to remove this file")
	}
	if err := checkPostLock(s.repos, param.BoardUid, param.PostUid, isAdmin); err != nil {
		return err
	}

	filePath, err := s.repos.BoardEdit.FindAttachedPathByUid(param.FileUid)
	if err != nil {
		return err
	}
	removes := s.repos.BoardView.RemoveAttachedFile(param.FileUid, filePath)

	for _, target := range removes {
		_ = utils.RemoveUploadFile(target)
	}
	return nil
}

// 게시글에 삽입한 이미지 삭제하기
func (s *NuboBoardService) RemoveInsertedImage(imageUid uint, userUid uint) {
	removePath, err := s.repos.BoardEdit.RemoveInsertedImage(imageUid, userUid)
	if err != nil {
		return
	}
	if len(removePath) > 0 {
		_ = utils.RemoveUploadFile(removePath)
	}
}

// 게시글 삭제하기
func (s *NuboBoardService) RemovePost(boardUid uint, postUid uint, userUid uint, key string) error {
	if !s.repos.BoardView.IsPostInBoard(postUid, boardUid) {
		return fmt.Errorf("post does not belong to this board")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(userUid, boardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, boardUid, models.TABLE_POST, postUid, userUid, key)
	if err != nil {
		return err
	}
	if anonymous && !isAdmin && !isAuthor {
		return ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return fmt.Errorf("you have no permission to remove this post")
	}
	if err := checkPostLock(s.repos, boardUid, postUid, isAdmin); err != nil {
		return err
	}
	// 남의 글을 지운 관리자는 정한 날 안에 되돌릴 수 있다. 글쓴이가 지운 자기 글은 바로 없앤다.
	if !isAuthor && s.repos.Manage != nil {
		_, err := s.repos.Manage.Trash(postUid, userUid, "")
		return err
	}
	return s.erasePost(postUid)
}

// 글과 댓글을 지운 상태로 두고 첨부한 파일을 없앤다. 되돌릴 수 없다.
func (s *NuboBoardService) erasePost(postUid uint) error {
	anonymous := false
	if s.repos.Anonymous != nil {
		var err error
		if anonymous, err = isAnonymousContent(s.repos, s.repos.Noti.FindBoardUidByPostUid(postUid), models.TABLE_POST, postUid); err != nil {
			return err
		}
	}
	if err := s.repos.BoardView.RemovePost(postUid); err != nil {
		return err
	}
	s.repos.BoardView.RemoveComments(postUid)
	s.repos.BoardView.RemovePostTags(postUid)
	removes := s.repos.BoardView.RemoveAttachments(postUid)

	for _, path := range removes {
		_ = utils.RemoveUploadFile(path)
	}
	if anonymous {
		return s.repos.Anonymous.Erase(models.TABLE_POST, postUid)
	}
	return nil
}

// 첨부파일들을 저장하기
// 파일과 썸네일의 uid가 상세 화면의 사진 순서와 표지를 정하므로 DB 등록은 올린 순서대로 하고,
// 오래 걸리는 썸네일 생성과 AI 설명만 동시에 처리한다.
func (s *NuboBoardService) SaveAttachments(param models.EditorSaveAttachedParam) error {
	saved := make([]*savedAttachment, 0, len(param.Files))
	if err := s.saveAttachmentsInOrder(param, &saved); err != nil {
		for _, attachment := range saved {
			for _, path := range s.repos.BoardView.RemoveAttachedFile(attachment.fileUid, attachment.publicPath) {
				_ = utils.RemoveUploadFile(path)
			}
			for _, path := range []string{attachment.thumb.Small, utils.MediumPhotoPath(attachment.thumb.Small), attachment.thumb.Large} {
				if path != "" {
					_ = os.Remove(path)
				}
			}
		}
		return err
	}
	return nil
}

type savedAttachment struct {
	file       *multipart.FileHeader
	fileUid    uint
	savedPath  string
	publicPath string
	thumb      models.BoardThumbnail
	exif       models.BoardExif
	err        error
}

// 실패해도 호출자가 되돌릴 수 있도록 등록을 마친 파일은 바로 saved에 남긴다.
func (s *NuboBoardService) saveAttachmentsInOrder(param models.EditorSaveAttachedParam, saved *[]*savedAttachment) error {
	for _, file := range param.Files {
		name := utils.CutString(file.Filename, 100)
		save := utils.SaveAttachmentFile
		if param.Anonymous {
			save = utils.SaveAnonymousPhoto
		}
		savedPath, err := save(file)
		if err != nil {
			if savedPath != "" {
				_ = os.Remove(savedPath)
			}
			return err
		}
		if param.Anonymous {
			name = "photo-" + filepath.Base(savedPath)
		}
		publicPath, err := utils.PublicUploadPath(savedPath)
		if err != nil {
			_ = os.Remove(savedPath)
			return err
		}
		fileUid, err := s.repos.BoardEdit.InsertFile(models.EditorSaveFileParam{
			BoardUid: param.BoardUid,
			PostUid:  param.PostUid,
			Name:     name,
			Path:     publicPath,

			Anonymous: param.Anonymous,
		})
		if err != nil {
			_ = os.Remove(savedPath)
			return err
		}
		*saved = append(*saved, &savedAttachment{
			file: file, fileUid: fileUid, savedPath: savedPath, publicPath: publicPath,
		})
	}

	images := make([]*savedAttachment, 0, len(*saved))
	for _, attachment := range *saved {
		if param.Anonymous || utils.IsImage(attachment.file.Filename) {
			images = append(images, attachment)
		}
	}

	var wg sync.WaitGroup
	for _, image := range images {
		wg.Go(func() {
			image.thumb, image.err = utils.SaveThumbnailImage(image.savedPath)
			if image.err == nil && !param.Anonymous {
				image.exif = utils.ExtractExif(image.savedPath)
			}
		})
	}
	wg.Wait()

	for _, image := range images {
		if image.err != nil {
			return image.err
		}
		publicLarge, err := utils.PublicUploadPath(image.thumb.Large)
		if err != nil {
			return err
		}
		publicSmall, err := utils.PublicUploadPath(image.thumb.Small)
		if err != nil {
			return err
		}
		if err := s.repos.BoardEdit.InsertFileThumbnail(models.EditorSaveThumbnailParam{
			BoardThumbnail: models.BoardThumbnail{Large: publicLarge, Small: publicSmall},
			FileUid:        image.fileUid,
			PostUid:        param.PostUid,
		}); err != nil {
			return err
		}
		if param.Anonymous {
			utils.RoundFileTime(image.savedPath, image.thumb.Small, utils.MediumPhotoPath(image.thumb.Small), image.thumb.Large)
			continue
		}
		if err := s.repos.BoardEdit.InsertExif(image.fileUid, param.PostUid, image.exif); err != nil {
			return err
		}
	}

	descriptionCandidates := s.imageDescriptionCandidates(param.Files)
	for _, image := range images {
		if _, shouldDescribe := descriptionCandidates[image.file]; shouldDescribe {
			wg.Go(func() { s.describeAttachment(param, image) })
		}
	}
	wg.Wait()
	return nil
}

// AI 설명은 부가 정보이므로 실패해도 첨부 저장을 되돌리지 않는다.
func (s *NuboBoardService) describeAttachment(param models.EditorSaveAttachedParam, image *savedAttachment) {
	result, err := s.requestImageDescription(param.Context, image.thumb.Small)
	if err != nil {
		log.Printf("ai: image description failed post_uid=%d file_uid=%d model=%s: %v", param.PostUid, image.fileUid, s.imageDescriptionConfig.Model, err)
		return
	}
	if err := s.repos.BoardEdit.InsertImageDescription(image.fileUid, param.PostUid, result.Description); err != nil {
		log.Printf("ai: image description storage failed post_uid=%d file_uid=%d model=%s: %v", param.PostUid, image.fileUid, result.Model, err)
		return
	}
	log.Printf("ai: image description generated post_uid=%d file_uid=%d model=%s input_tokens=%d output_tokens=%d", param.PostUid, image.fileUid, result.Model, result.InputTokens, result.OutputTokens)
}

// 해시태그들 저장하기
func (s *NuboBoardService) SaveTags(boardUid uint, postUid uint, tags []string) error {
	for _, tag := range tags {
		tidyTag := utils.Purify(tag)
		if len(tidyTag) < 2 {
			continue
		}

		var hashtagUid uint
		hashtagUid = s.repos.BoardEdit.FindTagUidByName(tag)
		if hashtagUid > 0 {
			err := s.repos.BoardEdit.UpdateTag(hashtagUid)
			if err != nil {
				return err
			}
		} else {
			uid, err := s.repos.BoardEdit.InsertTag(boardUid, postUid, tag)
			if err != nil {
				return err
			}
			hashtagUid = uid
		}

		err := s.repos.BoardEdit.InsertPostHashtag(boardUid, postUid, hashtagUid)
		if err != nil {
			return err
		}
	}
	return nil
}

// 썸네일 이미지 생성 및 저장하기
func (s *NuboBoardService) SaveThumbnail(fileUid uint, postUid uint, path string) models.BoardThumbnail {
	thumb, err := utils.SaveThumbnailImage(path)
	if err != nil {
		return thumb
	}
	publicSmall, smallPathErr := utils.PublicUploadPath(thumb.Small)
	publicLarge, largePathErr := utils.PublicUploadPath(thumb.Large)
	if smallPathErr != nil || largePathErr != nil {
		return models.BoardThumbnail{}
	}
	s.repos.BoardEdit.InsertFileThumbnail(models.EditorSaveThumbnailParam{
		BoardThumbnail: models.BoardThumbnail{
			Small: publicSmall,
			Large: publicLarge,
		},
		FileUid: fileUid,
		PostUid: postUid,
	})
	return thumb
}

// 게시글에 삽입할 이미지 파일 업로드 처리하기
func (s *NuboBoardService) UploadInsertImage(boardUid uint, userUid uint, images []*multipart.FileHeader) ([]string, error) {
	imagePaths := make([]string, 0)
	if hasPerm := s.repos.Auth.CheckPermissionForAction(userUid, models.USER_ACTION_WRITE_POST); !hasPerm {
		return imagePaths, fmt.Errorf("you have no permission to write a new post")
	}

	hasPerm, err := s.repos.BoardEdit.CheckWriterForBlog(boardUid, userUid)
	if err != nil {
		return imagePaths, err
	}
	if !hasPerm {
		return imagePaths, fmt.Errorf("only blog owner can write a new post")
	}

	_, userPt, needPt, err := checkBoardAction(s.repos, boardUid, userUid, models.BOARD_ACTION_WRITE)
	if err != nil {
		return imagePaths, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return imagePaths, fmt.Errorf("not enough point")
	}

	writerUid, err := anonymousWriter(s.repos, boardUid)
	if err != nil {
		return imagePaths, err
	}
	if writerUid > 0 {
		if err := reserveAnonymous(anonymousImages, userUid); err != nil {
			return imagePaths, err
		}
		userUid = writerUid
	}

	// 사진마다 걸리는 시간이 다르다. 먼저 끝난 차례가 아니라 고른 차례로 돌려준다.
	photos, err := saveInsertImages(images, writerUid > 0)
	if err != nil {
		return nil, err
	}
	for _, photo := range photos {
		imagePaths = append(imagePaths, photo.Path)
	}

	if err := s.repos.BoardEdit.InsertImagePaths(boardUid, userUid, photos, writerUid > 0); err != nil {
		for _, imagePath := range imagePaths {
			_ = utils.RemoveUploadFile(imagePath)
		}
		return nil, err
	}

	return imagePaths, nil
}

// 본문 사진들을 함께 저장하고 받은 차례대로 공개 경로를 돌려준다. 하나라도 실패하면 모두 지운다.
func saveInsertImages(images []*multipart.FileHeader, anonymous bool) ([]models.InsertedPhoto, error) {
	photos := make([]models.InsertedPhoto, len(images))
	errs := make([]error, len(images))
	var wg sync.WaitGroup
	// 메모리가 작은 서버에서 큰 사진 여러 장을 한꺼번에 펼치지 않는다.
	slots := make(chan struct{}, 3)
	for index, header := range images {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			photos[index], errs[index] = saveInsertImage(header, anonymous)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		for _, photo := range photos {
			if photo.Path != "" {
				_ = utils.RemoveUploadFile(photo.Path)
			}
		}
		return nil, err
	}
	return photos, nil
}

func saveInsertImage(header *multipart.FileHeader, anonymous bool) (models.InsertedPhoto, error) {
	photo := models.InsertedPhoto{}
	file, err := header.Open()
	if err != nil {
		return photo, err
	}
	defer file.Close()
	tempPath, err := utils.SaveUploadedFile(file, header.Filename)
	if err != nil {
		return photo, err
	}
	defer os.Remove(tempPath)
	imagePath, err := utils.SaveInsertImage(tempPath, anonymous)
	if err != nil {
		return photo, err
	}
	if anonymous {
		utils.RoundFileTime(imagePath, utils.SmallInsertPath(imagePath))
	}
	photo.Width, photo.Height, err = utils.WebpSize(imagePath)
	if err == nil {
		photo.Path, err = utils.PublicUploadPath(imagePath)
	}
	if err != nil {
		_ = os.Remove(imagePath)
		_ = os.Remove(utils.SmallInsertPath(imagePath))
		return models.InsertedPhoto{}, err
	}
	// 찾을 때 쓰는 이름이므로 너무 길면 앞부분만 남긴다.
	photo.Name, _ = utils.CleanLine(utils.CutString(header.Filename, models.MaxPhotoText), models.MaxPhotoText)
	return photo, nil
}

// 새 게시글 작성하기
func (s *NuboBoardService) WritePost(param models.EditorWriteParam) (uint, error) {
	boardType := s.repos.Board.GetBoardConfig(param.BoardUid).Type
	if boardType == models.BOARD_TRADE {
		return models.FAILED, fmt.Errorf("trade posts must be written through the trade endpoint")
	}
	if boardType != models.BOARD_DEAL {
		param.Deal = nil
	} else if param.Deal == nil {
		return models.FAILED, fmt.Errorf("a purchase link and price are required")
	}
	if hasPerm := s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST); !hasPerm {
		return models.FAILED, fmt.Errorf("you have no permission to write a new post")
	}
	hasPerm, err := s.repos.BoardEdit.CheckWriterForBlog(param.BoardUid, param.UserUid)
	if err != nil {
		return models.FAILED, err
	}
	if !hasPerm {
		return models.FAILED, fmt.Errorf("only blog owner can write a new post")
	}

	userLv, userPt, needPt, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE)
	if err != nil {
		return models.FAILED, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return models.FAILED, fmt.Errorf("not enough point")
	}
	writerUid, err := anonymousWriter(s.repos, param.BoardUid)
	if err != nil {
		return models.FAILED, err
	}
	onAnonymousBoard := writerUid > 0
	if onAnonymousBoard {
		if param.IsNotice && s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid) {
			// 공지는 게시판 관리자가 이름을 걸고 쓴다.
			writerUid, param.Poll = 0, nil
			if err := checkAnonymousFiles(param.Files); err != nil {
				return models.FAILED, err
			}
		} else if err := prepareAnonymousPost(&param); err != nil {
			return models.FAILED, err
		}
	}
	if err := applyBoardRule(s.repos, &param, 0); err != nil {
		return models.FAILED, err
	}
	if err := checkPostExtras(s.repos, &param); err != nil {
		return models.FAILED, err
	}
	if s.policy != nil {
		title, content := submissionText(param)
		// 도배 대기 시간은 글을 실제로 올릴 때만 시작해야 하므로 마지막에 확인한다.
		if err := s.policy.CheckAffiliateLinks(userLv, param.Deal != nil && param.Deal.Affiliate, "", content); err != nil {
			return models.FAILED, err
		}
		if err := s.policy.CheckPostSubmission(param.UserUid, userLv, title, content); err != nil {
			return models.FAILED, err
		}
	}
	if param.IsNotice {
		if isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid); !isAdmin {
			param.IsNotice = false
		}
	}

	point := models.UpdatePointParam{
		UserUid:  param.UserUid,
		BoardUid: param.BoardUid,
		Action:   models.POINT_ACTION_WRITE,
		Point:    needPt,
	}
	if param.Anonymous {
		if err := reserveAnonymous(anonymousPosts, param.UserUid); err != nil {
			return models.FAILED, err
		}
		// 여기부터는 누가 썼는지 알 수 없다. 포인트와 업적, 알림, 메일처럼 회원과 이어지는 일은 하지 않는다.
		param.UserUid, point = writerUid, models.UpdatePointParam{}
	}
	postUid, err := s.repos.BoardEdit.InsertPost(param, point)
	if err != nil {
		return postUid, err
	}
	if err := s.SaveTags(param.BoardUid, postUid, param.Tags); err != nil {
		log.Printf("board: failed to save tags for post %d: %v", postUid, err)
	}
	attachmentsSaved := true
	if err := s.SaveAttachments(models.EditorSaveAttachedParam{
		Context:  param.Context,
		BoardUid: param.BoardUid,
		PostUid:  postUid,
		Files:    param.Files,

		Anonymous: onAnonymousBoard,
	}); err != nil {
		attachmentsSaved = false
		log.Printf("board: failed to save attachments for post %d: %v", postUid, err)
	}
	if param.Anonymous {
		return postUid, nil
	}
	grantAchievement(s.repos.Badge, param.UserUid, models.BADGE_FIRST_POST, "post", postUid)
	s.managers.OnPostCreated(param, postUid)
	if s.reward != nil {
		hasPhoto := (attachmentsSaved && containsImage(param.Files)) || strings.Contains(param.Content, "<img")
		s.reward.OnPostCreated(param.UserUid, postUid, hasPhoto)
	}

	if models.IsSenstaClient(param.ClientKey) && attachmentsSaved && containsImage(param.Files) && s.repos.Badge != nil {
		now := uint64(time.Now().UnixMilli())
		if err := s.repos.Badge.RecordPostOrigin(models.PostOriginParam{
			PostUid: postUid, ClientKey: param.ClientKey, AppVersion: param.AppVersion, RecordedAt: now,
		}); err != nil {
			log.Printf("badge: failed to record post %d origin: %v", postUid, err)
		} else {
			grantAchievement(s.repos.Badge, param.UserUid, models.BADGE_SENSTA_APP, "post", postUid)
		}
	}
	return postUid, nil
}
