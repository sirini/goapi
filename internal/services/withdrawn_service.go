package services

import (
	"errors"
	"strings"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

var ErrWithdrawnMissing = errors.New("withdrawn member record not found")

const withdrawnPageSize = 20

// 라우터에서 최고 관리자만 들어오게 막고, 조회와 삭제는 관리자 감사 기록에 남는다.
type WithdrawnService interface {
	Get(uid uint) (models.WithdrawnMemberDetail, error)
	List(keyword string, page uint) (models.WithdrawnMemberList, error)
	Remove(uid uint) error
}

type NuboWithdrawnService struct{ repos *repositories.Repository }

func NewNuboWithdrawnService(repos *repositories.Repository) *NuboWithdrawnService {
	return &NuboWithdrawnService{repos: repos}
}

func (s *NuboWithdrawnService) List(keyword string, page uint) (models.WithdrawnMemberList, error) {
	page = min(max(page, 1), 100000)
	return s.repos.Withdrawn.ListWithdrawn(strings.TrimSpace(keyword), withdrawnPageSize, (page-1)*withdrawnPageSize)
}

func (s *NuboWithdrawnService) Get(uid uint) (models.WithdrawnMemberDetail, error) {
	return s.repos.Withdrawn.GetWithdrawn(uid)
}

func (s *NuboWithdrawnService) Remove(uid uint) error {
	removed, err := s.repos.Withdrawn.RemoveWithdrawn(uid)
	if err == nil && !removed {
		return ErrWithdrawnMissing
	}
	return err
}
