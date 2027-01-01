package services

import (
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

const staffRefresh = 30 * time.Second

var (
	ErrStaffMenu     = errors.New("this admin menu cannot be delegated")
	ErrStaffMember   = errors.New("this member cannot run admin menus")
	ErrStaffTarget   = errors.New("only the site administrator can manage this member")
	ErrStaffPassword = errors.New("only the site administrator can change member passwords")
)

// 회원에게 맡길 수 있는 관리 메뉴와, 그 메뉴가 쓰는 요청. 여기 적지 않은 요청은 최고 관리자만 할 수 있다.
// 사이트 설정, AI, 스킨, 단체 메일, 회원과 게시판 삭제, 탈퇴 회원 기록, 회원 목록 받기는 일부러 넣지 않았다.
var staffRoutes = map[string][]string{
	"Board": {"board/load", "board/create", "board/modify", "board/fields", "board/template", "board/rule", "board/copy", "board/candidates",
		"group/load", "group/candidates", "group/boardids", "group/list", "group/groupids", "group/create", "group/update", "group/admin"},
	"User": {"user/create", "user/list", "user/load", "user/modify", "user/consent/*", "user/invites", "user/invite", "user/invite/*",
		"badge/definitions", "badge/user", "badge/grant", "report/user", "report/sanction", "report/sanction/revoke"},
	"Badge":      {"badge/definitions", "badge/definition", "badge/user", "badge/grant"},
	"Report":     {"report/reports", "report/resolve", "report/user", "report/sanction", "report/sanction/revoke"},
	"Item":       {"item/list", "item/kinds", "item/setting", "item/save", "item/merge", "item/remove", "item/kind"},
	"Sticker":    {"sticker/list", "sticker/review"},
	"Logs":       {"system/logs", "system/visits", "system/visit-statistics", "system/ip-block"},
	"Suggestion": {"suggestion/list", "suggestion/review", "suggestion/setting"},
	"Site":       {"site/pages", "site/page", "site/image", "site/popups", "site/menu"},
}

type StaffService interface {
	CanOpen(userUid uint, path string) bool
	CanManage(userUid uint, targetUid uint) error
	GetStaff() ([]models.Staff, error)
	Has(userUid uint, menus ...string) bool
	Menus(userUid uint) []string
	SaveStaff(param models.StaffParam) error
}

type NuboStaffService struct {
	repos  *repositories.Repository
	mu     sync.Mutex
	menus  map[uint][]string
	loaded time.Time
}

func NewNuboStaffService(repos *repositories.Repository) *NuboStaffService {
	return &NuboStaffService{repos: repos}
}

func (s *NuboStaffService) GetStaff() ([]models.Staff, error) { return s.repos.Site.FindStaff() }

// Menus는 이 회원이 맡은 관리 메뉴다. 최고 관리자는 모두 할 수 있으므로 따로 담지 않는다.
func (s *NuboStaffService) Menus(userUid uint) []string {
	if s == nil || s.repos == nil || s.repos.Site == nil || userUid < 1 || userUid == siteAdminUid {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.menus == nil || time.Since(s.loaded) > staffRefresh {
		staff, err := s.GetStaff()
		if err != nil {
			// 읽지 못하면 아무에게도 허락하지 않는다.
			log.Printf("staff: failed to load: %v", err)
			s.menus = nil
			return nil
		}
		s.menus, s.loaded = make(map[uint][]string, len(staff)), time.Now()
		for _, item := range staff {
			s.menus[item.User.UserUid] = item.Menus
		}
	}
	return s.menus[userUid]
}

func (s *NuboStaffService) Has(userUid uint, menus ...string) bool {
	return slices.ContainsFunc(s.Menus(userUid), func(menu string) bool { return slices.Contains(menus, menu) })
}

// CanOpen은 /admin/ 뒤의 주소를 이 회원이 쓸 수 있는지 본다.
func (s *NuboStaffService) CanOpen(userUid uint, path string) bool {
	_, path, found := strings.Cut(strings.ToLower(strings.TrimRight(path, "/")), "/admin/")
	if !found {
		return false
	}
	return slices.ContainsFunc(s.Menus(userUid), func(menu string) bool {
		return slices.ContainsFunc(staffRoutes[menu], func(route string) bool {
			prefix, any := strings.CutSuffix(route, "*")
			return path == route || (any && strings.HasPrefix(path, prefix) && !strings.Contains(path[len(prefix):], "/"))
		})
	})
}

// CanManage는 운영자가 스스로의 권한을 올리거나 다른 운영자를 막지 못하게 한다.
func (s *NuboStaffService) CanManage(userUid uint, targetUid uint) error {
	if userUid == siteAdminUid {
		return nil
	}
	if targetUid < 1 || targetUid == siteAdminUid || targetUid == userUid || len(s.Menus(targetUid)) > 0 {
		return ErrStaffTarget
	}
	return nil
}

func (s *NuboStaffService) SaveStaff(param models.StaffParam) error {
	menus := make([]string, 0, len(param.Menus))
	for _, menu := range param.Menus {
		if staffRoutes[menu] == nil {
			return ErrStaffMenu
		}
		if !slices.Contains(menus, menu) {
			menus = append(menus, menu)
		}
	}
	param.Menus = menus
	if user := s.repos.Auth.FindMyInfoByUid(param.UserUid); param.UserUid == siteAdminUid || user.Uid < 1 || (len(menus) > 0 && (user.Blocked || user.Id == "")) {
		return ErrStaffMember
	}
	err := s.repos.Site.SaveStaff(param)
	s.mu.Lock()
	s.menus = nil
	s.mu.Unlock()
	return err
}
