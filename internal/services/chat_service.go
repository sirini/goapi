package services

import (
	"errors"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var ErrChatBlocked = errors.New("chat is unavailable because of a block relation")

type ChatService interface {
	GetChattingList(userUid uint, limit uint) ([]models.ChatItem, error)
	GetChattingHistory(actionUserUid uint, targetUserUid uint, limit uint) ([]models.ChatHistory, error)
	SaveChatMessage(actionUserUid uint, param models.ChatSendMessage) (uint, error)
	MarkChatRead(actionUserUid uint, targetUserUid uint, throughUid uint) (models.ChatReadResult, error)
}

type NuboChatService struct {
	repos         *repositories.Repository
	notifications *notificationPublisher
	policy        PolicyService
}

// 리포지토리 묶음 주입받기
func NewNuboChatService(repos *repositories.Repository) *NuboChatService {
	return &NuboChatService{
		repos:         repos,
		notifications: newNotificationPublisher(repos, disabledPushSender{}),
	}
}

// 쪽지 목록들 가져오기
func (s *NuboChatService) GetChattingList(userUid uint, limit uint) ([]models.ChatItem, error) {
	return s.repos.Chat.LoadChatList(userUid, limit)
}

// 상대방과의 대화내용 가져오기
func (s *NuboChatService) GetChattingHistory(actionUserUid uint, targetUserUid uint, limit uint) ([]models.ChatHistory, error) {
	// 어느 한쪽이라도 상대를 차단한 경우 기존 대화를 노출하지 않는다.
	if s.hasBlockRelation(actionUserUid, targetUserUid) {
		return []models.ChatHistory{}, nil
	}
	return s.repos.Chat.LoadChatHistory(actionUserUid, targetUserUid, limit)
}

// 다른 사용자에게 쪽지 남기기
func (s *NuboChatService) SaveChatMessage(actionUserUid uint, param models.ChatSendMessage) (uint, error) {
	if s.hasBlockRelation(actionUserUid, param.TargetUserUid) {
		return 0, ErrChatBlocked
	}
	if param.PostUid > 0 {
		if err := s.checkChatPost(actionUserUid, param.TargetUserUid, param.PostUid); err != nil {
			return 0, err
		}
	}
	if s.policy != nil {
		userLv, _ := s.repos.User.GetUserLevelPoint(actionUserUid)
		if err := s.policy.CheckChatSubmission(actionUserUid, param.TargetUserUid, userLv, param.Message); err != nil {
			return 0, err
		}
	}
	insertId := s.repos.Chat.InsertNewChat(actionUserUid, param.TargetUserUid, utils.Escape(param.Message), param.PostUid)
	if insertId < 1 {
		return 0, errors.New("failed to send a message")
	}
	s.notifications.Save(models.InsertNotificationParam{
		ActionUserUid: actionUserUid,
		TargetUserUid: param.TargetUserUid,
		NotiType:      models.NOTI_CHAT_MESSAGE,
	}, false)
	return insertId, nil
}

// 쪽지에 연결하는 글은 보낸 사람이 볼 수 있고, 둘 중 한 명이 쓴 글이어야 한다.
func (s *NuboChatService) checkChatPost(actionUserUid uint, targetUserUid uint, postUid uint) error {
	boardUid := s.repos.Noti.FindBoardUidByPostUid(postUid)
	if boardUid < 1 {
		return errors.New("post is not available")
	}
	if err := refuseAnonymous(s.repos, boardUid); err != nil {
		return err
	}
	if err := checkPostAccess(s.repos, boardUid, postUid, actionUserUid); err != nil {
		return err
	}
	if !s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, targetUserUid) &&
		!s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, actionUserUid) {
		return errors.New("post does not belong to this conversation")
	}
	return nil
}

// 상대방에게서 받은 쪽지를 현재 화면에 표시한 마지막 지점까지 읽음 처리한다.
func (s *NuboChatService) MarkChatRead(actionUserUid uint, targetUserUid uint, throughUid uint) (models.ChatReadResult, error) {
	if s.hasBlockRelation(actionUserUid, targetUserUid) {
		return models.ChatReadResult{}, ErrChatBlocked
	}
	readAt := uint64(time.Now().UnixMilli())
	updatedCount, err := s.repos.Chat.MarkChatRead(actionUserUid, targetUserUid, throughUid, readAt)
	if err != nil {
		return models.ChatReadResult{}, err
	}
	return models.ChatReadResult{
		ThroughUid:   throughUid,
		ReadAt:       readAt,
		UpdatedCount: updatedCount,
	}, nil
}

func (s *NuboChatService) hasBlockRelation(actionUserUid uint, targetUserUid uint) bool {
	return s.repos.User.IsBannedByTarget(actionUserUid, targetUserUid) ||
		s.repos.User.IsBannedByTarget(targetUserUid, actionUserUid)
}
