package main

import (
	"sync"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestMigrationListCoversSchemaModels(t *testing.T) {
	want := make(map[string]bool, len(database.Models()))
	cache := &sync.Map{}
	for _, value := range database.Models() {
		parsed, err := schema.Parse(value, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		want[parsed.Table] = false
	}
	for _, migration := range migrations() {
		if _, exists := want[migration.name]; !exists {
			t.Fatalf("migration list contains unknown table %q", migration.name)
		}
		if want[migration.name] {
			t.Fatalf("migration list contains duplicate table %q", migration.name)
		}
		want[migration.name] = true
	}
	for table, covered := range want {
		if !covered {
			t.Errorf("migration list is missing table %q", table)
		}
	}
}

func TestCanvasHistoryCompositeKeyMigration(t *testing.T) {
	source, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:history-migration-source?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	target, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:history-migration-target?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	for _, db := range []*gorm.DB{source, target} {
		if err := db.AutoMigrate(&model.Resource{}, &model.CanvasSnapshotResource{}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.Resource{ID: "resource"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	refs := []model.CanvasSnapshotResource{{SnapshotID: "b", ResourceID: "resource"}, {SnapshotID: "a", ResourceID: "resource"}}
	if err := source.Create(&refs).Error; err != nil {
		t.Fatal(err)
	}
	count, err := migrateTable[model.CanvasSnapshotResource]("canvas_snapshot_resources").run(source, target, true)
	if err != nil || count != 2 {
		t.Fatalf("history refs not copied/verified: %d %v", count, err)
	}
}

func TestDramaSettingsPresetMigration(t *testing.T) {
	open := func() *gorm.DB {
		t.Helper()
		db, err := database.Open(database.Config{Driver: "sqlite", DSN: t.TempDir() + "/presets.db"})
		if err != nil {
			t.Fatal(err)
		}
		connection, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		if err := db.AutoMigrate(&model.DramaSettingsPreset{}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	source, target := open(), open()
	preset := model.DramaSettingsPreset{ID: "saved", UserID: "owner", Name: "固定机位", SettingsJSON: `{"aspectRatio":"16:9"}`, BudgetMicrocredits: 12500}
	if err := source.Create(&preset).Error; err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations() {
		if migration.name == "drama_settings_presets" {
			count, err := migration.run(source, target, true)
			if err != nil || count != 1 {
				t.Fatalf("settings preset copy: %d rows, %v", count, err)
			}
			return
		}
	}
	t.Fatal("settings preset migration not registered")
}

func TestTaskResourceReferencesMigration(t *testing.T) {
	open := func() *gorm.DB {
		t.Helper()
		db, err := database.Open(database.Config{Driver: "sqlite", DSN: t.TempDir() + "/task-refs.db"})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := db.AutoMigrate(&model.Task{}, &model.TaskResourceReference{}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	source, target := open(), open()
	task := model.Task{ID: "task", UserID: "owner", ResourceReferencesIndexed: true}
	if err := source.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	references := []model.TaskResourceReference{
		{TaskID: task.ID, ResourceID: "shared", Role: model.TaskResourceInput},
		{TaskID: task.ID, ResourceID: "shared", Role: model.TaskResourceResult},
	}
	if err := source.Create(&references).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := migrateTable[model.Task]("tasks").run(source, target, true); err != nil {
		t.Fatal(err)
	}
	if count, err := migrateTable[model.TaskResourceReference]("task_resource_references").run(source, target, true); err != nil || count != len(references) {
		t.Fatalf("task resource reference copy: %d rows, %v", count, err)
	}
}

func TestMigrationDependencyOrder(t *testing.T) {
	positions := make(map[string]int)
	for i, migration := range migrations() {
		positions[migration.name] = i
	}
	for _, dependency := range [][2]string{
		{"channel_websites", "model_channels"},
		{"model_channels", "channel_catalog_snapshots"},
		{"channel_websites", "channel_protocol_selections"},
		{"channel_models", "channel_protocol_selections"},
		{"users", "channel_protocol_selections"},
		{"users", "mcp_connection_grants"},
		{"mcp_connections", "mcp_connection_grants"},
		{"users", "mcp_storage_usages"},
		{"users", "agent_storage_usages"},
		{"resource_objects", "resources"},
		{"resource_objects", "resource_object_pins"},
		{"canvas_transfer_exports", "canvas_transfer_imports"},
	} {
		parent, parentFound := positions[dependency[0]]
		child, childFound := positions[dependency[1]]
		if !parentFound || !childFound || parent >= child {
			t.Errorf("migration must copy %s before %s", dependency[0], dependency[1])
		}
	}
}
