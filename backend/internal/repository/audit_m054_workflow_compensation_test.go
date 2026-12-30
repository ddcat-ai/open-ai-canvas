package repository

import (
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func auditM054Repo(t *testing.T, models ...any) *Repository {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestAuditM054SuccessfulWorkflowTasksSkipsRegisteredTasks(t *testing.T) {
	r := auditM054Repo(t, &model.Task{}, &model.WorkflowStepTask{})
	registered := model.Task{ID: "task-registered", UserID: "u1", ProjectID: "p1", Type: "image", Status: model.TaskStatusSucceeded, Prompt: "should-not-load", ResultJSON: `{"url":"a"}`, InputJSON: `{}`}
	pending := model.Task{ID: "task-pending", UserID: "u1", ProjectID: "p1", Type: "image", Status: model.TaskStatusSucceeded, Prompt: "should-not-load", ResultJSON: `{"url":"b"}`, InputJSON: `{}`}
	for i := range []*model.Task{&registered, &pending} {
		task := []*model.Task{&registered, &pending}[i]
		if err := r.db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := r.db.Create(&model.WorkflowStepTask{ID: "link-1", WorkflowStepID: "step-1", TaskID: registered.ID}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := r.SuccessfulWorkflowTasksForProject("u1", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != pending.ID {
		t.Fatalf("expected only unregistered task, got %+v", got)
	}
	if got[0].ResultJSON != pending.ResultJSON {
		t.Fatalf("expected result json to be loaded, got %q", got[0].ResultJSON)
	}
	if got[0].Prompt != "" {
		t.Fatalf("expected unrelated prompt column not to be loaded, got %q", got[0].Prompt)
	}
}
