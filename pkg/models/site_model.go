package models

const (
	MaxSitePages       = 200
	MaxSitePageContent = 200_000
	MaxSitePopups      = 10
	MaxSitePopupText   = 5_000
	MaxSiteMenuItems   = 200
	// site_setting의 값은 TEXT라 64KB를 넘을 수 없다.
	MaxSiteSettingBytes = 60_000
)

// 소개, 자주 묻는 질문처럼 주소가 정해진 화면. 목록에서는 Content가 비어 있다.
type SitePage struct {
	Uid     uint   `json:"uid"`
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Content string `json:"content"`
	// 제목만 보이고, 누르면 그 아래 내용이 펼쳐진다.
	Folded   bool   `json:"folded"`
	Hidden   bool   `json:"hidden"`
	Created  uint64 `json:"created"`
	Modified uint64 `json:"modified"`
}

// 첫 화면에 띄우는 공지 창. Ends가 0이면 끄기 전까지 보인다.
type SitePopup struct {
	Uid      uint64 `json:"uid"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Starts   uint64 `json:"starts"`
	Ends     uint64 `json:"ends"`
	Enabled  bool   `json:"enabled"`
	HomeOnly bool   `json:"homeOnly"`
}

type SiteMenuBoard struct {
	Id     string `json:"id"`
	Hidden bool   `json:"hidden"`
}

// Label이 비면 그룹 ID를 그대로 보여 준다.
type SiteMenuGroup struct {
	Id     string          `json:"id"`
	Label  string          `json:"label"`
	Boards []SiteMenuBoard `json:"boards"`
}

// Key가 link:로 시작하면 운영자가 더한 것이고, 나머지는 NUBO나 스킨이 만든 메뉴다.
type SiteMenuLink struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Url    string `json:"url"`
	Hidden bool   `json:"hidden"`
}

// 메뉴의 순서와 모양. 여기 없는 게시판과 메뉴는 원래 순서로 뒤에 온다.
type SiteMenu struct {
	Groups []SiteMenuGroup `json:"groups"`
	Links  []SiteMenuLink  `json:"links"`
}

// 관리 메뉴의 일부를 맡은 회원
type Staff struct {
	User  UserBasicInfo `json:"user"`
	Menus []string      `json:"menus"`
}

type StaffParam struct {
	UserUid uint     `json:"userUid"`
	Menus   []string `json:"menus"`
}

// 회원 목록 파일의 한 줄
type MemberRow struct {
	Uid        uint
	Id         string
	Name       string
	Level      uint
	Point      uint
	Signup     int64
	Signin     int64
	Blocked    bool
	Newsletter bool
}
