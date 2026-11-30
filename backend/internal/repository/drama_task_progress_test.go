package repository

import (
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestRunningTaskProgressCountsAllStreamingTextDeltas(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskTextDelta{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.Task{ID: "streaming", UserID: "user", Status: model.TaskStatusRunning, Stage: "调用生成模型", Progress: 35, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create([]model.TaskTextDelta{
		{ID: "delta-1", UserID: "user", TaskID: "streaming", Sequence: 1, Content: "第一段", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		{ID: "delta-2", UserID: "user", TaskID: "streaming", Sequence: 2, Content: "第二段🎬", CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
	}).Error; err != nil {
		t.Fatal(err)
	}

	snapshots, err := New(db).RunningTaskProgress("user", []string{"streaming"})
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshots["streaming"].TextChars; got != 7 {
		t.Fatalf("streaming text chars = %d, want 7", got)
	}
}
