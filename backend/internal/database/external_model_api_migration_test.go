package database

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestMigrateSchemaV120AddsExternalAPIKeys(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropTable(&model.APIKey{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM schema_migrations WHERE version >= 120").Error; err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "existing-user", Username: "existing-user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("schema status: %+v, %v", status, err)
	}
	if !db.Migrator().HasIndex(&model.APIKey{}, "idx_api_keys_user_id") || !db.Migrator().HasIndex(&model.APIKey{}, "idx_api_keys_token_hash") {
		t.Fatal("missing API key indexes after upgrade")
	}
	if err := db.First(&model.User{}, "id = ?", user.ID).Error; err != nil {
		t.Fatalf("existing user after upgrade: %v", err)
	}
}
