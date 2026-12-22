package utils

import (
	"sync"
	"time"
)

const attemptLimiterMaxKeys = 50000

type attemptRecord struct {
	count   int
	expires time.Time
}

// AttemptLimiter는 키별 실패 횟수를 일정 시간 동안 기억해 무차별 대입을 막는다.
// GOAPI는 단일 프로세스로 동작하므로 메모리에만 보관한다.
type AttemptLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	records map[string]attemptRecord
}

func NewAttemptLimiter(max int, window time.Duration) *AttemptLimiter {
	return &AttemptLimiter{max: max, window: window, records: make(map[string]attemptRecord)}
}

// Reserve는 시도 한 번을 미리 차감하고 허용 여부를 반환한다.
// 검증 전에 차감해야 동시에 보낸 요청들이 한도를 넘지 못한다.
func (l *AttemptLimiter) Reserve(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[key]
	if !exists || !now.Before(record.expires) {
		if !exists && len(l.records) >= attemptLimiterMaxKeys {
			l.evict(now)
		}
		record = attemptRecord{expires: now.Add(l.window)}
	}
	if record.count >= l.max {
		return false
	}
	record.count++
	l.records[key] = record
	return true
}

// Reset은 검증에 성공한 키의 실패 기록을 지운다.
func (l *AttemptLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.records, key)
}

// 만료된 기록을 정리하고, 그래도 가득 차 있으면 임의의 기록 하나를 비운다.
func (l *AttemptLimiter) evict(now time.Time) {
	for key, record := range l.records {
		if !now.Before(record.expires) {
			delete(l.records, key)
		}
	}
	if len(l.records) < attemptLimiterMaxKeys {
		return
	}
	for key := range l.records {
		delete(l.records, key)
		return
	}
}
