package services

import (
	"errors"
	"strings"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var ErrPhotoText = errors.New("photo name or description is too long")

// 사진 보관함. 게시판과 관계없이 내가 본문에 넣으려고 올린 사진을 모아 본다.
type PhotoService interface {
	GetPhotos(param models.PhotoListParam) (models.PhotoList, error)
	GetUsage(userUid uint, uid uint) (models.PhotoUsage, error)
	SaveText(param models.PhotoTextParam) error
}

type NuboPhotoService struct{ repos *repositories.Repository }

func NewNuboPhotoService(repos *repositories.Repository) *NuboPhotoService {
	return &NuboPhotoService{repos: repos}
}

func (s *NuboPhotoService) GetPhotos(param models.PhotoListParam) (models.PhotoList, error) {
	param.Limit = min(max(param.Limit, 1), models.MaxPhotosPerLoad)
	// 이름과 대체 글은 이스케이프해서 저장하므로 찾는 말도 같게 바꾼다.
	param.Keyword = utils.Escape(utils.CutString(strings.TrimSpace(param.Keyword), 50))
	return s.repos.Photo.FindPhotos(param)
}

func (s *NuboPhotoService) GetUsage(userUid uint, uid uint) (models.PhotoUsage, error) {
	return s.repos.Photo.FindUsage(userUid, uid)
}

func (s *NuboPhotoService) SaveText(param models.PhotoTextParam) error {
	name, nameOk := utils.CleanLine(param.Name, models.MaxPhotoText)
	alt, altOk := utils.CleanLine(param.Alt, models.MaxPhotoText)
	if !nameOk || !altOk {
		return ErrPhotoText
	}
	param.Name, param.Alt = name, alt
	return s.repos.Photo.SaveText(param)
}
