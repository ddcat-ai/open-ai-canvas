package repository

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func auditM055Repo(t *testing.T, models ...any) *Repository {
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

func auditM055Seed(t *testing.T, r *Repository) (model.Project, model.WorkflowInstance, model.WorkflowStepInstance, model.WorkflowStepInstance) {
	t.Helper()
	now := time.Now().UTC()
	project := model.Project{ID: "project-1", UserID: "u1", Name: "p", Revision: 1, CreatedAt: now, UpdatedAt: now}
	instance := model.WorkflowInstance{ID: "instance-1", ProjectID: project.ID, TemplateVersionID: "tv1", Status: model.WorkflowStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	step := model.WorkflowStepInstance{ID: "step-1", WorkflowInstanceID: instance.ID, StepKey: "k1", Status: model.WorkflowStepStatusPending, CreatedAt: now, UpdatedAt: now}
	next := model.WorkflowStepInstance{ID: "step-2", WorkflowInstanceID: instance.ID, StepKey: "k2", Status: model.WorkflowStepStatusPending, CreatedAt: now, UpdatedAt: now}
	for _, row := range []any{&project, &instance, &step, &next} {
		if err := r.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return project, instance, step, next
}

func TestAuditM055UpdateWorkflowStepRejectsMissingStep(t *testing.T) {
	r := auditM055Repo(t, &model.Project{}, &model.WorkflowInstance{}, &model.WorkflowStepInstance{})
	_, _, step, _ := auditM055Seed(t, r)
	now := time.Now().UTC()
	step.Status = model.WorkflowStepStatusRunning
	step.UpdatedAt = now
	if err := r.UpdateWorkflowStep(&step); err != nil {
		t.Fatalf("expected existing step update to succeed, got %v", err)
	}
	if err := r.db.Delete(&model.WorkflowStepInstance{}, "id = ?", step.ID).Error; err != nil {
		t.Fatal(err)
	}
	step.Status = model.WorkflowStepStatusCompleted
	if err := r.UpdateWorkflowStep(&step); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected gorm.ErrRecordNotFound for deleted step, got %v", err)
	}
}

func TestAuditM055UpdateWorkflowProgressRejectsMissingStep(t *testing.T) {
	r := auditM055Repo(t, &model.Project{}, &model.WorkflowInstance{}, &model.WorkflowStepInstance{})
	project, instance, step, next := auditM055Seed(t, r)
	now := time.Now().UTC()
	step.Status = model.WorkflowStepStatusCompleted
	step.UpdatedAt = now
	instance.Status = model.WorkflowStatusCompleted
	instance.UpdatedAt = now
	if err := r.UpdateWorkflowProgress(&step, &next, &instance, project.ID); err != nil {
		t.Fatalf("expected existing progress update to succeed, got %v", err)
	}
	if err := r.db.Delete(&model.WorkflowStepInstance{}, "id = ?", next.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateWorkflowProgress(&step, &next, &instance, project.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected gorm.ErrRecordNotFound for deleted next step, got %v", err)
	}
}
