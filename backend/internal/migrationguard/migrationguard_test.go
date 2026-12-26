package migrationguard

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestEnsureNoActiveTasks(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:migrationguard?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	if err := EnsureNoActiveTasks(db, nil); err != nil {
		t.Fatalf("empty ids: %v", err)
	}
	if err := EnsureNoActiveTasks(db, []string{"model-a"}); err != nil {
		t.Fatalf("no tasks: %v", err)
	}
	tasks := []model.Task{
		{ID: "queued", UserID: "u", LogicalModelID: "model-a", Status: model.TaskStatusQueued},
		{ID: "running", UserID: "u", LogicalModelID: "model-a", Status: model.TaskStatusRunning},
		{ID: "done", UserID: "u", LogicalModelID: "model-b", Status: model.TaskStatusSucceeded},
	}
	if err := db.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	err = EnsureNoActiveTasks(db, []string{"model-a", "model-a", "model-b"})
	if err == nil {
		t.Fatal("active tasks must block migration")
	}
	var activeErr *ActiveTasksError
	if !errors.As(err, &activeErr) {
		t.Fatalf("error type = %T: %v", err, err)
	}
	if activeErr.Count() != 2 {
		t.Fatalf("active count = %d", activeErr.Count())
	}
	if err := EnsureNoActiveTasks(db, []string{"model-b"}); err != nil {
		t.Fatalf("succeeded task must not block: %v", err)
	}
}

func TestDecodeLegacyModelIDs(t *testing.T) {
	if _, err := DecodeLegacyModelIDs(`{"broken":`); err == nil {
		t.Fatal("invalid JSON must return an error")
	}
	if ids, err := DecodeLegacyModelIDs("  "); err != nil || len(ids) != 0 {
		t.Fatalf("blank value: %v %v", ids, err)
	}
	if ids, err := DecodeLegacyModelIDs(`["old-a","old-b"]`); err != nil || len(ids) != 2 || ids[0] != "old-a" {
		t.Fatalf("valid value: %v %v", ids, err)
	}
}

func TestMigrationAdmin(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:migrationguard-admin?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrationAdmin(db); err == nil {
		t.Fatal("missing admin must return an error")
	}
	if err := db.Create(&model.User{ID: "admin", Username: "admin", Role: model.UserRoleAdmin}).Error; err != nil {
		t.Fatal(err)
	}
	actor, err := MigrationAdmin(db)
	if err != nil || actor.ID != "admin" {
		t.Fatalf("admin = %v %v", actor, err)
	}
}
