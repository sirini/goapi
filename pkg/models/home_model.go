package models

// 버전 응답 구조체
type HomeVisitResult struct {
	Success         bool   `json:"success"`
	OfficialWebsite string `json:"officialWebsite"`
	Version         string `json:"version"`
	License         string `json:"license"`
	Github          string `json:"github"`
}

// 홈 사이드바에 출력할 게시판 목록 형태 정의
type HomeSidebarBoardResult struct {
	Id   string `json:"id"`
	Type Board  `json:"type"`
	Name string `json:"name"`
	Info string `json:"info"`
}

// 최근 게시글과 검색 결과 응답. Searching이면 아직 살펴보지 않은 오래된 글이 있다.
// 같은 요청을 다시 보내면 이어서 찾은 결과를 받는다.
type HomeLatestResponse struct {
	ResponseCommon
	Searching bool `json:"searching"`
}

// 최근 게시글 가져올 때 프론트엔드로부터 받는 파라미터들 정의
type HomeLoadAllPostParam struct {
	SinceUid uint   `json:"sinceUid"`
	Bunch    uint   `json:"bunch"`
	Option   Search `json:"option"`
	Keyword  string `json:"keyword"`
}

// 최근 게시글 가져올 때 필요한 최종 파라미터 정의
type HomePostParam struct {
	HomeLoadAllPostParam
	UserUid  uint `json:"userUid"`
	BoardUid uint `json:"boardUid"`
	// 이 열람자가 목록을 볼 수 있는 게시판의 글만 조회한다. 빈 값은 비로그인 방문자다.
	Viewer ContentViewer `json:"-"`
}

// 홈 사이드바에 출력할 그룹 목록 형태 정의
type HomeSidebarGroupResult struct {
	Group  string                   `json:"group"`
	Boards []HomeSidebarBoardResult `json:"boards"`
}

// 최근 게시글들 최종 리턴 타입 정의
type BoardHomePostItem struct {
	BoardCommonPostItem
	BoardCommonListItem
	Id          string `json:"id"`
	Type        Board  `json:"type"`
	UseCategory bool   `json:"useCategory"`
	// 거래 게시판의 글이고 열람자가 본문을 볼 수 있을 때만 채운다.
	Trade *TradeResult `json:"trade,omitempty"`
}

// 최근 게시글들 최종 리턴 타입 및 게시판 정보 정의
type BoardHomePostResult struct {
	Items  []BoardHomePostItem `json:"items"`
	Config BoardConfig         `json:"config"`
}

// 최근 게시글 리턴 타입 정의
type HomePostItem struct {
	BoardCommonPostItem
	BoardUid    uint `json:"boardUid"`
	UserUid     uint `json:"userUid"`
	CategoryUid uint `json:"categoryUid"`
}

// 검색 엔진에 알릴 공개 주소. modified는 마지막으로 바뀐 시각(ms)이다.
type SitemapBoard struct {
	Id       string `json:"id"`
	Name     string `json:"name"`
	Info     string `json:"info"`
	Modified uint64 `json:"modified"`
}

type SitemapPost struct {
	BoardId  string `json:"boardId"`
	Uid      uint   `json:"uid"`
	Title    string `json:"title"`
	Modified uint64 `json:"modified"`
}

type SitemapItem struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Modified uint64 `json:"modified"`
}

type SitemapResult struct {
	Boards []SitemapBoard `json:"boards"`
	Posts  []SitemapPost  `json:"posts"`
	Items  []SitemapItem  `json:"items"`
	Pages  []SitemapItem  `json:"pages"`
}

// 옮겨 온 글의 지금 위치
type ImportedPostResult struct {
	BoardId     string `json:"boardId"`
	PostUid     uint   `json:"postUid"`
	CategoryUid uint   `json:"categoryUid,omitempty"` // 분류의 옛 주소였다
	Page        string `json:"page,omitempty"`        // 사이트 화면의 옛 주소였다
}

// imported_post에서 글이 아닌 것을 가리키는 이름. 게시판 이름으로는 쓸 수 없는 글자를 넣었다.
const (
	ImportedPage     = "~page"
	ImportedCategory = "~category"
)
