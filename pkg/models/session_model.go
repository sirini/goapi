package models

// 한 회원이 함께 로그인해 둘 수 있는 기기 수. 넘으면 가장 오래 쓰지 않은 기기부터 로그아웃된다.
const MaxUserSessions = 10

// 로그인해 있는 기기 하나
type UserSession struct {
	// 기기 이름을 저장하기 전에 로그인한 것이면 비어 있다. 그 기기에서 다시 접속하면 채워진다.
	Id      string `json:"id"`
	Device  string `json:"device"`
	Created uint64 `json:"created"`
	Used    uint64 `json:"used"`
	Current bool   `json:"current"`
}
