package configs

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestEnsureUserLocaleSchemaAddsMissingColumn(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM information_schema\.COLUMNS`).
		WithArgs("nubo_user").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`ALTER TABLE nubo_user ADD COLUMN locale VARCHAR\(16\) NOT NULL DEFAULT '' AFTER signature`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	if err := ensureUserLocaleSchema(db, "nubo_"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureUserLocaleSchemaIsRepeatable(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM information_schema\.COLUMNS`).
		WithArgs("nubo_user").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	if err := ensureUserLocaleSchema(db, "nubo_"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
