package main

import (
	"strings"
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

func TestTargetAllowsBothMigrationLedgers(t *testing.T) {
	tables := []string{"schema_migrations", "yingce_schema_migrations"}
	for _, item := range migrations() {
		tables = append(tables, item.name)
	}
	if err := validateTargetTableNames(tables); err != nil {
		t.Fatal(err)
	}
	if err := validateTargetTableNames(append(tables, "unexpected_table")); err == nil {
		t.Fatal("unexpected table accepted")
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

func TestFullMigrationRepeatsWithoutLosingStoredValues(t *testing.T) {
	open := func() *gorm.DB {
		t.Helper()
		db, err := database.Open(database.Config{Driver: "sqlite", DataDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })
		return db
	}
	source, target := open(), open()
	if err := database.MigrateSchema(source); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE id_sequences SET value = 41 WHERE name = 'id:CHANNEL'`,
		`DELETE FROM mcp_server_templates WHERE id = 'builtin-exa'`,
		`UPDATE skill_curation_settings SET enabled = true, revision = 3 WHERE id = 1`,
		`UPDATE skill_curation_roots SET name = 'Edited' WHERE id = 'drama'`,
		`UPDATE douyin_settings SET interval_hours = 12, max_pages = 3 WHERE id = 1`,
		`INSERT INTO douyin_points (id,collected,plays) VALUES ('sample',1,40),('sample',2,50)`,
		`INSERT INTO video_replication_projects (id,prompt) VALUES ('legacy','preserved')`,
		`INSERT INTO channel_websites (id,name,deleted_at) VALUES ('archived','deleted site',CURRENT_TIMESTAMP)`,
	} {
		if err := source.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := target.Transaction(prepareEmptyTarget); err != nil {
		t.Fatal(err)
	}
	// Check physical tables, not just agreement between two Go lists.
	var tables []string
	if err := target.Raw(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	if err := validateTargetTableNames(tables); err != nil {
		t.Fatal(err)
	}
	for _, copyRows := range []bool{true, false} {
		for _, m := range migrations() {
			if _, err := m.run(source, target, copyRows); err != nil {
				t.Fatalf("%s copy=%v: %v", m.name, copyRows, err)
			}
		}
	}
	for _, sql := range []string{
		`SELECT COUNT(*) FROM video_replication_projects WHERE id='legacy' AND execution_json IS NULL AND auto_lease_token IS NULL AND auto_lease_until IS NULL`,
		`SELECT COUNT(*) FROM channel_websites WHERE id='archived' AND deleted_at IS NOT NULL`,
		`SELECT COUNT(*) FROM skill_curation_roots WHERE id='drama' AND name='Edited'`,
		`SELECT COUNT(*) FROM douyin_settings WHERE id=1 AND interval_hours=12 AND max_pages=3`,
		`SELECT COUNT(*) FROM douyin_points WHERE id='sample' AND collected=1 AND plays=40`,
		`SELECT COUNT(*) FROM douyin_points WHERE id='sample' AND collected=2 AND plays=50`,
		`SELECT COUNT(*) FROM skill_curation_settings WHERE id=1 AND enabled AND revision=3`,
		`SELECT COUNT(*) FROM id_sequences WHERE name='id:CHANNEL' AND value=41`,
		`SELECT NOT EXISTS (SELECT 1 FROM mcp_server_templates WHERE id='builtin-exa')`,
	} {
		var count int64
		if err := target.Raw(sql).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("stored value mismatch: count=%d err=%v: %s", count, err, sql)
		}
	}
	if err := target.Exec(`UPDATE video_replication_projects SET execution_json = '' WHERE id = 'legacy'`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := migrateTable[model.VideoReplicationProject]("video_replication_projects").run(source, target, false); err == nil || !strings.Contains(err.Error(), "execution_json") {
		t.Fatalf("empty string accepted in place of NULL: %v", err)
	}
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
