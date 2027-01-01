package services

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const draftTitleLimit = 100

var (
	ErrDraftInvalid    = errors.New("invalid draft")
	ErrTemplateInvalid = errors.New("invalid post template")
	ErrReactorsDenied  = errors.New("only the author and board managers can see who reacted")
)

type DraftService interface {
	GetDrafts(userUid uint) ([]models.PostDraft, error)
	GetDraft(userUid uint, uid uint) (models.PostDraft, error)
	RemoveDraft(userUid uint, uid uint) error
	SaveDraft(param models.PostDraftParam) (models.PostDraft, error)
	GetTemplate(boardUid uint) (string, error)
	SaveTemplate(param models.BoardTemplateParam) (string, error)
	GetReactors(boardUid uint, postUid uint, userUid uint) (models.PostReactorList, error)
}

type NuboDraftService struct{ repos *repositories.Repository }

func NewNuboDraftService(repos *repositories.Repository) *NuboDraftService {
	return &NuboDraftService{repos: repos}
}

func (s *NuboDraftService) GetDrafts(userUid uint) ([]models.PostDraft, error) {
	return s.repos.Draft.FindDrafts(userUid)
}

func (s *NuboDraftService) GetDraft(userUid uint, uid uint) (models.PostDraft, error) {
	return s.repos.Draft.GetDraft(userUid, uid)
}

func (s *NuboDraftService) RemoveDraft(userUid uint, uid uint) error {
	return s.repos.Draft.RemoveDraft(userUid, uid)
}

func (s *NuboDraftService) SaveDraft(param models.PostDraftParam) (models.PostDraft, error) {
	if len(param.Data) > models.MaxDraftLength || !strings.HasPrefix(param.Data, "{") || !json.Valid([]byte(param.Data)) || !s.repos.BoardView.BoardExists(param.BoardUid) {
		return models.PostDraft{}, ErrDraftInvalid
	}
	if err := refuseAnonymous(s.repos, param.BoardUid); err != nil {
		return models.PostDraft{}, err
	}
	title := []rune(strings.Join(strings.Fields(param.Title), " "))
	param.Title, _ = utils.CleanLine(string(title[:min(len(title), draftTitleLimit)]), draftTitleLimit)
	return s.repos.Draft.SaveDraft(param)
}

func (s *NuboDraftService) GetTemplate(boardUid uint) (string, error) {
	return s.repos.Draft.GetTemplate(boardUid)
}

func (s *NuboDraftService) SaveTemplate(param models.BoardTemplateParam) (string, error) {
	if len(param.Content) > models.MaxTemplateLength || !s.repos.BoardView.BoardExists(param.BoardUid) {
		return "", ErrTemplateInvalid
	}
	param.Content = strings.TrimSpace(utils.Sanitize(param.Content))
	// 편집기를 비우면 빈 문단 하나가 남는다.
	if param.Content == "<p></p>" {
		param.Content = ""
	}
	return param.Content, s.repos.Draft.SaveTemplate(param)
}

// 지금까지 반응은 글쓴이에게만 이름과 함께 알렸다. 같은 범위와 게시판 관리자에게만 보여 준다.
func (s *NuboDraftService) GetReactors(boardUid uint, postUid uint, userUid uint) (models.PostReactorList, error) {
	if !s.repos.BoardView.IsPostInBoard(postUid, boardUid) {
		return models.PostReactorList{Items: []models.PostReactor{}}, ErrReactorsDenied
	}
	if err := checkPostAccess(s.repos, boardUid, postUid, userUid); err != nil {
		return models.PostReactorList{Items: []models.PostReactor{}}, err
	}
	if !s.repos.BoardView.IsWriter(models.TABLE_POST, postUid, userUid) && !s.repos.Auth.CheckPermissionByUid(userUid, boardUid) {
		return models.PostReactorList{Items: []models.PostReactor{}}, ErrReactorsDenied
	}
	return s.repos.Draft.FindReactors(postUid)
}
