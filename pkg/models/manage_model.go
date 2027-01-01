package models

const (
	// 관리자가 지운 글을 되살릴 수 있는 날 수
	TrashDays      = 30
	MaxManagePosts = 100
	TrashPageSize  = 20
)

const (
	MANAGE_MOVE    = "move"
	MANAGE_TRASH   = "trash"
	MANAGE_RESTORE = "restore"
	MANAGE_PURGE   = "purge"
	MANAGE_COPY    = "copy"
	MANAGE_SORT    = "category"
)

// 글에 붙은 파일. 사진이 아니면 Photo가 비어 있다.
type PostFile struct {
	Uid   uint
	Path  string
	Photo BoardThumbnail
}

// 여러 글을 한꺼번에 옮기거나 복사하거나 지우거나 되살린다.
type ManagePostsParam struct {
	UserUid        uint   `json:"-"`
	BoardUid       uint   `json:"boardUid"`
	PostUids       []uint `json:"postUids"`
	Action         string `json:"action"`
	TargetBoardUid uint   `json:"targetBoardUid"`
	CategoryUid    uint   `json:"categoryUid"`
	Reason         string `json:"reason"`
}

// 처리한 글과, 처리하지 못한 글의 수
type ManagePostsResult struct {
	Done   []uint `json:"done"`
	Failed uint   `json:"failed"`
}

type TrashItem struct {
	PostUid uint   `json:"postUid"`
	Title   string `json:"title"`
	Writer  string `json:"writer"`
	Remover string `json:"remover"`
	Reason  string `json:"reason"`
	Removed uint64 `json:"removed"`
	// 아주 지워지는 때
	Expires uint64 `json:"expires"`
}

type TrashList struct {
	Items   []TrashItem `json:"items"`
	Total   uint        `json:"total"`
	HasNext bool        `json:"hasNext"`
}
