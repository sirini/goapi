package models

import (
	"context"
	"mime/multipart"
)

// 기본값들 정의
const FAILED = 0
const EXIF_APERTURE_FACTOR = 100
const EXIF_EXPOSURE_FACTOR = 1000000

// 게시판 타입 정의
type Board uint8

// 게시판 타입 목록
const (
	BOARD_BOARD Board = iota
	BOARD_GALLERY
	BOARD_BLOG
	BOARD_WEBZINE
	BOARD_TRADE
	BOARD_DEAL
)

// 새 게시판 종류는 위 목록 끝에만 추가한다. 저장된 번호와 앱이 받는 값이 바뀌면 안 된다.
const lastBoardType = BOARD_DEAL

func (b Board) Valid() bool { return b <= lastBoardType }

// 게시글마다 추가 정보가 따로 저장되는 종류다. 일반 이동 기능으로 옮기면 정보가 사라진다.
func (b Board) HasPostDetail() bool { return b == BOARD_TRADE || b == BOARD_DEAL }

// 익명 게시판은 회원 정보와 이어진 기능이 없는 종류만 될 수 있다.
func (b Board) CanBeAnonymous() bool { return b == BOARD_BOARD || b == BOARD_GALLERY }

// 관리자가 스킨을 고르지 않았을 때 쓰는 기본 스킨
func (b Board) DefaultSkin() string {
	if b == BOARD_TRADE {
		return "nubo-basic-trade"
	}
	if b == BOARD_DEAL {
		return "nubo-minimal-deal"
	}
	return "nubo-basic-board"
}

// 분류를 입력하지 않고 게시판을 만들 때 넣는 기본 분류
func (b Board) DefaultCategories() []string {
	if b.HasPostDetail() {
		return []string{"기타"}
	}
	return []string{"qna", "news", "humor"}
}

func (b Board) String() string {
	switch b {
	case BOARD_GALLERY:
		return "gallery"
	case BOARD_BLOG:
		return "blog"
	case BOARD_WEBZINE:
		return "webzine"
	case BOARD_TRADE:
		return "trade"
	case BOARD_DEAL:
		return "deal"
	default:
		return "board"
	}
}

// 게시글 상태 정의
type Status int8

// 게시글 상태들
const (
	CONTENT_REMOVED Status = -1 + iota
	CONTENT_NORMAL
	CONTENT_NOTICE
	CONTENT_SECRET
)

// 검색 옵션 정의
type Search uint8

// 검색 옵션들
const (
	SEARCH_TITLE Search = iota
	SEARCH_CONTENT
	SEARCH_WRITER
	SEARCH_TAG
	SEARCH_CATEGORY
	SEARCH_REPORT_TO
	SEARCH_REPORT_FROM
	SEARCH_REPORT_REQUEST
	SEARCH_REPORT_RESPONSE
	SEARCH_USER_NAME
	SEARCH_USER_ID
	SEARCH_USER_LEVEL
	SEARCH_IMAGE_DESC
	SEARCH_NONE
	SEARCH_TITLE_CONTENT
	SEARCH_COMMENT
)

// 글을 차례로 훑어야 하는 검색인지. 제목, 본문, 댓글 검색이 그렇다.
func (s Search) LooksThroughText() bool {
	return s == SEARCH_TITLE || s == SEARCH_CONTENT || s == SEARCH_TITLE_CONTENT || s == SEARCH_COMMENT
}

// 본문이나 댓글을 읽을 수 있어야 할 수 있는 검색인지. 결과 유무로 내용을 짐작하지 못하게 한다.
func (s Search) NeedsReading() bool {
	return s == SEARCH_CONTENT || s == SEARCH_TITLE_CONTENT || s == SEARCH_COMMENT || s == SEARCH_IMAGE_DESC
}

func (s Search) String() string {
	switch s {
	case SEARCH_TITLE:
		return "title"
	case SEARCH_CONTENT:
		return "content"
	case SEARCH_WRITER:
		return "user_uid"
	case SEARCH_CATEGORY:
		return "category_uid"
	case SEARCH_TAG:
		return "tag"
	case SEARCH_REPORT_TO:
		return "to"
	case SEARCH_REPORT_FROM:
		return "from"
	case SEARCH_REPORT_REQUEST:
		return "request"
	case SEARCH_REPORT_RESPONSE:
		return "response"
	case SEARCH_USER_NAME:
		return "name"
	case SEARCH_USER_ID:
		return "id"
	case SEARCH_USER_LEVEL:
		return "level"
	case SEARCH_IMAGE_DESC:
		return "description"
	default:
		return ""
	}
}

// 게시판 기본 설정값들 반환 타입 정의
type BoardBasicSettingResult struct {
	Id          string
	Type        Board
	UseCategory bool
	LevelView   int
	PointView   int
}

// 게시판·게시글 열람 자격을 판단할 열람자 정보 정의. 빈 값은 비로그인 방문자다.
type ContentViewer struct {
	UserUid uint
	Level   int
	// 회원 그룹에만 연 게시판 가운데 이 열람자가 들어갈 수 있는 게시판. 작은 번호부터 담는다.
	Open []uint
}

// 홈화면 게시글 공통 리턴 타입 정의
type BoardCommonPostItem struct {
	Uid       uint   `json:"uid"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Submitted uint64 `json:"submitted"`
	Modified  uint64 `json:"modified"`
	Hit       uint   `json:"hit"`
	Status    Status `json:"status"`
}

// 게시글 목록보기에 추가로 필요한 리턴 타입 정의
// 계약: reactions는 종류별 집계, myReaction은 현재 사용자의 종류(비로그인이면 null)다.
type BoardCommonListItem struct {
	Category   Pair              `json:"category"`
	Cover      string            `json:"cover"`
	Comment    uint              `json:"comment"`
	Like       uint              `json:"like"`
	Liked      bool              `json:"liked"`
	Reactions  ReactionCountsDTO `json:"reactions"`
	MyReaction *Reaction         `json:"myReaction"`
	Writer     BoardWriter       `json:"writer"`
	// 구매 정보 게시판의 글이고 열람자가 본문을 볼 수 있을 때만 채운다.
	Deal *DealResult `json:"deal,omitempty"`
}

// 게시글 목록보기용 리턴 타입 정의
type BoardListItem struct {
	BoardCommonPostItem
	BoardCommonListItem
	// 댓글을 닫아 둔 글. 상세 보기에서만 채운다.
	CommentsClosed bool `json:"commentsClosed,omitempty"`
	// 사진이 있는지, 사진이 아닌 첨부 파일이 있는지. 목록에서만 채운다.
	HasImage bool `json:"hasImage,omitempty"`
	HasFile  bool `json:"hasFile,omitempty"`
	// 글쓴이가 적은 요약. 없으면 화면이 본문의 앞부분을 보여 준다.
	Summary string `json:"summary,omitempty"`
	// 서버 안에서만 쓴다. 상세 보기에서만 채운다.
	BoardUid uint      `json:"-"`
	Lacks    PostLacks `json:"-"`
}

// 글에 없는 것. 확인하지 않았으면 모두 false이고, 이때는 직접 조회해야 한다.
type PostLacks struct {
	Files  bool
	Tags   bool
	Items  bool
	Fields bool
	Poll   bool
}

// 게시판 목록 페이징 이동 방향 정의
type Paging int8

const (
	PAGE_PREV Paging = -1
	PAGE_NEXT Paging = 1
)

// 페이징 방향 반환 시 쿼리에 사용할 문자열 반환
func (p Paging) Query() (string, string) {
	switch p {
	case PAGE_PREV:
		return ">", "ASC"
	default:
		return "<", "DESC"
	}
}

// 활동별로 필요한 포인트 정의
type BoardActionPoint struct {
	View     int `json:"view"`
	Write    int `json:"write"`
	Comment  int `json:"comment"`
	Download int `json:"download"`
}

// 활동별로 필요한 레벨 정의
type BoardActionLevel struct {
	BoardActionPoint
	List int `json:"list"`
}

// 그룹/게시판 관리자 고유번호 정의
type BoardAdminUid struct {
	Group uint `json:"group"`
	Board uint `json:"board"`
}

// 게시판 설정 타입 정의
type BoardConfig struct {
	Uid         uint             `json:"uid"`
	Id          string           `json:"id"`
	GroupUid    uint             `json:"groupUid"`
	Admin       BoardAdminUid    `json:"admin"`
	Type        Board            `json:"type"`
	Name        string           `json:"name"`
	Info        string           `json:"info"`
	RowCount    uint             `json:"rowCount"`
	Width       uint             `json:"width"`
	UseCategory bool             `json:"useCategory"`
	Category    []Pair           `json:"category"`
	Level       BoardActionLevel `json:"level"`
	Point       BoardActionPoint `json:"point"`
	SkinKey     string           `json:"skinKey"`
	Rule        BoardRule        `json:"rule"`
	// 누가 썼는지 저장하지 않는 게시판
	Anonymous bool   `json:"anonymous"`
	Header    string `json:"header,omitempty"`
	Footer    string `json:"footer,omitempty"`
}

// 게시글 가져오기 시 필요한 파라미터 정의
type BoardListParam struct {
	Limit       uint   `json:"limit"`
	Option      Search `json:"option"`
	Keyword     string `json:"keyword"`
	UserUid     uint   `json:"userUid"`
	BoardUid    uint   `json:"boardUid"`
	Page        uint
	NoticeCount uint
	CategoryUid uint          // 0이면 모든 분류
	Sort        BoardListSort // 비어 있으면 최신순. 검색할 때는 늘 최신순이다.
	// 거래 게시판 목록에서만 쓴다.
	Trade *TradeFilter
	// 게시판 관리자만 다른 회원의 비밀글까지 제목·본문·태그 검색 대상에 포함한다.
	SearchAllSecrets bool
	// 내 글만 보이는 게시판에서 관리자가 아닌 사람에게는 자기 글만 준다.
	OwnOnly bool
}

// 목록을 늘어놓는 순서
type BoardListSort string

const (
	BOARD_SORT_RECENT   BoardListSort = ""
	BOARD_SORT_VIEWS    BoardListSort = "views"
	BOARD_SORT_LIKES    BoardListSort = "likes"
	BOARD_SORT_COMMENTS BoardListSort = "comments"
)

// 주소에 적힌 순서를 읽는다. 모르는 값이면 false다.
func ParseBoardListSort(value string) (BoardListSort, bool) {
	switch sort := BoardListSort(value); sort {
	case BOARD_SORT_RECENT, BOARD_SORT_VIEWS, BOARD_SORT_LIKES, BOARD_SORT_COMMENTS:
		return sort, true
	case "recent":
		return BOARD_SORT_RECENT, true
	}
	return BOARD_SORT_RECENT, false
}

// 분류나 순서를 골라 좁혀 본 목록인지. 이때는 공지를 섞지 않는다.
func (p BoardListParam) Narrowed() bool {
	return p.CategoryUid > 0 || p.Sort != BOARD_SORT_RECENT
}

// 게시글 목록보기 리턴 값 정의
type BoardListResult struct {
	TotalPostCount uint            `json:"totalPostCount"`
	Config         BoardConfig     `json:"config"`
	Notices        []BoardListItem `json:"notices"`
	Posts          []BoardListItem `json:"posts"`
	BlackList      []uint          `json:"blackList"`
	IsAdmin        bool            `json:"isAdmin"`
	// 아직 살펴보지 않은 오래된 글이 있다. 같은 요청을 다시 보내면 이어서 찾은 결과를 받는다.
	IsSearching bool `json:"isSearching"`
}

// 사용자 작품 스튜디오 정렬 방식 정의
type BoardStudioSort string

const (
	BOARD_STUDIO_SORT_RECENT   BoardStudioSort = "recent"
	BOARD_STUDIO_SORT_VIEWS    BoardStudioSort = "views"
	BOARD_STUDIO_SORT_LIKES    BoardStudioSort = "likes"
	BOARD_STUDIO_SORT_COMMENTS BoardStudioSort = "comments"
)

// 사용자 작품 스튜디오 조회 파라미터 정의
type BoardStudioParam struct {
	PublicOnly  bool
	SummaryOnly bool
	BoardUid    uint
	UserUid     uint
	Page        uint
	Limit       uint
	Sort        BoardStudioSort
}

// 사용자 작품 스튜디오 누적 성과 정의
type BoardStudioSummary struct {
	PostCount    uint64 `json:"postCount"`
	PhotoCount   uint64 `json:"photoCount"`
	ViewCount    uint64 `json:"viewCount"`
	LikeCount    uint64 `json:"likeCount"`
	CommentCount uint64 `json:"commentCount"`
}

// 사용자 작품 스튜디오 게시글 정의
// reactions는 종류별 집계, myReaction은 현재 사용자의 종류(없으면 null)다.
type BoardStudioPostItem struct {
	Uid        uint              `json:"uid"`
	Title      string            `json:"title"`
	Cover      string            `json:"cover"`
	Submitted  uint64            `json:"submitted"`
	Modified   uint64            `json:"modified"`
	Status     Status            `json:"status"`
	ImageCount uint64            `json:"imageCount"`
	Hit        uint64            `json:"hit"`
	Like       uint64            `json:"like"`
	Comment    uint64            `json:"comment"`
	Reactions  ReactionCountsDTO `json:"reactions"`
	MyReaction *Reaction         `json:"myReaction"`
}

// 사용자 작품 스튜디오 페이지 정의
type BoardStudioPosts struct {
	Page       uint                  `json:"page"`
	Limit      uint                  `json:"limit"`
	TotalCount uint64                `json:"totalCount"`
	HasNext    bool                  `json:"hasNext"`
	Items      []BoardStudioPostItem `json:"items"`
}

// 사용자 작품 스튜디오 반환값 정의
type BoardStudioResult struct {
	Summary BoardStudioSummary `json:"summary"`
	Posts   BoardStudioPosts   `json:"posts"`
}

// 사용자의 포인트 변경하기에 필요한 파라미터 정의
type ChangeUserPointParam struct {
	BoardUid uint
	UserUid  uint
	Action   PointAction
}

// 게시판 관련 액션 정의
type BoardAction uint

// 게시판 관련 액션들
const (
	BOARD_ACTION_LIST BoardAction = iota
	BOARD_ACTION_VIEW
	BOARD_ACTION_COMMENT
	BOARD_ACTION_WRITE
	BOARD_ACTION_DOWNLOAD
)

// 게시판 액션들 문자로 변환
func (ba BoardAction) String() string {
	switch ba {
	case BOARD_ACTION_VIEW:
		return "view"
	case BOARD_ACTION_COMMENT:
		return "comment"
	case BOARD_ACTION_WRITE:
		return "write"
	case BOARD_ACTION_DOWNLOAD:
		return "download"
	default:
		return "list"
	}
}

// 게시판 첨부파일 구조체 정의
type BoardAttachment struct {
	Pair
	Size uint `json:"size"`
	// 글쓴이가 아닌 회원이 내려받은 횟수
	Downloads uint `json:"downloads"`
}

// 게시판 첨부 이미지 구조체 정의
type BoardAttachedImage struct {
	File        BoardFile      `json:"file"`
	Thumbnail   BoardThumbnail `json:"thumbnail"`
	Exif        BoardExif      `json:"exif"`
	Description string         `json:"description"`
	// AI가 아니라 사람이 쓴 설명인지
	Written bool `json:"written,omitempty"`
}

// 게시글 작성자의 최근 글/댓글에 전달할 게시판 기본 설정값 정의
type BoardBasicConfig struct {
	Id   string `json:"id"`
	Type Board  `json:"type"`
	Name string `json:"name"`
}

// EXIF 구조체 정의
type BoardExif struct {
	Make        string `json:"make"`
	Model       string `json:"model"`
	Aperture    uint   `json:"aperture"`
	ISO         uint   `json:"iso"`
	FocalLength uint   `json:"focalLength"`
	Exposure    uint   `json:"exposure"`
	Width       uint   `json:"width"`
	Height      uint   `json:"height"`
	Date        uint64 `json:"date"`
}

// 파일 기본 구조 정의
type BoardFile struct {
	Uid  uint   `json:"uid"`
	Path string `json:"-"`
}

// 게시글 이동에 필요한 게시판 목록 타입 정의
type BoardItem struct {
	Pair
	Id   string `json:"id"`
	Type Board  `json:"type"`
	Info string `json:"info"`
}

// 최근 사용된 해시태그 타입 정의
type BoardTag struct {
	Uid     uint   `json:"uid"`
	Name    string `json:"name"`
	PostUid uint   `json:"postUid"`
}

// 썸네일 크기별 종류 정의
type BoardThumbnail struct {
	Large string `json:"large"`
	Small string `json:"small"`
}

// 게시글 보기에서 공통으로 쓰이는 파라미터 정의
type BoardViewCommonParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
	UserUid  uint `json:"userUid"`
}

// 첨부파일 다운로드 결과 정의
type BoardViewDownloadResult struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// 원본 이미지 접근 결과 정의. 서비스 내부에서는 업로드 경로를 담지만,
// 핸들러가 권한 확인을 마친 뒤 짧은 수명의 스트리밍 URL로 교체한다.
type BoardOriginalImageResult struct {
	Path string `json:"path"`
}

// 게시글 보기에 필요한 파라미터 정의
type BoardViewParam struct {
	Id            string `query:"id"`
	BoardUid      uint
	UserUid       uint
	PostUid       uint `query:"postUid"`
	NeedUpdateHit bool `query:"needUpdateHit"`
	LatestLimit   uint `query:"latestLimit"`
	Comments      uint `query:"comments"` // 0보다 크면 첫 댓글들을 이만큼 함께 준다
	Nearby        uint `query:"nearby"`   // 0보다 크면 앞뒤 글을 합쳐 이만큼 함께 준다
}

// 게시글 보기에 반환 타입 정의
type BoardViewResult struct {
	Config         BoardConfig                `json:"config"`
	Post           BoardListItem              `json:"post"`
	Images         []BoardAttachedImage       `json:"images"`
	Files          []BoardAttachment          `json:"files"`
	Tags           []Pair                     `json:"tags"`
	PrevPostUid    uint                       `json:"prevPostUid"`
	NextPostUid    uint                       `json:"nextPostUid"`
	WriterPosts    []BoardWriterLatestPost    `json:"writerPosts"`
	WriterComments []BoardWriterLatestComment `json:"writerComments"`
	IsAdmin        bool                       `json:"isAdmin"`
	Items          []ItemLink                 `json:"items,omitempty"`
	Fields         []PostField                `json:"fields,omitempty"`
	Poll           *Poll                      `json:"poll,omitempty"`
	// 로그인한 회원이 이 글을 스크랩했는지
	Scrapped bool               `json:"scrapped,omitempty"`
	Comments *CommentListResult `json:"comments,omitempty"`
	// 이 글을 가운데 둔 앞뒤 글. 최신순이고 이 글도 들어 있다. 공지는 넣지 않는다.
	Nearby []BoardListItem `json:"nearby,omitempty"`
	// 같은 게시판에서 태그가 겹치는 글. 블로그에서만 채운다.
	Similar []SimilarPost `json:"similar,omitempty"`
}

// 게시글 좋아하기에 필요한 파라미터 정의
type BoardViewLikeParam struct {
	BoardViewCommonParam
	Liked bool `json:"liked"`
}

// 게시글 이동에 필요한 파라미터 정의
type BoardMovePostParam struct {
	BoardViewCommonParam
	TargetBoardUid uint
}

// 게시글 작성자 타입 정의
type BoardWriter struct {
	UserBasicInfo
	Signature string      `json:"signature"`
	Badges    []UserBadge `json:"badges,omitempty"`
}

// 게시글 작성자의 최근 글/댓글 공통 요소 정의
type BoardWriterLatestCommon struct {
	Board     BoardBasicConfig `json:"board"`
	PostUid   uint             `json:"postUid"`
	Like      uint             `json:"like"`
	Submitted uint             `json:"submitted"`
}

// 게시글 작성자의 최근 댓글 정의
type BoardWriterLatestComment struct {
	BoardWriterLatestCommon
	Content string `json:"content"`
}

// 게시글 작성자의 최근 글 정의
type BoardWriterLatestPost struct {
	BoardWriterLatestCommon
	Comment uint   `json:"comment"`
	Title   string `json:"title"`
}

// 게시글 작성자의 최근 (댓)글 리턴값 정의
type BoardWriterLatestContent struct {
	Posts    []BoardWriterLatestPost    `json:"posts"`
	Comments []BoardWriterLatestComment `json:"comments"`
}

// 에디터에서 게시판 설정 및 카테고리 불러오기 결과 타입 정의
type EditorConfigResult struct {
	Config     BoardConfig `json:"config"`
	IsAdmin    bool        `json:"isAdmin"`
	Categories []Pair      `json:"categories"`
	// 제휴 링크를 올릴 수 있는 최소 레벨
	AffiliateMinLevel int `json:"affiliateMinLevel"`
	// 이 게시판에서 글을 쓸 때 더 받는 항목
	Fields []BoardField `json:"fields,omitempty"`
	// 새 글을 쓸 때 미리 채워 두는 내용
	Template string `json:"template,omitempty"`
	// 레벨이나 회원 그룹 때문에 새 글을 쓸 수 없는 까닭. 쓸 수 있으면 없다.
	WriteDenied string `json:"writeDenied,omitempty"`
}

// EXIF 저장할 때 필요한 파라미터 정의
type EditorSaveExifParam struct {
	BoardExif
	FileUid uint
	PostUid uint
}

// 첨부파일 저장할 때 필요한 파라미터 정의
type EditorSaveFileParam struct {
	BoardUid uint
	PostUid  uint
	Name     string
	Path     string
	// 올린 시각을 한 시간 단위로만 남긴다.
	Anonymous bool
}

// 썸네일 이미지 저장할 때 필요한 파라미터 정의
type EditorSaveThumbnailParam struct {
	BoardThumbnail
	FileUid uint
	PostUid uint
}

// 게시글에 삽입한 이미지 목록 가져오는 파라미터 정의
type EditorInsertImageParam struct {
	BoardUid uint
	LastUid  uint
	UserUid  uint
	Bunch    uint
}

// 게시글에 삽입한 이미지 목록 반환 타입 정의
type EditorInsertImageResult struct {
	Images          []Pair `json:"images"`
	MaxImageUid     uint   `json:"maxImageUid"`
	TotalImageCount uint   `json:"totalImageCount"`
}

// 게시글 수정 시 가져오는 정보들 반환 타입 정의
type EditorLoadPostResult struct {
	Post   BoardListItem     `json:"post"`
	Files  []BoardAttachment `json:"files"`
	Tags   []Pair            `json:"tags"`
	Items  []ItemLink        `json:"items,omitempty"`
	Fields []PostField       `json:"fields,omitempty"`
	Poll   *Poll             `json:"poll,omitempty"`
}

// 게시글 수정 시 필요한 파라미터 정의
type EditorModifyParam struct {
	EditorWriteParam
	PostUid uint
}

// 게시글 수정 시 첨부된 파일 삭제하기에 필요한 파라미터 정의
type EditorRemoveAttachedParam struct {
	BoardUid uint
	PostUid  uint
	FileUid  uint
	UserUid  uint
	// 익명 글을 쓴 브라우저가 보낸 열쇠
	AnonymousKey string
}

// 첨부파일을 저장할때 필요한 파라미터 정의
type EditorSaveAttachedParam struct {
	Context  context.Context
	BoardUid uint
	PostUid  uint
	Files    []*multipart.FileHeader
	// 사진만 받고 촬영 정보와 파일 이름, 올린 시각을 남기지 않는다.
	Anonymous bool
}

// 태그 자동완성 결과 타입 정의
type EditorTagItem struct {
	Pair
	Count uint `json:"count"`
}

// 게시글 작성 시 필요한 파라미터 정의
type EditorWriteParam struct {
	Context     context.Context
	BoardUid    uint
	UserUid     uint
	CategoryUid uint
	Title       string
	Content     string
	Files       []*multipart.FileHeader
	Tags        []string
	IsNotice    bool
	IsSecret    bool
	ClientKey   string
	AppVersion  string
	// 구매 정보 게시판에서만 저장한다. 값을 보내지 않은 수정 요청은 기존 정보를 유지한다.
	Deal *DealInfo
	// 연결할 아이템. nil이면 이전 앱처럼 이 항목을 모르는 요청이므로 기존 연결을 그대로 둔다.
	ItemUids *[]uint
	// 댓글을 닫을지. nil이면 이 항목을 모르는 요청이므로 그대로 둔다.
	CommentsClosed *bool
	// 추가 입력 항목의 값. nil이면 이 항목을 모르는 요청이므로 그대로 둔다.
	Fields *map[uint]string
	// 붙일 투표. nil이면 그대로 둔다.
	Poll *PollParam
	// 요약과 표지. nil이면 이 항목을 모르는 요청이므로 그대로 둔다.
	Meta *PostMeta
	// 익명 글이다. 이때 UserUid는 저장하기 직전에 공용 회원으로 바뀐다.
	Anonymous    bool
	AnonymousKey string
}

// 갤러리 그리드형 반환타입 정의
type GalleryGridItem struct {
	Uid     uint                 `json:"uid"`
	Like    uint                 `json:"like"`
	Liked   bool                 `json:"liked"`
	Writer  BoardWriter          `json:"writer"`
	Comment uint                 `json:"comment"`
	Title   string               `json:"title"`
	Images  []BoardAttachedImage `json:"images"`
}

// 갤러리 사진 보기 반환 타입 정의
type GalleryPhotoResult struct {
	Config BoardConfig          `json:"config"`
	Images []BoardAttachedImage `json:"images"`
}

// 갤러리 리스트 반환 타입 정의
type GalleryListResult struct {
	Config         BoardConfig       `json:"config"`
	Images         []GalleryGridItem `json:"images"`
	TotalPostCount uint              `json:"totalPostCount"`
}

// 게시글 삭제하기 파리머티 정의
type RemovePostParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
}
