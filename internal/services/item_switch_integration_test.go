package services

import (
	"testing"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/testdb"
)

func TestItemSwitchMySQL(t *testing.T) {
	db, _ := testdb.Open(t)
	service := NewService(repositories.NewRepository(db))
	if !service.Item.Enabled() {
		t.Fatal("items must be on until the operator turns them off")
	}
	if err := service.Item.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if service.Item.Enabled() {
		t.Fatal("items stayed on after turning them off")
	}
	if err := service.Item.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if !service.Item.Enabled() {
		t.Fatal("items stayed off after turning them on again")
	}
}
