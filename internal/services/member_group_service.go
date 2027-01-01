package services

import (
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

var (
	ErrGroupOnly       = errors.New("this board is open to member groups only")
	ErrMemberGroup     = errors.New("invalid member group")
	ErrMemberGroupName = errors.New("the member group name is already in use")
	ErrMemberGroupUsed = errors.New("boards still use this member group")
	ErrBoardGate       = errors.New("choose at least one member group")
	ErrBoardLevel      = errors.New("the board level is too high")
	ErrGateManager     = errors.New("only the site administrator can change a board open to member groups")
)

type MemberGroupService interface {
	GetGroups() ([]models.MemberGroup, error)
	SaveGroup(group models.MemberGroup) ([]models.MemberGroup, error)
	RemoveGroup(groupUid uint) ([]models.MemberGroup, error)
	GetUsers(groupUid uint, keyword string, page uint) (models.MemberGroupUserList, error)
	SetUsers(param models.MemberGroupUserParam) error
	GetUserGroups(userUid uint) ([]uint, error)
	SetUserGroups(param models.UserMemberGroupParam) ([]uint, error)
	GetGate(boardUid uint) (models.BoardGate, error)
	SaveGate(gate models.BoardGate) (models.BoardGate, error)
	FillLevels(config *models.BoardConfig) error
	CanEnter(userUid uint, boardUid uint) bool
	CheckManager(userUid uint, boardUids ...uint) error
	CheckGroupManager(userUid uint, boardGroupUid uint) error
}

type NuboMemberGroupService struct{ repos *repositories.Repository }

func NewNuboMemberGroupService(repos *repositories.Repository) *NuboMemberGroupService {
	return &NuboMemberGroupService{repos: repos}
}

func (s *NuboMemberGroupService) GetGroups() ([]models.MemberGroup, error) {
	return s.repos.MemberGroup.FindGroups()
}

func (s *NuboMemberGroupService) SaveGroup(group models.MemberGroup) ([]models.MemberGroup, error) {
	group.Name, group.Memo = oneLine(group.Name), oneLine(group.Memo)
	if !group.Valid() {
		return nil, ErrMemberGroup
	}
	group.Name, group.Memo = utils.Escape(group.Name), utils.Escape(group.Memo)
	groups, err := s.GetGroups()
	if err != nil {
		return nil, err
	}
	known := group.Uid == 0 && len(groups) < models.MaxMemberGroups
	for _, other := range groups {
		if other.Uid == group.Uid {
			known = true
		} else if strings.EqualFold(other.Name, group.Name) {
			return nil, ErrMemberGroupName
		}
	}
	if !known {
		return nil, ErrMemberGroup
	}
	if _, err := s.repos.MemberGroup.SaveGroup(group); err != nil {
		return nil, err
	}
	return s.GetGroups()
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func (s *NuboMemberGroupService) RemoveGroup(groupUid uint) ([]models.MemberGroup, error) {
	removed, err := s.repos.MemberGroup.RemoveGroup(groupUid)
	if err != nil {
		return nil, err
	}
	groups, err := s.GetGroups()
	if err == nil && !removed && slices.ContainsFunc(groups, func(group models.MemberGroup) bool { return group.Uid == groupUid }) {
		return groups, ErrMemberGroupUsed
	}
	return groups, err
}

func (s *NuboMemberGroupService) GetUsers(groupUid uint, keyword string, page uint) (models.MemberGroupUserList, error) {
	return s.repos.MemberGroup.FindUsers(groupUid, utils.Escape(oneLine(keyword)), page)
}

func (s *NuboMemberGroupService) SetUsers(param models.MemberGroupUserParam) error {
	if param.GroupUid < 1 || len(param.Users) < 1 || len(param.Users) > models.MaxMemberGroupAdd {
		return ErrMemberGroup
	}
	return s.repos.MemberGroup.SetUsers(param)
}

func (s *NuboMemberGroupService) GetUserGroups(userUid uint) ([]uint, error) {
	return s.repos.MemberGroup.GroupsOf(userUid)
}

func (s *NuboMemberGroupService) SetUserGroups(param models.UserMemberGroupParam) ([]uint, error) {
	if param.UserUid < 1 || len(param.Groups) > models.MaxMemberGroups {
		return nil, ErrMemberGroup
	}
	if err := s.repos.MemberGroup.SetUserGroups(param); err != nil {
		return nil, err
	}
	return s.GetUserGroups(param.UserUid)
}

func (s *NuboMemberGroupService) GetGate(boardUid uint) (models.BoardGate, error) {
	gates, err := s.repos.MemberGroup.Gates()
	gate := gates[boardUid]
	gate.BoardUid, gate.Groups = boardUid, append([]uint{}, gate.Groups...)
	return gate, err
}

func (s *NuboMemberGroupService) SaveGate(gate models.BoardGate) (models.BoardGate, error) {
	if gate.Scope > models.GATE_WRITE || !s.repos.BoardView.BoardExists(gate.BoardUid) {
		return gate, ErrBoardGate
	}
	if gate.Scope == models.GATE_NONE {
		gate.Groups = nil
	} else {
		groups, err := s.GetGroups()
		if err != nil {
			return gate, err
		}
		slices.Sort(gate.Groups)
		gate.Groups = slices.Compact(gate.Groups)
		known := func(uid uint) bool {
			return slices.ContainsFunc(groups, func(group models.MemberGroup) bool { return group.Uid == uid })
		}
		if len(gate.Groups) < 1 || slices.ContainsFunc(gate.Groups, func(uid uint) bool { return !known(uid) }) {
			return gate, ErrBoardGate
		}
	}
	if err := s.repos.MemberGroup.SaveGate(gate); err != nil {
		return gate, err
	}
	return s.GetGate(gate.BoardUid)
}

// FillLevels는 관리 화면에 그룹에 맡기기 전의 레벨을 보여 준다.
func (s *NuboMemberGroupService) FillLevels(config *models.BoardConfig) error {
	level, gated, err := s.repos.MemberGroup.OriginalLevels(config.Uid)
	if err == nil && gated {
		config.Level = level
	}
	return err
}

// CanEnter는 회원 그룹에만 연 게시판이 아니거나, 그 게시판이 부른 회원이면 참이다.
func (s *NuboMemberGroupService) CanEnter(userUid uint, boardUid uint) bool {
	return checkGate(s.repos, boardUid, userUid, models.BOARD_ACTION_LIST) == nil
}

// CheckManager는 게시판 관리를 맡은 운영자가 스스로 게시판 관리자가 되어 그룹 게시판에 들어가지 못하게 한다.
func (s *NuboMemberGroupService) CheckManager(userUid uint, boardUids ...uint) error {
	if userUid == superAdminUid {
		return nil
	}
	gates, err := s.repos.MemberGroup.Gates()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(boardUids, func(uid uint) bool { return gates[uid].Scope != models.GATE_NONE }) {
		return ErrGateManager
	}
	return nil
}

// 게시판을 묶는 그룹의 관리자도 그 안의 게시판에 모두 들어갈 수 있으므로 똑같이 막는다.
func (s *NuboMemberGroupService) CheckGroupManager(userUid uint, boardGroupUid uint) error {
	if userUid == superAdminUid {
		return nil
	}
	gates, err := s.repos.MemberGroup.Gates()
	if err != nil {
		return err
	}
	for boardUid := range gates {
		if s.repos.Board.GetBoardConfig(boardUid).GroupUid == boardGroupUid {
			return ErrGateManager
		}
	}
	return nil
}

// 회원 그룹에 맡긴 게시판. 읽지 못하면 비워 두며, 그때는 아무에게도 열리지 않는다.
func boardGates(repos *repositories.Repository) map[uint]models.BoardGate {
	if repos.MemberGroup == nil {
		return nil
	}
	gates, err := repos.MemberGroup.Gates()
	if err != nil {
		log.Printf("member group: failed to load board gates: %v", err)
		return nil
	}
	return gates
}

// 게시판이 부른 그룹에 든 회원이나 그 게시판의 관리자인지 확인한다.
func isInvited(repos *repositories.Repository, gate models.BoardGate, boardUid uint, userUid uint) bool {
	if userUid < 1 {
		return false
	}
	if repos.Auth.CheckPermissionByUid(userUid, boardUid) {
		return true
	}
	if len(gate.Groups) < 1 {
		return false
	}
	groups, err := repos.MemberGroup.GroupsOf(userUid)
	if err != nil {
		log.Printf("member group: failed to load groups of user %d: %v", userUid, err)
		return false
	}
	return slices.ContainsFunc(groups, func(uid uint) bool { return slices.Contains(gate.Groups, uid) })
}

// 그룹 회원만 들어가는 게시판 가운데 이 회원이 들어갈 수 있는 것을 번호순으로 준다.
func openBoards(repos *repositories.Repository, userUid uint) []uint {
	var open []uint
	if userUid < 1 {
		return open
	}
	for boardUid, gate := range boardGates(repos) {
		if gate.Scope == models.GATE_ENTER && isInvited(repos, gate, boardUid, userUid) {
			open = append(open, boardUid)
		}
	}
	slices.Sort(open)
	return open
}

// 회원의 메뉴에 더할 그룹 게시판
func memberBoards(repos *repositories.Repository, userUid uint) []models.MemberBoard {
	open := openBoards(repos, userUid)
	if len(open) == 0 {
		return nil
	}
	boards, err := repos.MemberGroup.FindBoards(open)
	if err != nil {
		log.Printf("member group: failed to load boards of user %d: %v", userUid, err)
	}
	return boards
}
