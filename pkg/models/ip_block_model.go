package models

const (
	MaxIpBlocks    = 1000
	MaxIpBlockDays = 3650
	// 이보다 넓은 범위는 통신사 하나를 통째로 막을 수 있어 받지 않는다.
	MinIpv4Bits = 16
	MinIpv6Bits = 32
	// 가정용 IPv6는 한 집에 /64가 통째로 주어진다. 주소 하나만 막으면 바로 다른 주소로 바뀐다.
	HomeIpv6Bits = 64
)

// 가입, 로그인, 글쓰기를 막은 주소
type IpBlock struct {
	Uid     uint   `json:"uid"`
	Address string `json:"address"`
	Memo    string `json:"memo"`
	Created uint64 `json:"created"`
	// 0이면 풀 때까지 막는다.
	Expires uint64 `json:"expires"`
}

type IpBlockParam struct {
	Address string `json:"address"`
	Memo    string `json:"memo"`
	Days    uint   `json:"days"`
}

type IpBlockList struct {
	Items []IpBlock `json:"items"`
	// 지금 이 화면을 보는 관리자의 주소
	Current string `json:"current"`
	// 방문자의 주소를 알 수 없는 서버다. 모두 서버 자신의 주소로 보인다.
	Unknown bool `json:"unknown"`
}
