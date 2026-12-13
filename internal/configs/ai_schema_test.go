package configs

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestEnsureSiteSettingAndAiUsageSchemas(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS nubo_site_setting`).WillReturnResult(sqlmock.NewResult(0, 0))
	if err := ensureSiteSettingSchema(db, "nubo_"); err != nil {
		t.Fatalf("ensureSiteSettingSchema failed: %v", err)
	}

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS nubo_ai_usage_log`).WillReturnResult(sqlmock.NewResult(0, 0))
	if err := ensureAiUsageSchema(db, "nubo_"); err != nil {
		t.Fatalf("ensureAiUsageSchema failed: %v", err)
	}

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM information_schema\.COLUMNS`).
		WithArgs("nubo_point_history").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`ALTER TABLE nubo_point_history ADD COLUMN created BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER point`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := ensurePointHistorySchema(db, "nubo_"); err != nil {
		t.Fatalf("ensurePointHistorySchema failed: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHasOpenAIProviderConfiguredSupportsCompatibleBaseURL(t *testing.T) {
	old := Env
	t.Cleanup(func() { Env = old })

	Env = Config{}
	if HasOpenAIProviderConfigured("") {
		t.Fatal("expected false when neither key nor base URL is set")
	}
	if !HasOpenAIProviderConfigured("http://llm.internal:8000/v1") {
		t.Fatal("expected true when base URL override is provided")
	}
	Env = Config{OpenaiBaseURL: "http://ollama.local:11434/v1"}
	if !HasOpenAIProviderConfigured("") {
		t.Fatal("expected true when env OpenaiBaseURL is set")
	}
}
