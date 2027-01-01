package services

import (
	"errors"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const scrapFolderNameLimit = 30

var (
	ErrScrapFolderName  = errors.New("invalid scrap folder name")
	ErrScrapFolderTaken = errors.New("you already have a folder with this name")
	ErrScrapFolderLimit = errors.New("too many scrap folders")
)

type ScrapService interface {
	GetList(userUid uint, folderUid int, page uint) (models.ScrapList, error)
	Save(param models.ScrapParam) error
	SaveFolder(param models.ScrapFolderParam) ([]models.ScrapFolder, error)
	RemoveFolder(userUid uint, folderUid uint) error
}

type NuboScrapService struct{ repos *repositories.Repository }

func NewNuboScrapService(repos *repositories.Repository) *NuboScrapService {
	return &NuboScrapService{repos: repos}
}

func (s *NuboScrapService) GetList(userUid uint, folderUid int, page uint) (models.ScrapList, error) {
	list := models.ScrapList{}
	var err error
	if list.Folders, list.Total, err = s.repos.Scrap.FindFolders(userUid); err != nil {
		return list, err
	}
	list.Items, list.HasNext, err = s.repos.Scrap.FindPosts(contentViewer(s.repos, userUid), folderUid, page)
	return list, err
}

// 스크랩을 지울 때는 글을 더는 볼 수 없어도 된다.
func (s *NuboScrapService) Save(param models.ScrapParam) error {
	if param.On {
		boardUid := s.repos.Noti.FindBoardUidByPostUid(param.PostUid)
		if err := refuseAnonymous(s.repos, boardUid); err != nil {
			return err
		}
		if err := checkPostAccess(s.repos, boardUid, param.PostUid, param.UserUid); err != nil {
			return err
		}
	}
	return s.repos.Scrap.Save(param)
}

func (s *NuboScrapService) SaveFolder(param models.ScrapFolderParam) ([]models.ScrapFolder, error) {
	name, ok := utils.CleanLine(param.Name, scrapFolderNameLimit)
	if !ok || name == "" {
		return nil, ErrScrapFolderName
	}
	param.Name = name
	folders, _, err := s.repos.Scrap.FindFolders(param.UserUid)
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		if folder.Name == name && folder.Uid != param.Uid {
			return nil, ErrScrapFolderTaken
		}
	}
	if param.Uid < 1 && len(folders) >= models.MaxScrapFolders {
		return nil, ErrScrapFolderLimit
	}
	if err := s.repos.Scrap.SaveFolder(param); err != nil {
		return nil, err
	}
	folders, _, err = s.repos.Scrap.FindFolders(param.UserUid)
	return folders, err
}

func (s *NuboScrapService) RemoveFolder(userUid uint, folderUid uint) error {
	return s.repos.Scrap.RemoveFolder(userUid, folderUid)
}
