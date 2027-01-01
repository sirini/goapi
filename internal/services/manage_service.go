package services

import (
	"errors"
	"io/fs"
	"log"
	"time"

	"github.com/google/uuid"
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
		models.MANAGE_MOVE: s.move, models.MANAGE_COPY: s.copy, models.MANAGE_TRASH: s.trash, models.MANAGE_RESTORE: s.restore, models.MANAGE_PURGE: s.purge, models.MANAGE_SORT: s.sort,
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

// 글과 첨부 파일을 다른 게시판에 복사한다. 파일도 따로 만들어 한쪽을 지워도 다른 쪽이 남는다.
func (s *NuboManageService) copy(param models.ManagePostsParam, postUid uint) (bool, error) {
	if err := s.board.checkBoardChange(param.UserUid, param.BoardUid, param.TargetBoardUid); err != nil {
		return false, err
	}
	files, err := s.repos.Manage.FindFiles(postUid)
	if err != nil {
		return false, err
	}
	copied := make([]models.PostFile, 0, len(files))
	undo := func() {
		for _, file := range copied {
			for _, path := range []string{file.Path, file.Photo.Small, file.Photo.Large} {
				if path != "" {
					_ = utils.RemoveUploadFile(path)
				}
			}
		}
	}
	for _, file := range files {
		next := models.PostFile{Uid: file.Uid}
		if next.Path, err = utils.CopyUploadFile(file.Path, models.UPLOAD_ATTACH, uuid.New().String()[:8]); errors.Is(err, fs.ErrNotExist) {
			continue // 파일이 이미 사라진 첨부는 복사할 것이 없다.
		} else if err != nil {
			undo()
			return false, err
		}
		copied = append(copied, next)
		if file.Photo.Small == "" {
			continue
		}
		photo, err := utils.CopyPhotoSizes(file.Photo)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			undo()
			return false, err
		}
		copied[len(copied)-1].Photo = photo
	}
	uid, err := s.repos.Manage.CopyPost(postUid, param.TargetBoardUid, copied)
	if err != nil || uid < 1 {
		undo()
		return false, err
	}
	return true, nil
}

// 같은 게시판의 다른 분류로 옮긴다.
func (s *NuboManageService) sort(param models.ManagePostsParam, postUid uint) (bool, error) {
	return s.repos.Manage.SetCategory(postUid, param.CategoryUid)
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
