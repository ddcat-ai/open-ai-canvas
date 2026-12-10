package database

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestCommerceMigrationPreservesExistingProject(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	tables := []any{&model.ShopWorkflowSubmission{}, &model.ShopClipProject{}, &model.ShopClipResource{}, &model.ShopClipAttempt{},
		&model.CanvasTemplate{}, &model.CanvasTemplateResource{}, &model.CanvasTemplateLike{}, &model.CanvasTemplateReport{}, &model.UserFollow{}}
	if err := db.Migrator().DropTable(tables...); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"AnalysisPreview", "ExecutionJSON", "AutoLeaseToken", "AutoLeaseUntil"} {
		if err := db.Migrator().DropColumn(&model.VideoReplicationProject{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("version = ?", 9).Delete(&yingceSchemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	legacy := model.VideoReplicationProject{
		ID: "existing-replication", UserID: "owner", Prompt: "保留原片节奏",
		Status: model.VideoReplicationStatusAnalyzed, StoryboardRevision: 2,
	}
	if err := db.Select("ID", "UserID", "Prompt", "Status", "StoryboardRevision").Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var got model.VideoReplicationProject
	if err := db.First(&got, "id = ?", legacy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.UserID != legacy.UserID || got.Prompt != legacy.Prompt || got.Status != legacy.Status || got.StoryboardRevision != legacy.StoryboardRevision {
		t.Fatal("existing replication project changed during migration")
	}
	if got.ExecutionJSON != "" || got.AutoLeaseToken != "" || got.AutoLeaseUntil != nil {
		t.Fatal("migration created execution or lease state for an existing project")
	}
	lease := map[string]any{"execution_json": `{"test":true}`, "auto_lease_token": "lease", "auto_lease_until": nil}
	if err := db.Model(&got).Updates(lease).Error; err != nil {
		t.Fatalf("persist new execution and lease fields: %v", err)
	}
}
