package repositories

import (
	"database/sql"
	"sync"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

const (
	maxRememberedRows = 50_000
	// 이 서버를 거친 변경은 바로 반영된다. DB를 직접 고친 경우만 이만큼 늦는다.
	// 회원은 정지 여부가 들어 있어 짧게 둔다.
	userRowLifetime  = 5 * time.Second
	quietRowLifetime = time.Minute
)

type rowKey struct {
	db   *sql.DB
	kind string
	a, b uint
}

type rowEntry struct {
	value   any
	version uint64
	expires time.Time
}

// 화면마다 여러 번 읽지만 드물게 바뀌는 행을 기억한다. 관련 테이블에 쓰기가 있으면 모두 버린다.
// 가득 차면 최근에 저장하지 않은 절반부터 잊는다.
type rowMemory struct {
	mu          sync.RWMutex
	recent, old map[rowKey]rowEntry
}

var rows = &rowMemory{recent: map[rowKey]rowEntry{}}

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
	if len(m.recent) >= maxRememberedRows/2 {
		m.old, m.recent = m.recent, map[rowKey]rowEntry{}
	}
	m.recent[key] = entry
}

// version은 읽기 전에 구한 것이어야 한다. 읽는 사이 바뀌었다면 저장해도 다음에 맞지 않아 쓰이지 않는다.
// 돌려주는 값은 여러 요청이 함께 쓰므로 고치지 않는다. load가 false를 돌려주면 저장하지 않는다.
func remember[T any](key rowKey, lifetime time.Duration, load func() (T, bool), tables ...models.Table) T {
	version, tracked := models.TablesVersion(key.db, tables...)
	if tracked {
		if value, ok := rows.find(key, version); ok {
			return value.(T)
		}
	}
	value, ok := load()
	if tracked && ok {
		rows.save(key, rowEntry{value: value, version: version, expires: time.Now().Add(lifetime)})
	}
	return value
}
