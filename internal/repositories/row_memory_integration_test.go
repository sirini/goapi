package repositories_test

import (
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestRememberedUserFollowsEveryKindOfWrite(t *testing.T) {
	db, prefix := testdb.Open(t)
	insert := "INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked) VALUES (?, ?, '', '', 1, 10, '', 0, 0, 0)"
	user := testdb.Exec(t, db, prefix, insert, "a@example.com", "가")
	auth := repositories.NewNuboAuthRepository(db)
	users := repositories.NewNuboUserRepository(db)
	want := func(step string, name string, level int, point int, blocked bool) {
		t.Helper()
		for range 2 {
			info := auth.FindMyInfoByUid(user)
			gotLevel, gotPoint := users.GetUserLevelPoint(user)
			if info.Name != name || info.Blocked != blocked || gotLevel != level || gotPoint != point {
				t.Fatalf("%s: got %+v, level %d, point %d", step, info, gotLevel, gotPoint)
			}
		}
	}
	want("insert", "가", 1, 10, false)

	testdb.Exec(t, db, prefix, "UPDATE {p}user SET blocked = 1 WHERE uid = ?", user)
	want("update", "가", 1, 10, true)

	stmt, err := db.Prepare(testdb.Q(prefix, "UPDATE `{p}user` SET level = ?, blocked = 0 WHERE uid = ?"))
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	for level := 2; level < 4; level++ {
		if _, err := stmt.Exec(level, user); err != nil {
			t.Fatal(err)
		}
		want("prepared update", "가", level, 10, false)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(testdb.Q(prefix, "UPDATE {p}user SET point = 77 WHERE uid = ?"), user); err != nil {
		t.Fatal(err)
	}
	// 끝나지 않은 묶음은 아직 보이지 않고, 그때 읽어 기억한 값이 끝난 뒤까지 남지 않아야 한다.
	want("open transaction", "가", 3, 10, false)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	want("commit", "가", 3, 77, false)

	testdb.Exec(t, db, prefix, "DELETE FROM {p}user WHERE uid = ?", user)
	if info := auth.FindMyInfoByUid(user); info.Uid != 0 {
		t.Fatalf("a deleted user is still there: %+v", info)
	}
	again := testdb.Exec(t, db, prefix, insert, "b@example.com", "나")
	if info := auth.FindMyInfoByUid(again); info.Name != "나" {
		t.Fatalf("a new user is missing: %+v", info)
	}
}

func TestRememberedBlocksAndNotificationsFollowWrites(t *testing.T) {
	db, prefix := testdb.Open(t)
	insert := "INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked) VALUES (?, ?, '', '', 1, 10, '', 0, 0, 0)"
	first, second := testdb.Exec(t, db, prefix, insert, "a@example.com", "가"), testdb.Exec(t, db, prefix, insert, "b@example.com", "나")
	board := repositories.NewNuboBoardRepository(db)
	view := repositories.NewNuboBoardViewRepository(db, board)
	users := repositories.NewNuboUserRepository(db)
	blocked := func(want bool) {
		t.Helper()
		if view.AreUsersBlocked(first, second) != want || view.AreUsersBlocked(second, first) != want {
			t.Fatalf("blocked must be %v in both directions", want)
		}
	}
	blocked(false)
	if err := users.InsertBlackList(second, first); err != nil {
		t.Fatal(err)
	}
	blocked(true)
	testdb.Exec(t, db, prefix, "DELETE FROM {p}user_black_list WHERE user_uid = ?", second)
	blocked(false)

	noti := repositories.NewNuboNotiRepository(db)
	list := func() []models.NotificationItem {
		t.Helper()
		items, err := noti.FindNotificationByUserUid(first, 10)
		if err != nil || items == nil {
			t.Fatalf("items %v, err %v", items, err)
		}
		return items
	}
	if len(list()) != 0 {
		t.Fatal("no notifications yet")
	}
	noti.InsertNotification(models.InsertNotificationParam{ActionUserUid: second, TargetUserUid: first})
	items := list()
	if len(items) != 1 || items[0].Checked || items[0].FromUser.Name != "나" {
		t.Fatalf("got %+v", items)
	}
	items[0].Checked = true // 받은 쪽이 고쳐도 기억한 값은 그대로다
	if list()[0].Checked {
		t.Fatal("callers must not share the list")
	}
	noti.UpdateAllChecked(first)
	if !list()[0].Checked {
		t.Fatal("the read mark is missing")
	}
}
