package models

import (
	"mime/multipart"
	"sync"
	"time"
)

// 대시보드 통계 추출 시 필요한 컬럼 타입 정의
type StatisticColumn uint8

// 통계용 컬럼 타입 목록
const (
	COLUMN_TIMESTAMP StatisticColumn = iota
	COLUMN_SIGNUP
	COLUMN_SUBMITTED
)

func (s StatisticColumn) String() string {
	switch s {
	case COLUMN_SIGNUP:
		return "signup"
	case COLUMN_SUBMITTED:
		return "submitted"
	default:
		return "timestamp"
	}
}

// 그룹 생성 시 기본값 정의
const CREATE_GROUP_ADMIN = 1

// 게시판 레벨 제한 반환값 정의
type AdminBoardLevelPolicy struct {
	Uid   uint             `json:"uid"`
	Admin BoardWriter      `json:"admin"`
	Level BoardActionLevel `json:"level"`
}

// 게시판 설정 반환값 정의
type AdminBoardResult struct {
	Config     BoardConfig     `json:"config"`
	Groups     []Pair          `json:"groups"`
	Categories []BoardCategory `json:"categories"`
}

// 게시판 포인트 정책 반환값 정의
type AdminBoardPointPolicy struct {
	Uid uint `json:"uid"`
	BoardActionPoint
}

// 게시판 생성에 필요한 파라미터 정의
type AdminBoardCreateParam struct {
	AdminUid      uint          `json:"adminUid"`
	Categories    CategoryNames `json:"categories,omitempty"`
	GroupUid      uint          `json:"groupUid"`
	Id            string        `json:"id"`
	Info          string        `json:"info"`
	LevelComment  uint          `json:"levelComment"`
	LevelDownload uint          `json:"levelDownload"`
	LevelList     uint          `json:"levelList"`
	LevelView     uint          `json:"levelView"`
	LevelWrite    uint          `json:"levelWrite"`
	Name          string        `json:"name"`
	PointComment  int           `json:"pointComment"`
	PointDownload int           `json:"pointDownload"`
	PointView     int           `json:"pointView"`
	PointWrite    int           `json:"pointWrite"`
	RowCount      uint          `json:"rowCount"`
	Type          Board         `json:"type"`
	UseCategory   bool          `json:"useCategory"`
	Width         uint          `json:"width"`
	SkinKey       string        `json:"skinKey"`
}

type SkinSettings map[string]string

type AdminSkinSettingParam struct {
	Type    string `json:"type"`
	SkinKey string `json:"skinKey"`
}

// 게시판 수정에 필요한 파라미터 정의
type AdminBoardModifyParam struct {
	AdminBoardCreateParam
	BoardUid     uint          `json:"boardUid"`
	CategoryEdit *CategoryEdit `json:"categoryEdit,omitempty"`
}

// 대시보드에서 볼 업로드 사용량 캐시
type UploadUsageCache struct {
	mu          sync.RWMutex
	TotalBytes  uint64
	LastUpdated time.Time
}

// 사용량 구조체 노출
var AdminUploadUsage = &UploadUsageCache{}

// 업로드 사용량 업데이트
func (s *UploadUsageCache) Update(bytes uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.TotalBytes = bytes
	s.LastUpdated = time.Now()
}

// 캐시 읽기 함수
func (s *UploadUsageCache) Get() (uint64, time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.TotalBytes, s.LastUpdated
}

// 캐시 만료 여부 확인
func (s *UploadUsageCache) IsExpired() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.LastUpdated.IsZero() || time.Since(s.LastUpdated) > 1*time.Hour
}

// 대시보드 아이템(그룹, 게시판, 회원 최신순 목록) 반환값 정의
type AdminDashboardItem struct {
	Groups  []Pair        `json:"groups"`
	Boards  []Pair        `json:"boards"`
	Members []BoardWriter `json:"members"`
}

// 대시보드 최근 신고 목록 반환값 정의
type AdminDashboardReport struct {
	Uid     uint        `json:"uid"`
	Content string      `json:"content"`
	Writer  BoardWriter `json:"writer"`
}

// 대시보드 최근 통계들 반환값 정의
type AdminDashboardStatisticResult struct {
	Visit  AdminDashboardStatistic `json:"visit"`
	Member AdminDashboardStatistic `json:"member"`
	Post   AdminDashboardStatistic `json:"post"`
	Reply  AdminDashboardStatistic `json:"reply"`
	File   AdminDashboardStatistic `json:"file"`
	Image  AdminDashboardStatistic `json:"image"`
}

// 대시보드 최근 통계 반환값 정의
type AdminDashboardStatistic struct {
	History []AdminDashboardStatus `json:"history"`
	Total   uint                   `json:"total"`
}

// 대시보드 일자별 데이터 반환값 정의
type AdminDashboardStatus struct {
	Date  uint64 `json:"date"`
	Visit uint   `json:"visit"`
}

// 그룹 관리화면 게시판 (및 통계) 목록 반환값 정의
type AdminGroupBoardItem struct {
	AdminGroupConfig
	Id      string                `json:"id"`
	Type    Board                 `json:"type"`
	Name    string                `json:"name"`
	Info    string                `json:"info"`
	SkinKey string                `json:"skinKey"`
	Total   AdminGroupBoardStatus `json:"total"`
}

// 게시판 별 간단 통계 반환값 정의
type AdminGroupBoardStatus struct {
	Post    uint `json:"post"`
	Comment uint `json:"comment"`
	File    uint `json:"file"`
	Image   uint `json:"image"`
}

// 그룹 설정 및 소속 게시판들 정보 반환값 정의
type AdminGroupListResult struct {
	Config AdminGroupConfig      `json:"config"`
	Boards []AdminGroupBoardItem `json:"boards"`
}

// 그룹 관리화면 일반 설정들 반환값 정의
type AdminGroupConfig struct {
	Uid     uint        `json:"uid"`
	Id      string      `json:"id"`
	Count   uint        `json:"count"`
	Manager BoardWriter `json:"manager"`
}

// 새 그룹 생성하기에 필요한 파라미터 정의
type AdminGroupCreateParam struct {
	NewGroupId string `json:"newGroupId"`
}

// 그룹 ID 변경하는 파라미터 정의
type AdminGroupChangeParam struct {
	GroupUid   uint   `json:"groupUid"`
	NewGroupId string `json:"newGroupId"`
}

// 최근 (댓)글 출력에 필요한 공통 반환값 정의
type AdminLatestCommon struct {
	Uid    uint        `json:"uid"`
	Id     string      `json:"id"`
	Type   Board       `json:"type"`
	Name   string      `json:"name"`
	Like   uint        `json:"like"`
	Date   uint64      `json:"date"`
	Status Status      `json:"status"`
	Writer BoardWriter `json:"writer"`
}

// 최근 댓글 반환값 정의
type AdminLatestComment struct {
	AdminLatestCommon
	Content string `json:"content"`
	PostUid uint   `json:"postUid"`
}

// (댓)글 검색하기에 필요한 파라미터 정의
type AdminLatestParam struct {
	Page    uint   `query:"page" json:"page"`
	Limit   uint   `query:"limit" json:"limit"`
	Option  Search `query:"option" json:"option"`
	Keyword string `query:"keyword" json:"keyword"`
}

// 최근 글 반환값 정의
type AdminLatestPost struct {
	AdminLatestCommon
	Title   string `json:"title"`
	Comment uint   `json:"comment"`
	Hit     uint   `json:"hit"`
}

// 신고 목록 검색하기에 필요한 파라미터 정의
type AdminReportSearchParam struct {
	AdminLatestParam
	IsSolved bool `query:"isSolved" json:"isSolved"`
}

// 신고 목록 반환값 정의
type AdminReportItem struct {
	Uid         uint             `json:"uid"`
	To          BoardWriter      `json:"to"`
	From        BoardWriter      `json:"from"`
	Request     string           `json:"request"`
	Response    string           `json:"response"`
	Date        uint64           `json:"date"`
	Solved      bool             `json:"solved"`
	Target      ReportTargetInfo `json:"target"`
	Reason      ReportReason     `json:"reason"`
	Snapshot    string           `json:"snapshot"`
	Resolution  ReportResolution `json:"resolution"`
	Resolved    uint64           `json:"resolved"`
	TargetCount uint             `json:"targetCount"`
	UserCount   uint             `json:"userCount"`
}

type AdminReportListResult struct {
	Item  []AdminReportItem `json:"item"`
	Total uint              `json:"total"`
}

type AdminReportResolveParam struct {
	ReportUid  uint             `json:"reportUid"`
	Response   string           `json:"response"`
	Resolution ReportResolution `json:"resolution"`
}

// 새 사용자 계정 추가시 필요한 파라미터 정의
type AdminUserCreateParam struct {
	Id         string                `form:"id"`
	Name       string                `form:"name"`
	Password   string                `form:"password"`
	Profile    *multipart.FileHeader `form:"profile"`
	OldProfile string                `form:"oldProfile"`
	Level      uint                  `form:"level"`
	Point      uint                  `form:"point"`
	Signature  string                `form:"signature"`
}

// 사용자 계정 수정시 필요한 파라미터 정의
type AdminUserModifyParam struct {
	AdminUserCreateParam
	UserUid uint `form:"userUid"`
}

// 사용자 목록 검색하기에 필요한 파라미터 정의
type AdminUserParam struct {
	AdminLatestParam
	IsBlocked bool `query:"isBlocked" json:"isBlocked"`
}

// 사용자 목록 아이템
type AdminUserItem struct {
	UserBasicInfo
	Id     string `json:"id"`
	Level  uint   `json:"level"`
	Point  uint   `json:"point"`
	Signup uint64 `json:"signup"`
}

// 사용자 목록 결과
type AdminUserListResult struct {
	Item  []AdminUserItem `json:"item"`
	Total uint            `json:"total"`
}

// 사용자 정보 반환값 정의
type AdminUserInfo struct {
	BoardWriter
	Id    string `json:"id"`
	Level uint   `json:"level"`
	Point uint   `json:"point"`
}
