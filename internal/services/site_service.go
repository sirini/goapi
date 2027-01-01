package services

import (
	"encoding/json"
	"errors"
	"log"
	"mime/multipart"
	"net/url"
	"os"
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
	settingSiteMenu   = "site.menu"
	settingSitePopups = "site.popups"
)

var (
	ErrSitePage     = errors.New("invalid page address, title or content")
	ErrSitePageGone = errors.New("page not found")
	ErrSitePageMany = errors.New("too many pages")
	ErrSitePopup    = errors.New("invalid notice window")
	ErrSiteMenu     = errors.New("invalid site menu")

	pageSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,49}$`)
	menuKeyPattern  = regexp.MustCompile(`^[\w:/.\-]{1,100}$`)
)

// 고정 화면, 공지 창, 메뉴
type SiteService interface {
	GetPage(slug string, canSeeHidden bool) (models.SitePage, error)
	GetPageByUid(uid uint) (models.SitePage, error)
	GetPages() ([]models.SitePage, error)
	GetPopups() ([]models.SitePopup, error)
	PublicSettings() map[string]string
	RemovePage(uid uint) error
	SaveMenu(menu models.SiteMenu) error
	SavePage(page models.SitePage) (models.SitePage, error)
	SavePopups(popups []models.SitePopup) ([]models.SitePopup, error)
	UploadImages(images []*multipart.FileHeader) ([]string, error)
}

type NuboSiteService struct {
	repos *repositories.Repository
	now   func() time.Time
}

func NewNuboSiteService(repos *repositories.Repository) *NuboSiteService {
	return &NuboSiteService{repos: repos, now: time.Now}
}

func (s *NuboSiteService) GetPages() ([]models.SitePage, error) { return s.repos.Site.FindPages() }

func foundPage(page models.SitePage, err error) (models.SitePage, error) {
	if err == nil && page.Uid < 1 {
		err = ErrSitePageGone
	}
	return page, err
}

func (s *NuboSiteService) GetPage(slug string, canSeeHidden bool) (models.SitePage, error) {
	if !pageSlugPattern.MatchString(slug) {
		return models.SitePage{}, ErrSitePageGone
	}
	page, err := foundPage(s.repos.Site.FindPage(slug))
	if err == nil && page.Hidden && !canSeeHidden {
		return models.SitePage{}, ErrSitePageGone
	}
	return page, err
}

func (s *NuboSiteService) GetPageByUid(uid uint) (models.SitePage, error) {
	return foundPage(s.repos.Site.FindPageByUid(uid))
}

func (s *NuboSiteService) SavePage(page models.SitePage) (models.SitePage, error) {
	page.Title = strings.TrimSpace(page.Title)
	if !pageSlugPattern.MatchString(page.Slug) || page.Title == "" || utf8.RuneCountInString(page.Title) > 100 || len(page.Content) > models.MaxSitePageContent {
		return page, ErrSitePage
	}
	if page.Uid > 0 {
		if _, err := s.GetPageByUid(page.Uid); err != nil {
			return page, err
		}
	} else if pages, err := s.GetPages(); err != nil {
		return page, err
	} else if len(pages) >= models.MaxSitePages {
		return page, ErrSitePageMany
	}
	page.Title, page.Content = utils.Escape(page.Title), cleanNote(page.Content)
	page.Modified = uint64(s.now().UnixMilli())
	uid, err := s.repos.Site.SavePage(page)
	if err != nil {
		return page, err
	}
	return s.GetPageByUid(uid)
}

func (s *NuboSiteService) RemovePage(uid uint) error {
	found, err := s.repos.Site.RemovePage(uid)
	if err == nil && !found {
		err = ErrSitePageGone
	}
	return err
}

func (s *NuboSiteService) setting(key string, target any) error {
	raw, found, err := s.repos.SiteSetting.Get(key)
	if err != nil || !found || raw == "" {
		return err
	}
	return json.Unmarshal([]byte(raw), target)
}

func (s *NuboSiteService) saveSetting(key string, value any, tooLarge error) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(raw) > models.MaxSiteSettingBytes {
		return tooLarge
	}
	return s.repos.SiteSetting.SetMany(map[string]string{key: string(raw)})
}

func (s *NuboSiteService) GetPopups() ([]models.SitePopup, error) {
	popups := make([]models.SitePopup, 0)
	return popups, s.setting(settingSitePopups, &popups)
}

// 공지 창은 늘 전체를 함께 저장한다. 보낸 순서가 보여 주는 순서다.
func (s *NuboSiteService) SavePopups(popups []models.SitePopup) ([]models.SitePopup, error) {
	if len(popups) > models.MaxSitePopups {
		return popups, ErrSitePopup
	}
	now := uint64(s.now().UnixMilli())
	seen := map[uint64]bool{}
	saved := make([]models.SitePopup, 0, len(popups))
	for index, popup := range popups {
		popup.Title, popup.Content = strings.TrimSpace(popup.Title), cleanNote(popup.Content)
		if popup.Title == "" || popup.Content == "" || utf8.RuneCountInString(popup.Title) > 60 || len(popup.Content) > models.MaxSitePopupText*3 ||
			(popup.Ends > 0 && popup.Ends <= popup.Starts) {
			return popups, ErrSitePopup
		}
		// "오늘 그만 보기"를 창마다 기억하므로 번호가 겹치면 안 된다.
		if popup.Uid < 1 || seen[popup.Uid] {
			popup.Uid = now + uint64(index)
		}
		seen[popup.Uid] = true
		popup.Title = utils.Escape(popup.Title)
		saved = append(saved, popup)
	}
	return saved, s.saveSetting(settingSitePopups, saved, ErrSitePopup)
}

// 사이트 안의 주소이거나 http(s) 주소여야 한다.
func validMenuUrl(address string) bool {
	if len(address) > 500 || strings.ContainsAny(address, "\\\r\n\t ") {
		return false
	}
	if strings.HasPrefix(address, "/") {
		return !strings.HasPrefix(address, "//")
	}
	parsed, err := url.Parse(address)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" && parsed.User == nil
}

func (s *NuboSiteService) SaveMenu(menu models.SiteMenu) error {
	count := len(menu.Groups) + len(menu.Links)
	label := func(value string) (string, bool) {
		value = strings.TrimSpace(value)
		return utils.Escape(value), utf8.RuneCountInString(value) <= 30
	}
	ok := true
	for index := range menu.Groups {
		group := &menu.Groups[index]
		count += len(group.Boards)
		if group.Label, ok = label(group.Label); !ok || group.Id == "" || len(group.Id) > 100 {
			return ErrSiteMenu
		}
		for _, board := range group.Boards {
			if board.Id == "" || len(board.Id) > 100 {
				return ErrSiteMenu
			}
		}
	}
	for index := range menu.Links {
		link := &menu.Links[index]
		if link.Label, ok = label(link.Label); !ok || !menuKeyPattern.MatchString(link.Key) {
			return ErrSiteMenu
		}
		if strings.HasPrefix(link.Key, "link:") {
			if link.Label == "" || !validMenuUrl(link.Url) {
				return ErrSiteMenu
			}
		} else {
			link.Url = ""
		}
	}
	if count > models.MaxSiteMenuItems {
		return ErrSiteMenu
	}
	return s.saveSetting(settingSiteMenu, menu, ErrSiteMenu)
}

// 메뉴 순서를 정한 뒤에 그룹 회원에게만 연 게시판은 id도 알려 주지 않는다.
func (s *NuboSiteService) withoutClosedBoards(raw string) string {
	closed := map[string]bool{}
	for boardUid, gate := range boardGates(s.repos) {
		if gate.Scope == models.GATE_ENTER {
			closed[s.repos.Board.GetBoardConfig(boardUid).Id] = true
		}
	}
	menu := models.SiteMenu{}
	if len(closed) == 0 || json.Unmarshal([]byte(raw), &menu) != nil {
		return raw
	}
	for index := range menu.Groups {
		group := &menu.Groups[index]
		group.Boards = slices.DeleteFunc(group.Boards, func(board models.SiteMenuBoard) bool { return closed[board.Id] })
	}
	shown, err := json.Marshal(menu)
	if err != nil {
		return ""
	}
	return string(shown)
}

// PublicSettings는 모든 화면이 함께 받는 값이다. 공지 창은 지금 보여 줄 것만 담는다.
func (s *NuboSiteService) PublicSettings() map[string]string {
	settings := map[string]string{}
	if menu, _, err := s.repos.SiteSetting.Get(settingSiteMenu); err != nil {
		log.Printf("site: failed to load the menu: %v", err)
	} else if menu != "" {
		settings["siteMenu"] = s.withoutClosedBoards(menu)
	}
	popups, err := s.GetPopups()
	if err != nil {
		log.Printf("site: failed to load notice windows: %v", err)
	}
	now := uint64(s.now().UnixMilli())
	shown := make([]models.SitePopup, 0, len(popups))
	for _, popup := range popups {
		if popup.Enabled && popup.Starts <= now && (popup.Ends == 0 || popup.Ends > now) {
			shown = append(shown, popup)
		}
	}
	if raw, err := json.Marshal(shown); err == nil && len(shown) > 0 {
		settings["sitePopups"] = string(raw)
	}
	return settings
}

// UploadImages는 고정 화면과 공지 창에 넣을 그림을 저장한다. 게시판에 딸리지 않으므로 게시판을 지워도 남는다.
func (s *NuboSiteService) UploadImages(images []*multipart.FileHeader) ([]string, error) {
	paths := make([]string, 0, len(images))
	for _, image := range images {
		path, err := saveSiteImage(image)
		if err != nil {
			return paths, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func saveSiteImage(image *multipart.FileHeader) (string, error) {
	file, err := image.Open()
	if err != nil {
		return "", err
	}
	defer file.Close()
	tempPath, err := utils.SaveUploadedFile(file, image.Filename)
	if err != nil {
		return "", err
	}
	defer os.Remove(tempPath)
	savedPath, err := utils.SaveInsertImage(tempPath, false)
	if err != nil {
		return "", err
	}
	return utils.PublicUploadPath(savedPath)
}
