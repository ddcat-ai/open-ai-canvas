package database

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

// 分支侧的 agent_runtime_configs 迁移曾占用 120，与主线已发布的 120（drama_batch_pipeline）撞号。
// 改号到 124 后，已经按旧号（120 + v120 校验和）记账的库必须由账本归一**自动改写**，
// 不让用户手工改库；并且改写要有明确的拒绝条件（别猜）。

func newLedgerDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + name + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestNormalizeAgentRuntimeConfigsMigrationRewritesLegacyLedgerRow(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-normalize")
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&schemaMigration{Version: 120, Name: "agent_runtime_configs", Checksum: "sha256:agent-runtime-configs-v120-20261206", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}

	if err := normalizeAgentRuntimeConfigsMigration(db); err != nil {
		t.Fatalf("归一化旧账本应成功：%v", err)
	}

	var moved schemaMigration
	if err := db.First(&moved, "version = ?", agentRuntimeConfigsMigrationVersion).Error; err != nil {
		t.Fatalf("新号 %d 应有记录：%v", agentRuntimeConfigsMigrationVersion, err)
	}
	if moved.Name != agentRuntimeConfigsMigrationName {
		t.Errorf("迁移名应为 %s，实际 %s", agentRuntimeConfigsMigrationName, moved.Name)
	}
	if moved.Checksum != agentRuntimeConfigsMigrationChecksum {
		t.Errorf("校验和应为 %s，实际 %s", agentRuntimeConfigsMigrationChecksum, moved.Checksum)
	}
	if !moved.AppliedAt.Equal(stamp) {
		t.Errorf("改号不应改动 applied_at：期望 %s，实际 %s", stamp, moved.AppliedAt)
	}
	var old schemaMigration
	if err := db.First(&old, "version = ?", agentRuntimeConfigsLegacyVersion).Error; err == nil {
		t.Error("旧号 120 上的旧身份记录应已被改走，不该残留")
	}
}

func TestNormalizeAgentRuntimeConfigsMigrationLeavesPublishedChainAlone(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-published")
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	// 主线已发布的 120：名字与校验和都不是分支侧旧身份 → 一律不动。
	if err := db.Create(&schemaMigration{Version: 120, Name: "drama_batch_pipeline", Checksum: "sha256:drama-batch-pipeline-v120", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	if err := normalizeAgentRuntimeConfigsMigration(db); err != nil {
		t.Fatalf("非旧身份应原样放过：%v", err)
	}
	var record schemaMigration
	if err := db.First(&record, "version = ?", 120).Error; err != nil {
		t.Fatalf("主线 120 应仍在：%v", err)
	}
	if record.Name != "drama_batch_pipeline" || record.Checksum != "sha256:drama-batch-pipeline-v120" {
		t.Errorf("主线 120 不该被改动，实际 %s / %s", record.Name, record.Checksum)
	}
}

func TestNormalizeAgentRuntimeConfigsMigrationRefusesWhenLaterRecordsExist(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-later")
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&schemaMigration{Version: 120, Name: "agent_runtime_configs", Checksum: "sha256:agent-runtime-configs-v120-20261206", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	// 已经有更晚的迁移记录 → 那种库的主线迁移已跑过，手工核对比自动猜安全。
	if err := db.Create(&schemaMigration{Version: 121, Name: "discover_canvases", Checksum: "sha256:discover-canvases-v121-20261205", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	if err := normalizeAgentRuntimeConfigsMigration(db); err == nil {
		t.Error("存在后续迁移记录时必须拒绝自动改写账本")
	}
}

func TestNormalizeAgentRuntimeConfigsMigrationRefusesWhenTableMissing(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-no-table")
	stamp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&schemaMigration{Version: 120, Name: "agent_runtime_configs", Checksum: "sha256:agent-runtime-configs-v120-20261206", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	// 表不完整 → 拒绝启动，让部署管理员从备份恢复，而不是让改写掩盖数据缺失。
	if err := normalizeAgentRuntimeConfigsMigration(db); err == nil {
		t.Error("目标表缺失时必须拒绝改写账本")
	}
}
