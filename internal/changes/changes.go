// Package changes는 이 프로세스가 처리한 내용 변경을 세고 기록한다.
//
// 웹 서버는 기록을 읽어 관련된 화면만 새로 그리고, GOAPI는 거의 바뀌지 않는 설정을 메모리에 두고 쓴다.
package changes

import (
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Change는 무엇이 바뀌었는지 알려 준다. Board가 비어 있으면 무엇이 바뀌었는지 모르므로 전부 바뀐 것으로 본다.
type Change struct {
	Seq   uint64 `json:"seq"`
	Board string `json:"board,omitempty"`
	Post  uint   `json:"post,omitempty"`
}

// Snapshot은 since 이후의 기록이다. Reset이면 기록이 모자라므로 저장한 것을 모두 버려야 한다.
type Snapshot struct {
	Boot    string   `json:"boot"`
	Seq     uint64   `json:"seq"`
	Reset   bool     `json:"reset,omitempty"`
	Changes []Change `json:"changes,omitempty"`
}

const keep = 512

var (
	// 다시 시작하면 번호가 처음부터 시작하므로 실행할 때마다 다른 이름을 붙인다.
	boot = strconv.FormatInt(time.Now().UnixNano(), 36)

	mu     sync.Mutex
	seq    uint64
	recent []Change

	inflight   atomic.Int64
	generation atomic.Uint64
)

// Begin은 변경 요청을 시작할 때 부른다. 끝날 때까지 설정을 메모리에서 읽지 않는다.
func Begin() { inflight.Add(1) }

// End는 처리가 끝난 뒤에 부른다. 바뀌기 전 내용이 새 번호로 저장되지 않게 한다.
func End(change Change) {
	record(change)
	if change.Board == "" {
		generation.Add(1)
	}
	inflight.Add(-1)
}

func record(change Change) {
	mu.Lock()
	defer mu.Unlock()
	seq++
	change.Seq = seq
	recent = append(recent, change)
	if len(recent) > keep {
		recent = slices.Delete(recent, 0, len(recent)-keep)
	}
}

// Since는 since번 이후의 변경을 돌려준다.
func Since(name string, since uint64) Snapshot {
	mu.Lock()
	defer mu.Unlock()
	snapshot := Snapshot{Boot: boot, Seq: seq}
	if name != boot || since > seq || seq-since > uint64(len(recent)) {
		snapshot.Reset = true
		return snapshot
	}
	snapshot.Changes = slices.Clone(recent[len(recent)-int(seq-since):])
	return snapshot
}

// 이 프로세스 밖에서(설치 명령, DB 도구) 설정을 바꿔도 이 시간이 지나면 다시 읽는다.
const settingLifetime = 10 * time.Second

type setting struct {
	value      any
	generation uint64
	loaded     time.Time
}

var (
	enabled  atomic.Bool
	settings sync.Map
	stored   atomic.Int64
)

// 없는 게시판 이름 같은 임의의 키로 메모리가 늘지 않게 한다.
const maxSettings = 5000

// EnableSettings는 HTTP 변경 요청이 모두 Begin/End를 거치는 서버에서만 부른다.
func EnableSettings() { enabled.Store(true) }

// DisableSettings는 저장한 설정을 버리고 매번 DB에서 읽게 한다. 테스트에서 쓴다.
func DisableSettings() {
	enabled.Store(false)
	clearSettings()
}

func clearSettings() {
	settings.Clear()
	stored.Store(0)
}

// Setting은 거의 바뀌지 않는 설정을 메모리에서 읽는다. load가 false를 돌려주면(오류, 없는 값) 저장하지 않는다.
// 여러 요청이 같은 값을 함께 쓰므로 받은 쪽에서 슬라이스나 맵의 내용을 고치면 안 된다.
func Setting[T any](key string, load func() (T, bool)) T {
	if !enabled.Load() || inflight.Load() > 0 {
		value, _ := load()
		return value
	}
	now := generation.Load()
	if found, ok := settings.Load(key); ok {
		item := found.(setting)
		if item.generation == now && time.Since(item.loaded) < settingLifetime {
			return item.value.(T)
		}
	}
	value, ok := load()
	// 읽는 사이에 변경 요청이 시작되었거나 끝났으면 어느 쪽 값인지 알 수 없으므로 저장하지 않는다.
	if ok && inflight.Load() == 0 && generation.Load() == now {
		if _, replaced := settings.Swap(key, setting{value, now, time.Now()}); !replaced && stored.Add(1) > maxSettings {
			clearSettings()
		}
	}
	return value
}
