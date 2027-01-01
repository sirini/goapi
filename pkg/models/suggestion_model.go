package models

// 회원이 어떤 화면에 대해 남긴 제안. 운영자가 승인한 것만 다른 사람에게 보인다.
type Suggestion struct {
	Uid  uint          `json:"uid"`
	User UserBasicInfo `json:"user"`
	// 제안한 화면의 주소(/로 시작한다)와 그 화면의 이름
	Target  string           `json:"target"`
	Title   string           `json:"title"`
	Kind    SuggestionKind   `json:"kind"`
	Content string           `json:"content"`
	Source  string           `json:"source"`
	Status  SuggestionStatus `json:"status"`
	// 운영자의 답. 제안한 회원과 운영자에게만 보인다.
	Answer  string `json:"answer"`
	Created uint64 `json:"created"`
	Handled uint64 `json:"handled"`
}

type SuggestionKind uint8

const (
	// 고칠 곳
	SUGGESTION_FIX SuggestionKind = iota
	// 써 본 느낌이나 덧붙일 이야기
	SUGGESTION_NOTE
	// 아직 없는 항목
	SUGGESTION_NEW
	SUGGESTION_KINDS
)

type SuggestionStatus uint8

const (
	SUGGESTION_PENDING SuggestionStatus = iota
	// 회원이 쓴 그대로 화면에 보인다.
	SUGGESTION_ACCEPTED
	// 본문에 반영했다. 글은 보이지 않고 도와준 회원의 이름만 보인다.
	SUGGESTION_APPLIED
	SUGGESTION_DECLINED
	SUGGESTION_STATUSES
)

type SuggestionParam struct {
	UserUid uint           `json:"-"`
	Target  string         `json:"target"`
	Title   string         `json:"title"`
	Kind    SuggestionKind `json:"kind"`
	Content string         `json:"content"`
	Source  string         `json:"source"`
}

type SuggestionReviewParam struct {
	AdminUid uint             `json:"-"`
	Uid      uint             `json:"uid"`
	Status   SuggestionStatus `json:"status"`
	Answer   string           `json:"answer"`
}

// 한 화면에 보여 줄 제안
type SuggestionBoard struct {
	Enabled bool         `json:"enabled"`
	Items   []Suggestion `json:"items"`
	// 제안이 본문에 반영된 회원
	Helpers []UserBasicInfo `json:"helpers"`
}

type SuggestionList struct {
	Items []Suggestion `json:"items"`
	Total uint         `json:"total"`
}

type SuggestionSetting struct {
	Enabled bool `json:"enabled"`
}
