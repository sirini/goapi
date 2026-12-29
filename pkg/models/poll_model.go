package models

const (
	MinPollChoices = 2
	MaxPollChoices = 20
)

// 글에 붙일 투표. 이미 표가 들어온 투표는 끝나는 때만 바꿀 수 있다.
type PollParam struct {
	Question string   `json:"question"`
	Choices  []string `json:"choices"`
	// 한 사람이 고를 수 있는 개수
	Max uint `json:"max"`
	// 끝나는 시각(밀리초). 0이면 끝나지 않는다.
	Ends uint64 `json:"ends"`
	// 붙인 투표를 떼어 낸다.
	Remove bool `json:"remove"`
}

type PollChoice struct {
	Uid   uint   `json:"uid"`
	Label string `json:"label"`
	Votes uint   `json:"votes"`
}

type Poll struct {
	Question string       `json:"question"`
	Max      uint         `json:"max"`
	Ends     uint64       `json:"ends"`
	Closed   bool         `json:"closed"`
	Choices  []PollChoice `json:"choices"`
	// 참여한 사람 수. 옮겨 온 투표는 사람 수를 모르므로 표의 수를 더한다.
	Voters uint `json:"voters"`
	// 내가 고른 것. 아직 참여하지 않았으면 비어 있다.
	Mine []uint `json:"mine"`
}

type PollVoteParam struct {
	UserUid uint   `json:"-"`
	PostUid uint   `json:"postUid"`
	Choices []uint `json:"choices"`
}
