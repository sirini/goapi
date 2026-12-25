package services

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var ErrMemoInvalid = errors.New("invalid member memo")

type UserMemoService interface {
	GetMemos(userUid uint) ([]models.UserMemo, error)
	SaveMemo(userUid uint, param models.UserMemoParam) (models.UserMemo, error)
}

type NuboUserMemoService struct{ repos *repositories.Repository }

func NewNuboUserMemoService(repos *repositories.Repository) *NuboUserMemoService {
	return &NuboUserMemoService{repos: repos}
}

func (s *NuboUserMemoService) GetMemos(userUid uint) ([]models.UserMemo, error) {
	if userUid < 1 {
		return []models.UserMemo{}, ErrMemoInvalid
	}
	return s.repos.UserMemo.GetMemos(userUid)
}

// 상대에게는 알리지 않는다. 빈 메모를 보내면 지운다.
func (s *NuboUserMemoService) SaveMemo(userUid uint, param models.UserMemoParam) (models.UserMemo, error) {
	memo := strings.Join(strings.Fields(param.Memo), " ")
	if userUid < 1 || param.TargetUserUid < 1 || param.TargetUserUid == userUid || utf8.RuneCountInString(memo) > models.MaxUserMemoLength {
		return models.UserMemo{}, ErrMemoInvalid
	}
	if memo == "" {
		return models.UserMemo{UserUid: param.TargetUserUid}, s.repos.UserMemo.RemoveMemo(userUid, param.TargetUserUid)
	}
	return s.repos.UserMemo.SaveMemo(userUid, param.TargetUserUid, utils.Escape(memo))
}
