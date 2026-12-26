package repository

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
)

func newM049Repository(t *testing.T) *Repository {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "m049-projects.db") + "?_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&model.Project{}, &model.CanvasProject{}, &model.CanvasUnitLink{}, &model.ProductionTaskLink{},
		&model.Task{}, &model.CanvasShare{}, &model.CloudAgentExecution{}, &model.ProjectUnit{},
		&model.Shot{}, &model.ShotArtifact{}, &model.ShotRevision{}, &model.ShotAssetReference{},
		&model.WorkflowInstance{}, &model.WorkflowStepInstance{}, &model.WorkflowStepTask{},
		&model.ProjectAssetLink{}, &model.ProjectAssetFolder{}, &model.ProjectAssetCandidate{},
	); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func seedM049Project(t *testing.T, repo *Repository, userID, projectID, canvasID string) {
	t.Helper()
	if err := repo.db.Create(&model.Project{ID: projectID, UserID: userID, Name: "项目-" + projectID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(&model.ProjectUnit{ID: projectID + "-unit", ProjectID: projectID, Title: "单元"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(&model.CanvasProject{ID: canvasID, UserID: userID, ProjectID: projectID, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(&model.CanvasUnitLink{ID: projectID + "-link", ProjectID: projectID, CanvasID: canvasID, UnitID: projectID + "-unit"}).Error; err != nil {
		t.Fatal(err)
	}
}

// 单元仍有排队/运行中的生成任务时不能删除，避免产物登记落空。
func TestAuditM049DeleteProjectUnitRejectsActiveTasks(t *testing.T) {
	repo := newM049Repository(t)
	const userID, projectID, canvasID = "m049-user", "m049-unit-project", "m049-unit-canvas"
	seedM049Project(t, repo, userID, projectID, canvasID)
	if err := repo.db.Create(&model.Task{ID: "m049-task", UserID: userID, ProjectID: projectID, Status: model.TaskStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(&model.ProductionTaskLink{ID: "m049-ptl", TaskID: "m049-task", ProjectID: projectID, UnitID: projectID + "-unit"}).Error; err != nil {
		t.Fatal(err)
	}
	err := repo.DeleteProjectUnit(projectID, projectID+"-unit")
	if !errors.Is(err, ErrProjectHasActiveTasks) {
		t.Fatalf("DeleteProjectUnit() error = %v, want ErrProjectHasActiveTasks", err)
	}
}

// 解绑正在被 Agent 操作的画布必须返回忙碌错误，并保留关联。
func TestAuditM049UnassignCanvasRejectsAgentActivity(t *testing.T) {
	repo := newM049Repository(t)
	const userID, projectID, canvasID = "m049-agent-user", "m049-agent-project", "m049-agent-canvas"
	seedM049Project(t, repo, userID, projectID, canvasID)
	if err := repo.db.Create(&model.Task{ID: "m049-agent-task", UserID: userID, ProjectID: canvasID, Operation: "cloud_agent", Status: model.TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	err := repo.UnassignCanvasFromProject(userID, projectID, canvasID, "{\"nodes\":[]}", time.Now(), 1)
	if !errors.Is(err, ErrCanvasAgentBusy) {
		t.Fatalf("UnassignCanvasFromProject() error = %v, want ErrCanvasAgentBusy", err)
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if canvas.ProjectID != projectID {
		t.Fatalf("canvas project_id = %q, want %q", canvas.ProjectID, projectID)
	}
}

// 删除项目时按画布 ID 撤销分享链接；CanvasShare.ProjectID 存的是画布 ID。
func TestAuditM049DeleteProjectRevokesCanvasShares(t *testing.T) {
	repo := newM049Repository(t)
	const userID, projectID, canvasID = "m049-share-user", "m049-share-project", "m049-share-canvas"
	seedM049Project(t, repo, userID, projectID, canvasID)
	share := model.CanvasShare{ID: "m049-share", UserID: userID, ProjectID: canvasID, TokenHash: "hash", Enabled: true}
	if err := repo.db.Create(&share).Error; err != nil {
		t.Fatal(err)
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteProject(userID, projectID, []model.CanvasProject{{ID: canvasID, Revision: canvas.Revision, PayloadJSON: canvas.PayloadJSON, UpdatedAt: time.Now()}}); err != nil {
		t.Fatalf("DeleteProject() error = %v", err)
	}
	var count int64
	if err := repo.db.Model(&model.CanvasShare{}).Where("id = ?", share.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("canvas share count = %d, want 0", count)
	}
}
