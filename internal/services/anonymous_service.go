package services

import (
	"errors"
	"log"
	"mime/multipart"
	"regexp"
	"strconv"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	anonymousPostMax    = 5
	anonymousCommentMax = 30
	anonymousImageMax   = 30
	anonymousWindow     = time.Hour
)

var (
	ErrAnonymousKey     = errors.New("only the browser that wrote this anonymous post can change it")
	ErrAnonymousNoKey   = errors.New("anonymous boards need a newer app or a web browser")
	ErrAnonymousLimit   = errors.New("too many anonymous posts in a short time")
	ErrAnonymousOff     = errors.New("not available on anonymous boards")
	ErrAnonymousPhotos  = errors.New("only photos can be attached on anonymous boards")
	ErrAnonymousWriter  = errors.New("the shared anonymous member cannot be changed")
	ErrAnonymousConfirm = errors.New("invalid anonymous board")

	anonymousKeyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type AnonymousService interface {
	Enable(boardUid uint) (models.AnonymousBoardState, error)
	GetState(boardUid uint) (models.AnonymousBoardState, error)
	// 요청 기록과 방문 기록에서 회원 번호와 IP를 빼야 하는 게시판인지
	IsAnonymous(boardUid uint) bool
	IsAnonymousId(boardId string) bool
}

type NuboAnonymousService struct{ repos *repositories.Repository }

func NewNuboAnonymousService(repos *repositories.Repository) *NuboAnonymousService {
	return &NuboAnonymousService{repos: repos}
}

func (s *NuboAnonymousService) GetState(boardUid uint) (models.AnonymousBoardState, error) {
	return s.repos.Anonymous.GetState(boardUid)
}

func (s *NuboAnonymousService) Enable(boardUid uint) (models.AnonymousBoardState, error) {
	if boardUid < 1 {
		return models.AnonymousBoardState{}, ErrAnonymousConfirm
	}
	if err := s.repos.Anonymous.Enable(boardUid); err != nil {
		return models.AnonymousBoardState{}, err
	}
	return s.repos.Anonymous.GetState(boardUid)
}

func (s *NuboAnonymousService) IsAnonymous(boardUid uint) bool {
	return boardUid > 0 && s.repos.Board.GetBoardConfig(boardUid).Anonymous
}

func (s *NuboAnonymousService) IsAnonymousId(boardId string) bool {
	return s.IsAnonymous(s.repos.Board.GetBoardUidById(boardId))
}

// 익명 글쓰기 횟수. 누가 썼는지 남지 않으므로 서버 메모리에서만 세고, 다시 켜면 사라진다.
var (
	anonymousPosts    = utils.NewAttemptLimiter(anonymousPostMax, anonymousWindow)
	anonymousComments = utils.NewAttemptLimiter(anonymousCommentMax, anonymousWindow)
	anonymousImages   = utils.NewAttemptLimiter(anonymousImageMax, anonymousWindow)
)

func reserveAnonymous(limiter *utils.AttemptLimiter, userUid uint) error {
	if !limiter.Reserve(strconv.FormatUint(uint64(userUid), 10), time.Now()) {
		return ErrAnonymousLimit
	}
	return nil
}

// 이 게시판의 글에 적을 공용 회원. 익명 게시판이 아니면 0이다. 확인하지 못하면 회원 번호를 남길 수 있으므로 글을 쓰지 않는다.
func anonymousWriter(repos *repositories.Repository, boardUid uint) (uint, error) {
	if repos.Anonymous == nil {
		return 0, nil
	}
	return repos.Anonymous.WriterOf(boardUid)
}

// 공용 회원이 쓴 것으로 저장한 글이나 댓글인지. 게시판 관리자가 이름을 걸고 쓴 공지는 아니다.
func isAnonymousContent(repos *repositories.Repository, boardUid uint, table models.Table, uid uint) (bool, error) {
	writerUid, err := anonymousWriter(repos, boardUid)
	if err != nil || writerUid < 1 {
		return false, err
	}
	return repos.BoardView.IsWriter(table, uid, writerUid), nil
}

// contentAuthor는 글이나 댓글을 쓴 사람인지 확인한다. 익명 글은 회원 번호가 아니라 브라우저가 보낸 열쇠로 가린다.
func contentAuthor(repos *repositories.Repository, boardUid uint, table models.Table, uid uint, userUid uint, key string) (isAuthor bool, anonymous bool, err error) {
	if anonymous, err = isAnonymousContent(repos, boardUid, table, uid); err != nil {
		return false, false, err
	}
	if anonymous {
		return repos.Anonymous.IsKeyHolder(table, uid, key), true, nil
	}
	return repos.BoardView.IsWriter(table, uid, userUid), false, nil
}

// 누가 눌렀는지 저장해야 하는 기능은 익명 게시판에서 쓸 수 없다.
func refuseAnonymous(repos *repositories.Repository, boardUid uint) error {
	writerUid, err := anonymousWriter(repos, boardUid)
	if err == nil && writerUid > 0 {
		err = ErrAnonymousOff
	}
	return err
}

// 익명 글에 둘 수 없는 것을 빼고, 받을 수 없는 요청은 거절한다.
func prepareAnonymousPost(param *models.EditorWriteParam) error {
	if !anonymousKeyPattern.MatchString(param.AnonymousKey) {
		return ErrAnonymousNoKey
	}
	param.Anonymous = true
	param.IsNotice, param.IsSecret = false, false
	param.Deal, param.ItemUids, param.Poll, param.Meta = nil, nil, nil, nil
	param.ClientKey, param.AppVersion = "", ""
	return checkAnonymousFiles(param.Files)
}

// 댓글 목록에 글쓴이와 익명 번호를 이름으로 붙인다.
func nameAnonymousComments(repos *repositories.Repository, boardUid uint, postUid uint, comments []models.CommentItem) {
	if len(comments) < 1 || repos.Anonymous == nil || !repos.Board.GetBoardConfig(boardUid).Anonymous {
		return
	}
	aliases, err := repos.Anonymous.FindAliases(postUid)
	if err != nil {
		log.Printf("anonymous: failed to load comment numbers of post %d: %v", postUid, err)
		return
	}
	for i := range comments {
		alias, found := aliases[comments[i].Uid]
		if !found {
			continue
		}
		comments[i].Alias = &alias
		comments[i].Writer.Name = models.AnonymousPostWriter
		if alias > 0 {
			comments[i].Writer.Name = models.AnonymousName + " " + strconv.FormatUint(uint64(alias), 10)
		}
	}
}

func checkAnonymousFiles(files []*multipart.FileHeader) error {
	for _, file := range files {
		if !utils.IsImage(file.Filename) {
			return ErrAnonymousPhotos
		}
	}
	return nil
}
