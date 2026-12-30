package repository

import (
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 非 JSON 且非定位符的任务文档不能被静默标记为已索引，必须让写入失败。
func TestSyncTaskResourceReferencesRejectsInvalidDocument(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:m064-invalid-document?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	task := &model.Task{ID: "m064-task", InputJSON: `{"nodes":`}
	if err := repo.syncTaskResourceReferences(task, true); err == nil {
		t.Fatal("expected parse error for invalid task document")
	}
}
