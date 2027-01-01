package services

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrRuleInvalid   = errors.New("invalid board rules")
	ErrBoardCopy     = errors.New("invalid board to copy")
	ErrBoardTaken    = errors.New("the board id is already in use")
	ErrPostCommented = errors.New("posts with comments cannot be changed on this board")
	ErrPostTooOld    = errors.New("posts and comments this old cannot be changed on this board")
	ErrOwnPostsOnly  = errors.New("only your own posts can be read on this board")

	boardIdPattern = regexp.MustCompile(`^\w{2,30}$`)
)

type BoardRuleService interface {
	CopyBoard(param models.BoardCopyParam) (uint, error)
	GetRule(boardUid uint) (models.BoardRuleParam, error)
	SaveRule(param models.BoardRuleParam) (models.BoardRuleParam, error)
}

type NuboBoardRuleService struct{ repos *repositories.Repository }

func NewNuboBoardRuleService(repos *repositories.Repository) *NuboBoardRuleService {
	return &NuboBoardRuleService{repos: repos}
}

func (s *NuboBoardRuleService) GetRule(boardUid uint) (models.BoardRuleParam, error) {
	return s.repos.Rule.GetRule(boardUid)
}

func (s *NuboBoardRuleService) SaveRule(param models.BoardRuleParam) (models.BoardRuleParam, error) {
	rule := param.Rule
	if !s.repos.BoardView.BoardExists(param.BoardUid) || len(param.Header) > models.MaxBoardNoteLength || len(param.Footer) > models.MaxBoardNoteLength ||
		rule.LockDays > models.MaxRuleLockDays || rule.MaxFiles > models.MaxRuleFiles || rule.MaxFileMb > models.MaxRuleFileMb ||
		max(rule.MinLength, rule.MaxLength) > models.MaxRuleLength || (rule.MaxLength > 0 && rule.MinLength > rule.MaxLength) {
		return param, ErrRuleInvalid
	}
	if s.repos.Board.GetBoardConfig(param.BoardUid).Anonymous && (rule.Secret() || rule.MailNewPost) {
		// 비밀글과 새 글 메일은 글쓴이나 쓴 시각을 알아야 쓸 수 있다.
		return param, ErrAnonymousOff
	}
	param.Header, param.Footer = cleanNote(param.Header), cleanNote(param.Footer)
	return param, s.repos.Rule.SaveRule(param)
}

func cleanNote(content string) string {
	content = strings.TrimSpace(utils.Sanitize(content))
	// 편집기를 비우면 빈 문단 하나가 남는다.
	if content == "<p></p>" {
		return ""
	}
	return content
}

func (s *NuboBoardRuleService) CopyBoard(param models.BoardCopyParam) (uint, error) {
	param.Name = strings.TrimSpace(param.Name)
	if !boardIdPattern.MatchString(param.Id) || param.Name == "" || utf8.RuneCountInString(param.Name) > 20 {
		return 0, ErrBoardCopy
	}
	if s.repos.Admin.IsAdded(models.TABLE_BOARD, param.Id) {
		return 0, ErrBoardTaken
	}
	uid, err := s.repos.Rule.CopyBoard(param)
	if err == nil && uid < 1 {
		err = ErrBoardCopy
	}
	return uid, err
}

// 글을 쓰거나 고칠 때 게시판 규칙을 지키게 한다. 새 글이면 postUid는 0이다.
// 비밀글 규칙은 모두에게, 길이와 첨부 제한은 게시판 관리자를 뺀 회원에게 적용한다.
func applyBoardRule(repos *repositories.Repository, param *models.EditorWriteParam, postUid uint) error {
	rule := repos.Board.GetBoardConfig(param.BoardUid).Rule
	if rule == (models.BoardRule{}) {
		return nil
	}
	isAdmin := repos.Auth.CheckPermissionByUid(param.UserUid, param.BoardUid)
	if rule.Secret() && !(param.IsNotice && isAdmin) {
		param.IsSecret = true
	}
	if isAdmin {
		return nil
	}
	length := uint(utf8.RuneCountInString(utils.PlainText(param.Content)))
	if length < rule.MinLength {
		return fmt.Errorf("content is shorter than %d characters", rule.MinLength)
	}
	if rule.MaxLength > 0 && length > rule.MaxLength {
		return fmt.Errorf("content is longer than %d characters", rule.MaxLength)
	}
	if len(param.Files) == 0 {
		return nil
	}
	for _, file := range param.Files {
		if rule.MaxFileMb > 0 && file.Size > int64(rule.MaxFileMb)<<20 {
			return fmt.Errorf("attached files must be %dMB or smaller", rule.MaxFileMb)
		}
	}
	if rule.MaxFiles == 0 {
		return nil
	}
	count := uint(0)
	if postUid > 0 {
		var err error
		if count, err = repos.Rule.CountFiles(postUid); err != nil {
			return err
		}
	}
	if count+uint(len(param.Files)) > rule.MaxFiles {
		return fmt.Errorf("only %d files can be attached", rule.MaxFiles)
	}
	return nil
}

// 글쓴이가 더는 고치거나 지울 수 없는 글인지 확인한다. 게시판 관리자는 언제나 할 수 있다.
func checkPostLock(repos *repositories.Repository, boardUid uint, postUid uint, isAdmin bool) error {
	rule := repos.Board.GetBoardConfig(boardUid).Rule
	if isAdmin {
		return nil
	}
	if rule.LockCommented {
		if found, err := repos.Rule.HasOthersComment(postUid); err != nil {
			return err
		} else if found {
			return ErrPostCommented
		}
	}
	return checkAgeLock(repos, rule, models.TABLE_POST, postUid)
}

func checkCommentLock(repos *repositories.Repository, boardUid uint, commentUid uint, isAdmin bool) error {
	if isAdmin {
		return nil
	}
	return checkAgeLock(repos, repos.Board.GetBoardConfig(boardUid).Rule, models.TABLE_COMMENT, commentUid)
}

func checkAgeLock(repos *repositories.Repository, rule models.BoardRule, table models.Table, uid uint) error {
	if rule.LockDays == 0 {
		return nil
	}
	if old, err := repos.Rule.IsOlderThan(table, uid, rule.LockDays); err != nil {
		return err
	} else if old {
		return ErrPostTooOld
	}
	return nil
}
