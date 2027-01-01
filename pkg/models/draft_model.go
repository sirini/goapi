package models

const (
	// 예약할 수 있는 가장 먼 날
	MaxPublishDays      = 366
	MaxPostDrafts       = 20
	MaxDraftLength      = 1 << 20
	MaxTemplateLength   = 200_000
	MaxReactorsToReturn = 100
)

// 쓰다 만 글. Data는 웹이 저장한 그대로의 JSON이고 목록에는 넣지 않는다.
type PostDraft struct {
	Uid       uint   `json:"uid"`
	UserUid   uint   `json:"-"`
	BoardId   string `json:"boardId"`
	BoardName string `json:"boardName"`
	Title     string `json:"title"`
	Data      string `json:"data,omitempty"`
	Modified  uint64 `json:"modified"`
	// 올리기로 예약한 시각. 0이면 예약하지 않았다.
	PublishAt uint64 `json:"publishAt,omitempty"`
	// 예약한 글을 올리지 못한 까닭
	PublishError string `json:"publishError,omitempty"`
	BoardUid     uint   `json:"-"`
}

type PublishDraftParam struct {
	Uid     uint `json:"uid"`
	UserUid uint `json:"-"`
	// 0이면 예약을 취소한다.
	PublishAt uint64 `json:"publishAt"`
}

type PostDraftParam struct {
	// 0이면 새로 만든다.
	Uid      uint   `json:"uid"`
	UserUid  uint   `json:"-"`
	BoardUid uint   `json:"boardUid"`
	Title    string `json:"title"`
	Data     string `json:"data"`
}

// 게시판에서 새 글을 쓸 때 미리 채워 두는 내용
type BoardTemplateParam struct {
	BoardUid uint   `json:"boardUid"`
	Content  string `json:"content"`
}

// 글에 반응을 남긴 회원
type PostReactor struct {
	UserBasicInfo
	Reaction  Reaction `json:"reaction"`
	Timestamp uint64   `json:"timestamp"`
}

type PostReactorList struct {
	Items []PostReactor `json:"items"`
	Total uint          `json:"total"`
}
