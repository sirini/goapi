package services

import (
	"errors"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrRevisionDenied = errors.New("only the author and board managers can see the edit history")
	ErrRevisionGone   = errors.New("edit history not found")
)

type RevisionService interface {
	GetRevision(param models.PostRevisionParam) (models.PostRevision, error)
	GetRevisions(param models.PostRevisionParam) ([]models.PostRevision, error)
	Remove(param models.PostRevisionParam) error
	Restore(param models.PostRevisionParam) error
}

type NuboRevisionService struct {
	repos  *repositories.Repository
	policy PolicyService
}

func NewNuboRevisionService(repos *repositories.Repository, policy PolicyService) *NuboRevisionService {
	return &NuboRevisionService{repos: repos, policy: policy}
}

// 글쓴이와 게시판 관리자만 기록을 다룬다. 게시판 관리자인지 함께 돌려준다.
func (s *NuboRevisionService) access(param models.PostRevisionParam) (bool, error) {
	if !s.repos.BoardView.IsPostInBoard(param.PostUid, param.BoardUid) || s.repos.Comment.GetPostStatus(param.PostUid) == models.CONTENT_REMOVED {
		return false, ErrRevisionGone
	}
	isAdmin := s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	if !isAdmin && !s.repos.BoardView.IsWriter(models.TABLE_POST, param.PostUid, param.UserUid) {
		return false, ErrRevisionDenied
	}
	if err := checkGate(s.repos, param.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE); err != nil {
		return false, err
	}
	return isAdmin, nil
}

func (s *NuboRevisionService) GetRevisions(param models.PostRevisionParam) ([]models.PostRevision, error) {
	if _, err := s.access(param); err != nil {
		return []models.PostRevision{}, err
	}
	return s.repos.Revision.FindRevisions(param.PostUid)
}

func (s *NuboRevisionService) GetRevision(param models.PostRevisionParam) (models.PostRevision, error) {
	if _, err := s.access(param); err != nil {
		return models.PostRevision{}, err
	}
	found, err := s.repos.Revision.FindRevision(param.PostUid, param.RevisionUid)
	if err != nil {
		return found, ErrRevisionGone
	}
	return found, nil
}

// 글을 고칠 수 있는 사람만 되돌린다. 그사이 정한 금지어와 링크 제한도 다시 확인한다.
func (s *NuboRevisionService) Restore(param models.PostRevisionParam) error {
	isAdmin, err := s.access(param)
	if err != nil {
		return err
	}
	if err := checkPostLock(s.repos, param.BoardUid, param.PostUid, isAdmin); err != nil {
		return err
	}
	if !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST) {
		return errors.New("you have no permission to edit post")
	}
	found, err := s.repos.Revision.FindRevision(param.PostUid, param.RevisionUid)
	if err != nil {
		return ErrRevisionGone
	}
	content := utils.Sanitize(found.Content)
	if s.policy != nil {
		level, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		if err := s.policy.CheckPostModification(param.UserUid, level, found.Title, content); err != nil {
			return err
		}
		if err := s.policy.CheckAffiliateLinks(level, false, storedText(s.repos, models.TABLE_POST, param.PostUid), content); err != nil {
			return err
		}
	}
	return s.repos.Revision.RestoreRevision(param, found.Title, content)
}

// 잘못 올린 개인정보처럼 남기고 싶지 않은 내용을 지운다. 잠긴 글의 기록은 글처럼 관리자만 지운다.
func (s *NuboRevisionService) Remove(param models.PostRevisionParam) error {
	isAdmin, err := s.access(param)
	if err != nil {
		return err
	}
	if err := checkPostLock(s.repos, param.BoardUid, param.PostUid, isAdmin); err != nil {
		return err
	}
	removed, err := s.repos.Revision.RemoveRevision(param.PostUid, param.RevisionUid)
	if err == nil && !removed {
		err = ErrRevisionGone
	}
	return err
}
