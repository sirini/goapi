package models

const (
	// 요약의 글자 수
	MaxPostSummary = 200
	// 비슷한 글로 보여 주는 수
	MaxSimilarPosts = 3
)

// 글쓴이가 정한 요약과 표지. 둘 다 비면 본문과 첨부 사진에서 고른다.
type PostMeta struct {
	Summary string `json:"summary"`
	Cover   string `json:"cover"`
}

type SimilarPost struct {
	Uid       uint   `json:"uid"`
	Title     string `json:"title"`
	Cover     string `json:"cover"`
	Submitted uint64 `json:"submitted"`
}
