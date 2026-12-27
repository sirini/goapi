package models

type TradePriceType uint8
type TradeProductCondition uint8
type TradeShippingType uint8
type TradeStatus uint8

const (
	TRADE_PRICE_FIXED TradePriceType = iota
	TRADE_PRICE_NEGOTIABLE
	TRADE_PRICE_FREE
)

const (
	TRADE_CONDITION_UNOPENED TradeProductCondition = iota
	TRADE_CONDITION_LIKE_NEW
	TRADE_CONDITION_USED
	TRADE_CONDITION_WORN
	TRADE_CONDITION_DAMAGED
)

const (
	TRADE_SHIPPING_PARCEL TradeShippingType = iota
	TRADE_SHIPPING_MEETUP
	TRADE_SHIPPING_BOTH
)

const (
	TRADE_AVAILABLE TradeStatus = iota
	TRADE_RESERVED
	TRADE_SOLD
	TRADE_WITHDRAWN
)

func (v TradePriceType) Valid() bool        { return v <= TRADE_PRICE_FREE }
func (v TradeProductCondition) Valid() bool { return v <= TRADE_CONDITION_DAMAGED }
func (v TradeShippingType) Valid() bool     { return v <= TRADE_SHIPPING_BOTH }
func (v TradeStatus) Valid() bool           { return v <= TRADE_WITHDRAWN }

func (v TradeShippingType) NeedsLocation() bool {
	return v == TRADE_SHIPPING_MEETUP || v == TRADE_SHIPPING_BOTH
}

// 물품 거래 공통 항목 정의
type TradeCommonItem struct {
	Brand            string                `json:"brand"`
	Price            uint64                `json:"price"`
	PriceType        TradePriceType        `json:"priceType"`
	Currency         string                `json:"currency"`
	ProductCondition TradeProductCondition `json:"productCondition"`
	Location         string                `json:"location"`
	ShippingType     TradeShippingType     `json:"shippingType"`
	Status           TradeStatus           `json:"status"`
}

// 물품 거래 작성용 파라미터 정의
type TradeWriteParam struct {
	EditorWriteParam
	TradeCommonItem
}

type TradeModifyParam struct {
	EditorModifyParam
	TradeCommonItem
}

type TradeStatusParam struct {
	BoardUid uint
	PostUid  uint
	UserUid  uint
	Status   TradeStatus
}

// 물품 거래 내용 정의
type TradeResult struct {
	TradeCommonItem
	Uid       uint   `json:"uid"`
	Completed uint64 `json:"completed"`
}

type TradeListItem struct {
	Post  BoardListItem `json:"post"`
	Trade TradeResult   `json:"trade"`
}

type TradeListResult struct {
	TotalPostCount uint            `json:"totalPostCount"`
	Config         BoardConfig     `json:"config"`
	Notices        []TradeListItem `json:"notices"`
	Posts          []TradeListItem `json:"posts"`
	BlackList      []uint          `json:"blackList"`
	IsAdmin        bool            `json:"isAdmin"`
	IsSearching    bool            `json:"isSearching"`
}

type TradeViewResult struct {
	BoardViewResult
	Trade    TradeResult        `json:"trade"`
	Watch    TradeWatchState    `json:"watch"`
	Seller   TradeReputation    `json:"seller"`
	Contract *TradeContractView `json:"contract,omitempty"`
}

type TradeLoadPostResult struct {
	Board EditorLoadPostResult `json:"board"`
	Trade TradeResult          `json:"trade"`
}

type TradeWriteResult struct {
	PostUid uint `json:"postUid"`
}

type TradeSort string

const (
	TRADE_SORT_LATEST     TradeSort = ""
	TRADE_SORT_PRICE_ASC  TradeSort = "priceAsc"
	TRADE_SORT_PRICE_DESC TradeSort = "priceDesc"
)

// 거래 목록 필터. nil인 항목은 조건으로 쓰지 않는다.
type TradeFilter struct {
	Status    *TradeStatus
	OpenOnly  bool
	MinPrice  *uint64
	MaxPrice  *uint64
	Condition *TradeProductCondition
	Shipping  *TradeShippingType
	Location  string
	Sort      TradeSort
}

func (f *TradeFilter) Active() bool {
	return f != nil && (f.Status != nil || f.OpenOnly || f.MinPrice != nil || f.MaxPrice != nil ||
		f.Condition != nil || f.Shipping != nil || f.Location != "" || f.Sort != TRADE_SORT_LATEST)
}

type TradeWatchState struct {
	Count uint `json:"count"`
	Mine  bool `json:"mine"`
}

type TradePostParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
	UserUid  uint `json:"-"`
}

type TradeWatchParam struct {
	TradePostParam
	Watching bool `json:"watching"`
}

type TradeContractStatus uint8

const (
	TRADE_CONTRACT_REQUESTED TradeContractStatus = iota
	TRADE_CONTRACT_CONFIRMED
)

// 판매자가 지정하고 구매자가 확인하는 거래 기록. 대금 보관이나 이행 보증이 아니다.
type TradeContract struct {
	Uid       uint                `json:"uid"`
	PostUid   uint                `json:"postUid"`
	SellerUid uint                `json:"sellerUid"`
	BuyerUid  uint                `json:"buyerUid"`
	Status    TradeContractStatus `json:"status"`
	Created   uint64              `json:"created"`
	Confirmed uint64              `json:"confirmed"`
}

type TradeReview struct {
	Uid     uint        `json:"uid"`
	Rating  uint8       `json:"rating"`
	Content string      `json:"content"`
	Created uint64      `json:"created"`
	Writer  BoardWriter `json:"writer"`
	// 후기를 쓴 사람이 그 거래의 판매자였는지
	FromSeller bool `json:"fromSeller"`
}

// 거래 당사자에게만 보여주는 진행 상태
type TradeContractView struct {
	TradeContract
	Partner        BoardWriter  `json:"partner"`
	Title          string       `json:"title"`
	BoardId        string       `json:"boardId"`
	ReviewDeadline uint64       `json:"reviewDeadline"`
	CanReview      bool         `json:"canReview"`
	MyReview       *TradeReview `json:"myReview"`
	// 서로 후기를 썼거나 작성 기한이 지난 뒤에만 채운다.
	PartnerReview *TradeReview `json:"partnerReview"`
}

type TradePartner struct {
	User      BoardWriter `json:"user"`
	LastChat  uint64      `json:"lastChat"`
	AskedHere bool        `json:"askedHere"`
}

type TradeContractParam struct {
	TradePostParam
	BuyerUid uint `json:"buyerUid"`
}

type TradeContractReplyParam struct {
	ContractUid uint `json:"contractUid"`
	UserUid     uint `json:"-"`
	Accept      bool `json:"accept"`
}

type TradeReviewParam struct {
	ContractUid uint   `json:"contractUid"`
	UserUid     uint   `json:"-"`
	Rating      uint8  `json:"rating"`
	Content     string `json:"content"`
}

// 공개된 거래 후기 요약. Ratings는 아쉬워요·좋아요·최고예요 순서의 개수다.
type TradeReputation struct {
	Completed uint          `json:"completed"`
	Ratings   [3]uint       `json:"ratings"`
	Reviews   []TradeReview `json:"reviews,omitempty"`
}

type TradeMineResult struct {
	Contracts []TradeContractView `json:"contracts"`
	Watching  []BoardHomePostItem `json:"watching"`
}
