package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestDramaApplyResultDBErrorRetriesNextTick 证明结果回写的数据库瞬时错误不会判作业失败，下一轮可重放成功。
func TestDramaApplyResultDBErrorRetriesNextTick(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	var castJob model.DramaJob
	for range 20 {
		runDramaTicks(t, svc, project, 1)
		var jobs []model.DramaJob
		if err := fake.db.Where("project_id = ? AND kind = ? AND status = ?", project, model.DramaJobCastImage, model.DramaJobRunning).Find(&jobs).Error; err != nil {
			t.Fatal(err)
		}
		if len(jobs) > 0 {
			castJob = jobs[0]
			break
		}
	}
	if castJob.ID == "" {
		t.Fatal("no cast image job awaiting result apply")
	}
	inject := true
	if err := fake.db.Callback().Update().Before("gorm:update").Register("audit_wp09_drama_cast_image_update", func(tx *gorm.DB) {
		// 只让结果回写（带 image_resource_id 的 SET）失败；每轮 tick 的历史状态归一 UPDATE 不受影响。
		if fields, ok := tx.Statement.Dest.(map[string]any); ok {
			if _, apply := fields["image_resource_id"]; inject && apply && tx.Statement.Table == "drama_casts" {
				tx.AddError(errors.New("audit: database is busy"))
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Update().Remove("audit_wp09_drama_cast_image_update") })

	runDramaTicks(t, svc, project, 1)
	held, err := svc.repo.DramaJob(project, castJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if held.Status != model.DramaJobRunning {
		t.Fatalf("DB error applying result must keep the job running: %+v", held)
	}
	cast, err := svc.repo.DramaCast(project, castJob.CastID)
	if err != nil {
		t.Fatal(err)
	}
	if cast.ImageStatus == model.DramaMediaReady {
		t.Fatalf("failed update must not mark the cast ready: %+v", cast)
	}

	inject = false
	runDramaTicks(t, svc, project, 1)
	done, err := svc.repo.DramaJob(project, castJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != model.DramaJobSucceeded {
		t.Fatalf("retry tick must apply the result: %+v", done)
	}
	cast, err = svc.repo.DramaCast(project, castJob.CastID)
	if err != nil {
		t.Fatal(err)
	}
	if cast.ImageStatus != model.DramaMediaReady || cast.ImageResourceID == "" {
		t.Fatalf("retry tick must mark the cast ready: %+v", cast)
	}
}
