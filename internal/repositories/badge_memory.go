package repositories

import (
	"sync"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

const (
	// 배지를 주거나 고치면 바로 잊는다. 데이터베이스를 직접 고친 경우를 위해 1분마다 다시 읽는다.
	featuredBadgeLifetime = time.Minute
	maxFeaturedBadgeUsers = 50_000
)

type featuredEntry struct {
	badges  []models.UserBadge
	expires time.Time
}

type featuredBadges struct {
	mu    sync.RWMutex
	users map[uint]featuredEntry
	// 배지가 바뀔 때마다 오른다. 바뀌기 전에 읽은 결과를 바뀐 뒤에 저장하지 않게 한다.
	version uint64
}

func newFeaturedBadges() *featuredBadges {
	return &featuredBadges{users: map[uint]featuredEntry{}}
}

// 기억하는 회원의 배지와 아직 모르는 회원을 나눠 준다.
func (f *featuredBadges) find(userUids []uint) (map[uint][]models.UserBadge, []uint, uint64) {
	found := make(map[uint][]models.UserBadge)
	var missing []uint
	now := time.Now()
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, userUid := range userUids {
		entry, ok := f.users[userUid]
		if !ok || now.After(entry.expires) {
			missing = append(missing, userUid)
		} else if len(entry.badges) > 0 {
			// 받은 쪽이 목록을 늘려도 기억한 값은 바뀌지 않게 한다.
			found[userUid] = entry.badges[:len(entry.badges):len(entry.badges)]
		}
	}
	return found, missing, f.version
}

func (f *featuredBadges) save(userUids []uint, loaded map[uint][]models.UserBadge, version uint64) {
	expires := time.Now().Add(featuredBadgeLifetime)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.version != version {
		return
	}
	if len(f.users)+len(userUids) > maxFeaturedBadgeUsers {
		clear(f.users)
	}
	for _, userUid := range userUids {
		f.users[userUid] = featuredEntry{badges: loaded[userUid], expires: expires}
	}
}

func (f *featuredBadges) forget(userUid uint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version++
	delete(f.users, userUid)
}

func (f *featuredBadges) forgetAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version++
	clear(f.users)
}
