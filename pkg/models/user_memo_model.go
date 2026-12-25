package models

const (
	MaxUserMemoLength = 100
	MaxUserMemoCount  = 2000
)

// 다른 회원에게 붙인 개인 메모. 작성한 본인에게만 보인다.
type UserMemo struct {
	UserUid uint   `json:"userUid"`
	Name    string `json:"name"`
	// 처음 메모할 때의 이름. 상대가 이름을 바꿔도 누구였는지 알 수 있다.
	FirstName string `json:"firstName"`
	Memo      string `json:"memo"`
	Updated   uint64 `json:"updated"`
}

// Memo가 비어 있으면 메모를 지운다.
type UserMemoParam struct {
	TargetUserUid uint   `json:"targetUserUid"`
	Memo          string `json:"memo"`
}
