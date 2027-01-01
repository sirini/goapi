package services

import (
	"sync"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type HomeService interface {
	FindImportedPost(board string, oldId uint, slug string) (models.ImportedPostResult, bool)
	HasImportedPosts() bool
	AddVisitorLog(userUid uint)
	GetLatestPosts(param models.HomePostParam) ([]models.BoardHomePostItem, error)
	SearchLatestPosts(param models.HomePostParam) ([]models.BoardHomePostItem, bool, error)
	GetSitemap() (models.SitemapResult, error)
	GetSidebarLinks() ([]models.HomeSidebarGroupResult, error)
}

type NuboHomeService struct {
	repos *repositories.Repository
}

// 리포지토리 묶음 주입받기
func NewNuboHomeService(repos *repositories.Repository) *NuboHomeService {
	return &NuboHomeService{repos: repos}
}

// 방문자 접속 기록하기
func (s *NuboHomeService) AddVisitorLog(userUid uint) {
	s.repos.Home.InsertVisitorLog(userUid)
}

// 지정된 게시글 번호 이하의 최근글들 가져오기
func (s *NuboHomeService) GetLatestPosts(param models.HomePostParam) ([]models.BoardHomePostItem, error) {
	items, _, err := s.SearchLatestPosts(param)
	return items, err
}

// 오래 걸리는 검색은 찾은 만큼만 돌려주고, 더 나올 수 있으면 true를 함께 돌려준다.
func (s *NuboHomeService) SearchLatestPosts(param models.HomePostParam) ([]models.BoardHomePostItem, bool, error) {
	searching := false
	posts := make([]models.HomePostItem, 0)
	var err error
	viewer := contentViewer(s.repos, param.UserUid)
	param.Viewer = viewer
	param.Bunch = min(param.Bunch, maxPublicBunch)

	if len(param.Keyword) < 2 {
		posts, err = s.repos.Home.GetLatestPosts(param)
	} else {
		switch param.Option {
		case models.SEARCH_TAG:
			posts, err = s.repos.Home.FindLatestPostsByTag(param)
		case models.SEARCH_CATEGORY, models.SEARCH_WRITER:
			posts, err = s.repos.Home.FindLatestPostsByUserUidCatUid(param)
		case models.SEARCH_IMAGE_DESC:
			posts, err = s.repos.Home.FindLatestPostsByImageDescription(param)
		case models.SEARCH_TITLE, models.SEARCH_CONTENT, models.SEARCH_TITLE_CONTENT, models.SEARCH_COMMENT:
			posts, searching, err = s.repos.Home.FindLatestPostsByTitleContent(param)
		}
	}
	if err != nil {
		return nil, false, err
	}
	return s.enrichPosts(posts, viewer), searching, nil
}

// 글에 작성자·리액션·댓글 수와 거래·구매 정보를 붙인다.
func (s *NuboHomeService) enrichPosts(posts []models.HomePostItem, viewer models.ContentViewer) []models.BoardHomePostItem {
	items := make([]models.BoardHomePostItem, 0, len(posts))
	if len(posts) == 0 {
		return items
	}
	// 배치 조회를 지원하는 실제 DB 저장소에서는 N+1 쿼리를 6개의 병렬 IN 쿼리로 축소한다.
	if batcher, ok := s.repos.Home.(repositories.HomeBatchEnricher); ok {
		return s.enrichLatestPostsBatched(batcher, posts, viewer)
	}

	readable := make(map[uint]bool, len(posts))
	for _, post := range posts {
		settings := s.repos.Home.GetBoardBasicSettings(post.BoardUid)
		if len(settings.Id) < 2 {
			continue
		}

		item := models.BoardHomePostItem{}
		item.Uid = post.Uid
		item.Title = post.Title
		if canReadHomeBody(settings, post, viewer) {
			item.Content = post.Content
			readable[post.Uid] = true
		}
		item.Submitted = post.Submitted
		item.Modified = post.Modified
		item.Hit = post.Hit
		item.Status = post.Status
		item.Id = settings.Id
		item.Type = settings.Type
		item.UseCategory = settings.UseCategory
		item.Category = s.repos.Board.GetCategoryByUid(post.CategoryUid)
		item.Cover = s.repos.Board.GetCoverImage(post.Uid)
		item.Comment = s.repos.Board.GetCommentCount(post.Uid)
		item.Writer = s.repos.Board.GetWriterInfo(post.UserUid)
		item.Like = s.repos.Board.GetLikeCount(post.Uid)
		item.Liked = s.repos.Board.CheckLikedPost(post.Uid, viewer.UserUid)
		items = append(items, item)
	}

	postUids := make([]uint, 0, len(items))
	userUids := make([]uint, 0, len(items))
	for _, item := range items {
		postUids = append(postUids, item.Uid)
		userUids = append(userUids, item.Writer.UserUid)
	}
	if summaries, err := s.repos.Board.GetPostReactionSummaries(postUids, viewer.UserUid); err == nil {
		for i := range items {
			state := summaries[items[i].Uid]
			items[i].Reactions = state.Reactions
			items[i].MyReaction = state.MyReaction
		}
	}
	badges := loadFeaturedBadges(s.repos.Badge, userUids)
	for i := range items {
		items[i].Writer.Badges = badges[items[i].Writer.UserUid]
	}
	attachPurchaseInfo(s.repos, items, readable)
	return items
}

// 본문 보기 레벨이 부족하거나 포인트가 필요한 게시판의 본문은 작성자 본인에게만 전달한다.
func canReadHomeBody(settings models.BoardBasicSettingResult, post models.HomePostItem, viewer models.ContentViewer) bool {
	if viewer.UserUid == superAdminUid || (viewer.UserUid > 0 && viewer.UserUid == post.UserUid) {
		return true
	}
	return viewer.Allows(post.BoardUid, settings.LevelView) && settings.PointView >= 0
}

func (s *NuboHomeService) enrichLatestPostsBatched(
	batcher repositories.HomeBatchEnricher,
	posts []models.HomePostItem,
	viewer models.ContentViewer,
) []models.BoardHomePostItem {
	boardUids := make([]uint, 0, len(posts))
	categoryUids := make([]uint, 0, len(posts))
	postUids := make([]uint, 0, len(posts))
	userUids := make([]uint, 0, len(posts))
	for _, p := range posts {
		boardUids = append(boardUids, p.BoardUid)
		categoryUids = append(categoryUids, p.CategoryUid)
		postUids = append(postUids, p.Uid)
		userUids = append(userUids, p.UserUid)
	}

	var (
		boardMap    map[uint]models.BoardBasicSettingResult
		categoryMap map[uint]models.Pair
		coverMap    map[uint]string
		commentMap  map[uint]uint
		writerMap   map[uint]models.BoardWriter
		summaries   map[uint]models.ReactionState
		badges      map[uint][]models.UserBadge
		wg          sync.WaitGroup
	)

	wg.Add(7)
	go func() {
		defer wg.Done()
		boardMap, _ = batcher.GetBoardBasicSettingsBatch(boardUids)
	}()
	go func() {
		defer wg.Done()
		categoryMap, _ = batcher.GetCategoriesBatch(categoryUids)
	}()
	go func() {
		defer wg.Done()
		coverMap, _ = batcher.GetCoverImagesBatch(postUids)
	}()
	go func() {
		defer wg.Done()
		commentMap, _ = batcher.GetCommentCountsBatch(postUids)
	}()
	go func() {
		defer wg.Done()
		writerMap, _ = batcher.GetWritersBatch(userUids)
	}()
	go func() {
		defer wg.Done()
		summaries, _ = s.repos.Board.GetPostReactionSummaries(postUids, viewer.UserUid)
	}()
	go func() {
		defer wg.Done()
		badges = loadFeaturedBadges(s.repos.Badge, userUids)
	}()
	wg.Wait()

	items := make([]models.BoardHomePostItem, 0, len(posts))
	readable := make(map[uint]bool, len(posts))
	for _, post := range posts {
		settings, ok := boardMap[post.BoardUid]
		if !ok || len(settings.Id) < 2 {
			continue
		}
		writer := writerMap[post.UserUid]
		writer.Badges = badges[writer.UserUid]
		state := summaries[post.Uid]

		item := models.BoardHomePostItem{}
		item.Uid = post.Uid
		item.Title = post.Title
		if canReadHomeBody(settings, post, viewer) {
			item.Content = post.Content
			readable[post.Uid] = true
		}
		item.Submitted = post.Submitted
		item.Modified = post.Modified
		item.Hit = post.Hit
		item.Status = post.Status
		item.Id = settings.Id
		item.Type = settings.Type
		item.UseCategory = settings.UseCategory
		item.Category = categoryMap[post.CategoryUid]
		item.Cover = coverMap[post.Uid]
		item.Comment = commentMap[post.Uid]
		item.Writer = writer
		item.Reactions = state.Reactions
		item.MyReaction = state.MyReaction
		item.Like = state.Reactions.Like
		item.Liked = state.MyReaction != nil && *state.MyReaction == models.REACTIONS.LIKE
		items = append(items, item)
	}
	attachPurchaseInfo(s.repos, items, readable)
	return items
}

// 사이트맵 한 파일에 담을 수 있는 주소는 5만 개다. 게시판과 아이템 자리를 남긴다.
const sitemapLimit uint = 20000

// 검색 엔진에 알릴 공개 게시판, 글, 아이템 가져오기
func (s *NuboHomeService) GetSitemap() (models.SitemapResult, error) {
	return s.repos.Home.GetSitemap(sitemapLimit)
}

// 사이드바 그룹/게시판들 목록 가져오기
func (s *NuboHomeService) GetSidebarLinks() ([]models.HomeSidebarGroupResult, error) {
	return s.repos.Home.GetGroupBoardLinks()
}

// 옮겨 오기 전의 주소로 지금 글 찾기
func (s *NuboHomeService) HasImportedPosts() bool { return s.repos.Home.HasImportedPosts() }

func (s *NuboHomeService) FindImportedPost(board string, oldId uint, slug string) (models.ImportedPostResult, bool) {
	slugKey := ""
	if oldId < 1 && slug != "" {
		slugKey = utils.ImportedSlugKey(slug)
	}
	return s.repos.Home.FindImportedPost(board, oldId, slugKey)
}
