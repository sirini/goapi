package models

const (
	FeedPageSize = 20
	FEED_POSTS   = "posts"
	FEED_REPLIES = "comments"
)

// 여러 게시판의 글이나 댓글을 새것부터 이어서 읽는다. WriterUid가 있으면 그 회원의 것만 읽는다.
type FeedParam struct {
	Kind      string `query:"kind"`
	WriterUid uint   `query:"userUid"`
	// 이 번호보다 오래된 것만 준다. 0이면 맨 앞부터 준다.
	Before uint `query:"before"`
}

// 글이면 Uid와 PostUid가 같다. 댓글이면 Title은 댓글이 달린 글의 제목이고 Content는 댓글이다.
type FeedItem struct {
	Uid       uint             `json:"uid"`
	PostUid   uint             `json:"postUid"`
	Board     BoardBasicConfig `json:"board"`
	Title     string           `json:"title"`
	Content   string           `json:"content,omitempty"`
	Cover     string           `json:"cover,omitempty"`
	Writer    UserBasicInfo    `json:"writer"`
	Secret    bool             `json:"secret"`
	Submitted uint64           `json:"submitted"`
	Comment   uint             `json:"comment"`
	Like      uint             `json:"like"`
}

type FeedList struct {
	Items   []FeedItem `json:"items"`
	HasNext bool       `json:"hasNext"`
}
