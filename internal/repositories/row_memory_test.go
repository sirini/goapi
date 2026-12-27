package repositories

import (
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

func TestRowMemoryStaysWithinItsLimits(t *testing.T) {
	memory := &rowMemory{limit: 400, recent: map[rowKey]rowEntry{}}
	expires := time.Now().Add(time.Minute)
	post := func(size int) []models.HomePostItem {
		items := make([]models.HomePostItem, 1)
		items[0].Content = strings.Repeat("a", size)
		return items
	}
	for i := range uint(300) {
		memory.save(rowKey{a: i}, rowEntry{value: post(1 << 20), expires: expires})
		total := 0
		for _, saved := range []map[rowKey]rowEntry{memory.recent, memory.old} {
			for _, entry := range saved {
				total += roughSize(entry.value)
			}
		}
		if total > maxRememberedBytes {
			t.Fatalf("%d bytes after %d lists", total, i+1)
		}
		if _, ok := memory.find(rowKey{a: i}, 0); !ok {
			t.Fatalf("list %d was not kept", i)
		}
	}
	memory.save(rowKey{a: 999}, rowEntry{value: post(maxRememberedBytes / 4), expires: expires})
	if _, ok := memory.find(rowKey{a: 999}, 0); ok {
		t.Fatal("an oversized list was kept")
	}
	for i := range uint(5000) {
		memory.save(rowKey{b: i + 1}, rowEntry{value: i, expires: expires})
	}
	if kept := len(memory.recent) + len(memory.old); kept > 400 {
		t.Fatalf("%d entries", kept)
	}
}
