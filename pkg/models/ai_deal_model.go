package models

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const AI_ACTION_DEAL = "deal"

// 구매 정보를 채울 때 AI에게 보여 줄 자료
type AiDealInput struct {
	Url         string `json:"url"`
	OfficialUrl string `json:"officialUrl"`
	// 회원이 붙여 넣은 상품 설명
	Note string `json:"note"`
	// 회원이 올린 화면 캡처 (data:image/...;base64,...). 저장하지 않는다.
	Image string `json:"image"`
	// 회원이 이미 적어 둔 가격, 판매처, 사양. 자료와 다르면 알려 준다.
	Current string `json:"current"`
	// 회원 기기의 현재 시각. "내일까지" 같은 표현을 날짜로 바꿀 때 쓴다.
	Now string `json:"now"`
	// 서버가 읽은 페이지 내용
	ShopPage     string `json:"-"`
	OfficialPage string `json:"-"`
}

// AI는 금액을 숫자나 "374,400" 같은 글자로 돌려줄 수 있다.
type AiPrice float64

func (p *AiPrice) UnmarshalJSON(raw []byte) error {
	*p = 0
	var number float64
	if json.Unmarshal(raw, &number) == nil {
		*p = AiPrice(number)
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return nil
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' {
			return r
		}
		return -1
	}, text)
	if number, err := strconv.ParseFloat(digits, 64); err == nil {
		*p = AiPrice(number)
	}
	return nil
}

func (p AiPrice) MarshalJSON() ([]byte, error) { return json.Marshal(float64(p)) }

// 화면에 그대로 저장하지 않고 작성자가 확인한 뒤 쓰는 후보값
type AiDealResult struct {
	Title         string  `json:"title"`
	Shop          string  `json:"shop"`
	Price         AiPrice `json:"price"`
	OriginalPrice AiPrice `json:"originalPrice"`
	Currency      string  `json:"currency"`
	Coupon        string  `json:"coupon"`
	// 회원 기기의 시각 기준 2006-01-02T15:04. 모르면 빈 값
	Ends        string   `json:"ends"`
	ProductName string   `json:"productName"`
	Description string   `json:"description"`
	Brand       string   `json:"brand"`
	Model       string   `json:"model"`
	Highlights  []string `json:"highlights"`
	Tags        []string `json:"tags"`
	// 자료끼리 또는 회원이 적은 내용과 어긋나는 점
	Warnings []string `json:"warnings"`
	// 아래 값은 AI가 아니라 서버가 페이지에서 읽어 채운다.
	Url          string `json:"url"`
	OfficialUrl  string `json:"officialUrl"`
	PreviewImage string `json:"previewImage"`
	Affiliate    bool   `json:"affiliate"`
	ShopRead     bool   `json:"shopRead"`
	OfficialRead bool   `json:"officialRead"`
}

func (r AiDealResult) IsEmpty() bool {
	return r.Price <= 0 && strings.TrimSpace(r.ProductName) == "" && strings.TrimSpace(r.Model) == ""
}

func (p AiPrice) String() string { return fmt.Sprintf("%.2f", float64(p)) }
