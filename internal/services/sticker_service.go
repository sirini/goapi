package services

import (
	"errors"
	"fmt"
	"html"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/imageprocessor"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	stickerPageSize    = 12
	stickerSubmitLimit = 10
	// 한 회원이 받아 둘 수 있는 묶음을 한 번에 보여주는 한도
	stickerOwnedLimit = 200
)

var (
	ErrStickerDisabled = errors.New("stickers are not used on this site")
	ErrStickerLevel    = errors.New("adding stickers requires a higher level")
	ErrStickerInvalid  = errors.New("sticker packs need a name, consent and 3 to 40 images")
	ErrStickerSize     = errors.New("each sticker image must be 2MB or smaller")
	ErrStickerPending  = errors.New("too many sticker packs are waiting for review")
	ErrStickerReason   = errors.New("please write the reason for this sticker decision")
)

type StickerService interface {
	Acquire(userUid uint, packUid uint) (bool, error)
	Cancel(userUid uint, packUid uint) error
	List(param models.StickerListParam) (models.StickerListResult, error)
	Mine(userUid uint) (models.StickerMineResult, error)
	Review(param models.StickerReviewParam) error
	Submit(param models.StickerSubmitParam) (uint, error)
}

type NuboStickerService struct {
	repos         *repositories.Repository
	policy        PolicyService
	notifications *notificationPublisher
	limiter       *utils.AttemptLimiter
}

func NewNuboStickerService(repos *repositories.Repository, policy PolicyService, notifications *notificationPublisher) *NuboStickerService {
	return &NuboStickerService{repos: repos, policy: policy, notifications: notifications,
		limiter: utils.NewAttemptLimiter(stickerSubmitLimit, 24*time.Hour)}
}

func stickerRule(policy PolicyService) models.StickerRule {
	reward := defaultRewardPolicy
	if policy != nil {
		if current, err := policy.GetPolicy(); err == nil {
			reward = current.RewardPolicy
		}
	}
	return models.StickerRule{Enabled: reward.StickerMinLevel > 0, MinLevel: reward.StickerMinLevel, Price: reward.StickerPrice,
		// 만든 회원의 몫이 가격보다 크면 부계정으로 포인트를 만들 수 있다.
		CreatorPoint: min(reward.StickerCreatorPoint, reward.StickerPrice)}
}

func (s *NuboStickerService) List(param models.StickerListParam) (models.StickerListResult, error) {
	result := models.StickerListResult{StickerRule: stickerRule(s.policy), Items: []models.StickerPack{}}
	param.Limit = stickerPageSize
	param.Page = min(max(param.Page, 1), 10000)
	param.Keyword = utils.Escape(utils.CutString(strings.TrimSpace(param.Keyword), 50))
	var err error
	result.Items, result.Total, err = s.repos.Sticker.ListPacks(param)
	return result, err
}

func (s *NuboStickerService) Mine(userUid uint) (models.StickerMineResult, error) {
	result := models.StickerMineResult{StickerRule: stickerRule(s.policy), Owned: []models.StickerPack{}, Made: []models.StickerPack{}}
	var err error
	if result.Owned, _, err = s.repos.Sticker.ListPacks(models.StickerListParam{
		Status: models.STICKER_APPROVED, ViewerUid: userUid, OwnerUid: userUid, Limit: stickerOwnedLimit}); err != nil {
		return result, err
	}
	result.Made, _, err = s.repos.Sticker.ListPacks(models.StickerListParam{AnyStatus: true, ViewerUid: userUid, WriterUid: userUid, Limit: stickerOwnedLimit})
	return result, err
}

func (s *NuboStickerService) Acquire(userUid uint, packUid uint) (bool, error) {
	rule := stickerRule(s.policy)
	if !rule.Enabled {
		return false, ErrStickerDisabled
	}
	return s.repos.Sticker.AcquirePack(userUid, packUid, rule.Price, rule.CreatorPoint)
}

// 회원이 올린 그림을 줄여 저장하고 검토를 기다리게 한다.
func (s *NuboStickerService) Submit(param models.StickerSubmitParam) (uint, error) {
	rule := stickerRule(s.policy)
	if !rule.Enabled {
		return 0, ErrStickerDisabled
	}
	level, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
	if param.UserUid != superAdminUid && level < rule.MinLevel ||
		!s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_COMMENT) {
		return 0, ErrStickerLevel
	}
	param.Name = strings.Join(strings.Fields(param.Name), " ")
	param.Description = strings.Join(strings.Fields(param.Description), " ")
	if length := utf8.RuneCountInString(param.Name); !param.Consent || length < 2 || length > 20 || utf8.RuneCountInString(param.Description) > 100 ||
		len(param.Images) < models.StickerMinCount || len(param.Images) > models.StickerMaxCount {
		return 0, ErrStickerInvalid
	}
	for _, image := range param.Images {
		if len(image) > models.StickerMaxBytes {
			return 0, ErrStickerSize
		}
	}
	if policy, err := s.policy.GetPolicy(); err == nil && containsForbiddenWord(policy.ForbiddenWords, param.Name, param.Description) {
		return 0, ErrForbiddenWordDetected
	}
	if param.UserUid != superAdminUid {
		pending, err := s.repos.Sticker.CountPending(param.UserUid)
		if err != nil {
			return 0, err
		}
		if pending >= models.StickerMaxPending || !s.limiter.Reserve(strconv.FormatUint(uint64(param.UserUid), 10), time.Now()) {
			return 0, ErrStickerPending
		}
	}
	param.Name, param.Description = utils.Escape(param.Name), utils.Escape(param.Description)

	directory, err := utils.MakeSavePath(models.UPLOAD_STICKER)
	if err != nil {
		return 0, err
	}
	paths := make([]string, 0, len(param.Images))
	uid, err := func() (uint, error) {
		for _, image := range param.Images {
			file := fmt.Sprintf("%s/%s.webp", directory, uuid.New().String())
			public, err := utils.PublicUploadPath(file)
			if err != nil {
				return 0, err
			}
			if err := imageprocessor.SaveSticker(image, file, models.StickerMaxPixel); err != nil {
				return 0, err
			}
			paths = append(paths, public)
		}
		return s.repos.Sticker.InsertPack(param, paths)
	}()
	if err != nil {
		removeStickerFiles(paths)
		return 0, err
	}
	// 최고 관리자가 올린 묶음은 따로 검토하지 않는다.
	if param.UserUid == superAdminUid {
		_, _, err = s.repos.Sticker.ReviewPack(models.StickerReviewParam{Uid: uid, Status: models.STICKER_APPROVED, AdminUid: param.UserUid})
	}
	return uid, err
}

func removeStickerFiles(paths []string) {
	for _, path := range paths {
		if err := utils.RemoveUploadFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("sticker: failed to remove %s: %v", path, err)
		}
	}
}

func (s *NuboStickerService) Cancel(userUid uint, packUid uint) error {
	paths, err := s.repos.Sticker.CancelPack(userUid, packUid)
	if err != nil {
		return err
	}
	removeStickerFiles(paths)
	return nil
}

func (s *NuboStickerService) Review(param models.StickerReviewParam) error {
	param.Reason = strings.TrimSpace(param.Reason)
	if param.Status != models.STICKER_APPROVED && utf8.RuneCountInString(param.Reason) < 2 {
		return ErrStickerReason
	}
	param.Reason = utils.Escape(utils.CutString(param.Reason, 100))
	creatorUid, paths, err := s.repos.Sticker.ReviewPack(param)
	if err != nil {
		return err
	}
	removeStickerFiles(paths)
	if creatorUid != param.AdminUid {
		s.notifications.SaveOwn(creatorUid, models.NOTI_STICKER_REVIEWED, 0)
	}
	return nil
}

var (
	stickerImagePattern = regexp.MustCompile(`<img[^>]*` + models.StickerPathMark + `[^>]*>`)
	stickerPathPattern  = regexp.MustCompile(models.StickerPathMark + `[^"'\s>]+`)
)

// 본문에 직접 넣은 이모티콘 그림을 지운다. 받지 않은 이모티콘을 붙여 넣는 일을 막고, 답글에 인용된 이모티콘도 되풀이하지 않는다.
// 이미 댓글에 있던 것(previous)은 수정할 때 그대로 둔다.
func stripStickers(content string, previous string) string {
	if !strings.Contains(content, models.StickerPathMark) {
		return content
	}
	return stickerImagePattern.ReplaceAllStringFunc(content, func(tag string) string {
		if path := stickerPathPattern.FindString(tag); path != "" && strings.Contains(previous, path) {
			return tag
		}
		return ""
	})
}

func stickerHTML(path string) string {
	return fmt.Sprintf(`<p><img class="nubo-sticker" src="%s" alt="[이모티콘]"/></p>`, html.EscapeString(path))
}

// 댓글 내용을 저장할 모습으로 만든다. 이모티콘이 있으면 글자가 없어도 된다.
func (s *NuboCommentService) composeContent(param models.CommentWriteParam) (string, error) {
	content := stripStickers(param.Content, "")
	if param.StickerUid < 1 {
		if content != param.Content && len(content) < 10 {
			return "", fmt.Errorf("content is too short")
		}
		return content, nil
	}
	if s.repos.Sticker == nil || !stickerRule(s.policy).Enabled {
		return "", ErrStickerDisabled
	}
	path, err := s.repos.Sticker.FindUsableSticker(param.UserUid, param.StickerUid)
	if err != nil {
		return "", err
	}
	if utils.PlainText(content) == "" && !strings.Contains(content, "<img") {
		content = ""
	}
	return content + stickerHTML(path), nil
}
