package database

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

// 分支侧的 agent_runtime_configs 迁移与主线已发布迁移两次撞号：初版占 120（撞主线 120
// drama_batch_pipeline），第一次让位到分支侧 124；上游发布 124~126 后再让位到 127。
// 已经按任一旧号（120 + v120、分支侧 124 + v124）记账的库必须由账本归一**自动改写**，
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
	if err := db.First(&old, "version = ?", 120).Error; err == nil {
		t.Error("旧号 120 上的旧身份记录应已被改走，不该残留")
	}
}

// 第一次让位（120 → 分支侧 124）之后、上游发布 124~126 之前部署的库：账本上是分支侧 124 身份，
// 升级到合并后的构建要被自动改写到 127，随后主线的 124~126 照常补跑。
func TestNormalizeAgentRuntimeConfigsMigrationRewritesBranchSide124(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-branch-124")
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&schemaMigration{Version: 124, Name: "agent_runtime_configs", Checksum: "sha256:agent-runtime-configs-v124-20261206", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}

	if err := normalizeAgentRuntimeConfigsMigration(db); err != nil {
		t.Fatalf("归一化分支侧 124 账本应成功：%v", err)
	}

	var moved schemaMigration
	if err := db.First(&moved, "version = ?", agentRuntimeConfigsMigrationVersion).Error; err != nil {
		t.Fatalf("新号 %d 应有记录：%v", agentRuntimeConfigsMigrationVersion, err)
	}
	if moved.Name != agentRuntimeConfigsMigrationName || moved.Checksum != agentRuntimeConfigsMigrationChecksum {
		t.Errorf("新身份不对：实际 %s / %s", moved.Name, moved.Checksum)
	}
	if !moved.AppliedAt.Equal(stamp) {
		t.Errorf("改号不应改动 applied_at：期望 %s，实际 %s", stamp, moved.AppliedAt)
	}
	var old schemaMigration
	if err := db.First(&old, "version = ?", 124).Error; err == nil {
		t.Error("旧号 124 上的分支侧身份记录应已被改走，不该残留")
	}
}

func TestNormalizeAgentRuntimeConfigsMigrationLeavesPublishedChainAlone(t *testing.T) {
	db := newLedgerDB(t, "agent-runtime-configs-published")
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	// 主线已发布的 120 与 124：名字与校验和都不是分支侧历史身份 → 一律不动。
	if err := db.Create(&schemaMigration{Version: 120, Name: "drama_batch_pipeline", Checksum: "sha256:drama-batch-pipeline-v120", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&schemaMigration{Version: 124, Name: "task_resource_references", Checksum: "sha256:task-resource-references-v124", AppliedAt: stamp}).Error; err != nil {
		t.Fatal(err)
	}
	if err := normalizeAgentRuntimeConfigsMigration(db); err != nil {
		t.Fatalf("非旧身份应原样放过：%v", err)
	}
	var drama schemaMigration
	if err := db.First(&drama, "version = ?", 120).Error; err != nil {
		t.Fatalf("主线 120 应仍在：%v", err)
	}
	if drama.Name != "drama_batch_pipeline" || drama.Checksum != "sha256:drama-batch-pipeline-v120" {
		t.Errorf("主线 120 不该被改动，实际 %s / %s", drama.Name, drama.Checksum)
	}
	var references schemaMigration
	if err := db.First(&references, "version = ?", 124).Error; err != nil {
		t.Fatalf("主线 124 应仍在：%v", err)
	}
	if references.Name != "task_resource_references" || references.Checksum != "sha256:task-resource-references-v124" {
		t.Errorf("主线 124 不该被改动，实际 %s / %s", references.Name, references.Checksum)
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
	// 已经有更晚的迁移记录 → 那种库的后续迁移已跑过，手工核对比自动猜安全。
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
