package repository

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

// TestAgentRuntimeConfigUpsertListAndGet 断言执行 Agent 配置的写入、覆盖写、读取与列表：
// 没有配置行时必须报「未配置」（ErrRecordNotFound），不由读取侧造默认配置。
func TestAgentRuntimeConfigUpsertListAndGet(t *testing.T) {
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:agent-runtime-configs?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)

	if _, err := repo.AgentRuntimeConfig("dsh"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("未配置时应返回 ErrRecordNotFound，实际 %v", err)
	}

	config := &model.AgentRuntimeConfig{
		AgentKey:         "dsh",
		Enabled:          true,
		ChannelID:        "CHANNEL_000001",
		DefaultModelKey:  "glm-5",
		AllowedModelKeys: []string{"glm-5", "kimi-k2"},
		UpdatedBy:        "admin-1",
	}
	if err := repo.SaveAgentRuntimeConfig(config); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.AgentRuntimeConfig("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Enabled || stored.ChannelID != "CHANNEL_000001" || stored.DefaultModelKey != "glm-5" {
		t.Fatalf("落库内容不对：%+v", stored)
	}
	if len(stored.AllowedModelKeys) != 2 || stored.AllowedModelKeys[0] != "glm-5" || stored.AllowedModelKeys[1] != "kimi-k2" {
		t.Fatalf("允许模型范围落库不对：%v", stored.AllowedModelKeys)
	}
	if stored.UpdatedBy != "admin-1" {
		t.Fatalf("UpdatedBy = %q, want admin-1", stored.UpdatedBy)
	}

	// 覆盖写：同一 key 再写一次是覆盖，不是插入第二行。
	config.DefaultModelKey = "kimi-k2"
	config.AllowedModelKeys = []string{"kimi-k2"}
	config.UpdatedBy = "admin-2"
	if err := repo.SaveAgentRuntimeConfig(config); err != nil {
		t.Fatal(err)
	}
	items, err := repo.AgentRuntimeConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("配置条数 = %d, want 1（覆盖写不得新增行）", len(items))
	}
	if items[0].DefaultModelKey != "kimi-k2" || len(items[0].AllowedModelKeys) != 1 {
		t.Fatalf("覆盖写结果不对：%+v", items[0])
	}
	if items[0].UpdatedBy != "admin-2" {
		t.Fatalf("UpdatedBy = %q, want admin-2", items[0].UpdatedBy)
	}
	if items[0].CreatedAt.IsZero() {
		t.Fatal("覆盖写不得抹掉创建时间")
	}
}
