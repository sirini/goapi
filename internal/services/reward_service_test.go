package services

import (
	"errors"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

type fakeRewardRepo struct {
	updatedLevel  int
	postCount     int
	commentCount  int
	reactionCount int
	helpfulRows   map[string]bool
	commentMeta   map[uint][3]uint // boardUid, postUid, writerUid
	mentionUids   []uint
	history       []models.PointHistoryItem
}

func (r *fakeRewardRepo) UpdateUserLevel(_ uint, level int) (bool, error) {
	if level >= 9 {
		return false, nil
	}
	r.updatedLevel = level
	return true, nil
}
func (r *fakeRewardRepo) GetPointHistory(uint, int) ([]models.PointHistoryItem, error) {
	return r.history, nil
}
func (r *fakeRewardRepo) CountUserPosts(uint, int) int    { return r.postCount }
func (r *fakeRewardRepo) CountUserComments(uint, int) int { return r.commentCount }
func (r *fakeRewardRepo) CountPostReactions(uint) int {
	return r.reactionCount
}
func (r *fakeRewardRepo) FindUserUidsByNames([]string) ([]uint, error) {
	return r.mentionUids, nil
}
func (r *fakeRewardRepo) InsertCommentHelpful(commentUid uint, userUid uint) (bool, error) {
	if r.helpfulRows == nil {
		r.helpfulRows = map[string]bool{}
	}
	key := string(rune(commentUid)) + ":" + string(rune(userUid))
	if r.helpfulRows[key] {
		return false, nil
	}
	r.helpfulRows[key] = true
	return true, nil
}
func (r *fakeRewardRepo) CountCommentHelpful(uint) int {
	return len(r.helpfulRows)
}
func (r *fakeRewardRepo) GetCommentMeta(commentUid uint) (uint, uint, uint, error) {
	meta, ok := r.commentMeta[commentUid]
	if !ok {
		return 0, 0, 0, errors.New("not found")
	}
	return meta[0], meta[1], meta[2], nil
}

type fakeRewardUserRepo struct {
	repositories.UserRepository
	level int
	point int
}

func (r *fakeRewardUserRepo) GetUserLevelPoint(uint) (int, int) { return r.level, r.point }
func (r *fakeRewardUserRepo) ApplyPointChange(param models.UpdatePointParam) error {
	r.point += param.Point
	return nil
}

func TestAutoLevelUpNeverPromotesToAdmin(t *testing.T) {
	rewardRepo := &fakeRewardRepo{}
	userRepo := &fakeRewardUserRepo{level: 1, point: 999999}
	svc := NewNuboRewardService(&repositories.Repository{
		Reward: rewardRepo,
		User:   userRepo,
	}, nil)

	newLv, ok := svc.EvaluateAutoLevelUp(7)
	if !ok || newLv != 8 || rewardRepo.updatedLevel != 8 {
		t.Fatalf("expected auto level cap at 8, got level=%d ok=%v updated=%d", newLv, ok, rewardRepo.updatedLevel)
	}

	// Admin (Lv.9) must never be modified by auto-level
	userRepo.level = 9
	rewardRepo.updatedLevel = 0
	if lv, ok := svc.EvaluateAutoLevelUp(1); ok || lv != 9 || rewardRepo.updatedLevel != 0 {
		t.Fatalf("admin level should never be touched: lv=%d ok=%v updated=%d", lv, ok, rewardRepo.updatedLevel)
	}
}

func TestUserPointSummaryComputesProgressPercent(t *testing.T) {
	svc := NewNuboRewardService(&repositories.Repository{
		Reward: &fakeRewardRepo{},
		User:   &fakeRewardUserRepo{level: 2, point: 100}, // Lv2 starts at 50, Lv3 at 150 -> 50%
	}, nil)

	summary, err := svc.GetUserPointSummary(7, 20)
	if err != nil {
		t.Fatal(err)
	}
	if summary.NextLevel != 3 || summary.PointsToNextLevel != 50 || summary.ProgressPercent != 50 {
		t.Fatalf("unexpected progress summary: %+v", summary)
	}
}

func TestExtractMentionNamesDeduplicatesAndStripsHTML(t *testing.T) {
	names := ExtractMentionNames(`<p>@sirini 안녕하세요! @Alice, 그리고 @sirini 다시 불러요. email@test.com 은 제외.</p>`)
	if len(names) != 2 || names[0] != "sirini" || names[1] != "Alice" {
		t.Fatalf("unexpected extracted mentions: %+v", names)
	}
}

func TestMarkCommentHelpfulPreventsSelfAndRewardsOnce(t *testing.T) {
	rewardRepo := &fakeRewardRepo{
		commentMeta: map[uint][3]uint{42: {1, 10, 9}},
	}
	userRepo := &fakeRewardUserRepo{level: 1, point: 46}
	comments := reactionAccessCommentRepo{postStatus: map[uint]models.Status{10: models.CONTENT_NORMAL}}
	svc := NewNuboRewardService(&repositories.Repository{
		Reward:    rewardRepo,
		User:      userRepo,
		Comment:   comments,
		BoardView: reactionAccessBoardViewRepo{},
		Auth:      writableDenyAuthRepo{},
	}, nil)

	// 읽을 수 없는 비밀글의 댓글에는 추천할 수 없다.
	comments.postStatus[10] = models.CONTENT_SECRET
	if _, err := svc.MarkCommentHelpful(7, 42); !errors.Is(err, ErrCommentMissing) {
		t.Fatalf("helpful mark on an unreadable post = %v, want ErrCommentMissing", err)
	}
	comments.postStatus[10] = models.CONTENT_NORMAL

	// Self helpful rejected
	if _, err := svc.MarkCommentHelpful(9, 42); !errors.Is(err, ErrSelfHelpful) {
		t.Fatalf("expected ErrSelfHelpful, got %v", err)
	}

	// First helpful from user 7 awards +5pt (46 -> 51 => triggers auto level up to Lv.2!)
	res, err := svc.MarkCommentHelpful(7, 42)
	if err != nil {
		t.Fatalf("MarkCommentHelpful failed: %v", err)
	}
	if !res.Added || res.PointsAwarded != 5 || userRepo.point != 51 || rewardRepo.updatedLevel != 2 {
		t.Fatalf("unexpected helpful result: %+v (point=%d level=%d)", res, userRepo.point, rewardRepo.updatedLevel)
	}

	// Repeat helpful from same user 7 does NOT award points again
	res2, err := svc.MarkCommentHelpful(7, 42)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Added || res2.PointsAwarded != 0 || userRepo.point != 51 {
		t.Fatalf("repeat helpful should be idempotent: %+v (point=%d)", res2, userRepo.point)
	}
}
