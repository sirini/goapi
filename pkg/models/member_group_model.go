package models

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// 회원 그룹에만 연 게시판은 레벨을 이 값으로 올려 둔다. 그룹을 모르는 조회는 저절로 아무것도 보지 못한다.
	GROUP_ONLY_LEVEL = 254
	// 회원이나 게시판에 정할 수 있는 가장 높은 레벨
	MaxLevel = GROUP_ONLY_LEVEL - 1

	MaxMemberGroups        = 200
	MemberGroupPageSize    = 30
	MaxMemberGroupAdd      = 200
	maxMemberGroupNameRune = 30
	maxMemberGroupMemoRune = 200
)

// 게시판을 회원 그룹에게 어디까지 맡기는지
type GateScope uint8

const (
	GATE_NONE GateScope = iota
	// 목록부터 그룹 회원만 본다.
	GATE_ENTER
	// 읽기는 게시판의 레벨을 따르고 글과 댓글만 그룹 회원이 쓴다.
	GATE_WRITE
)

// 회원 그룹. 게시판을 묶는 그룹과는 다르다.
type MemberGroup struct {
	Uid     uint     `json:"uid"`
	Name    string   `json:"name"`
	Memo    string   `json:"memo"`
	Created uint64   `json:"created"`
	Members uint     `json:"members"`
	Boards  []string `json:"boards"`
}

func (g MemberGroup) Valid() bool {
	return g.Name != "" && len([]rune(g.Name)) <= maxMemberGroupNameRune && len([]rune(g.Memo)) <= maxMemberGroupMemoRune
}

type MemberGroupUser struct {
	UserBasicInfo
	Id    string `json:"id"`
	Level uint   `json:"level"`
	Added uint64 `json:"added"`
}

type MemberGroupUserList struct {
	Items []MemberGroupUser `json:"items"`
	Total uint              `json:"total"`
}

type MemberGroupUserParam struct {
	GroupUid uint   `json:"groupUid"`
	Users    []uint `json:"users"`
	On       bool   `json:"on"`
}

// 회원 한 명이 든 그룹을 한 번에 정한다.
type UserMemberGroupParam struct {
	UserUid uint   `json:"userUid"`
	Groups  []uint `json:"groups"`
}

// 게시판에 들어올 수 있는 회원 그룹
type BoardGate struct {
	BoardUid uint      `json:"boardUid"`
	Scope    GateScope `json:"scope"`
	Groups   []uint    `json:"groups"`
}

// 그룹 회원에게만 메뉴에 보이는 게시판
type MemberBoard struct {
	Group string `json:"group"`
	HomeSidebarBoardResult
}

// Allows는 이 레벨이 필요한 게시판을 열람자가 볼 수 있는지 알려 준다.
func (v ContentViewer) Allows(boardUid uint, level int) bool {
	return v.Level >= level || (level == GROUP_ONLY_LEVEL && slices.Contains(v.Open, boardUid))
}

// Key는 열람자에 따라 달라지는 조회 결과를 기억할 때 쓴다. 볼 수 있는 게시판이 다르면 값도 다르다.
func (v ContentViewer) Key() string {
	if len(v.Open) == 0 {
		return fmt.Sprint(v.Level)
	}
	return fmt.Sprintf("%d+%s", v.Level, v.openList())
}

// Clause는 열람자가 볼 수 있는 게시판만 고르는 조건이다. 받는 값은 코드에 적힌 열 이름뿐이다.
func (v ContentViewer) Clause(levelColumn string, uidColumn string) string {
	if len(v.Open) == 0 {
		return fmt.Sprintf("%s <= %d", levelColumn, v.Level)
	}
	return fmt.Sprintf("(%s <= %d OR %s IN (%s))", levelColumn, v.Level, uidColumn, v.openList())
}

func (v ContentViewer) openList() string {
	uids := make([]string, len(v.Open))
	for i, uid := range v.Open {
		uids[i] = fmt.Sprint(uid)
	}
	return strings.Join(uids, ",")
}
