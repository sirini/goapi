package services

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	publishBatch = 20
	// 올리는 도중에 서버가 멈추면 이 문장이 남는다.
	publishInterrupted = "publishing was interrupted"
	// 멈춘 글을 쓴 사람에게 알린 뒤에는 이 문장으로 바꿔 두 번 알리지 않는다.
	publishUnfinished = "publishing did not finish"
	publishRetry      = uint64(time.Minute / time.Millisecond)
)

var (
	ErrPublishTime  = errors.New("invalid publishing time")
	ErrPublishBoard = errors.New("posts on this board cannot be scheduled")
	errPublishUser  = errors.New("this account cannot publish posts")
)

// PublishService는 쓰다 만 글을 정한 시각에 올린다. 올릴 때도 회원이 직접 올리는 것과 똑같이 확인한다.
type PublishService interface {
	Schedule(param models.PublishDraftParam) error
	PublishDue() error
	ReportInterrupted() error
}

type NuboPublishService struct {
	repos         *repositories.Repository
	board         BoardService
	notifications *notificationPublisher
	now           func() uint64
}

func NewNuboPublishService(repos *repositories.Repository, board BoardService, notifications *notificationPublisher) *NuboPublishService {
	return &NuboPublishService{repos: repos, board: board, notifications: notifications, now: func() uint64 { return uint64(time.Now().UnixMilli()) }}
}

// 웹의 WriteDraftParam 가운데 글로 올리는 데 쓰는 것
type draftContent struct {
	Title          string            `json:"title"`
	Content        string            `json:"content"`
	Tags           []string          `json:"tags"`
	IsSecret       bool              `json:"isSecret"`
	IsNotice       bool              `json:"isNotice"`
	CommentsClosed bool              `json:"commentsClosed"`
	CategoryUid    uint              `json:"categoryUid"`
	Summary        string            `json:"summary"`
	Cover          string            `json:"cover"`
	Fields         map[string]string `json:"fields"`
	Poll           *models.PollParam `json:"poll"`
	Items          []struct {
		Uid uint `json:"uid"`
	} `json:"items"`
}

func postFromDraft(draft models.PostDraft) (models.EditorWriteParam, error) {
	data := draftContent{}
	if err := json.Unmarshal([]byte(draft.Data), &data); err != nil {
		return models.EditorWriteParam{}, ErrDraftInvalid
	}
	title := utils.CutString(utils.Escape(strings.TrimSpace(data.Title)), 299)
	if len(title) < 2 {
		return models.EditorWriteParam{}, errors.New("invalid title, too short")
	}
	// 빈 줄이 사라지지 않게 하는 방법이 웹에서 직접 올릴 때와 같다.
	content := utils.Sanitize(strings.ReplaceAll(strings.TrimSpace(data.Content), "<p></p>", "<p>&nbsp;</p>"))
	if len(content) < 2 {
		return models.EditorWriteParam{}, errors.New("invalid content, too short")
	}
	meta := utils.CleanPostMeta(models.PostMeta{Summary: data.Summary, Cover: data.Cover})
	items := make([]uint, 0, len(data.Items))
	for _, item := range data.Items {
		if item.Uid > 0 && !slices.Contains(items, item.Uid) {
			items = append(items, item.Uid)
		}
	}
	if len(items) > utils.MaxItemLinks || len(data.Fields) > models.MaxBoardFields {
		return models.EditorWriteParam{}, ErrDraftInvalid
	}
	// 비어 있어도 넘겨야 그사이에 생긴 필수 항목을 확인한다. nil은 추가 항목을 모르는 예전 앱이라는 뜻이다.
	fields := make(map[uint]string, len(data.Fields))
	for key, value := range data.Fields {
		if uid, err := strconv.ParseUint(key, 10, 32); err == nil {
			fields[uint(uid)] = value
		}
	}
	param := models.EditorWriteParam{
		Context: context.Background(), BoardUid: draft.BoardUid, UserUid: draft.UserUid, CategoryUid: data.CategoryUid,
		Title: title, Content: content, Tags: data.Tags, IsNotice: data.IsNotice, IsSecret: data.IsSecret,
		CommentsClosed: &data.CommentsClosed, ItemUids: &items, Poll: data.Poll, Meta: &meta, Fields: &fields,
	}
	return param, nil
}

func (s *NuboPublishService) Schedule(param models.PublishDraftParam) error {
	draft, err := s.repos.Draft.GetDraft(param.UserUid, param.Uid)
	if err != nil {
		return err
	}
	if param.PublishAt == 0 {
		return s.repos.Draft.SetPublishAt(param)
	}
	now := s.now()
	if param.PublishAt <= now || param.PublishAt > now+models.MaxPublishDays*oneDayMillis {
		return ErrPublishTime
	}
	// 거래와 구매 정보는 올리는 때의 가격과 상태가 중요하고, 익명 글은 누구의 것인지 적어 둘 수 없다.
	config := s.repos.Board.GetBoardConfig(draft.BoardUid)
	if config.Anonymous || config.Type == models.BOARD_TRADE || config.Type == models.BOARD_DEAL {
		return ErrPublishBoard
	}
	if _, err := postFromDraft(draft); err != nil {
		return err
	}
	if allowed, err := s.repos.BoardEdit.CheckWriterForBlog(draft.BoardUid, param.UserUid); err != nil || !allowed {
		return errors.Join(err, ErrPublishBoard)
	}
	if err := checkGate(s.repos, draft.BoardUid, param.UserUid, models.BOARD_ACTION_WRITE); err != nil {
		return err
	}
	return s.repos.Draft.SetPublishAt(param)
}

func (s *NuboPublishService) PublishDue() error {
	due, err := s.repos.Draft.FindDueDrafts(s.now(), publishBatch)
	for _, item := range due {
		err = errors.Join(err, s.publish(item))
	}
	return err
}

func (s *NuboPublishService) publish(due models.PostDraft) error {
	claimed, err := s.repos.Draft.ClaimDraft(due, publishInterrupted)
	if err != nil || !claimed {
		return err
	}
	draft, err := s.repos.Draft.GetDraft(due.UserUid, due.Uid)
	if errors.Is(err, repositories.ErrDraftGone) {
		return nil
	}
	if err != nil {
		// 아직 올리지 않았으므로 예약을 되돌려 다음 차례에 다시 해 본다.
		return errors.Join(err, s.repos.Draft.SavePublishResult(due.Uid, due.PublishAt, ""))
	}
	postUid, err := s.write(draft)
	if errors.Is(err, ErrFloodCooldownActive) {
		// 방금 다른 글을 올렸을 뿐이므로 조금 뒤에 다시 올린다.
		return s.repos.Draft.SavePublishResult(draft.Uid, s.now()+publishRetry, "")
	}
	if err != nil {
		log.Printf("publish: draft %d of member %d was not published: %v", draft.Uid, draft.UserUid, err)
		s.notifications.SaveOwn(draft.UserUid, models.NOTI_PUBLISH_FAILED, 0)
		return s.repos.Draft.SavePublishResult(draft.Uid, 0, utils.CutString(utils.PublicError(err), 300))
	}
	s.notifications.SaveOwn(draft.UserUid, models.NOTI_POST_PUBLISHED, postUid)
	return s.repos.Draft.RemoveDraft(draft.UserUid, draft.Uid)
}

// write는 글 하나를 올린다. 올리다가 잘못돼도 서버는 계속 돌아야 한다.
func (s *NuboPublishService) write(draft models.PostDraft) (postUid uint, err error) {
	defer func() {
		if broken := recover(); broken != nil {
			log.Printf("publish: draft %d: %v\n%s", draft.Uid, broken, debug.Stack())
			err = errors.New(publishUnfinished)
		}
	}()
	// 예약한 뒤에 로그인이 막힌 회원의 글은 올리지 않는다.
	if user := s.repos.Auth.FindMyInfoByUid(draft.UserUid); user.Uid != draft.UserUid || user.Blocked {
		return 0, errPublishUser
	}
	param, err := postFromDraft(draft)
	if err != nil {
		return 0, err
	}
	// 웹 서버가 저장해 둔 목록을 새로 그리도록 요청으로 올릴 때처럼 바뀐 곳을 남긴다.
	changes.Begin()
	defer func() { changes.End(changes.Change{Board: draft.BoardId, Post: postUid}) }()
	return s.board.WritePost(param)
}

// ReportInterrupted는 올리는 도중에 서버가 멈춘 글을 쓴 사람에게 알린다. 글이 올라갔는지는 쓴 사람이 확인한다.
func (s *NuboPublishService) ReportInterrupted() error {
	drafts, err := s.repos.Draft.TakeInterruptedDrafts(publishInterrupted, publishUnfinished)
	for _, draft := range drafts {
		s.notifications.SaveOwn(draft.UserUid, models.NOTI_PUBLISH_FAILED, 0)
	}
	return err
}

// RunPublishing은 서버가 켜져 있는 동안 1분마다 시각이 된 글을 올린다. 같은 오류는 한 번만 기록한다.
func RunPublishing(service PublishService) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	previous := ""
	reported := false
	for range ticker.C {
		message := ""
		err := service.PublishDue()
		// 켜진 바로 뒤에는 새 버전으로 바꾸는 동안 아직 일하는 예전 서버가 있을 수 있어 1분 뒤에 한 번만 살핀다.
		if !reported {
			failure := service.ReportInterrupted()
			reported = failure == nil
			err = errors.Join(err, failure)
		}
		if err != nil {
			message = err.Error()
		}
		if message != "" && message != previous {
			log.Printf("publish: failed: %s", message)
		}
		previous = message
	}
}
