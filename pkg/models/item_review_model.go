package models

const (
	MaxItemQuestions       = 5
	MaxItemQuestionOptions = 20
	MaxItemReviewText      = 500
	MaxItemReviewDetail    = 100
)

// 후기를 쓸 때 고르는 질문. 종류마다 운영자가 정한다. 예: 쓰는 곳 — 집, 회사
type ItemQuestion struct {
	Name    string   `json:"name"`
	Options []string `json:"options"`
}

type ItemReviewStatus uint8

const (
	ITEM_REVIEW_USING ItemReviewStatus = iota
	ITEM_REVIEW_PAST
)

type ItemReviewWriter struct {
	UserUid uint   `json:"uid"`
	Name    string `json:"name"`
	Profile string `json:"profile"`
}

// 회원이 써 본 아이템. 한 회원은 한 아이템에 하나만 남기고 언제든 고친다.
type ItemReview struct {
	Uid  uint     `json:"uid"`
	Item ItemLink `json:"item"`
	Kind Pair     `json:"kind"`
	// 승인 전 아이템이라 요청한 회원에게만 보인다.
	Pending bool             `json:"pending"`
	Writer  ItemReviewWriter `json:"writer"`
	Status  ItemReviewStatus `json:"status"`
	// 1~5. 0이면 아직 고르지 않았다.
	Satisfaction uint8 `json:"satisfaction"`
	// 산 때. "2026-03" 또는 "2026" 형식이고 비워 둘 수 있다.
	Bought   string         `json:"bought"`
	Detail   string         `json:"detail"`
	Reason   string         `json:"reason"`
	Good     string         `json:"good"`
	Bad      string         `json:"bad"`
	Answers  []ItemQuestion `json:"answers"`
	Created  uint64         `json:"created"`
	Modified uint64         `json:"modified"`
}

type ItemReviewParam struct {
	ItemUid      uint             `json:"itemUid"`
	Status       ItemReviewStatus `json:"status"`
	Satisfaction uint8            `json:"satisfaction"`
	Bought       string           `json:"bought"`
	Detail       string           `json:"detail"`
	Reason       string           `json:"reason"`
	Good         string           `json:"good"`
	Bad          string           `json:"bad"`
	Answers      []ItemQuestion   `json:"answers"`
	UserUid      uint             `json:"-"`
}

type ItemReviewListParam struct {
	ItemUid uint `query:"itemUid"`
	UserUid uint `query:"userUid"`
	// 여러 아이템의 후기를 모을 때 종류와 고른 답으로 거른다.
	KindUid  uint          `query:"kind"`
	Question string        `query:"question"`
	Answer   string        `query:"answer"`
	SinceUid uint          `query:"sinceUid"`
	Bunch    uint          `query:"bunch"`
	Viewer   ContentViewer `query:"-"`
}

type ItemAnswerCount struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Count    uint   `json:"count"`
}

type ItemReviewSummary struct {
	Count   uint              `json:"count"`
	Using   uint              `json:"using"`
	Rated   uint              `json:"rated"`
	Average float64           `json:"average"`
	Answers []ItemAnswerCount `json:"answers"`
}

type ItemReviewListResult struct {
	Summary ItemReviewSummary `json:"summary"`
	Items   []ItemReview      `json:"items"`
}

// 여러 아이템을 견주는 화면에 붙이는 짧은 요약
type ItemReviewBrief struct {
	Slug    string  `json:"slug"`
	Count   uint    `json:"count"`
	Using   uint    `json:"using"`
	Average float64 `json:"average"`
	// 글로 남긴 가장 최근 후기. 없으면 null
	Latest *ItemReview `json:"latest"`
}
