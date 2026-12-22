package services

import (
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

type writableDenyAuthRepo struct {
	repositories.AuthRepository
}

func (writableDenyAuthRepo) CheckPermissionByUid(uint, uint) bool { return false }
func (writableDenyAuthRepo) CheckPermissionForAction(uint, models.UserAction) bool {
	return true
}

func TestCheckPostAccess(t *testing.T) {
	cases := []struct {
		name    string
		status  models.Status
		banned  bool
		level   int
		userUid uint
		wantErr string
	}{
		{"open post", models.CONTENT_NORMAL, false, 1, 7, ""},
		{"removed post", models.CONTENT_REMOVED, false, 1, 7, "not available"},
		{"blocked by writer", models.CONTENT_NORMAL, true, 1, 7, "blocked by writer"},
		{"below view level", models.CONTENT_NORMAL, false, 0, 7, "level restriction"},
		{"someone else's secret", models.CONTENT_SECRET, false, 1, 7, "no permission"},
		{"own secret", models.CONTENT_SECRET, false, 1, 2, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repos := &repositories.Repository{
				Auth:    writableDenyAuthRepo{},
				User:    reactionAccessUserRepo{level: tc.level},
				Comment: reactionAccessCommentRepo{postStatus: map[uint]models.Status{10: tc.status}},
				BoardView: reactionAccessBoardViewRepo{
					postBoard: map[uint]uint{10: 1},
					needLevel: 1,
					needPoint: -100, // 이미 낸 보기 포인트를 다시 요구하지 않는다.
					banned:    map[uint]bool{10: tc.banned},
					writerOf:  map[uint]uint{10: 2},
				},
			}
			err := checkPostAccess(repos, 1, 10, tc.userUid)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			// 댓글 읽기와 쓰기도 같은 규칙을 따라야 한다.
			comments := NewNuboCommentService(repos)
			if _, err := comments.List(models.CommentListParam{BoardUid: 1, PostUid: 10, UserUid: tc.userUid, Page: 1, Limit: 10}); err == nil {
				t.Fatal("comments of an unreadable post were listed")
			}
			if _, err := comments.Write(models.CommentWriteParam{BoardUid: 1, PostUid: 10, UserUid: tc.userUid, Content: "<p>hello there</p>"}); err == nil {
				t.Fatal("a comment was accepted on an unreadable post")
			}
		})
	}
}
