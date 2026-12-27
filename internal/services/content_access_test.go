package services

import (
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

// KVE-2026-4081: 게시글 목록 API가 비밀글과 회원 전용 게시판의 권한을 검사하지 않던 문제의 회귀 테스트

type listAccessBoardRepo struct {
	repositories.BoardRepository
	posts    []models.BoardListItem
	notices  []models.BoardListItem
	reads    *int
	received *models.BoardListParam
}

func (r listAccessBoardRepo) GetNoticePosts(uint, uint) ([]models.BoardListItem, error) {
	*r.reads++
	return append([]models.BoardListItem{}, r.notices...), nil
}
func (r listAccessBoardRepo) FindPostsSoFar(param models.BoardListParam) ([]models.BoardListItem, bool, error) {
	*r.received = param
	return append([]models.BoardListItem{}, r.posts...), false, nil
}
func (r listAccessBoardRepo) GetTotalCount(models.BoardListParam) uint { return uint(len(r.posts)) }
func (r listAccessBoardRepo) GetBoardConfig(uid uint) models.BoardConfig {
	return models.BoardConfig{Uid: uid, Type: models.BOARD_TRADE}
}

type listAccessBoardViewRepo struct {
	repositories.BoardViewRepository
	listLevel, viewLevel, viewPoint int
	post                            models.BoardListItem
	hits                            *int
}

func (r listAccessBoardViewRepo) GetNeededLevelPoint(_ uint, action models.BoardAction) (int, int) {
	if action == models.BOARD_ACTION_LIST {
		return r.listLevel, 0
	}
	return r.viewLevel, r.viewPoint
}
func (r listAccessBoardViewRepo) IsPostInBoard(uint, uint) bool       { return true }
func (r listAccessBoardViewRepo) CheckBannedByWriter(uint, uint) bool { return false }
func (r listAccessBoardViewRepo) AreUsersBlocked(uint, uint) bool     { return false }
func (r listAccessBoardViewRepo) GetPostItem(uint, uint) (models.BoardListItem, error) {
	return r.post, nil
}
func (r listAccessBoardViewRepo) GetAttachments(uint) ([]models.BoardAttachment, error) {
	return []models.BoardAttachment{{}}, nil
}
func (r listAccessBoardViewRepo) GetAttachedImages(uint) ([]models.BoardAttachedImage, error) {
	return []models.BoardAttachedImage{{Description: "secret image"}}, nil
}
func (r listAccessBoardViewRepo) UpdatePostHit(uint) { *r.hits++ }
func (r listAccessBoardViewRepo) GetTags(uint) []models.Pair {
	return []models.Pair{{Uid: 1, Name: "secret-tag"}}
}
func (r listAccessBoardViewRepo) GetNeighborPostUids(uint, uint) (uint, uint) { return 0, 0 }
func (r listAccessBoardViewRepo) GetWriterLatestPost(uint, models.ContentViewer, uint) ([]models.BoardWriterLatestPost, error) {
	return nil, nil
}
func (r listAccessBoardViewRepo) GetWriterLatestComment(uint, models.ContentViewer, uint) ([]models.BoardWriterLatestComment, error) {
	return nil, nil
}

type listAccessUserRepo struct {
	repositories.UserRepository
	levels map[uint]int
}

func (r listAccessUserRepo) GetUserLevelPoint(uid uint) (int, int)          { return r.levels[uid], 0 }
func (r listAccessUserRepo) GetUserBlackList(uint) []uint                   { return nil }
func (r listAccessUserRepo) ApplyPointChange(models.UpdatePointParam) error { return nil }

type listAccessTradeRepo struct{ repositories.TradeRepository }

func (listAccessTradeRepo) GetTradeItems(uids []uint) (map[uint]models.TradeResult, error) {
	items := map[uint]models.TradeResult{}
	for _, uid := range uids {
		items[uid] = models.TradeResult{Uid: uid, TradeCommonItem: models.TradeCommonItem{Price: 5000, Location: "서울"}}
	}
	return items, nil
}

func (listAccessTradeRepo) GetWatch(uint, uint) (models.TradeWatchState, error) {
	return models.TradeWatchState{}, nil
}

func (listAccessTradeRepo) GetReputation(uint, uint64, uint) (models.TradeReputation, error) {
	return models.TradeReputation{}, nil
}

func (listAccessTradeRepo) FindContract(string, uint) (models.TradeContract, error) {
	return models.TradeContract{}, repositories.ErrTradeContractNotFound
}
func (listAccessTradeRepo) GetTradeItem(uid uint) (models.TradeResult, error) {
	return models.TradeResult{Uid: uid, TradeCommonItem: models.TradeCommonItem{Price: 5000, Location: "서울"}}, nil
}

const (
	accessWriter = uint(7)
	accessMember = uint(8)
	accessAdmin  = uint(9)
)

func accessPost(uid uint, status models.Status) models.BoardListItem {
	post := models.BoardListItem{}
	post.Uid = uid
	post.Title = "원래 제목"
	post.Content = "원래 본문"
	post.Cover = "/upload/cover.webp"
	post.Status = status
	post.Writer.UserUid = accessWriter
	return post
}

type accessFixture struct {
	view     listAccessBoardViewRepo
	service  *NuboBoardService
	trade    *NuboTradeService
	reads    int
	hits     int
	received models.BoardListParam
}

func newAccessFixture(view listAccessBoardViewRepo) *accessFixture {
	f := &accessFixture{}
	view.hits = &f.hits
	view.post = accessPost(12, models.CONTENT_SECRET)
	view.post.BoardUid = 1
	repos := &repositories.Repository{
		Auth: tradeAuthRepo{admins: map[uint]bool{accessAdmin: true}},
		Board: listAccessBoardRepo{
			posts:    []models.BoardListItem{accessPost(12, models.CONTENT_SECRET), accessPost(11, models.CONTENT_NORMAL)},
			notices:  []models.BoardListItem{accessPost(10, models.CONTENT_NOTICE)},
			reads:    &f.reads,
			received: &f.received,
		},
		BoardView: view,
		User:      listAccessUserRepo{levels: map[uint]int{accessWriter: 1, accessMember: 1, accessAdmin: 1}},
		Trade:     listAccessTradeRepo{},
	}
	f.service = NewNuboBoardService(repos)
	f.trade = NewNuboTradeService(repos, f.service)
	return f
}

func TestListMasksSecretPostsForEveryoneButWriterAndAdmin(t *testing.T) {
	for _, test := range []struct {
		name    string
		viewer  uint
		visible bool
	}{
		{"anonymous", 0, false},
		{"other member", accessMember, false},
		{"writer", accessWriter, true},
		{"board admin", accessAdmin, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newAccessFixture(listAccessBoardViewRepo{})
			result, err := f.service.GetListItem(models.BoardListParam{BoardUid: 1, UserUid: test.viewer, Page: 1, Limit: 20})
			if err != nil {
				t.Fatal(err)
			}
			secret := result.Posts[0]
			exposed := secret.Title == "원래 제목" || secret.Content == "원래 본문" || secret.Cover != ""
			if exposed != test.visible {
				t.Fatalf("secret post exposed=%v, want %v: %+v", exposed, test.visible, secret)
			}
			if result.Posts[1].Content != "원래 본문" || result.Notices[0].Content != "원래 본문" {
				t.Fatal("readable posts were masked")
			}
			if f.received.SearchAllSecrets != (test.viewer == accessAdmin) {
				t.Fatalf("SearchAllSecrets = %v", f.received.SearchAllSecrets)
			}
		})
	}
}

func TestListRejectsViewersBelowListLevelBeforeReadingPosts(t *testing.T) {
	f := newAccessFixture(listAccessBoardViewRepo{listLevel: 2, viewLevel: 2})
	for _, viewer := range []uint{0, accessMember} {
		if _, err := f.service.GetListItem(models.BoardListParam{BoardUid: 1, UserUid: viewer, Page: 1}); err == nil {
			t.Fatalf("viewer %d listed a restricted board", viewer)
		}
	}
	if _, err := f.trade.GetList(models.BoardListParam{BoardUid: 1, Page: 1}); err == nil {
		t.Fatal("anonymous viewer listed a restricted trade board")
	}
	if f.reads != 0 {
		t.Fatalf("posts were read %d times before the access check", f.reads)
	}
	if _, err := f.service.GetListItem(models.BoardListParam{BoardUid: 1, UserUid: accessAdmin, Page: 1}); err != nil {
		t.Fatalf("board admin was rejected: %v", err)
	}
	if _, err := f.service.GetListItem(models.BoardListParam{Page: 1}); err == nil {
		t.Fatal("missing board was accepted")
	}
}

func TestListHidesBodiesWithoutViewPermission(t *testing.T) {
	for name, view := range map[string]listAccessBoardViewRepo{
		"view level": {viewLevel: 1},
		"view point": {viewPoint: -10},
	} {
		f := newAccessFixture(view)
		result, err := f.service.GetListItem(models.BoardListParam{BoardUid: 1, Page: 1, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		if result.Posts[1].Content != "" || result.Notices[0].Content != "" {
			t.Fatalf("%s: body leaked through the list", name)
		}
		if result.Posts[1].Title != "원래 제목" {
			t.Fatalf("%s: permitted title was removed", name)
		}
	}
	f := newAccessFixture(listAccessBoardViewRepo{viewLevel: 1})
	if _, err := f.service.GetListItem(models.BoardListParam{
		BoardUid: 1, Page: 1, Option: models.SEARCH_CONTENT, Keyword: "본문",
	}); err == nil {
		t.Fatal("anonymous viewer searched bodies they cannot read")
	}
}

func TestSecretViewReturnsNoContentOrSideEffects(t *testing.T) {
	f := newAccessFixture(listAccessBoardViewRepo{})
	result, err := f.service.GetViewItem(models.BoardViewParam{BoardUid: 1, PostUid: 12, UserUid: accessMember, NeedUpdateHit: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Post.Title != secretPostTitle || result.Post.Content != secretPostContent || result.Post.Cover != "" ||
		len(result.Tags) != 0 || len(result.Files) != 0 || len(result.Images) != 0 {
		t.Fatalf("secret post leaked: %+v", result)
	}
	if f.hits != 0 {
		t.Fatal("unreadable secret post was counted as viewed")
	}
}

func TestTradeMetadataOfSecretPostIsProtected(t *testing.T) {
	f := newAccessFixture(listAccessBoardViewRepo{})
	list, err := f.trade.GetList(models.BoardListParam{BoardUid: 1, Page: 1, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if list.Posts[0].Trade != (models.TradeResult{}) || list.Posts[1].Trade.Price != 5000 {
		t.Fatalf("unexpected trade metadata: %+v", list.Posts)
	}
	view, err := f.trade.GetView(models.BoardViewParam{BoardUid: 1, PostUid: 12})
	if err != nil {
		t.Fatal(err)
	}
	if view.Trade != (models.TradeResult{}) {
		t.Fatalf("secret trade leaked: %+v", view.Trade)
	}
	view, err = f.trade.GetView(models.BoardViewParam{BoardUid: 1, PostUid: 12, UserUid: accessWriter})
	if err != nil || view.Trade.Price != 5000 || len(view.Tags) != 1 {
		t.Fatalf("writer lost access: %+v, %v", view, err)
	}
}

func TestHomeBodyFollowsBoardViewPermission(t *testing.T) {
	post := models.HomePostItem{UserUid: accessWriter}
	member := models.ContentViewer{UserUid: accessMember, Level: 1}
	for _, test := range []struct {
		settings models.BoardBasicSettingResult
		viewer   models.ContentViewer
		want     bool
	}{
		{models.BoardBasicSettingResult{}, models.ContentViewer{}, true},
		{models.BoardBasicSettingResult{LevelView: 1}, models.ContentViewer{}, false},
		{models.BoardBasicSettingResult{LevelView: 1}, member, true},
		{models.BoardBasicSettingResult{LevelView: 2}, member, false},
		{models.BoardBasicSettingResult{PointView: -5}, member, false},
		{models.BoardBasicSettingResult{LevelView: 9}, models.ContentViewer{UserUid: accessWriter}, true},
	} {
		if got := canReadHomeBody(test.settings, post, test.viewer); got != test.want {
			t.Errorf("canReadHomeBody(%+v, %+v) = %v", test.settings, test.viewer, got)
		}
	}
}

type hitCommentRepo struct {
	repositories.CommentRepository
	status models.Status
}

func (r hitCommentRepo) GetPostStatus(uint) models.Status { return r.status }

type hitUserRepo struct {
	listAccessUserRepo
	t *testing.T
}

func (r hitUserRepo) ApplyPointChange(models.UpdatePointParam) error {
	r.t.Fatal("recording a view must not charge points again")
	return nil
}

type hitBoardViewRepo struct{ listAccessBoardViewRepo }

func (hitBoardViewRepo) IsWriter(_ models.Table, _ uint, userUid uint) bool {
	return userUid == accessWriter
}

func TestRecordViewCountsReadersOnly(t *testing.T) {
	for _, test := range []struct {
		name      string
		viewer    uint
		viewLevel int
		status    models.Status
		hits      int
	}{
		{"guest", 0, 0, models.CONTENT_NORMAL, 1},
		{"member with no points left", accessMember, 0, models.CONTENT_NORMAL, 1},
		{"guest below the level", 0, 1, models.CONTENT_NORMAL, 0},
		{"removed post", accessMember, 0, models.CONTENT_REMOVED, 0},
		{"secret post of another member", accessMember, 0, models.CONTENT_SECRET, 0},
		{"secret post of the writer", accessWriter, 0, models.CONTENT_SECRET, 1},
		{"secret post for the board admin", accessAdmin, 0, models.CONTENT_SECRET, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newAccessFixture(listAccessBoardViewRepo{})
			view := listAccessBoardViewRepo{viewLevel: test.viewLevel, viewPoint: -10, hits: &f.hits}
			repos := f.service.repos
			repos.BoardView = hitBoardViewRepo{view}
			repos.Comment = hitCommentRepo{status: test.status}
			repos.User = hitUserRepo{listAccessUserRepo{levels: map[uint]int{accessWriter: 1, accessMember: 1, accessAdmin: 1}}, t}
			err := f.service.RecordView(1, 12, test.viewer)
			if f.hits != test.hits || (err == nil) != (test.hits == 1) {
				t.Fatalf("hits=%d err=%v, want %d", f.hits, err, test.hits)
			}
		})
	}
}

type viewCommentRepo struct {
	repositories.CommentRepository
	received *models.CommentListParam
}

func (r viewCommentRepo) GetComments(param models.CommentListParam) ([]models.CommentItem, error) {
	*r.received = param
	return []models.CommentItem{{Uid: 3, Content: "댓글"}}, nil
}

func TestViewCarriesFirstCommentsOnlyForReaders(t *testing.T) {
	for _, test := range []struct {
		name      string
		viewer    uint
		requested uint
		want      bool
	}{
		{"writer of the secret post", accessWriter, 20, true},
		{"another member", accessMember, 20, false},
		{"not requested", accessWriter, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newAccessFixture(listAccessBoardViewRepo{})
			received := models.CommentListParam{}
			view := f.service.repos.BoardView.(listAccessBoardViewRepo)
			view.post.Comment = 1
			f.service.repos.BoardView = view
			f.service.repos.Comment = viewCommentRepo{received: &received}
			result, err := f.service.GetViewItem(models.BoardViewParam{BoardUid: 1, PostUid: 12, UserUid: test.viewer, Comments: test.requested})
			if err != nil {
				t.Fatal(err)
			}
			if (result.Comments != nil) != test.want {
				t.Fatalf("comments=%+v, want present=%v", result.Comments, test.want)
			}
			if test.want && (result.Comments.TotalCommentCount != 1 || len(result.Comments.Comments) != 1 || received.PostUid != 12 || received.UserUid != test.viewer) {
				t.Fatalf("unexpected comments: %+v, param %+v", result.Comments, received)
			}
		})
	}
}
