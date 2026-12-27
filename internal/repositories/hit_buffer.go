package repositories

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/pkg/models"
)

// 조회 수를 볼 때마다 디스크에 쓰지 않고 모았다가 한 번에 더한다.
// 서버가 갑자기 꺼지면 마지막 간격 동안의 조회 수만 잃는다.
const hitFlushInterval = 2 * time.Second

type hitBuffer struct {
	mu     sync.Mutex
	counts map[uint]uint
}

var (
	hitBuffersMu sync.Mutex
	hitBuffers   = map[*sql.DB]*hitBuffer{}
)

// StartHitBuffer는 이 DB의 조회 수를 모아 쓰기 시작한다. 돌려준 함수는 남은 조회 수를 쓰고 끝낸다.
func StartHitBuffer(db *sql.DB) (stop func()) {
	buffer := &hitBuffer{counts: make(map[uint]uint)}
	hitBuffersMu.Lock()
	hitBuffers[db] = buffer
	hitBuffersMu.Unlock()

	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(hitFlushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				buffer.flush(db)
			case <-done:
				return
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(done)
		<-finished
		// 이 뒤에 오는 조회는 바로 DB에 쓴다.
		hitBuffersMu.Lock()
		delete(hitBuffers, db)
		hitBuffersMu.Unlock()
		buffer.flush(db)
	})
}

func hitBufferOf(db *sql.DB) *hitBuffer {
	hitBuffersMu.Lock()
	defer hitBuffersMu.Unlock()
	return hitBuffers[db]
}

func (b *hitBuffer) add(postUid uint) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.counts[postUid]++
}

func (b *hitBuffer) flush(db *sql.DB) {
	b.mu.Lock()
	counts := b.counts
	b.counts = make(map[uint]uint)
	b.mu.Unlock()

	// 같은 횟수끼리 묶어 문장 수를 줄인다.
	groups := make(map[uint][]any)
	for postUid, count := range counts {
		groups[count] = append(groups[count], postUid)
	}
	for count, uids := range groups {
		for len(uids) > 0 {
			chunk := uids[:min(len(uids), 500)]
			uids = uids[len(chunk):]
			query := fmt.Sprintf("UPDATE %s%s %s? WHERE uid IN (?%s)",
				configs.Env.Prefix, models.TABLE_POST, models.PostHitUpdate, strings.Repeat(",?", len(chunk)-1))
			if _, err := db.Exec(query, append([]any{count}, chunk...)...); err != nil {
				log.Printf("hit: failed to save %d view counts: %v", len(chunk), err)
			}
		}
	}
}
