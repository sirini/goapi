package services

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const (
	itemRequestsPerDay = 10
	maxItemAttributes  = 20
	itemPhotoLimit     = 12
	siteAdminUid       = 1
)

var ErrItemRequestLimit = errors.New("too many item requests today")

type ItemService interface {
	Enabled() bool
	SetEnabled(enabled bool) error
	GetItem(slug string, viewerUid uint) (models.ItemViewResult, error)
	GetItems(param models.ItemListParam) (models.ItemListResult, error)
	GetKinds() ([]models.ItemKind, error)
	GetOwnReview(itemUid uint, userUid uint) (*models.ItemReview, error)
	GetPosts(param models.ItemPostParam, viewerUid uint) ([]models.BoardHomePostItem, error)
	GetReviewBriefs(slugs []string, viewerUid uint) ([]models.ItemReviewBrief, error)
	GetReviews(param models.ItemReviewListParam, viewerUid uint) (models.ItemReviewListResult, error)
	MergeItem(param models.ItemMergeParam) error
	RemoveItem(uid uint) error
	RemoveKind(uid uint) error
	RemoveReview(uid uint, userUid uint) error
	RequestItem(param models.ItemSaveParam) (models.Item, error)
	SaveItem(param models.ItemSaveParam) (models.Item, error)
	SaveKind(kind models.ItemKind) error
	SaveReview(param models.ItemReviewParam) (models.ItemReview, error)
}

type NuboItemService struct {
	repos  *repositories.Repository
	home   *NuboHomeService
	policy PolicyService
}

func NewNuboItemService(repos *repositories.Repository, home *NuboHomeService, policy PolicyService) *NuboItemService {
	return &NuboItemService{repos: repos, home: home, policy: policy}
}

func (s *NuboItemService) GetKinds() ([]models.ItemKind, error) { return s.repos.Item.FindKinds() }

func (s *NuboItemService) GetItems(param models.ItemListParam) (models.ItemListResult, error) {
	param.Keyword = utils.Escape(utils.CutString(strings.TrimSpace(param.Keyword), 100))
	if param.Limit < 1 || param.Limit > maxPublicBunch {
		param.Limit = 24
	}
	result, err := s.repos.Item.FindItems(param)
	if param.Status == models.ITEM_ACTIVE {
		for i := range result.Items {
			result.Items[i].RequestedBy = 0
		}
	}
	return result, err
}

// 한 아이템의 소개와 회원들의 글 수, 참고 가격, 사진을 모은다. 열람자가 볼 수 없는 글은 어디에도 반영하지 않는다.
func (s *NuboItemService) GetItem(slug string, viewerUid uint) (models.ItemViewResult, error) {
	result := models.ItemViewResult{Photos: make([]models.ItemPhoto, 0)}
	item, mergedInto, err := s.repos.Item.FindBySlug(slug)
	if err != nil {
		return result, err
	}
	if item.Status == models.ITEM_MERGED {
		target, _, err := s.repos.Item.FindByUid(mergedInto)
		if err != nil || target.Status != models.ITEM_ACTIVE {
			return result, repositories.ErrItemNotFound
		}
		result.Redirect = target.Slug
		return result, nil
	}
	if item.Status != models.ITEM_ACTIVE {
		return result, repositories.ErrItemNotFound
	}
	item.RequestedBy = 0
	viewer := contentViewer(s.repos, viewerUid)
	now := uint64(time.Now().UnixMilli())
	if result.Counts, err = s.repos.Item.CountSections(item.Uid, viewer); err != nil {
		return result, err
	}
	item.PostCount = 0
	for _, count := range result.Counts {
		item.PostCount += count
	}
	result.Item = item
	if result.Counts[models.ITEM_SECTION_TRADE] > 0 {
		if result.Used, err = s.repos.Item.GetPriceSummary(item.Uid, models.ITEM_SECTION_TRADE, viewer, now); err != nil {
			return result, err
		}
	}
	if result.Counts[models.ITEM_SECTION_DEAL] > 0 {
		if result.Deal, err = s.repos.Item.GetPriceSummary(item.Uid, models.ITEM_SECTION_DEAL, viewer, now); err != nil {
			return result, err
		}
	}
	if result.Counts[models.ITEM_SECTION_TALK] > 0 {
		result.Photos, err = s.repos.Item.FindPhotos(item.Uid, viewer, itemPhotoLimit)
	}
	return result, err
}

func (s *NuboItemService) GetPosts(param models.ItemPostParam, viewerUid uint) ([]models.BoardHomePostItem, error) {
	if !param.Section.Valid() {
		return nil, fmt.Errorf("invalid section")
	}
	if item, _, err := s.repos.Item.FindByUid(param.ItemUid); err != nil || item.Status != models.ITEM_ACTIVE {
		return nil, repositories.ErrItemNotFound
	}
	param.Viewer = contentViewer(s.repos, viewerUid)
	param.Bunch = min(max(param.Bunch, 1), 50)
	posts, err := s.repos.Item.FindPosts(param)
	if err != nil {
		return nil, err
	}
	return s.home.enrichPosts(posts, param.Viewer), nil
}

// 회원이 목록에 없는 아이템을 요청한다. 이미 같은 이름이 있으면 새로 만들지 않고 그 아이템을 돌려준다.
// 운영자는 승인할 사람이 자기 자신이므로 하루 제한 없이 바로 공개한다.
func (s *NuboItemService) RequestItem(param models.ItemSaveParam) (models.Item, error) {
	if param.RequestedBy < 1 || !s.repos.Auth.CheckPermissionForAction(param.RequestedBy, models.USER_ACTION_WRITE_POST) {
		return models.Item{}, fmt.Errorf("you have no permission to request an item")
	}
	if s.policy != nil {
		level, _ := s.repos.User.GetUserLevelPoint(param.RequestedBy)
		if err := s.policy.CheckPostModification(param.RequestedBy, level, param.Brand+"\n"+param.Name, param.OfficialUrl); err != nil {
			return models.Item{}, err
		}
	}
	if param.RequestedBy == siteAdminUid {
		return s.store(models.ItemSaveParam{KindUid: param.KindUid, Name: param.Name, Brand: param.Brand, OfficialUrl: param.OfficialUrl,
			Status: models.ITEM_ACTIVE}, true)
	}
	count, err := s.repos.Item.CountRecentRequests(param.RequestedBy, uint64(time.Now().UnixMilli())-oneDayMillis)
	if err != nil {
		return models.Item{}, err
	}
	if count >= itemRequestsPerDay {
		return models.Item{}, ErrItemRequestLimit
	}
	requested := models.ItemSaveParam{KindUid: param.KindUid, Name: param.Name, Brand: param.Brand, OfficialUrl: param.OfficialUrl,
		Status: models.ITEM_REQUESTED, RequestedBy: param.RequestedBy}
	return s.store(requested, true)
}

// 관리자가 아이템을 등록하거나 고친다. 요청받은 아이템은 저장하면 바로 공개된다.
func (s *NuboItemService) SaveItem(param models.ItemSaveParam) (models.Item, error) {
	param.Status = models.ITEM_ACTIVE
	param.RequestedBy = 0
	return s.store(param, false)
}

func (s *NuboItemService) store(param models.ItemSaveParam, reuse bool) (models.Item, error) {
	var err error
	param.Name = utils.Escape(strings.Join(strings.Fields(param.Name), " "))
	param.Brand = utils.Escape(strings.Join(strings.Fields(param.Brand), " "))
	param.Summary = utils.Escape(strings.TrimSpace(param.Summary))
	if utf8.RuneCountInString(param.Name) < 1 || utf8.RuneCountInString(param.Name) > 120 ||
		utf8.RuneCountInString(param.Brand) > 100 || utf8.RuneCountInString(param.Summary) > 1000 {
		return models.Item{}, fmt.Errorf("invalid item name or description")
	}
	kinds, err := s.repos.Item.FindKinds()
	if err != nil {
		return models.Item{}, err
	}
	known := false
	for _, kind := range kinds {
		known = known || kind.Uid == param.KindUid
	}
	if !known {
		return models.Item{}, fmt.Errorf("item kind not found")
	}
	if param.OfficialUrl != "" {
		if param.OfficialUrl, err = utils.NormalizeOfficialURL(param.OfficialUrl); err != nil {
			return models.Item{}, fmt.Errorf("invalid official page address")
		}
	}
	if param.Image != "" && !strings.HasPrefix(param.Image, "/upload/") {
		if param.Image, err = utils.NormalizePublicURL(param.Image, 500); err != nil || !strings.HasPrefix(param.Image, "https://") {
			return models.Item{}, fmt.Errorf("invalid image address")
		}
	}
	if len(param.Image) > 500 || strings.Contains(param.Image, "..") && strings.HasPrefix(param.Image, "/") {
		return models.Item{}, fmt.Errorf("invalid image address")
	}
	attributes := make([]models.ItemAttribute, 0, len(param.Attributes))
	for _, attribute := range param.Attributes {
		name := utils.Escape(utils.CutString(strings.TrimSpace(attribute.Name), 50))
		value := utils.Escape(utils.CutString(strings.TrimSpace(attribute.Value), 200))
		if name != "" && value != "" && len(attributes) < maxItemAttributes {
			attributes = append(attributes, models.ItemAttribute{Name: name, Value: value})
		}
	}
	param.Attributes = attributes

	same, err := s.repos.Item.FindSameName(param.KindUid, param.Brand, param.Name)
	if err == nil && same.Uid != param.Uid {
		if reuse {
			return same, nil
		}
		return models.Item{}, fmt.Errorf("the same item already exists")
	}
	if err != nil && !errors.Is(err, repositories.ErrItemNotFound) {
		return models.Item{}, err
	}
	if param.Uid < 1 {
		if param.Slug, err = s.newSlug(param.Brand, param.Name); err != nil {
			return models.Item{}, err
		}
	}
	uid, err := s.repos.Item.SaveItem(param)
	if err != nil {
		return models.Item{}, err
	}
	item, _, err := s.repos.Item.FindByUid(uid)
	return item, err
}

func itemSlug(brand string, name string) string {
	brand, name = strings.ToLower(utils.Unescape(brand)), strings.ToLower(utils.Unescape(name))
	if brand != "" && !strings.HasPrefix(name, brand) {
		name = brand + " " + name
	}
	slug := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), "-")
	if runes := []rune(slug); len(runes) > 100 {
		slug = strings.TrimRight(string(runes[:100]), "-")
	}
	if slug == "" {
		return "item"
	}
	return slug
}

func (s *NuboItemService) newSlug(brand string, name string) (string, error) {
	base := itemSlug(brand, name)
	slug := base
	for i := 2; i < 1000; i++ {
		exists, err := s.repos.Item.SlugExists(slug)
		if err != nil || !exists {
			return slug, err
		}
		slug = base + "-" + strconv.Itoa(i)
	}
	return "", fmt.Errorf("could not create an address for this item")
}

func (s *NuboItemService) SaveKind(kind models.ItemKind) error {
	kind.Name = utils.Escape(strings.TrimSpace(kind.Name))
	if length := utf8.RuneCountInString(kind.Name); length < 1 || length > 50 || len(kind.Attributes) > maxItemAttributes {
		return fmt.Errorf("invalid item kind")
	}
	attributes := make([]string, 0, len(kind.Attributes))
	for _, name := range kind.Attributes {
		if name = utils.Escape(utils.CutString(strings.TrimSpace(name), 50)); name != "" {
			attributes = append(attributes, name)
		}
	}
	kind.Attributes = attributes
	if kind.Questions != nil {
		questions, err := cleanQuestions(kind.Questions)
		if err != nil {
			return err
		}
		kind.Questions = questions
	}
	return s.repos.Item.SaveKind(kind)
}

func (s *NuboItemService) RemoveKind(uid uint) error { return s.repos.Item.RemoveKind(uid) }

func (s *NuboItemService) RemoveItem(uid uint) error { return s.repos.Item.RemoveItem(uid) }

func (s *NuboItemService) MergeItem(param models.ItemMergeParam) error {
	from, _, err := s.repos.Item.FindByUid(param.FromUid)
	if err != nil || from.Status == models.ITEM_MERGED {
		return repositories.ErrItemNotFound
	}
	return s.repos.Item.MergeItem(param.FromUid, param.ToUid)
}
