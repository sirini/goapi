package repositories_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
	"github.com/sirini/goapi/pkg/models"
)

func TestPreparedQueriesAreReusedAndEvicted(t *testing.T) {
	db, prefix := testdb.Open(t)
	db.SetMaxOpenConns(1)
	status := func(name string) (value int) {
		t.Helper()
		var ignored string
		if err := db.QueryRow("SHOW SESSION STATUS LIKE '"+name+"'").Scan(&ignored, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := status("Com_stmt_prepare")
	for i := range 5 {
		if got := testdb.Count(t, db, prefix, "SELECT ? + 1", i); got != i+1 {
			t.Fatalf("got %d, want %d", got, i+1)
		}
	}
	if prepared := status("Com_stmt_prepare") - before; prepared != 1 {
		t.Fatalf("prepared %d times, want 1", prepared)
	}
	for i := range 200 {
		if got := testdb.Count(t, db, prefix, fmt.Sprintf("SELECT ? + %d", i), 1); got != i+1 {
			t.Fatalf("got %d, want %d", got, i+1)
		}
	}
	if open := status("Com_stmt_prepare") - status("Com_stmt_close"); open > 64 {
		t.Fatalf("%d statements are left open", open)
	}
}

func TestPreparedQueriesWorkInTransactionsErrorsAndConcurrency(t *testing.T) {
	db, prefix := testdb.Open(t)
	user := testdb.Exec(t, db, prefix, "INSERT INTO {p}user (id, name, password, profile, level, point, signature, signup, signin, blocked) VALUES ('p@example.com', '이름😀', '', '', 1, 0, '', 0, 0, 0)")
	query := testdb.Q(prefix, "SELECT name FROM {p}user WHERE uid = ? AND name LIKE ? LIMIT ?")
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(testdb.Q(prefix, "UPDATE {p}user SET name = ? WHERE uid = ?"), "바뀐 이름😀", user); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		var name string
		if err := tx.QueryRow(query, user, "%이름😀", uint(1)).Scan(&name); err != nil || name != "바뀐 이름😀" {
			t.Fatalf("inside the transaction: %q, %v", name, err)
		}
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		var name string
		if err := db.QueryRow("SELECT missing FROM nowhere WHERE a = ?", 1).Scan(&name); err == nil || err == sql.ErrNoRows {
			t.Fatalf("a broken query must report its error: %v", err)
		}
	}
	var group sync.WaitGroup
	for range 40 {
		group.Go(func() {
			for range 20 {
				var name string
				if err := db.QueryRow(query, user, "%이름😀", 1).Scan(&name); err != nil || name != "이름😀" {
					t.Errorf("got %q, %v", name, err)
					return
				}
			}
		})
	}
	group.Wait()
}

func TestFeaturedBadgesFollowAwardsAndDefinitions(t *testing.T) {
	db, prefix := testdb.Open(t)
	repo := repositories.NewNuboBadgeRepository(db)
	names := func() string {
		t.Helper()
		badges, err := repo.FindFeaturedForUsers([]uint{1, 2})
		if err != nil {
			t.Fatal(err)
		}
		result := ""
		for _, badge := range badges[1] {
			result += badge.Name
		}
		if len(badges[2]) != 0 {
			t.Fatalf("user 2 has no badges: %+v", badges[2])
		}
		return result
	}
	testdb.Exec(t, db, prefix, "DELETE FROM {p}user_badge")
	definition := models.BadgeDefinition{Key: "lab", Name: "처음", IconKey: "star", ShowInline: true}
	if err := repo.CreateDefinition(definition); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "" {
		t.Fatalf("got %q before the award", got)
	}
	if _, err := repo.Award(models.BadgeAwardParam{UserUid: 1, BadgeKey: "lab", GrantSource: "admin"}); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "처음" {
		t.Fatalf("got %q after the award", got)
	}
	definition.Name = "나중"
	if _, err := repo.UpdateDefinition(definition); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "나중" {
		t.Fatalf("got %q after the rename", got)
	}
}
