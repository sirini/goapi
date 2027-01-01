package models

const (
	// 사진 보관함에서 한 번에 돌려주는 사진의 수
	MaxPhotosPerLoad = 60
	// 사진 이름과 대체 글의 길이
	MaxPhotoText = 200
	// 사진을 쓴 글을 알려 주는 수
	MaxPhotoPosts = 20
)

// 본문에 넣으려고 막 저장한 사진
type InsertedPhoto struct {
	Path   string
	Name   string
	Width  int
	Height int
}

// 회원이 본문에 넣으려고 올린 사진 하나. 이름과 대체 글은 본인만 본다.
type Photo struct {
	Uid       uint   `json:"uid"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Alt       string `json:"alt"`
	Width     uint   `json:"width"`
	Height    uint   `json:"height"`
	Created   uint64 `json:"created"`
	BoardId   string `json:"boardId"`
	BoardName string `json:"boardName"`
}

type PhotoListParam struct {
	UserUid uint
	// 이 번호보다 먼저 올린 사진부터 준다. 0이면 가장 최근 사진부터다.
	Before  uint
	Limit   uint
	Keyword string
}

type PhotoList struct {
	Photos []Photo `json:"photos"`
	// 이 사람이 올린 사진의 수. 찾는 말과 관계없다.
	Total uint `json:"total"`
	// 더 불러올 사진이 있다.
	More bool `json:"more"`
}

type PhotoTextParam struct {
	UserUid uint   `json:"-"`
	Uid     uint   `json:"uid"`
	Name    string `json:"name"`
	Alt     string `json:"alt"`
}

type PhotoPost struct {
	Uid     uint   `json:"uid"`
	Title   string `json:"title"`
	BoardId string `json:"boardId"`
}

// 사진을 쓰고 있는 내 글. 지우기 전에 알려 준다.
type PhotoUsage struct {
	Posts []PhotoPost `json:"posts"`
	// 쓰다 만 글에 들어 있는 수
	Drafts uint `json:"drafts"`
}
