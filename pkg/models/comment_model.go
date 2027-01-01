package models

// 댓글 목록 가져오기에 필요한 파라미터 정의
type CommentListParam struct {
	BoardUid uint `json:"boardUid"`
	PostUid  uint `json:"postUid"`
	UserUid  uint `json:"userUid"`
	Page     uint `json:"page"`
	Limit    uint `json:"limit"`
}

// 댓글 내용 항목 정의
// 계약: reactions는 종류별 집계, myReaction은 현재 사용자의 종류(비로그인이면 null)다.
type CommentItem struct {
	Uid        uint              `json:"uid"`
	ReplyUid   uint              `json:"replyUid"`
	ParentUid  uint              `json:"parentUid"`
	Depth      uint              `json:"depth"`
	PostUid    uint              `json:"postUid"`
	Writer     BoardWriter       `json:"writer"`
	Like       uint              `json:"like"`
	Liked      bool              `json:"liked"`
	Reactions  ReactionCountsDTO `json:"reactions"`
	MyReaction *Reaction         `json:"myReaction"`
	Submitted  uint64            `json:"submitted"`
	Modified   uint64            `json:"modified"`
	Status     Status            `json:"status"`
	Content    string            `json:"content"`
	// 비밀 댓글이라 내용을 가렸다.
	Hidden bool `json:"hidden,omitempty"`
	// 익명 댓글에 붙인 번호. 0은 글쓴이다.
	Alias *uint `json:"alias,omitempty"`
}

// 댓글 목록 가져오기 결과 정의
type CommentListResult struct {
	BoardUid          uint          `json:"boardUid"`
	SinceUid          uint          `json:"sinceUid"`
	TotalCommentCount uint          `json:"totalCommentCount"`
	Comments          []CommentItem `json:"comments"`
}

// 댓글에 좋아요 처리에 필요한 파라미터 정의
type CommentLikeParam struct {
	BoardUid   uint `json:"boardUid"`
	CommentUid uint `json:"commentUid"`
	UserUid    uint `json:"userUid"`
	Liked      bool `json:"liked"`
}

// 댓글 수정하기에 필요한 파라미터 정의
type CommentModifyParam struct {
	CommentWriteParam
	ModifyTargetUid uint `json:"modifyTargetUid"`
}

// 댓글 삭제하기에 필요한 파라미터 정의
type CommentRemoveParam struct {
	BoardUid        uint   `json:"boardUid"`
	UserUid         uint   `json:"userUid"`
	RemoveTargetUid uint   `json:"removeTargetUid"`
	AnonymousKey    string `json:"-"`
}

// 댓글의 스레드 정보: ReplyUid는 스레드 루트 uid, Depth는 루트부터의 깊이다.
type CommentThreadInfo struct {
	ReplyUid uint
	Depth    uint
}

// 답글 작성하기에 필요한 파라미터 정의
type CommentReplyParam struct {
	CommentWriteParam
	ReplyTargetUid uint `json:"replyTargetUid"`
}

// 새 댓글 작성하기에 필요한 파라미터 정의
type CommentWriteParam struct {
	BoardUid uint   `json:"boardUid"`
	PostUid  uint   `json:"postUid"`
	UserUid  uint   `json:"userUid"`
	Content  string `json:"content"`
	// 함께 붙일 이모티콘. 내가 받은 묶음의 것만 쓸 수 있고, 있으면 글자가 없어도 된다.
	StickerUid uint `json:"stickerUid"`
	// 비밀 댓글로 남길지. 이 항목을 모르는 앱은 보내지 않으며, 그때 답글은 원래 댓글을 따르고 수정은 지금 상태를 그대로 둔다.
	IsSecret *bool `json:"isSecret"`
	// 익명 댓글이다. 이때 UserUid는 저장하기 직전에 공용 회원으로 바뀐다. 열쇠는 요청 헤더로만 받는다.
	Anonymous    bool   `json:"-"`
	AnonymousKey string `json:"-"`
}
