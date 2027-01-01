package services

import (
	"errors"
	"fmt"
	"log"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/templates"
	"github.com/sirini/goapi/pkg/utils"
)

type CommentService interface {
	Like(param models.CommentLikeParam) error
	SetReaction(param models.CommentReactionParam) (models.ReactionState, error)
	List(param models.CommentListParam) (models.CommentListResult, error)
	Modify(param models.CommentModifyParam) error
	PostUidOf(commentUid uint) uint
	Remove(param models.CommentRemoveParam) error
	Reply(param models.CommentReplyParam) (uint, error)
	Write(param models.CommentWriteParam) (uint, error)
}

type NuboCommentService struct {
	repos         *repositories.Repository
	mailer        utils.Mailer
	notifications *notificationPublisher
	reward        RewardService
	policy        PolicyService
	consent       *NuboConsentService
}

// 리포지토리 묶음 주입받기
func NewNuboCommentService(repos *repositories.Repository) *NuboCommentService {
	return newNuboCommentService(repos, utils.NewResendMailer())
}

func newNuboCommentService(repos *repositories.Repository, mailer utils.Mailer) *NuboCommentService {
	return &NuboCommentService{
		repos:         repos,
		mailer:        mailer,
		notifications: newNotificationPublisher(repos, disabledPushSender{}),
	}
}

// 댓글에 좋아요 클릭하기
func (s *NuboCommentService) Like(param models.CommentLikeParam) error {
	if !s.repos.Comment.IsCommentInBoard(param.CommentUid, param.BoardUid) {
		return fmt.Errorf("comment does not belong to this board")
	}
	// liked:false가 접근 검사 전에 조기 성공하지 않도록 자격을 먼저 확인한다.
	if err := s.checkCommentReactionAccess(param.CommentUid, param.BoardUid, param.UserUid); err != nil {
		return err
	}
	if !param.Liked {
		// 현재 종류가 like일 때만 취소하고, 다른 리액션은 건드리지 않는다.
		if s.repos.Comment.GetCommentUserReaction(param.CommentUid, param.UserUid) != models.REACTION_LIKE {
			return nil
		}
	}
	_, err := s.SetReaction(models.CommentReactionParam{
		BoardUid: param.BoardUid, CommentUid: param.CommentUid, UserUid: param.UserUid,
		Reaction: models.REACTIONS.LIKE, ReactionIsNull: !param.Liked,
	})
	return err
}

// 댓글에 다중 리액션 남기기
func (s *NuboCommentService) SetReaction(param models.CommentReactionParam) (models.ReactionState, error) {
	if !s.repos.Comment.IsCommentInBoard(param.CommentUid, param.BoardUid) {
		return models.ReactionState{}, fmt.Errorf("comment does not belong to this board")
	}
	if err := s.checkCommentReactionAccess(param.CommentUid, param.BoardUid, param.UserUid); err != nil {
		return models.ReactionState{}, err
	}
	code := models.REACTION_NONE
	if param.ReactionIsNull {
		// 취소(null)는 활성 행을 0으로 바꾼다. 취소할 상태가 없으면 무변경으로 성공한다.
		if s.repos.Comment.GetCommentUserReaction(param.CommentUid, param.UserUid) == models.REACTION_NONE {
			state, err := s.repos.Comment.GetCommentReactionState(param.CommentUid, param.UserUid)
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
	if code == models.REACTION_LIKE {
		postUid, targetUserUid := s.repos.Comment.FindPostUserUidByUid(param.CommentUid)
		param.TargetUserUid = targetUserUid
		param.Notify = param.UserUid != targetUserUid
		changed, err := s.repos.Comment.SetCommentReaction(param)
		if err != nil {
			return models.ReactionState{}, err
		}
		state, err := s.repos.Comment.GetCommentReactionState(param.CommentUid, param.UserUid)
		if err != nil {
			return models.ReactionState{}, err
		}
		if changed && param.Notify {
			s.notifications.Save(models.InsertNotificationParam{
				ActionUserUid: param.UserUid,
				TargetUserUid: targetUserUid,
				NotiType:      models.NOTI_LIKE_COMMENT,
				PostUid:       postUid,
				CommentUid:    param.CommentUid,
			}, true)
		}
		return state, nil
	}
	if _, err := s.repos.Comment.SetCommentReaction(param); err != nil {
		return models.ReactionState{}, err
	}
	return s.repos.Comment.GetCommentReactionState(param.CommentUid, param.UserUid)
}

// 댓글 리액션은 삭제된 댓글(답글 자리만 남은 경우 포함)과 열람 자격이 없는 부모 게시글을 거부한다.
// 포인트는 차감하지 않고 열람 가능 여부만 확인한다.
func (s *NuboCommentService) checkCommentReactionAccess(commentUid uint, boardUid uint, userUid uint) error {
	if status := s.repos.Comment.GetCommentStatus(commentUid); status == models.CONTENT_REMOVED {
		return fmt.Errorf("comment has been removed")
	}
	if err := refuseAnonymous(s.repos, boardUid); err != nil {
		return err
	}
	postUid, _ := s.repos.Comment.FindPostUserUidByUid(commentUid)
	if err := checkPostAccess(s.repos, boardUid, postUid, userUid); err != nil {
		return err
	}
	_, userPt := s.repos.User.GetUserLevelPoint(userUid)
	_, needPt := s.repos.BoardView.GetNeededLevelPoint(boardUid, models.BOARD_ACTION_VIEW)
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return fmt.Errorf("not enough point")
	}
	return nil
}

// 댓글 목록 가져오기
func (s *NuboCommentService) List(param models.CommentListParam) (models.CommentListResult, error) {
	result := models.CommentListResult{}
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return result, fmt.Errorf("post does not belong to this board")
	}
	if err := checkPostAccess(s.repos, param.BoardUid, param.PostUid, param.UserUid); err != nil {
		return result, err
	}
	if param.Page < 1 {
		param.Page = 1
	}
	param.Limit = min(param.Limit, maxPublicBunch)

	result.BoardUid = param.BoardUid
	result.TotalCommentCount = s.repos.Board.GetCommentCount(param.PostUid)
	comments, err := s.repos.Comment.GetComments(param)
	if err != nil {
		return result, err
	}
	hideSecretComments(s.repos, comments, param.BoardUid, param.PostUid, param.UserUid)
	nameAnonymousComments(s.repos, param.BoardUid, param.PostUid, comments)
	attachFeaturedBadgesToComments(s.repos.Badge, comments)
	result.Comments = comments
	return result, nil
}

// 글쓴이가 댓글을 닫아 둔 글
var ErrCommentsClosed = errors.New("comments are closed")

const secretCommentContent = "A secret comment"

// 비밀 댓글은 댓글쓴이와 글쓴이, 게시판 관리자, 그리고 답글이면 원래 댓글을 쓴 사람만 읽을 수 있다. 댓글을 내보내는 곳은 모두 이 함수를 거쳐야 한다.
func hideSecretComments(repos *repositories.Repository, comments []models.CommentItem, boardUid uint, postUid uint, userUid uint) {
	asked, allowed := false, false
	writers := make(map[uint]uint, len(comments))
	for i := range comments {
		writers[comments[i].Uid] = comments[i].Writer.UserUid
	}
	repliedToMe := func(parentUid uint) bool {
		if userUid < 1 || parentUid < 1 {
			return false
		}
		// 원래 댓글은 앞쪽에 있을 수 있다.
		writerUid, found := writers[parentUid]
		if !found {
			_, writerUid = repos.Comment.FindPostUserUidByUid(parentUid)
			writers[parentUid] = writerUid
		}
		return writerUid == userUid
	}
	for i := range comments {
		comment := &comments[i]
		if comment.Status != models.CONTENT_SECRET || (userUid > 0 && comment.Writer.UserUid == userUid) {
			continue
		}
		if !asked {
			asked = true
			allowed = userUid > 0 && (repos.Auth.CheckPermissionByUid(userUid, boardUid) ||
				repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid))
		}
		if !allowed && !repliedToMe(comment.ParentUid) {
			comment.Content, comment.Hidden = secretCommentContent, true
		}
	}
}

// 댓글이 달린 글 번호
func (s *NuboCommentService) PostUidOf(commentUid uint) uint {
	postUid, _ := s.repos.Comment.FindPostUserUidByUid(commentUid)
	return postUid
}

// 기존 댓글 수정하기
func (s *NuboCommentService) Modify(param models.CommentModifyParam) error {
	if !s.repos.Comment.IsCommentInPost(param.ModifyTargetUid, param.PostUid, param.BoardUid) {
		return fmt.Errorf("comment does not belong to this post")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, param.BoardUid, models.TABLE_COMMENT, param.ModifyTargetUid, param.UserUid, param.AnonymousKey)
	if err != nil {
		return err
	}
	if anonymous && !isAuthor {
		return ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return fmt.Errorf("you have no permission to edit this comment")
	}
	if err := checkGate(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_COMMENT); err != nil {
		return err
	}
	if err := checkCommentLock(s.repos, param.BoardUid, param.ModifyTargetUid, isAdmin); err != nil {
		return err
	}
	if s.repos.Comment.GetCommentStatus(param.ModifyTargetUid) == models.CONTENT_REMOVED {
		return fmt.Errorf("comment has been removed")
	}
	if !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT) {
		return fmt.Errorf("you have no permission to edit a comment")
	}
	stripped := stripStickers(param.Content, storedText(s.repos, models.TABLE_COMMENT, param.ModifyTargetUid))
	if stripped != param.Content && len(stripped) < 10 {
		return fmt.Errorf("content is too short")
	}
	param.Content = stripped
	if s.policy != nil {
		userLv, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		if err := s.policy.CheckAffiliateLinks(userLv, false, storedText(s.repos, models.TABLE_COMMENT, param.ModifyTargetUid), param.Content); err != nil {
			return err
		}
		if err := s.policy.CheckCommentModification(param.UserUid, userLv, param.Content); err != nil {
			return err
		}
	}
	s.repos.Comment.UpdateComment(param.ModifyTargetUid, param.Content, anonymous)
	if param.IsSecret != nil && !anonymous {
		return s.repos.Comment.UpdateCommentSecret(param.ModifyTargetUid, *param.IsSecret)
	}
	return nil
}

// 댓글 삭제하기
func (s *NuboCommentService) Remove(param models.CommentRemoveParam) error {
	if !s.repos.Comment.IsCommentInBoard(param.RemoveTargetUid, param.BoardUid) {
		return fmt.Errorf("comment does not belong to this board")
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	isAuthor, anonymous, err := contentAuthor(s.repos, param.BoardUid, models.TABLE_COMMENT, param.RemoveTargetUid, param.UserUid, param.AnonymousKey)
	if err != nil {
		return err
	}
	if anonymous && !isAdmin && !isAuthor {
		return ErrAnonymousKey
	}
	if !isAdmin && !isAuthor {
		return fmt.Errorf("you have no permission to remove this comment")
	}
	if err := checkCommentLock(s.repos, param.BoardUid, param.RemoveTargetUid, isAdmin); err != nil {
		return err
	}

	if hasReply := s.repos.Comment.HasReplyComment(param.RemoveTargetUid); hasReply {
		s.repos.Comment.UpdateComment(param.RemoveTargetUid, "(deleted)", anonymous)
	} else {
		s.repos.Comment.RemoveComment(param.RemoveTargetUid)
		if anonymous && isAuthor {
			return s.repos.Anonymous.Erase(models.TABLE_COMMENT, param.RemoveTargetUid)
		}
	}
	return nil
}

// 새로운 답글 작성하기
// 대상의 스레드 루트를 reply_uid로 유지하고 직계 부모·깊이를 parent_uid·depth로 저장한다.
// 구 앱이 루트에만 답글을 다는 한 결과는 기존 2단계 계약과 동일하다.
func (s *NuboCommentService) Reply(param models.CommentReplyParam) (uint, error) {
	if !s.repos.Comment.IsCommentInPost(param.ReplyTargetUid, param.PostUid, param.BoardUid) {
		return models.FAILED, fmt.Errorf("reply target does not belong to this post")
	}
	info := s.repos.Comment.GetCommentThreadInfo(param.ReplyTargetUid)
	threadRoot := info.ReplyUid
	if threadRoot == 0 {
		threadRoot = param.ReplyTargetUid
	}
	return s.writeThread(param.CommentWriteParam, threadRoot, param.ReplyTargetUid, info.Depth+1)
}

// 새로운 댓글 작성하기
func (s *NuboCommentService) Write(param models.CommentWriteParam) (uint, error) {
	return s.writeThread(param, 0, 0, 0)
}

func (s *NuboCommentService) writeThread(param models.CommentWriteParam, replyUid uint, parentUid uint, depth uint) (uint, error) {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) {
		return models.FAILED, fmt.Errorf("post does not belong to this board")
	}
	if hasPerm := s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT); !hasPerm {
		return models.FAILED, fmt.Errorf("you have no permission to write a comment")
	}
	if err := checkPostAccess(s.repos, param.BoardUid, param.PostUid, param.UserUid); err != nil {
		return models.FAILED, err
	}

	if s.repos.Comment.CommentsClosed(param.PostUid) {
		return models.FAILED, ErrCommentsClosed
	}
	writerUid, err := anonymousWriter(s.repos, param.BoardUid)
	if err != nil {
		return models.FAILED, err
	}
	if writerUid > 0 {
		if !anonymousKeyPattern.MatchString(param.AnonymousKey) {
			return models.FAILED, ErrAnonymousNoKey
		}
		if param.StickerUid > 0 {
			// 가진 이모티콘으로 누구인지 짐작할 수 있다.
			return models.FAILED, ErrAnonymousOff
		}
		open := false
		param.Anonymous, param.IsSecret = true, &open
	}
	if param.IsSecret == nil && parentUid > 0 {
		// 답글에는 원래 댓글이 인용되므로 비밀 댓글의 내용이 드러나지 않게 한다.
		secret := s.repos.Comment.GetCommentStatus(parentUid) == models.CONTENT_SECRET
		param.IsSecret = &secret
	}

	userLv, userPt, needPt, err := checkBoardAction(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_COMMENT)
	if err != nil {
		return models.FAILED, err
	}
	if needPt < 0 && userPt < utils.Abs(needPt) {
		return models.FAILED, fmt.Errorf("not enough point")
	}
	content, err := s.composeContent(param)
	if err != nil {
		return models.FAILED, err
	}
	param.Content = content
	if s.policy != nil {
		if err := s.policy.CheckAffiliateLinks(userLv, false, "", param.Content); err != nil {
			return models.FAILED, err
		}
		if err := s.policy.CheckCommentSubmission(param.UserUid, userLv, param.Content); err != nil {
			return models.FAILED, err
		}
	}
	point := models.UpdatePointParam{
		UserUid:  param.UserUid,
		BoardUid: param.BoardUid,
		Action:   models.POINT_ACTION_COMMENT,
		Point:    needPt,
	}
	if param.Anonymous {
		if err := reserveAnonymous(anonymousComments, param.UserUid); err != nil {
			return models.FAILED, err
		}
		// 여기부터는 누가 썼는지 알 수 없다. 알림을 받을 회원도 알 수 없다.
		param.UserUid, point = writerUid, models.UpdatePointParam{}
	}
	insertId, err := s.repos.Comment.InsertComment(param, replyUid, parentUid, depth, point)
	if err != nil {
		return models.FAILED, err
	}
	if param.Anonymous {
		return insertId, nil
	}
	grantAchievement(s.repos.Badge, param.UserUid, models.BADGE_FIRST_COMMENT, "comment", insertId)
	// 같은 사람을 @멘션해도 알림이 겹치지 않도록 답글 알림을 멘션보다 먼저 남긴다.
	repliedUserUid := s.notifyReply(param, parentUid, insertId)
	if s.reward != nil {
		s.reward.OnCommentCreated(param.UserUid, param.PostUid, insertId, param.Content)
	}

	targetUserUid := s.repos.Comment.GetPostWriterUid(param.PostUid)
	if param.UserUid != targetUserUid {
		// 글 작성자가 답글을 받은 사람이면 이미 답글 알림을 받았다.
		if targetUserUid != repliedUserUid {
			s.notifications.Save(models.InsertNotificationParam{
				ActionUserUid: param.UserUid,
				TargetUserUid: targetUserUid,
				NotiType:      models.NOTI_LEAVE_COMMENT,
				PostUid:       param.PostUid,
				CommentUid:    insertId,
			}, false)
		}

		if s.mailer.Configured() && checkGate(s.repos, param.BoardUid, targetUserUid, models.BOARD_ACTION_VIEW) == nil {
			writerInfo := s.repos.Auth.FindMyInfoByUid(targetUserUid)
			address, invite := s.consent.CommentMail(targetUserUid, writerInfo.Id)
			commenterInfo := s.repos.Admin.FindWriterByUid(param.UserUid)
			config := s.repos.Board.GetBoardConfig(param.BoardUid)
			commentURL := fmt.Sprintf("%s/board/%s/%d", siteURL(), config.Id, param.PostUid)
			excerpt := utils.CutString(utils.PlainText(param.Content), 240)
			if excerpt == "" && param.StickerUid > 0 {
				excerpt = "[이모티콘]"
			}
			html, text, renderErr := templates.RenderTransactionalMail(templates.MailContent{
				SiteName:    configs.Env.Title,
				SiteURL:     siteURL(),
				Preheader:   fmt.Sprintf("%s님이 내 글에 댓글을 남겼습니다.", utils.Unescape(commenterInfo.Name)),
				Label:       "New comment",
				Heading:     "내 글에 새 댓글이 달렸습니다",
				Greeting:    fmt.Sprintf("안녕하세요, %s님.", utils.Unescape(writerInfo.Name)),
				Body:        fmt.Sprintf("%s님이 %s 게시판의 내 글에 댓글을 남겼습니다.", utils.Unescape(commenterInfo.Name), utils.Unescape(config.Name)),
				Highlight:   excerpt,
				ActionLabel: "댓글 확인하기",
				ActionURL:   commentURL,
				Notice:      "이 알림은 내 글에 새 댓글이 등록되어 발송되었습니다.",
				FooterLabel: invite.Label,
				FooterURL:   invite.URL,
			})
			if renderErr != nil {
				log.Printf("mail: failed to render comment notification %d: %v", insertId, renderErr)
			} else if address != "" {
				go func() {
					delivery, err := s.mailer.Send(models.MailMessage{
						To:             address,
						Subject:        fmt.Sprintf("[%s] 내 글에 새 댓글이 달렸습니다", configs.Env.Title),
						HTML:           html,
						Text:           text,
						IdempotencyKey: fmt.Sprintf("comment-notification/%d", insertId),
						Tags:           map[string]string{"type": "comment-notification"},
					})
					if err != nil {
						log.Printf("mail: comment notification %d delivery failed: %v", insertId, err)
						return
					}
					log.Printf("mail: comment notification %d accepted by %s as %s", insertId, delivery.Provider, delivery.MessageID)
				}()
			}
		}
	}

	return insertId, nil
}

// 답글이 달린 댓글의 작성자에게 알리고 그 회원 번호를 반환한다. 알릴 사람이 없으면 0이다.
func (s *NuboCommentService) notifyReply(param models.CommentWriteParam, parentUid uint, replyUid uint) uint {
	if parentUid == 0 || s.repos.Comment.GetCommentStatus(parentUid) == models.CONTENT_REMOVED {
		return 0
	}
	_, parentUserUid := s.repos.Comment.FindPostUserUidByUid(parentUid)
	if parentUserUid == 0 || parentUserUid == param.UserUid {
		return 0
	}
	s.notifications.Save(models.InsertNotificationParam{
		ActionUserUid: param.UserUid,
		TargetUserUid: parentUserUid,
		NotiType:      models.NOTI_REPLY_COMMENT,
		PostUid:       param.PostUid,
		CommentUid:    replyUid,
	}, false)
	return parentUserUid
}
