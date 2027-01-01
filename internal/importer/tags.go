package importer

import (
	"database/sql"
	"time"

	"github.com/sirini/goapi/pkg/utils"
)

// Tags는 글에 붙은 태그를 모은다. 같은 태그는 하나로 센다.
type Tags struct {
	uids  map[string]uint32
	names []string
	used  []int
	links []tagLink
	seen  map[[2]uint32]bool
}

type tagLink struct{ post, board, tag uint32 }

// NewTags는 빈 목록이다.
func NewTags() *Tags { return &Tags{uids: make(map[string]uint32), seen: make(map[[2]uint32]bool)} }

// Add는 글에 태그 하나를 붙인다. NUBO에서 쓸 수 없는 글자는 빠지고, 남는 글자가 없으면 붙이지 않는다.
func (t *Tags) Add(post, board uint32, name string) {
	if name = utils.CutString(utils.Purify(name), 30); name == "" {
		return
	}
	uid := t.uids[name]
	if uid == 0 {
		t.names, t.used = append(t.names, name), append(t.used, 0)
		uid = uint32(len(t.names))
		t.uids[name] = uid
	}
	if key := [2]uint32{post, uid}; !t.seen[key] {
		t.seen[key] = true
		t.used[uid-1]++
		t.links = append(t.links, tagLink{post, board, uid})
	}
}

// WriteTags는 모은 태그를 저장한다.
func (w *Writer) WriteTags(t *Tags) error {
	now := time.Now().UnixMilli()
	hashtags, posts := w.Bulk("INSERT", "hashtag", "uid", "name", "used", "timestamp"), w.Bulk("INSERT", "post_hashtag", "board_uid", "post_uid", "hashtag_uid")
	for i, name := range t.names {
		hashtags.Add(i+1, name, t.used[i], now)
	}
	for _, l := range t.links {
		posts.Add(l.board, l.post, l.tag)
	}
	w.Written.Add(int64(len(t.names)))
	return w.InTx(func(tx *sql.Tx) error { return SaveAll(tx, hashtags, posts) })
}
