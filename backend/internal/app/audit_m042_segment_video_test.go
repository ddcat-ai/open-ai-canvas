package app

import (
	"encoding/json"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestDramaVideoMediaRefsRejectMalformedItems 证明媒体项形状不符时返回错误，而不是用未检查断言 panic。
func TestDramaVideoMediaRefsRejectMalformedItems(t *testing.T) {
	valid := map[string]any{"id": "参考图1", "name": "参考图1", "mimeType": "image/png", "storageKey": "resource:res-1", "bytes": int64(10), "width": 1080, "height": 1920, "role": "reference_image"}
	refs, err := dramaMediaRefs([]any{valid})
	if err != nil || len(refs) != 1 || refs[0].ID != "参考图1" || refs[0].StorageKey != "resource:res-1" || refs[0].Size != 10 || refs[0].Width != 1080 || refs[0].Role != "reference_image" {
		t.Fatalf("valid media ref: %+v %v", refs, err)
	}
	for _, item := range []any{
		"not-a-map",
		map[string]any{"id": "x", "name": "x", "mimeType": "image/png", "storageKey": 42},
		map[string]any{"id": "x", "name": "x", "mimeType": "image/png", "storageKey": "file:res-1"},
		map[string]any{"id": "x", "name": "x", "mimeType": "image/png", "storageKey": "resource:"},
		map[string]any{"id": 1, "name": "x", "mimeType": "image/png", "storageKey": "resource:res-1"},
	} {
		if _, err := dramaMediaRefs([]any{item}); err == nil {
			t.Fatalf("malformed media ref must be rejected, not asserted: %#v", item)
		}
	}
}

// TestApplySegmentVideoRevisionRaceMarksResultStale 证明回写 CAS 落空时不会静默丢掉已付费视频。
func TestApplySegmentVideoRevisionRaceMarksResultStale(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewAuto)
	projectID := summary.Project.ID
	runDramaTicks(t, svc, projectID, 20)
	summary, err := svc.DramaSummary("usr-drama", projectID)
	if err != nil || len(summary.Episodes) == 0 {
		t.Fatalf("load generated episode: %+v %v", summary.Episodes, err)
	}
	segments, err := svc.repo.DramaSegments(summary.Episodes[0].ID)
	if err != nil || len(segments) == 0 {
		t.Fatalf("load segments: %+v %v", segments, err)
	}
	segment := segments[0]
	submittedRevision := segment.Revision
	// 保持修订号不变、清空当前视频：apply 读段时 current 为真且没有现成视频。
	if err := svc.repo.UpdateDramaSegmentFields(segment.ID, map[string]any{
		"video_status":              model.DramaMediaStale,
		"video_resource_id":         "",
		"video_content_duration_ms": 0,
		"tail_frame_resource_id":    "",
	}); err != nil {
		t.Fatal(err)
	}
	resourceID := fake.resource("usr-drama", "video", "video/mp4")
	payload, err := json.Marshal(dramaRevisionPayload{Revision: submittedRevision, Seconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: "raced-video", Prompt: "raced video", ResultJSON: `{"mode":"video","video":{"resourceId":"` + resourceID + `"}}`}

	// 在 apply 读完段之后、第一次写回之前把修订号 +1，模拟用户同时编辑本段。
	raced := false
	callback := "audit_m042_segment_video_revision_race"
	if err := fake.db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if raced || tx.Statement == nil || tx.Statement.Table != "drama_segments" {
			return
		}
		raced = true
		if err := tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE drama_segments SET revision = revision + 1, video_status = ? WHERE id = ?", model.DramaMediaStale, segment.ID).Error; err != nil {
			tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Update().Remove(callback) })

	run := &dramaRun{s: svc, project: &summary.Project}
	if err := run.applySegmentVideo(&model.DramaJob{ShotID: segment.ID, PayloadJSON: string(payload)}, task); err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.DramaSegment(projectID, segment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != submittedRevision+1 {
		t.Fatalf("race did not bump revision: %+v", current)
	}
	if current.VideoResourceID != resourceID || current.VideoStatus != model.DramaMediaStale {
		t.Fatalf("raced paid video must stay visible as stale: %+v", current)
	}
}
