package database

import (
	"path/filepath"
	"testing"
)

// v1.8.7 上游迁移 106-108 顺延为本地 115-117；名称与校验和沿用上游字符串，
// 已发布的 1-114 编号不得重新编号。
func TestUpstreamV187MigrationIdentities(t *testing.T) {
	expected := []struct {
		version        int64
		name, checksum string
	}{
		{100, "ecommerce_round_history", "sha256:ecommerce-round-history-v93-20261109"},
		{108, "ecommerce_video_replication", "sha256:ecommerce-video-replication-v108-20261115"},
		{113, "image_usage_billing", "sha256:image-usage-billing-v105"},
		{114, "pose_library_kind", "sha256:pose-library-kind-v106"},
		{115, "team_workspaces", "sha256:team-workspaces-v106"},
		{116, "company_workgroups", "sha256:company-workgroups-v107"},
		{117, "shared_workspace_content", "sha256:shared-workspace-content-v108"},
		{118, "model_protocol_releases", "sha256:model-protocol-releases-v109"},
		{119, "cloud_agent_history_archives", "sha256:cloud-agent-history-archives-v110-20261123"},
	}
	seen := make(map[int64]bool, len(expected))
	for _, want := range expected {
		found := false
		for _, step := range schemaMigrations {
			if step.version != want.version {
				continue
			}
			found = true
			seen[want.version] = true
			if step.name != want.name || step.checksum != want.checksum {
				t.Fatalf("migration %d identity changed: %+v", want.version, step)
			}
		}
		if !found {
			t.Fatalf("missing migration %d", want.version)
		}
	}
	if CurrentSchemaVersion < 119 {
		t.Fatalf("CurrentSchemaVersion = %d, want at least 119", CurrentSchemaVersion)
	}
}

func TestUpstreamV187PreservesReleased114Ledger(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "upstream-v187.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	expected := int64(len(yingceSchemaMigrations))
	if status.YingceCurrent != expected || status.YingceExpected != expected {
		t.Fatalf("official ledger status=%+v", status)
	}
}
