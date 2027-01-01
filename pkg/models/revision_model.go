package models

// 글 하나에 남기는 기록의 수. 넘으면 오래된 것부터 지우되 맨 처음 글은 남긴다.
const MaxPostRevisions = 30

// 글을 고치기 전의 제목과 본문. 첨부 파일과 분류는 남기지 않는다.
type PostRevision struct {
	Uid   uint   `json:"uid"`
	Title string `json:"title"`
	// 목록에서는 비어 있다.
	Content string `json:"content"`
	// 이 내용을 고친 회원과 시각
	Editor  BoardWriter `json:"editor"`
	Created uint64      `json:"created"`
}

type PostRevisionParam struct {
	UserUid     uint `json:"-"`
	BoardUid    uint `json:"boardUid"`
	PostUid     uint `json:"postUid"`
	RevisionUid uint `json:"revisionUid"`
}
