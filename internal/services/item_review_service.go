package services

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	itemReviewsPerUser = 500
	itemReviewBunch    = 50
	itemShelfBunch     = 100
	itemBriefLimit     = 60
)

var (
	ErrItemReviewInvalid = errors.New("invalid item review")
	ErrItemReviewLimit   = errors.New("too many item reviews")
	ErrItemReviewDenied  = errors.New("you have no permission to write an item review")

	boughtPattern = regexp.MustCompile(`^(19|20)\d{2}(-(0[1-9]|1[0-2]))?$`)
)

// 한 아이템의 후기, 한 회원이 써 본 아이템, 또는 같은 답을 고른 후기를 모은다.
func (s *NuboItemService) GetReviews(param models.ItemReviewListParam, viewerUid uint) (models.ItemReviewListResult, error) {
	result := models.ItemReviewListResult{Items: make([]models.ItemReview, 0)}
	param.Question, param.Answer = utils.Escape(strings.TrimSpace(param.Question)), utils.Escape(strings.TrimSpace(param.Answer))
	if param.ItemUid < 1 && param.UserUid < 1 && param.KindUid < 1 || (param.Question == "") != (param.Answer == "") {
		return result, ErrItemReviewInvalid
	}
	limit := uint(itemReviewBunch)
	if param.UserUid > 0 {
		limit = itemShelfBunch
	}
	if param.Bunch < 1 {
		param.Bunch = 10
	}
	param.Bunch = min(param.Bunch, limit)
	param.Viewer = contentViewer(s.repos, viewerUid)
	var err error
	if result.Summary, err = s.repos.ItemReview.GetReviewSummary(param); err != nil || result.Summary.Count == 0 {
		return result, err
	}
	result.Items, err = s.repos.ItemReview.FindReviews(param)
	return result, err
}

func (s *NuboItemService) GetReviewBriefs(slugs []string, viewerUid uint) ([]models.ItemReviewBrief, error) {
	wanted := make([]string, 0, len(slugs))
	for _, slug := range slugs {
		if slug = strings.TrimSpace(slug); slug != "" && len(slug) <= 500 && !slices.Contains(wanted, slug) {
			wanted = append(wanted, slug)
		}
	}
	if len(wanted) > itemBriefLimit {
		return nil, ErrItemReviewInvalid
	}
	return s.repos.ItemReview.FindBriefs(wanted, contentViewer(s.repos, viewerUid))
}

// 내가 이 아이템에 남긴 후기. 아직 없으면 nil이다.
func (s *NuboItemService) GetOwnReview(itemUid uint, userUid uint) (*models.ItemReview, error) {
	if itemUid < 1 || userUid < 1 {
		return nil, ErrItemReviewInvalid
	}
	review, err := s.repos.ItemReview.FindOwnReview(itemUid, userUid)
	if errors.Is(err, repositories.ErrItemReviewNotFound) {
		return nil, nil
	}
	return &review, err
}

func (s *NuboItemService) SaveReview(param models.ItemReviewParam) (models.ItemReview, error) {
	empty := models.ItemReview{}
	if param.UserUid < 1 || !s.repos.Auth.CheckPermissionForAction(param.UserUid, models.USER_ACTION_WRITE_POST) {
		return empty, ErrItemReviewDenied
	}
	item, _, err := s.repos.Item.FindByUid(param.ItemUid)
	if err != nil {
		return empty, err
	}
	if item.Status != models.ITEM_ACTIVE && !(item.Status == models.ITEM_REQUESTED && item.RequestedBy == param.UserUid) {
		return empty, repositories.ErrItemNotFound
	}
	param.Bought = strings.TrimSpace(param.Bought)
	// 서버보다 날짜가 하루 빠른 곳에서도 이번 달을 고를 수 있게 한다.
	latest := time.Now().UTC().Add(14 * time.Hour).Format("2006-01")
	if param.Status > models.ITEM_REVIEW_PAST || param.Satisfaction > 5 ||
		param.Bought != "" && (!boughtPattern.MatchString(param.Bought) || param.Bought > latest) {
		return empty, ErrItemReviewInvalid
	}
	param.Detail = strings.Join(strings.Fields(param.Detail), " ")
	if utf8.RuneCountInString(param.Detail) > models.MaxItemReviewDetail {
		return empty, ErrItemReviewInvalid
	}
	for _, text := range []*string{&param.Reason, &param.Good, &param.Bad} {
		if *text = strings.TrimSpace(strings.ReplaceAll(*text, "\r\n", "\n")); utf8.RuneCountInString(*text) > models.MaxItemReviewText {
			return empty, ErrItemReviewInvalid
		}
	}

	previous, err := s.repos.ItemReview.FindOwnReview(param.ItemUid, param.UserUid)
	if errors.Is(err, repositories.ErrItemReviewNotFound) {
		count, err := s.repos.ItemReview.CountReviews(param.UserUid)
		if err != nil {
			return empty, err
		}
		if count >= itemReviewsPerUser {
			return empty, ErrItemReviewLimit
		}
	} else if err != nil {
		return empty, err
	}
	// 여러 아이템을 한꺼번에 정리할 수 있도록 글쓰기 대기 시간은 적용하지 않는다.
	if s.policy != nil {
		level, _ := s.repos.User.GetUserLevelPoint(param.UserUid)
		// 검사할 때 태그처럼 보이는 글자가 빠지지 않도록 보이는 그대로 바꿔 넘긴다.
		text := utils.Escape(strings.Join([]string{param.Detail, param.Reason, param.Good, param.Bad}, "\n"))
		if err := s.policy.CheckPostModification(param.UserUid, level, "", text); err != nil {
			return empty, err
		}
		old := strings.Join([]string{previous.Detail, previous.Reason, previous.Good, previous.Bad}, "\n")
		if err := s.policy.CheckAffiliateLinks(level, false, old, text); err != nil {
			return empty, err
		}
	}
	if param.Answers, err = s.knownAnswers(item.Kind.Uid, param.Answers); err != nil {
		return empty, err
	}
	param.Detail, param.Reason, param.Good, param.Bad = utils.Escape(param.Detail), utils.Escape(param.Reason), utils.Escape(param.Good), utils.Escape(param.Bad)
	if _, err := s.repos.ItemReview.SaveReview(param); err != nil {
		return empty, err
	}
	return s.repos.ItemReview.FindOwnReview(param.ItemUid, param.UserUid)
}

// 운영자가 정한 질문과 선택지에 있는 답만 정해 둔 순서대로 남긴다.
func (s *NuboItemService) knownAnswers(kindUid uint, answers []models.ItemQuestion) ([]models.ItemQuestion, error) {
	known := make([]models.ItemQuestion, 0)
	kinds, err := s.repos.Item.FindKinds()
	if err != nil {
		return known, err
	}
	picked := make(map[[2]string]bool)
	for _, answer := range answers[:min(len(answers), models.MaxItemQuestions)] {
		for _, option := range answer.Options[:min(len(answer.Options), models.MaxItemQuestionOptions)] {
			picked[[2]string{utils.Escape(answer.Name), utils.Escape(option)}] = true
		}
	}
	for _, kind := range kinds {
		if kind.Uid != kindUid {
			continue
		}
		for _, question := range kind.Questions {
			options := make([]string, 0)
			for _, option := range question.Options {
				if picked[[2]string{question.Name, option}] {
					options = append(options, option)
				}
			}
			if len(options) > 0 {
				known = append(known, models.ItemQuestion{Name: question.Name, Options: options})
			}
		}
	}
	return known, nil
}

// 쓴 회원과 최고 관리자가 지울 수 있다.
func (s *NuboItemService) RemoveReview(uid uint, userUid uint) error {
	owner, err := s.repos.ItemReview.FindReviewOwner(uid)
	if err != nil {
		return err
	}
	if userUid < 1 || owner != userUid && userUid != superAdminUid {
		return repositories.ErrItemReviewNotFound
	}
	return s.repos.ItemReview.RemoveReview(uid)
}

func cleanQuestions(questions []models.ItemQuestion) ([]models.ItemQuestion, error) {
	cleaned := make([]models.ItemQuestion, 0, len(questions))
	names := make(map[string]bool)
	if len(questions) > models.MaxItemQuestions {
		return nil, ErrItemReviewInvalid
	}
	for _, question := range questions {
		name := utils.Escape(utils.CutString(strings.TrimSpace(question.Name), 50))
		if len(question.Options) > models.MaxItemQuestionOptions {
			return nil, ErrItemReviewInvalid
		}
		options := make([]string, 0, len(question.Options))
		for _, option := range question.Options {
			if option = utils.Escape(utils.CutString(strings.TrimSpace(option), 50)); option != "" && !slices.Contains(options, option) {
				options = append(options, option)
			}
		}
		if name == "" || names[name] || len(options) == 0 {
			return nil, ErrItemReviewInvalid
		}
		names[name] = true
		cleaned = append(cleaned, models.ItemQuestion{Name: name, Options: options})
	}
	return cleaned, nil
}
