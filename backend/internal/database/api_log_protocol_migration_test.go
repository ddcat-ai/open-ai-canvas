package database

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestAPILogProtocolMigrationLeavesHistoricalIdentityUnknown(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec("CREATE TABLE api_call_logs (id TEXT PRIMARY KEY, model TEXT, api_format TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO api_call_logs (id, model, api_format) VALUES ('old', 'same-model', 'openai')").Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrateAPILogProtocol(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"protocol_plugin_id", "protocol_plugin_name", "protocol_plugin_version", "protocol_provider_id"} {
		if !db.Migrator().HasColumn(&model.ApiCallLog{}, column) {
			t.Fatalf("missing column %s", column)
		}
	}
	var row model.ApiCallLog
	if err := db.First(&row, "id = ?", "old").Error; err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(row.APICallProtocol)
	if err != nil || string(encoded) != "{}" || row.Model != "same-model" || row.APIFormat != "openai" {
		t.Fatalf("historical request changed: %s %q %q %v", encoded, row.Model, row.APIFormat, err)
	}
}
