package app

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestEditPipelineReferenceResourceLookupFailureReturnsInternalError 证明参考编辑时资源查询失败
// 不会被包装成 400，内部错误文本由 handler 统一映射为 500 且不外泄。
func TestEditPipelineReferenceResourceLookupFailureReturnsInternalError(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewSample)
	project := summary.Project.ID
	runDramaTicks(t, svc, project, 24)
	updated, err := svc.DramaSummary("usr-drama", project)
	if err != nil || len(updated.Episodes) == 0 {
		t.Fatalf("load drama summary: %v", err)
	}
	episode := updated.Episodes[0].ID
	rows, err := svc.repo.DramaSegments(episode)
	if err != nil || len(rows) == 0 {
		t.Fatalf("load segments: %v %v", rows, err)
	}
	casts, err := svc.repo.DramaCasts(project)
	if err != nil || len(casts) == 0 {
		t.Fatalf("load casts: %v %v", casts, err)
	}
	rid := fake.resource("usr-drama", "image", "image/png")
	if err := fake.db.Model(&model.DramaCast{}).Where("project_id = ?", project).Updates(map[string]any{"image_status": model.DramaMediaReady, "image_resource_id": rid}).Error; err != nil {
		t.Fatal(err)
	}
	injected := false
	if err := fake.db.Callback().Query().After("gorm:query").Register("audit_m041_resource_read", func(query *gorm.DB) {
		if injected && query.Error == nil && query.Statement.Table == "resources" {
			query.AddError(errors.New("audit: database is busy"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Query().Remove("audit_m041_resource_read") })

	revision := rows[0].Revision
	injected = true
	err = svc.UpdateDramaSegment("usr-drama", project, episode, rows[0].SegmentIndex, UpdateDramaSegmentRequest{ExpectedRevision: &revision, MentionReference: "cast:" + casts[0].ID})
	injected = false
	if err == nil {
		t.Fatal("resource lookup failure must be returned")
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		t.Fatalf("resource lookup failure must stay an internal error, got %+v", appErr)
	}
	if strings.Contains(err.Error(), "参考") {
		t.Fatalf("resource lookup failure must not be reported as a business rejection: %v", err)
	}
}

// TestDramaReferenceImagesUnknownResourceReturnsBadRequest 证明用户传入不存在的参考图 ID 返回 400。
func TestDramaReferenceImagesUnknownResourceReturnsBadRequest(t *testing.T) {
	svc, _ := newDramaTestService(t)
	_, err := svc.dramaReferenceImages("usr-drama", []model.DramaReferenceImage{{ResourceID: "missing-resource"}})
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 || !strings.Contains(appErr.Message, "参考图片不存在") {
		t.Fatalf("unknown resource must be a 400 business rejection, got %v", err)
	}
}
