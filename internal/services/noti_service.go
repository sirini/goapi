package services

import (
	"errors"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

type NotiService interface {
	CheckedAllNoti(userUid uint)
	CheckedSingleNoti(notiUid uint, userUid uint)
	GetUserNoti(userUid uint, limit uint) ([]models.NotificationItem, error)
	GetSetting(userUid uint) (models.NotiSetting, error)
	SaveSetting(userUid uint, setting models.NotiSetting) error
	SaveNewNoti(param models.InsertNotificationParam)
}

type NuboNotiService struct {
	repos     *repositories.Repository
	publisher *notificationPublisher
}

// 리포지토리 묶음 주입받기
func NewNuboNotiService(repos *repositories.Repository) *NuboNotiService {
	return &NuboNotiService{
		repos:     repos,
		publisher: newNotificationPublisher(repos, disabledPushSender{}),
	}
}

// 모든 알람 확인 처리하기
func (s *NuboNotiService) CheckedAllNoti(userUid uint) {
	s.repos.Noti.UpdateAllChecked(userUid)
}

// 지정된 알림 번호에 대한 확인 처리하기
func (s *NuboNotiService) CheckedSingleNoti(notiUid uint, userUid uint) {
	s.repos.Noti.UpdateChecked(notiUid, userUid)
}

// 사용자의 알림 내역 가져오기
func (s *NuboNotiService) GetUserNoti(userUid uint, limit uint) ([]models.NotificationItem, error) {
	return s.repos.Noti.FindNotificationByUserUid(userUid, limit)
}

// 새로운 알림 저장하기
func (s *NuboNotiService) SaveNewNoti(param models.InsertNotificationParam) {
	s.publisher.Save(param, true)
}

// 받지 않기로 한 알림 종류
func (s *NuboNotiService) GetSetting(userUid uint) (models.NotiSetting, error) {
	setting := models.NotiSetting{Muted: make([]uint, 0)}
	muted, err := s.repos.NotiMute.FindMuted(userUid)
	for _, notiType := range muted {
		setting.Muted = append(setting.Muted, uint(notiType))
	}
	return setting, err
}

func (s *NuboNotiService) SaveSetting(userUid uint, setting models.NotiSetting) error {
	types := make([]models.Noti, 0, len(setting.Muted))
	for _, notiType := range setting.Muted {
		if notiType >= uint(models.NOTI_KINDS) {
			return errors.New("unknown notification type")
		}
		types = append(types, models.Noti(notiType))
	}
	return s.repos.NotiMute.SaveMuted(userUid, types)
}
