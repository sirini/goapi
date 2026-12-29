package services

import (
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type disabledReplyMailer struct{ utils.Mailer }

func (disabledReplyMailer) Configured() bool { return false }

type replyCommentRepo struct {
	repositories.CommentRepository
	writers    map[uint]uint
	statuses   map[uint]models.Status
	postWriter uint
}

func (r replyCommentRepo) IsCommentInPost(uint, uint, uint) bool { return true }
func (r replyCommentRepo) GetCommentThreadInfo(uint) models.CommentThreadInfo {
	return models.CommentThreadInfo{}
}
func (r replyCommentRepo) CommentsClosed(uint) bool         { return false }
func (r replyCommentRepo) GetPostStatus(uint) models.Status { return models.CONTENT_NORMAL }
func (r replyCommentRepo) GetCommentStatus(uid uint) models.Status {
	return r.statuses[uid]
}
func (r replyCommentRepo) FindPostUserUidByUid(uid uint) (uint, uint) { return 10, r.writers[uid] }
func (r replyCommentRepo) GetPostWriterUid(uint) uint                 { return r.postWriter }
func (r replyCommentRepo) InsertComment(models.CommentWriteParam, uint, uint, uint, models.UpdatePointParam) (uint, error) {
	return 99, nil
}

type replyAuthRepo struct{ repositories.AuthRepository }

func (replyAuthRepo) CheckPermissionForAction(uint, models.UserAction) bool { return true }

type replyNotiRepo struct {
	repositories.NotiRepository
	saved []models.InsertNotificationParam
}

func (r *replyNotiRepo) InsertNotification(param models.InsertNotificationParam) {
	r.saved = append(r.saved, param)
}

func TestReplyNotifiesParentCommentWriter(t *testing.T) {
	const actor, parentWriter, postWriter = uint(2), uint(1), uint(149)
	tests := []struct {
		name       string
		actor      uint
		postWriter uint
		status     models.Status
		reply      bool
		want       map[uint]models.Noti
	}{
		{"reply notifies both writers", actor, postWriter, models.CONTENT_NORMAL, true,
			map[uint]models.Noti{parentWriter: models.NOTI_REPLY_COMMENT, postWriter: models.NOTI_LEAVE_COMMENT}},
		{"post writer who is replied to gets one", actor, parentWriter, models.CONTENT_NORMAL, true,
			map[uint]models.Noti{parentWriter: models.NOTI_REPLY_COMMENT}},
		{"replying to myself stays silent", parentWriter, parentWriter, models.CONTENT_NORMAL, true,
			map[uint]models.Noti{}},
		{"removed comment is skipped", actor, postWriter, models.CONTENT_REMOVED, true,
			map[uint]models.Noti{postWriter: models.NOTI_LEAVE_COMMENT}},
		{"plain comment is unchanged", actor, postWriter, models.CONTENT_NORMAL, false,
			map[uint]models.Noti{postWriter: models.NOTI_LEAVE_COMMENT}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			noti := &replyNotiRepo{}
			s := newNuboCommentService(&repositories.Repository{
				Auth:      replyAuthRepo{},
				BoardView: reactionAccessBoardViewRepo{postBoard: map[uint]uint{10: 3}},
				User:      reactionAccessUserRepo{level: 9},
				Noti:      noti,
				Comment: replyCommentRepo{
					writers:    map[uint]uint{30: parentWriter},
					statuses:   map[uint]models.Status{30: tt.status},
					postWriter: tt.postWriter,
				},
			}, disabledReplyMailer{})
			write := models.CommentWriteParam{BoardUid: 3, PostUid: 10, UserUid: tt.actor, Content: "답글"}
			var err error
			if tt.reply {
				_, err = s.Reply(models.CommentReplyParam{CommentWriteParam: write, ReplyTargetUid: 30})
			} else {
				_, err = s.Write(write)
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(noti.saved) != len(tt.want) {
				t.Fatalf("saved %+v, want %v", noti.saved, tt.want)
			}
			for _, saved := range noti.saved {
				if kind, ok := tt.want[saved.TargetUserUid]; !ok || kind != saved.NotiType || saved.CommentUid != 99 {
					t.Fatalf("unexpected notification %+v, want %v", saved, tt.want)
				}
			}
		})
	}
}
