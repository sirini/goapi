package services

import (
	"errors"
	"log"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	trashBatch       = 100
	trashReasonLimit = 50
)

var (
	ErrManageDenied = errors.New("only a board manager can do this")
	ErrManageParam  = errors.New("invalid posts to manage")
)

type ManageService interface {
	GetTrash(boardUid uint, userUid uint, page uint) (models.TrashList, error)
	Manage(param models.ManagePostsParam) (models.ManagePostsResult, error)
	PurgeExpired() error
	TrashPost(postUid uint, userUid uint) error
}

type NuboManageService struct {
	repos *repositories.Repository
	board *NuboBoardService
}

func NewNuboManageService(repos *repositories.Repository, board *NuboBoardService) *NuboManageService {
	return &NuboManageService{repos: repos, board: board}
}

func (s *NuboManageService) GetTrash(boardUid uint, userUid uint, page uint) (models.TrashList, error) {
	if !s.repos.Auth.CheckPermissionByUid(userUid, boardUid) {
		return models.TrashList{Items: []models.TrashItem{}}, ErrManageDenied
	}
	return s.repos.Manage.FindTrash(boardUid, page)
}

// 사이트 관리자가 게시판을 가리지 않고 글을 휴지통에 넣는다.
func (s *NuboManageService) TrashPost(postUid uint, userUid uint) error {
	_, err := s.repos.Manage.Trash(postUid, userUid, "")
	return err
}

// 여러 글을 차례로 처리한다. 하나가 안 되더라도 나머지는 계속한다.
func (s *NuboManageService) Manage(param models.ManagePostsParam) (models.ManagePostsResult, error) {
	result := models.ManagePostsResult{Done: make([]uint, 0)}
	if !s.repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid) {
		return result, ErrManageDenied
	}
	reason, ok := utils.CleanLine(param.Reason, trashReasonLimit)
	if !ok || len(param.PostUids) < 1 || len(param.PostUids) > models.MaxManagePosts {
		return result, ErrManageParam
	}
	param.Reason = reason
	action := map[string]func(models.ManagePostsParam, uint) (bool, error){
		models.MANAGE_MOVE: s.move, models.MANAGE_TRASH: s.trash, models.MANAGE_RESTORE: s.restore, models.MANAGE_PURGE: s.purge,
	}[param.Action]
	if action == nil {
		return result, ErrManageParam
	}
	var failure error
	for _, postUid := range param.PostUids {
		done := false
		if s.repos.BoardView.IsPostInBoard(postUid, param.BoardUid) {
			var err error
			if done, err = action(param, postUid); err != nil {
				failure = err
			}
		}
		if done {
			result.Done = append(result.Done, postUid)
		} else {
			result.Failed++
		}
	}
	if len(result.Done) == 0 && failure != nil {
		return result, failure
	}
	return result, nil
}

func (s *NuboManageService) move(param models.ManagePostsParam, postUid uint) (bool, error) {
	err := s.board.MovePost(models.BoardMovePostParam{
		BoardViewCommonParam: models.BoardViewCommonParam{BoardUid: param.BoardUid, PostUid: postUid, UserUid: param.UserUid},
		TargetBoardUid:       param.TargetBoardUid,
	})
	return err == nil, err
}

func (s *NuboManageService) trash(param models.ManagePostsParam, postUid uint) (bool, error) {
	return s.repos.Manage.Trash(postUid, param.UserUid, param.Reason)
}

func (s *NuboManageService) restore(_ models.ManagePostsParam, postUid uint) (bool, error) {
	return s.repos.Manage.Restore(postUid)
}

// 휴지통에 든 글만 아주 지운다.
func (s *NuboManageService) purge(_ models.ManagePostsParam, postUid uint) (bool, error) {
	taken, err := s.repos.Manage.TakeTrash(postUid)
	if err != nil || !taken {
		return false, err
	}
	return true, s.board.erasePost(postUid)
}

func (s *NuboManageService) PurgeExpired() error {
	before := uint64(time.Now().Add(-models.TrashDays * 24 * time.Hour).UnixMilli())
	for {
		posts, err := s.repos.Manage.FindExpired(before, trashBatch)
		if err != nil || len(posts) == 0 {
			return err
		}
		for _, postUid := range posts {
			if _, err := s.purge(models.ManagePostsParam{}, postUid); err != nil {
				return err
			}
		}
	}
}

// RunTrashCleanup은 서버가 켜져 있는 동안 한 시간마다 기한이 지난 글을 아주 지운다.
func RunTrashCleanup(service ManageService) {
	for {
		if err := service.PurgeExpired(); err != nil {
			log.Printf("trash: failed to remove expired posts: %v", err)
		}
		time.Sleep(time.Hour)
	}
}
