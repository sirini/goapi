package services

import (
	"sync/atomic"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

type fakeBatchHomeRepo struct {
	repositories.HomeRepository
	posts       []models.HomePostItem
	batchCalls  atomic.Int32
	singleCalls atomic.Int32
}

func (r *fakeBatchHomeRepo) GetLatestPosts(models.HomePostParam) ([]models.HomePostItem, error) {
	return r.posts, nil
}
func (r *fakeBatchHomeRepo) GetBoardBasicSettings(uint) models.BoardBasicSettingResult {
	r.singleCalls.Add(1)
	return models.BoardBasicSettingResult{}
}
func (r *fakeBatchHomeRepo) GetBoardBasicSettingsBatch([]uint) (map[uint]models.BoardBasicSettingResult, error) {
	r.batchCalls.Add(1)
	return map[uint]models.BoardBasicSettingResult{
		1: {Id: "free", Type: models.BOARD_BOARD, UseCategory: true},
	}, nil
}
func (r *fakeBatchHomeRepo) GetCategoriesBatch([]uint) (map[uint]models.Pair, error) {
	r.batchCalls.Add(1)
	return map[uint]models.Pair{2: {Uid: 2, Name: "open"}}, nil
}
func (r *fakeBatchHomeRepo) GetCoverImagesBatch([]uint) (map[uint]string, error) {
	r.batchCalls.Add(1)
	return map[uint]string{101: "/upload/thumb.webp"}, nil
}
func (r *fakeBatchHomeRepo) GetCommentCountsBatch([]uint) (map[uint]uint, error) {
	r.batchCalls.Add(1)
	return map[uint]uint{101: 4}, nil
}
func (r *fakeBatchHomeRepo) GetWritersBatch([]uint) (map[uint]models.BoardWriter, error) {
	r.batchCalls.Add(1)
	var w models.BoardWriter
	w.UserUid = 7
	w.Name = "sirini"
	return map[uint]models.BoardWriter{7: w}, nil
}

type fakeBatchBoardRepo struct {
	repositories.BoardRepository
}

func (r *fakeBatchBoardRepo) GetPostReactionSummaries([]uint, uint) (map[uint]models.ReactionState, error) {
	like := models.REACTIONS.LIKE
	return map[uint]models.ReactionState{
		101: {
			Reactions:  models.ReactionCountsDTO{Like: 9, Best: 2},
			MyReaction: &like,
		},
	}, nil
}

func makeHomePost(uid, boardUid, userUid, catUid uint, title string) models.HomePostItem {
	var p models.HomePostItem
	p.Uid = uid
	p.BoardUid = boardUid
	p.UserUid = userUid
	p.CategoryUid = catUid
	p.Title = title
	return p
}

func TestHomeServiceUsesConcurrentBatchedEnrichment(t *testing.T) {
	homeRepo := &fakeBatchHomeRepo{
		posts: []models.HomePostItem{
			makeHomePost(101, 1, 7, 2, "첫 글"),
			makeHomePost(102, 1, 7, 2, "둘째 글"),
		},
	}
	svc := NewNuboHomeService(&repositories.Repository{
		Home:  homeRepo,
		Board: &fakeBatchBoardRepo{},
		User:  listAccessUserRepo{},
	})

	var param models.HomePostParam
	param.UserUid = 7
	param.Bunch = 20
	items, err := svc.GetLatestPosts(param)
	if err != nil {
		t.Fatal(err)
	}
	if homeRepo.singleCalls.Load() != 0 {
		t.Fatalf("expected 0 N+1 single calls, got %d", homeRepo.singleCalls.Load())
	}
	if homeRepo.batchCalls.Load() != 5 {
		t.Fatalf("expected 5 batch calls, got %d", homeRepo.batchCalls.Load())
	}
	if len(items) != 2 || items[0].Cover != "/upload/thumb.webp" || items[0].Comment != 4 || items[0].Like != 9 || !items[0].Liked || items[0].Writer.Name != "sirini" {
		t.Fatalf("unexpected enriched home items: %+v", items)
	}
}
