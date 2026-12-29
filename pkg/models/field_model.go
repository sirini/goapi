package models

const (
	MaxBoardFields       = 20
	MaxBoardFieldOptions = 50
	MaxPostFieldLength   = 2000
)

// 글을 쓸 때 더 받는 항목의 종류
const (
	FIELD_TEXT     = "text"
	FIELD_TEXTAREA = "textarea"
	FIELD_NUMBER   = "number"
	FIELD_URL      = "url"
	FIELD_EMAIL    = "email"
	FIELD_DATE     = "date"
	FIELD_SELECT   = "select"
	// 여러 개를 고를 수 있다. 고른 것은 줄바꿈으로 나눠 저장한다.
	FIELD_CHECKBOX = "checkbox"
)

// 게시판에 정해 둔 추가 입력 항목
type BoardField struct {
	Uid      uint     `json:"uid"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Options  []string `json:"options"`
	Hint     string   `json:"hint"`
	Required bool     `json:"required"`
}

// 추가 입력 항목을 통째로 저장한다. 목록에 없는 항목은 적어 둔 값과 함께 지운다.
type BoardFieldsParam struct {
	BoardUid uint         `json:"boardUid"`
	Fields   []BoardField `json:"fields"`
}

// 글에 적은 값
type PostField struct {
	Uid   uint   `json:"uid"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}
