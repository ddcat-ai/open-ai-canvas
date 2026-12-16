package database

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestVideoReplicationRunExtensionPreservesLedgerAndUniqueShots(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	verifyVideoReplicationRunExtension(t, db)
}

func TestPostgresVideoReplicationRunExtension(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}

	base, err := Open(Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	baseSQL, err := base.DB()
	if err != nil {
		t.Fatalf("postgres sql db: %v", err)
	}
	defer baseSQL.Close()

	schemaName := fmt.Sprintf("replication_run_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schemaName + `"`).Error; err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	defer func() {
		if err := base.Exec(`DROP SCHEMA IF EXISTS "` + schemaName + `" CASCADE`).Error; err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()

	testDSN, err := postgresDSNWithSearchPath(dsn, schemaName)
	if err != nil {
		t.Fatalf("test postgres dsn: %v", err)
	}
	db, err := Open(Config{Driver: "postgres", DSN: testDSN})
	if err != nil {
		t.Fatalf("open test schema: %v", err)
	}
	dbSQL, err := db.DB()
	if err != nil {
		t.Fatalf("test schema sql db: %v", err)
	}
	defer dbSQL.Close()

	verifyVideoReplicationRunExtension(t, db)
}

func verifyVideoReplicationRunExtension(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	// 还原二开扩展 10 已上线、分镜运行尚无唯一索引时的库。
	for _, statement := range []string{
		"DELETE FROM yingce_schema_migrations WHERE version=11",
		"DROP INDEX idx_video_replication_run_version",
		"DROP INDEX idx_video_replication_run_active",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if RequireSchemaVersion(db) == nil {
		t.Fatal("missing extension accepted")
	}
	add := func(id, kind, state string, version, seconds int) model.VideoReplicationShotRun {
		return model.VideoReplicationShotRun{ID: id, ProjectID: "p", ShotID: "s", Kind: kind,
			IdempotencyKey: id, TaskID: "task-" + id, Version: version, Status: state, CreatedAt: time.Unix(int64(seconds), 0).UTC()}
	}
	rows := []model.VideoReplicationShotRun{
		add("a", "video", "running", 1, 1), add("b", "video", "queued", 1, 2),
		add("c", "video", "submitting", 2, 3), add("d", "voice", "running", 1, 4),
		add("e", "video", "succeeded", 3, 5),
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
		var got []model.VideoReplicationShotRun
		if err := db.Order("id").Find(&got).Error; err != nil {
			t.Fatal(err)
		}
		if len(got) != len(rows) {
			t.Fatalf("count = %d", len(got))
		}
		for i, x := range got {
			want := rows[i].Status
			if i < 2 {
				want = "failed"
			}
			if x.Status != want || x.TaskID != rows[i].TaskID || x.IdempotencyKey != rows[i].IdempotencyKey {
				t.Fatalf("unexpected %s %s", x.ID, x.Status)
			}
			if pass == 2 && x.Version != rows[i].Version {
				t.Fatalf("non-idempotent version for %s", x.ID)
			}
			rows[i] = x
		}
	}
	for _, x := range []model.VideoReplicationShotRun{add("f", "video", "running", 9, 6), add("g", "video", "succeeded", 1, 7)} {
		if err := db.Create(&x).Error; err == nil {
			t.Fatalf("unique index did not block %s", x.ID)
		}
	}
	other := add("h", "video", "queued", 1, 8)
	other.ShotID = "s2"
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	for _, query := range []string{
		"SELECT COUNT(*) FROM schema_migrations WHERE version=134 AND name='payment_reconciliation_bill_import'",
		"SELECT COUNT(*) FROM schema_migrations WHERE version=135 AND name='database_backup_jobs'",
		"SELECT COUNT(*) FROM yingce_schema_migrations WHERE version=10 AND name='douyin_hot_videos'",
		"SELECT COUNT(*) FROM yingce_schema_migrations WHERE version=11 AND name='video_replication_run_uniqueness'",
	} {
		if err := db.Raw(query).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("%s: count=%d err=%v", query, count, err)
		}
	}
}
