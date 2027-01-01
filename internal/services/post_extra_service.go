package services

import (
	"errors"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrBoardFields   = errors.New("invalid board fields")
	ErrFieldRequired = errors.New("fill in every required field")
	ErrFieldValue    = errors.New("invalid field value")
	ErrPollInvalid   = errors.New("invalid poll")
)

const (
	fieldNameLimit    = 60
	fieldHintLimit    = 150
	fieldOptionLimit  = 100
	pollQuestionLimit = 150
	pollChoiceLimit   = 150
)

type PostExtraService interface {
	GetBoardFields(boardUid uint) ([]models.BoardField, error)
	SaveBoardFields(param models.BoardFieldsParam) ([]models.BoardField, error)
	Vote(param models.PollVoteParam) (*models.Poll, uint, error)
}

type NuboPostExtraService struct{ repos *repositories.Repository }

func NewNuboPostExtraService(repos *repositories.Repository) *NuboPostExtraService {
	return &NuboPostExtraService{repos: repos}
}

func (s *NuboPostExtraService) GetBoardFields(boardUid uint) ([]models.BoardField, error) {
	return s.repos.PostExtra.GetBoardFields(boardUid)
}

func (s *NuboPostExtraService) SaveBoardFields(param models.BoardFieldsParam) ([]models.BoardField, error) {
	if !s.repos.BoardView.BoardExists(param.BoardUid) || len(param.Fields) > models.MaxBoardFields {
		return nil, ErrBoardFields
	}
	names := make(map[string]bool)
	for i := range param.Fields {
		if err := cleanBoardField(&param.Fields[i]); err != nil {
			return nil, err
		}
		if names[param.Fields[i].Name] {
			return nil, ErrBoardFields
		}
		names[param.Fields[i].Name] = true
	}
	if err := s.repos.PostExtra.SaveBoardFields(param.BoardUid, param.Fields); err != nil {
		return nil, err
	}
	return s.repos.PostExtra.GetBoardFields(param.BoardUid)
}

func cleanBoardField(field *models.BoardField) error {
	var ok bool
	if field.Name, ok = utils.CleanLine(field.Name, fieldNameLimit); !ok || field.Name == "" {
		return ErrBoardFields
	}
	if field.Hint, ok = utils.CleanLine(field.Hint, fieldHintLimit); !ok {
		return ErrBoardFields
	}
	switch field.Kind {
	case models.FIELD_TEXT, models.FIELD_TEXTAREA, models.FIELD_NUMBER, models.FIELD_URL, models.FIELD_EMAIL, models.FIELD_DATE:
		field.Options = []string{}
		return nil
	case models.FIELD_SELECT, models.FIELD_CHECKBOX:
	default:
		return ErrBoardFields
	}
	options := make([]string, 0, len(field.Options))
	for _, raw := range field.Options {
		option, ok := utils.CleanLine(raw, fieldOptionLimit)
		if !ok {
			return ErrBoardFields
		}
		if option != "" && !slices.Contains(options, option) {
			options = append(options, option)
		}
	}
	if len(options) == 0 || len(options) > models.MaxBoardFieldOptions {
		return ErrBoardFields
	}
	field.Options = options
	return nil
}

// 적은 값을 확인하고 저장할 모양으로 바꾼다. 비워 둔 것은 빈 문자열이다.
func cleanFieldValue(field models.BoardField, raw string) (string, error) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if raw == "" {
		return "", nil
	}
	if utf8.RuneCountInString(raw) > models.MaxPostFieldLength || field.Kind != models.FIELD_TEXTAREA && field.Kind != models.FIELD_CHECKBOX && strings.Contains(raw, "\n") {
		return "", ErrFieldValue
	}
	valid := true
	switch field.Kind {
	case models.FIELD_NUMBER:
		_, err := strconv.ParseFloat(raw, 64)
		valid = err == nil
	case models.FIELD_URL:
		link, err := url.Parse(raw)
		valid = err == nil && (link.Scheme == "https" || link.Scheme == "http") && link.Host != ""
	case models.FIELD_EMAIL:
		address, err := mail.ParseAddress(raw)
		valid = err == nil && address.Address == raw
	case models.FIELD_DATE:
		_, err := time.Parse(time.DateOnly, raw)
		valid = err == nil
	case models.FIELD_SELECT, models.FIELD_CHECKBOX:
		picked := strings.Split(raw, "\n")
		for i, option := range picked {
			picked[i], _ = utils.CleanLine(option, fieldOptionLimit)
			valid = valid && slices.Contains(field.Options, picked[i])
		}
		if !valid || field.Kind == models.FIELD_SELECT && len(picked) > 1 {
			return "", ErrFieldValue
		}
		return strings.Join(picked, "\n"), nil
	}
	if !valid {
		return "", ErrFieldValue
	}
	return utils.Escape(raw), nil
}

func cleanPoll(poll *models.PollParam, now uint64) error {
	if poll == nil || poll.Remove {
		return nil
	}
	var ok bool
	if poll.Question, ok = utils.CleanLine(poll.Question, pollQuestionLimit); !ok || poll.Question == "" {
		return ErrPollInvalid
	}
	choices := make([]string, 0, len(poll.Choices))
	for _, raw := range poll.Choices {
		choice, ok := utils.CleanLine(raw, pollChoiceLimit)
		if !ok || slices.Contains(choices, choice) {
			return ErrPollInvalid
		}
		if choice != "" {
			choices = append(choices, choice)
		}
	}
	if len(choices) < models.MinPollChoices || len(choices) > models.MaxPollChoices || poll.Max < 1 || poll.Max > uint(len(choices)) ||
		poll.Ends > now+5*366*oneDayMillis {
		return ErrPollInvalid
	}
	poll.Choices = choices
	return nil
}

// 글과 함께 받은 추가 항목과 투표를 확인하고 저장할 모양으로 바꾼다.
// 이 게시판에 없는 항목은 조용히 버린다. 글을 쓰는 동안 관리자가 항목을 지웠을 수 있다.
func checkPostExtras(repos *repositories.Repository, param *models.EditorWriteParam) error {
	if repos.PostExtra == nil {
		param.Fields, param.Poll = nil, nil
		return nil
	}
	if err := cleanPoll(param.Poll, uint64(time.Now().UnixMilli())); err != nil {
		return err
	}
	if param.Fields == nil {
		return nil
	}
	fields, err := repos.PostExtra.GetBoardFields(param.BoardUid)
	if err != nil {
		return err
	}
	values := make(map[uint]string, len(fields))
	for _, field := range fields {
		value, err := cleanFieldValue(field, (*param.Fields)[field.Uid])
		if err != nil {
			return err
		}
		if value == "" && field.Required {
			return ErrFieldRequired
		}
		values[field.Uid] = value
	}
	param.Fields = &values
	return nil
}

// 표를 저장하고 지금까지의 결과와 글이 있는 게시판을 돌려준다.
func (s *NuboPostExtraService) Vote(param models.PollVoteParam) (*models.Poll, uint, error) {
	boardUid := s.repos.Noti.FindBoardUidByPostUid(param.PostUid)
	if err := refuseAnonymous(s.repos, boardUid); err != nil {
		return nil, 0, err
	}
	if err := checkPostAccess(s.repos, boardUid, param.PostUid, param.UserUid); err != nil {
		return nil, 0, err
	}
	if err := s.repos.PostExtra.SaveVote(param, uint64(time.Now().UnixMilli())); err != nil {
		return nil, 0, err
	}
	poll, err := s.repos.PostExtra.GetPoll(param.PostUid, param.UserUid)
	return poll, boardUid, err
}
