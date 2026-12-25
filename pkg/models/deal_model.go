package models

// 구매 정보. 결제는 판매처에서 이뤄지며 NUBO는 링크와 회원이 적은 가격만 보여준다.
type DealInfo struct {
	Url           string  `json:"url"`
	Shop          string  `json:"shop"`
	Price         float64 `json:"price"`
	OriginalPrice float64 `json:"originalPrice"`
	Currency      string  `json:"currency"`
	Coupon        string  `json:"coupon"`
	// 할인 종료 시각. 0이면 정해진 종료일이 없다.
	Ends               uint64 `json:"ends"`
	Affiliate          bool   `json:"affiliate"`
	OfficialUrl        string `json:"officialUrl"`
	PreviewTitle       string `json:"previewTitle"`
	PreviewDescription string `json:"previewDescription"`
	PreviewImage       string `json:"previewImage"`
}

type DealResult struct {
	DealInfo
	// 작성자가 가격을 마지막으로 확인한 시각
	Checked      uint64 `json:"checked"`
	Closed       bool   `json:"closed"`
	Ended        bool   `json:"ended"`
	DiscountRate int    `json:"discountRate"`
	// 끝났다고 알린 회원 수와 보고 있는 회원이 알렸는지 여부
	Reports  uint `json:"reports"`
	Reported bool `json:"reported"`
}

// DECIMAL(14,2)에 저장할 수 있는 가장 큰 가격
const MaxDealPrice = 999_999_999_999

// 저장하지 않고 읽을 때 계산하는 값을 채운다. 종료일이 지난 정보는 따로 처리하지 않아도 종료로 보인다.
func (d *DealResult) Resolve(now uint64) {
	d.Ended = d.Closed || (d.Ends > 0 && d.Ends <= now)
	d.DiscountRate = 0
	if d.OriginalPrice > d.Price && d.OriginalPrice > 0 {
		d.DiscountRate = int((d.OriginalPrice-d.Price)/d.OriginalPrice*100 + 0.5)
	}
}

type DealStatusParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
	UserUid  uint `json:"-"`
	Closed   bool `json:"closed"`
}

type DealReportParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
	UserUid  uint `json:"-"`
}

type DealReportResult struct {
	Reports uint `json:"reports"`
	Closed  bool `json:"closed"`
}

// 같은 상품 링크가 이미 올라왔는지 확인하는 요청. 수정 중인 글은 PostUid로 제외한다.
type DealDuplicateParam struct {
	Url     string `json:"url"`
	PostUid uint   `json:"postUid"`
	UserUid uint   `json:"-"`
}

type DealDuplicate struct {
	BoardUid uint    `json:"-"`
	BoardId  string  `json:"boardId"`
	PostUid  uint    `json:"postUid"`
	Title    string  `json:"title"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	Created  uint64  `json:"created"`
	Ended    bool    `json:"ended"`
}

// 제품 소개 페이지에서 가져온 정보. 그대로 저장하지 않고 작성자가 확인하고 고친 뒤 등록한다.
type LinkPreview struct {
	// 추적용 값을 지운 주소
	Url         string  `json:"url"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Image       string  `json:"image"`
	SiteName    string  `json:"siteName"`
	Price       float64 `json:"price"`
	Currency    string  `json:"currency"`
	// 페이지나 주소에 할인 전 가격이 함께 있을 때만 채운다.
	OriginalPrice float64 `json:"originalPrice"`
	// 널리 쓰이는 제휴 링크로 보이면 true. 표시할지는 작성자가 정한다.
	Affiliate bool `json:"affiliate"`
}

// 한 페이지에서 읽은 미리보기와 본문 글자. AI가 구매 정보를 정리할 때만 쓰고 저장하지 않는다.
type LinkPage struct {
	Preview LinkPreview
	Text    string
}
