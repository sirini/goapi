package models

type ItemStatus uint8

const (
	ITEM_ACTIVE ItemStatus = iota
	ITEM_REQUESTED
	ITEM_MERGED
)

// 사이트가 아이템 기능을 쓰는지
type ItemSetting struct {
	Enabled bool `json:"enabled"`
}

// 아이템 종류. 이름과 속성은 운영자가 정하므로 어떤 취미나 주제에도 쓸 수 있다.
type ItemKind struct {
	Uid        uint     `json:"uid"`
	Name       string   `json:"name"`
	Attributes []string `json:"attributes"`
	// 저장할 때 nil이면 이 값을 모르는 이전 화면이므로 원래 질문을 남긴다.
	Questions []ItemQuestion `json:"questions"`
	ItemCount uint           `json:"itemCount"`
}

type ItemAttribute struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// 글에 연결해 보여주는 최소 정보
type ItemLink struct {
	Uid   uint   `json:"uid"`
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Brand string `json:"brand"`
	Image string `json:"image"`
}

type Item struct {
	ItemLink
	Kind        Pair            `json:"kind"`
	Summary     string          `json:"summary"`
	OfficialUrl string          `json:"officialUrl"`
	Attributes  []ItemAttribute `json:"attributes"`
	Status      ItemStatus      `json:"status"`
	PostCount   uint            `json:"postCount"`
	RequestedBy uint            `json:"requestedBy,omitempty"`
	Modified    uint64          `json:"modified"`
}

type ItemListParam struct {
	KindUid uint   `query:"kind"`
	Keyword string `query:"keyword"`
	Page    uint   `query:"page"`
	Limit   uint   `query:"limit"`
	// 관리 화면에서만 쓴다. 공개 목록은 항상 등록된 아이템만 보여준다.
	Status  ItemStatus `query:"status"`
	UserUid uint       `query:"-"`
}

type ItemListResult struct {
	Total uint   `json:"total"`
	Items []Item `json:"items"`
}

// 아이템 페이지의 글 구역
type ItemSection string

const (
	ITEM_SECTION_TALK  ItemSection = "talk"
	ITEM_SECTION_TRADE ItemSection = "trade"
	ITEM_SECTION_DEAL  ItemSection = "deal"
)

func (s ItemSection) Valid() bool {
	return s == ITEM_SECTION_TALK || s == ITEM_SECTION_TRADE || s == ITEM_SECTION_DEAL
}

type ItemPostParam struct {
	ItemUid  uint        `query:"itemUid"`
	Section  ItemSection `query:"section"`
	SinceUid uint        `query:"sinceUid"`
	Bunch    uint        `query:"bunch"`
	Viewer   ContentViewer
}

// 회원이 올린 거래 글을 모아 계산한 참고 가격. 상태나 구성이 다를 수 있으므로 시세 보증이 아니다.
type ItemPriceSummary struct {
	Currency string  `json:"currency"`
	Count    uint    `json:"count"`
	Min      float64 `json:"min"`
	Avg      float64 `json:"avg"`
	Max      float64 `json:"max"`
}

type ItemViewResult struct {
	Item   Item                 `json:"item"`
	Counts map[ItemSection]uint `json:"counts"`
	Used   *ItemPriceSummary    `json:"used"`
	Deal   *ItemPriceSummary    `json:"deal"`
	Photos []ItemPhoto          `json:"photos"`
	// 합쳐진 아이템의 옛 주소로 들어오면 옮겨 갈 주소
	Redirect string `json:"redirect"`
}

type ItemPhoto struct {
	PostUid uint   `json:"postUid"`
	BoardId string `json:"boardId"`
	Title   string `json:"title"`
	Path    string `json:"path"`
}

type ItemSaveParam struct {
	Uid         uint            `json:"uid"`
	KindUid     uint            `json:"kindUid"`
	Name        string          `json:"name"`
	Brand       string          `json:"brand"`
	Summary     string          `json:"summary"`
	Image       string          `json:"image"`
	OfficialUrl string          `json:"officialUrl"`
	Attributes  []ItemAttribute `json:"attributes"`
	Status      ItemStatus      `json:"-"`
	RequestedBy uint            `json:"-"`
	Slug        string          `json:"-"`
}

type ItemMergeParam struct {
	FromUid uint `json:"fromUid"`
	ToUid   uint `json:"toUid"`
}

type ItemUidParam struct {
	Uid uint `json:"uid"`
}
