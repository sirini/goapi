package repositories

import (
	"database/sql"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

const (
	maxRememberedRows  = 50_000
	maxRememberedLists = 10_000
	// 글 묶음에는 본문까지 들어 있다. 긴 본문이 많은 사이트에서도 메모리를 이보다 많이 쓰지 않게 어림한 크기를 더해 함께 살핀다.
	maxRememberedBytes = 32 << 20
	bytesPerItem       = 256
	// 이 서버를 거친 변경은 바로 반영된다. DB를 직접 고친 경우만 이만큼 늦는다.
	// 회원은 정지 여부가 들어 있어 짧게 둔다.
	userRowLifetime  = 5 * time.Second
	quietRowLifetime = time.Minute
)

type rowKey struct {
	db   *sql.DB
	kind string
	a, b uint
	text string
}

type rowEntry struct {
	value   any
	version uint64
	expires time.Time
}

// 화면마다 여러 번 읽지만 드물게 바뀌는 행을 기억한다. 관련 테이블에 쓰기가 있으면 모두 버린다.
// 가득 차면 최근에 저장하지 않은 절반부터 잊는다.
type rowMemory struct {
	limit       int
	mu          sync.RWMutex
	recent, old map[rowKey]rowEntry
	bytes       int
}

var (
	rows  = &rowMemory{limit: maxRememberedRows, recent: map[rowKey]rowEntry{}}
	lists = &rowMemory{limit: maxRememberedLists, recent: map[rowKey]rowEntry{}}
)

func (m *rowMemory) find(key rowKey, version uint64) (any, bool) {
	m.mu.RLock()
	entry, ok := m.recent[key]
	if !ok {
		entry, ok = m.old[key]
	}
	m.mu.RUnlock()
	if !ok || entry.version != version || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.value, true
}

func (m *rowMemory) save(key rowKey, entry rowEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	size := roughSize(entry.value)
	if size > maxRememberedBytes/8 {
		return
	}
	if len(m.recent) >= m.limit/2 || m.bytes+size > maxRememberedBytes/2 {
		m.old, m.recent, m.bytes = m.recent, map[rowKey]rowEntry{}, 0
	}
	m.recent[key] = entry
	m.bytes += size
}

func roughSize(value any) int {
	size := bytesPerItem
	switch items := value.(type) {
	case []models.BoardListItem:
		for i := range items {
			size += len(items[i].Content)
		}
	case models.BoardListItem:
		size += len(items.Content)
	case []models.CommentItem:
		for i := range items {
			size += len(items[i].Content)
		}
	case []models.HomePostItem:
		for i := range items {
			size += len(items[i].Content)
		}
	case []models.BoardWriterLatestComment:
		for i := range items {
			size += len(items[i].Content)
		}
	}
	if kind := reflect.TypeOf(value).Kind(); kind == reflect.Slice || kind == reflect.Map {
		size += reflect.ValueOf(value).Len() * bytesPerItem
	}
	return size
}

// version은 읽기 전에 구한 것이어야 한다. 읽는 사이 바뀌었다면 저장해도 다음에 맞지 않아 쓰이지 않는다.
// 돌려주는 값은 여러 요청이 함께 쓰므로 고치지 않는다. load가 false를 돌려주면 저장하지 않는다.
func remember[T any](key rowKey, lifetime time.Duration, load func() (T, bool), tables ...models.Table) T {
	return rememberIn(rows, key, lifetime, load, tables...)
}

func rememberIn[T any](memory *rowMemory, key rowKey, lifetime time.Duration, load func() (T, bool), tables ...models.Table) T {
	version, tracked := models.TablesVersion(key.db, tables...)
	return rememberAt(memory, key, version, tracked, lifetime, load)
}

func rememberAt[T any](memory *rowMemory, key rowKey, version uint64, tracked bool, lifetime time.Duration, load func() (T, bool)) T {
	if tracked {
		if value, ok := memory.find(key, version); ok {
			return value.(T)
		}
	}
	value, ok := load()
	if tracked && ok {
		memory.save(key, rowEntry{value: value, version: version, expires: time.Now().Add(lifetime)})
	}
	return value
}

// 글 묶음이나 글 번호 묶음으로 찾은 결과를 기억한다. 관련 테이블에 쓰기가 없을 때 같은 묶음을 다시 찾으면 그대로 준다.
// 글 번호, 조건, 열람자처럼 결과를 바꾸는 값은 모두 parts에 숫자로 넣는다. 돌려주는 값은 함께 쓰므로 고치지 않는다.
func rememberList[T any](db *sql.DB, kind string, parts []any, load func() (T, error), tables ...models.Table) (T, error) {
	var failure error
	result := rememberIn(lists, rowKey{db: db, kind: kind, text: fmt.Sprint(parts)}, quietRowLifetime, func() (T, bool) {
		loaded, err := load()
		failure = err
		return loaded, err == nil
	}, tables...)
	return result, failure
}

// 글 하나에 딸린 결과를 기억한다. 다른 글에 댓글이 달려도 그대로 쓴다.
func rememberPost[T any](db *sql.DB, kind string, postUid uint, parts []any, load func() (T, error), tables ...models.Table) (T, error) {
	var failure error
	version, tracked := models.PostVersion(db, postUid, tables...)
	result := rememberAt(lists, rowKey{db: db, kind: kind, a: postUid, text: fmt.Sprint(parts)}, version, tracked, quietRowLifetime, func() (T, bool) {
		loaded, err := load()
		failure = err
		return loaded, err == nil
	})
	return result, failure
}
