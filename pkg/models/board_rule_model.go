package models

const (
	MaxBoardNoteLength = 50_000
	MaxRuleLockDays    = 36_500
	MaxRuleLength      = 1_000_000
	MaxRuleFiles       = 1_000
	MaxRuleFileMb      = 10_240
)

// 게시판마다 정하는 글쓰기 규칙. 0과 false는 정하지 않았다는 뜻이다. 게시판 관리자에게는 비밀글 규칙만 적용한다.
type BoardRule struct {
	// 다른 회원이 댓글을 단 글은 글쓴이가 고치거나 지우지 못한다.
	LockCommented bool `json:"lockCommented"`
	// 이 날수가 지난 글과 댓글은 쓴 사람이 고치거나 지우지 못한다.
	LockDays uint `json:"lockDays"`
	// 공지를 빼고는 자기 글만 보인다. 글은 모두 비밀글로 둔다.
	OwnOnly bool `json:"ownOnly"`
	// 공지를 빼고는 모두 비밀글이 된다.
	AlwaysSecret bool `json:"alwaysSecret"`
	MinLength    uint `json:"minLength"`
	MaxLength    uint `json:"maxLength"`
	MaxFiles     uint `json:"maxFiles"`
	MaxFileMb    uint `json:"maxFileMb"`
	// 새 글이 올라오면 게시판 관리자에게 메일을 보낸다.
	MailNewPost bool `json:"mailNewPost"`
}

// 새 글을 비밀글로 두어야 하는지
func (r BoardRule) Secret() bool { return r.OwnOnly || r.AlwaysSecret }

// 게시판 규칙과 목록·글 위아래에 보여 줄 안내 글
type BoardRuleParam struct {
	BoardUid uint      `json:"boardUid"`
	Rule     BoardRule `json:"rule"`
	Header   string    `json:"header"`
	Footer   string    `json:"footer"`
}

// 설정이 같은 게시판을 새로 만든다. 글은 가져오지 않는다.
type BoardCopyParam struct {
	BoardUid uint   `json:"boardUid"`
	Id       string `json:"id"`
	Name     string `json:"name"`
}
