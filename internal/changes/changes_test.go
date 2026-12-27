package changes

import "testing"

func TestSinceReturnsOnlyNewChangesAndResetsWhenHistoryIsMissing(t *testing.T) {
	start := Since("", 0)
	if !start.Reset {
		t.Fatal("다른 실행의 번호는 초기화해야 한다")
	}
	Begin()
	End(Change{Board: "free", Post: 7})
	Begin()
	End(Change{})
	got := Since(start.Boot, start.Seq)
	if got.Reset || len(got.Changes) != 2 || got.Changes[0].Post != 7 || got.Changes[1].Board != "" || got.Seq != start.Seq+2 {
		t.Fatalf("got %+v", got)
	}
	if again := Since(start.Boot, got.Seq); again.Reset || len(again.Changes) != 0 {
		t.Fatalf("got %+v", again)
	}
	for range keep + 1 {
		Begin()
		End(Change{Board: "free"})
	}
	if late := Since(start.Boot, got.Seq); !late.Reset {
		t.Fatal("기록보다 오래된 번호는 초기화해야 한다")
	}
	if future := Since(start.Boot, got.Seq+10_000); !future.Reset {
		t.Fatal("앞선 번호는 초기화해야 한다")
	}
}

func TestSettingNeverServesValuesFromBeforeAChange(t *testing.T) {
	EnableSettings()
	t.Cleanup(DisableSettings)
	value, loads := 1, 0
	read := func() int {
		return Setting("k", func() (int, bool) { loads++; return value, true })
	}
	read()
	if read(); loads != 1 {
		t.Fatalf("loads = %d", loads)
	}

	// 처리 중에는 방금 바꾼 값을 그대로 읽는다.
	Begin()
	value = 2
	if got := read(); got != 2 {
		t.Fatalf("처리 중 got %d", got)
	}
	End(Change{})
	if got := read(); got != 2 {
		t.Fatalf("처리 뒤 got %d", got)
	}

	// 읽는 사이에 변경이 끝나면 읽은 값을 저장하지 않는다.
	Begin()
	End(Change{})
	Setting("k", func() (int, bool) {
		Begin()
		value = 3
		End(Change{})
		return 2, true
	})
	if got := read(); got != 3 {
		t.Fatalf("경합 뒤 got %d", got)
	}

	// 글과 댓글은 설정을 바꾸지 않는다.
	loads = 0
	Begin()
	End(Change{Board: "free", Post: 1})
	if read(); loads != 0 {
		t.Fatal("글 변경으로 설정을 다시 읽었다")
	}

	// 실패한 읽기는 저장하지 않는다.
	failed := 0
	for range 2 {
		Setting("bad", func() (int, bool) { failed++; return 0, false })
	}
	if failed != 2 {
		t.Fatalf("failed = %d", failed)
	}
}
