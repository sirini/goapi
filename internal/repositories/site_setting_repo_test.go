package repositories

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSiteSettingRepositoryCachesReadsAndInvalidatesOnWrite(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := NewNuboSiteSettingRepository(db)

	// Expect ONLY ONE SELECT for repeated GetAll + Get calls while cache is warm.
	mock.ExpectQuery(`SELECT setting_key, setting_value FROM .*site_setting`).
		WillReturnRows(sqlmock.NewRows([]string{"setting_key", "setting_value"}).
			AddRow("ai.enabled", "true").
			AddRow("ai.model", "gpt-6-luna"))

	all1, err := repo.GetAll()
	if err != nil || all1["ai.enabled"] != "true" {
		t.Fatalf("first GetAll failed: %v %+v", err, all1)
	}
	// Mutate caller's map and verify cache isolation.
	all1["ai.enabled"] = "mutated"

	val, ok, err := repo.Get("ai.enabled")
	if err != nil || !ok || val != "true" {
		t.Fatalf("cached Get failed: ok=%v val=%q err=%v", ok, val, err)
	}

	// Write must invalidate cache so next GetAll hits DB again.
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO .*site_setting`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := repo.SetMany(map[string]string{"ai.enabled": "false"}); err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`SELECT setting_key, setting_value FROM .*site_setting`).
		WillReturnRows(sqlmock.NewRows([]string{"setting_key", "setting_value"}).
			AddRow("ai.enabled", "false"))
	val2, ok2, err := repo.Get("ai.enabled")
	if err != nil || !ok2 || val2 != "false" {
		t.Fatalf("post-invalidation Get failed: ok=%v val=%q err=%v", ok2, val2, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
