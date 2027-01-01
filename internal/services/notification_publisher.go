package services

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

type notificationPublisher struct {
	repos  *repositories.Repository
	sender PushSender
}

func newNotificationPublisher(repos *repositories.Repository, sender PushSender) *notificationPublisher {
	return &notificationPublisher{repos: repos, sender: sender}
}

func (p *notificationPublisher) Save(param models.InsertNotificationParam, deduplicate bool) {
	if param.ActionUserUid == param.TargetUserUid {
		return
	}
	if p.muted(param.TargetUserUid, param.NotiType) || p.closed(param) {
		return
	}
	if deduplicate && p.repos.Noti.IsNotiAdded(param) {
		return
	}
	p.repos.Noti.InsertNotification(param)
	p.send(param)
}

// 다른 회원의 행동이 아니라 내 활동의 결과를 나에게 알린다.
func (p *notificationPublisher) SaveOwn(userUid uint, notiType models.Noti, postUid uint) {
	if p == nil || p.repos.Noti == nil || userUid < 1 || p.muted(userUid, notiType) {
		return
	}
	param := models.InsertNotificationParam{ActionUserUid: userUid, TargetUserUid: userUid, NotiType: notiType, PostUid: postUid}
	p.repos.Noti.InsertNotification(param)
	p.send(param)
}

// 회원 그룹에만 연 게시판의 소식은 그룹에서 빠진 회원에게 알리지 않는다.
func (p *notificationPublisher) closed(param models.InsertNotificationParam) bool {
	return param.PostUid > 0 && len(boardGates(p.repos)) > 0 &&
		checkGate(p.repos, p.repos.Noti.FindBoardUidByPostUid(param.PostUid), param.TargetUserUid, models.BOARD_ACTION_VIEW) != nil
}

// 회원이 받지 않기로 한 종류인지. 확인하지 못하면 보낸다.
func (p *notificationPublisher) muted(userUid uint, notiType models.Noti) bool {
	return p.repos.NotiMute != nil && p.repos.NotiMute.IsMuted(userUid, notiType)
}

func (p *notificationPublisher) send(param models.InsertNotificationParam) {
	if p.repos.Push == nil {
		return
	}
	installationIDs, err := p.repos.Push.FindTokens(param.TargetUserUid)
	if err != nil || len(installationIDs) == 0 {
		return
	}
	name, _ := p.repos.Noti.FindUserNameProfileByUid(param.ActionUserUid)
	boardId := ""
	if boardUid := p.repos.Noti.FindBoardUidByPostUid(param.PostUid); boardUid > 0 {
		boardId, _ = p.repos.Noti.FindBoardIdTypeByUid(boardUid)
	}
	message := PushMessage{
		Title: configs.Env.Title,
		Body:  notificationBody(utils.Unescape(name), param.NotiType),
		Data: map[string]string{
			"type":        strconv.Itoa(int(param.NotiType)),
			"postUid":     strconv.FormatUint(uint64(param.PostUid), 10),
			"commentUid":  strconv.FormatUint(uint64(param.CommentUid), 10),
			"fromUserUid": strconv.FormatUint(uint64(param.ActionUserUid), 10),
			// 앱이 사진·소식 중 어느 화면을 열지 정한다. 게시글과 무관한 알림이면 빈 문자열이다.
			"boardId": boardId,
		},
	}

	// 알림 저장 응답을 지연시키지 않되 외부 호출이 무한정 남지 않도록 제한한다.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		invalid, sendErr := p.sender.Send(ctx, installationIDs, message)
		if len(invalid) > 0 {
			if removeErr := p.repos.Push.RemoveDevices(invalid); removeErr != nil {
				log.Printf("push: failed to remove invalid installations: %v", removeErr)
			}
		}
		if sendErr != nil {
			log.Printf("push: failed to deliver notification to user %d: %v", param.TargetUserUid, sendErr)
		}
	}()
}

func notificationBody(name string, notificationType models.Noti) string {
	if own := map[models.Noti]string{
		models.NOTI_DEAL_CLOSED:         "회원 제보로 내 구매 글이 종료로 바뀌었습니다. 아직 살 수 있다면 다시 열어 주세요",
		models.NOTI_DEAL_POPULAR:        "내 구매 정보가 추천을 받아 포인트를 받았습니다",
		models.NOTI_LEVEL_UP:            "레벨이 올랐습니다. 새로 할 수 있는 일을 확인해 보세요",
		models.NOTI_REMINDER:            "다시 보기로 한 글을 볼 시간입니다",
		models.NOTI_SPOTLIGHT:           "내 글이 첫 화면에 다시 소개됐습니다",
		models.NOTI_STICKER_REVIEWED:    "올린 이모티콘의 검토가 끝났습니다",
		models.NOTI_POST_PUBLISHED:      "예약한 글이 올라갔습니다",
		models.NOTI_PUBLISH_FAILED:      "예약한 글을 올리지 못했습니다. 임시 저장함에서 까닭을 확인해 주세요",
		models.NOTI_SUGGESTION_REVIEWED: "보낸 제안을 운영자가 확인했습니다",
	}[notificationType]; own != "" {
		return own
	}
	if name == "" {
		name = "누군가"
	}
	action := map[models.Noti]string{
		models.NOTI_LIKE_POST:       "내 사진을 좋아합니다",
		models.NOTI_LIKE_COMMENT:    "내 댓글을 좋아합니다",
		models.NOTI_LEAVE_COMMENT:   "내 사진에 댓글을 남겼습니다",
		models.NOTI_REPLY_COMMENT:   "내 댓글에 답글을 남겼습니다",
		models.NOTI_CHAT_MESSAGE:    "나에게 메시지를 보냈습니다",
		models.NOTI_TRADE_PRICE:     "관심 거래의 가격을 바꿨습니다",
		models.NOTI_TRADE_STATUS:    "관심 거래의 상태를 바꿨습니다",
		models.NOTI_TRADE_REQUEST:   "거래 확인을 요청했습니다",
		models.NOTI_TRADE_CONFIRMED: "거래를 확인했습니다",
		models.NOTI_TRADE_REVIEW:    "거래 후기를 남겼습니다",
		models.NOTI_DEAL_REPORT:     "내 구매 정보가 끝난 것 같다고 알려 주었습니다",
		models.NOTI_KEYWORD:         "관심 키워드가 들어간 글을 올렸습니다",
		models.NOTI_SUGGESTION_NEW:  "새 제안을 보냈습니다",
	}[notificationType]
	if action == "" {
		action = "새로운 활동을 남겼습니다"
	}
	return fmt.Sprintf("%s님이 %s", name, action)
}
