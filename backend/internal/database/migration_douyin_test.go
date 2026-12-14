package database

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestDouyinExtensionPreservesReleasedLedger(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	var cfg model.DouyinSetting
	if err := db.First(&cfg, 1).Error; err != nil || cfg.Board != 1001 || cfg.MaxPages != 1 || cfg.IntervalHours != 24 || cfg.Auto {
		t.Fatalf("unexpected initial configuration: %+v err=%v", cfg, err)
	}
	// 模拟已经写入部分榜单快照、尚未登记扩展 10 的旧库。
	for _, sql := range []string{
		`DELETE FROM yingce_schema_migrations WHERE version = 10`,
		`DROP TABLE douyin_points`,
		`UPDATE douyin_settings SET board = 1002 WHERE id = 1`,
		`INSERT INTO douyin_videos (board,id,collected,plays) VALUES (1002,'item',42,100)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := RequireSchemaVersion(db); err == nil {
		t.Fatal("missing extension accepted")
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var n int64
	for _, sql := range []string{
		`SELECT COUNT(*) FROM yingce_schema_migrations WHERE version=9 AND name='commerce_workflows_and_video_execution' AND checksum='sha256:yingce-commerce-workflows-and-video-execution-v1'`,
		`SELECT COUNT(*) FROM yingce_schema_migrations WHERE version=10 AND name='douyin_hot_videos'`,
		`SELECT COUNT(*) FROM douyin_settings WHERE id=1 AND board=1002`,
		`SELECT COUNT(*) FROM douyin_points WHERE id='item' AND collected=42 AND plays=100`,
	} {
		if err := db.Raw(sql).Scan(&n).Error; err != nil || n != 1 {
			t.Fatalf("%s: count=%d err=%v", sql, n, err)
		}
	}
}
