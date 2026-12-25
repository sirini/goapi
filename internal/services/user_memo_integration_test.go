package services

import (
	"errors"
	"strings"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestUserMemoMySQL(t *testing.T) {
	db, prefix := testdb.Open(t)
	service := NewNuboUserMemoService(repositories.NewRepository(db))
	me := testdb.User(t, db, prefix, "me", 1, 1)
	other := testdb.User(t, db, prefix, "other", 1, 1)
	target := testdb.User(t, db, prefix, "troll", 1, 1)
	save := func(user uint, uid uint, memo string) (models.UserMemo, error) {
		return service.SaveMemo(user, models.UserMemoParam{TargetUserUid: uid, Memo: memo})
	}

	memo, err := save(me, target, "  분탕 <주의>\n조심 ")
	if err != nil || memo.Memo != "분탕 &lt;주의&gt; 조심" || memo.Name != memo.FirstName || memo.Name == "" {
		t.Fatalf("saved memo = %+v, %v", memo, err)
	}
	firstName := memo.Name

	// 상대가 이름을 바꿔도 같은 메모가 따라가고, 메모를 고쳐도 처음 이름은 남는다.
	testdb.Exec(t, db, prefix, "UPDATE {p}user SET name = 'renamed' WHERE uid = ?", target)
	if memo, err = save(me, target, "여전함"); err != nil || memo.Name != "renamed" || memo.FirstName != firstName {
		t.Fatalf("memo after rename = %+v, %v", memo, err)
	}
	memos, err := service.GetMemos(me)
	if err != nil || len(memos) != 1 || memos[0] != memo {
		t.Fatalf("memos = %+v, %v; want %+v", memos, err, memo)
	}
	for _, user := range []uint{other, target} {
		if memos, err := service.GetMemos(user); err != nil || len(memos) != 0 {
			t.Fatalf("a private memo was shown to member %d: %+v, %v", user, memos, err)
		}
	}

	for name, run := range map[string]func() error{
		"myself":   func() error { _, err := save(me, me, "a"); return err },
		"guest":    func() error { _, err := save(0, target, "a"); return err },
		"too long": func() error { _, err := save(me, target, strings.Repeat("가", 101)); return err },
	} {
		if err := run(); !errors.Is(err, ErrMemoInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 특수문자가 가장 길게 바뀌는 메모도 저장된다.
	if _, err := save(me, target, strings.Repeat("\"", 100)); err != nil {
		t.Fatalf("longest escaped memo: %v", err)
	}
	if _, err := save(me, 999999, "a"); !errors.Is(err, repositories.ErrMemoTarget) {
		t.Fatalf("missing member = %v", err)
	}
	if _, err := save(me, target, " "); err != nil {
		t.Fatal(err)
	}
	if memos, _ := service.GetMemos(me); len(memos) != 0 {
		t.Fatalf("an empty memo did not remove it: %+v", memos)
	}
}
