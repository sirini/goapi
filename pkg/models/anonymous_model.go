package models

import "time"

// 익명 게시판에서 글쓴이를 가려내는 열쇠. 브라우저가 글마다 새로 만들고, 서버는 해시만 저장한다.
const ANONYMOUS_KEY_HEADER = "X-Nubo-Anonymous-Key"

const (
	// 익명 글과 댓글은 모두 이 이름의 회원 하나가 쓴 것으로 저장한다.
	AnonymousName = "익명"
	// 댓글 목록에서 글을 쓴 사람의 댓글에 붙이는 이름
	AnonymousPostWriter = "글쓴이"
	// 글쓴이를 저장하지 않으므로 사이트 설정에 이 회원의 번호만 적어 둔다.
	AnonymousWriterSetting = "anonymous.writer_uid"
)

// 익명 게시판 설정 화면에 보여 주는 상태
type AnonymousBoardState struct {
	BoardUid  uint `json:"boardUid"`
	Anonymous bool `json:"anonymous"`
	// 글이 한 번도 올라온 적 없는 일반·갤러리 게시판만 바꿀 수 있다.
	HasPosts bool `json:"hasPosts"`
	TypeOk   bool `json:"typeOk"`
}

type AnonymousBoardParam struct {
	BoardUid uint `json:"boardUid"`
}

// WrittenAt은 저장할 시각이다. 익명 글은 접속 기록과 맞춰 볼 수 없도록 한 시간 단위로만 남긴다.
func WrittenAt(now time.Time, anonymous bool) int64 {
	if anonymous {
		now = now.Truncate(time.Hour)
	}
	return now.UnixMilli()
}
