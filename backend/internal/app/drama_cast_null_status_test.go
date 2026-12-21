package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestLegacyNullCastImageStatusDoesNotRequeue(tt *testing.T) {
	svc, fake := newDramaTestService(tt)
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{
		Name:  "存量 NULL 状态",
		Start: true,
		Settings: DramaSettings{
			ReviewMode:  DramaReviewAuto,
			MediaMode:   DramaMediaAuto,
			Concurrency: 16,
			Models:      fakeDramaModels,
		},
		Chapters: []DramaChapterInput{{Title: "第一章", Text: "萧炎……"}},
	})
	if err != nil {
		tt.Fatal(err)
	}
	project := summary.Project.ID
	// 模拟历史版本建出的设定行：image_status 在库里是 NULL，GORM 读出空串。
	now := time.Now()
	legacy := model.DramaCast{ID: "legacy-cast", ProjectID: project, Kind: "prop", Name: "退婚书", Appearance: "烫金红纸卷轴", CreatedAt: now, UpdatedAt: now}
	if err := fake.db.Create(&legacy).Error; err != nil {
		tt.Fatal(err)
	}
	if err := fake.db.Model(&model.DramaCast{}).Where("id = ?", legacy.ID).Updates(map[string]any{"image_status": nil}).Error; err != nil {
		tt.Fatal(err)
	}
	runDramaTicks(tt, svc, project, 12)
	row, err := svc.repo.DramaCast(project, legacy.ID)
	if err != nil {
		tt.Fatal(err)
	}
	if row.ImageStatus == "" {
		tt.Fatalf("legacy cast image_status still NULL/empty")
	}
	if row.ImageStatus == model.DramaMediaQueued {
		tt.Fatalf("legacy cast was requeued as never-requested: %+v", row)
	}
	// 推进几轮后不能反复新建参考图作业。
	jobs, err := svc.repo.RecentDramaJobs(project, 200)
	if err != nil {
		tt.Fatal(err)
	}
	counts := map[string]int{}
	for _, job := range jobs {
		if job.CastID == legacy.ID {
			counts[job.Kind]++
		}
	}
	if counts[model.DramaJobCastImage] > 1 {
		tt.Fatalf("legacy cast scheduled %d image jobs: %v", counts[model.DramaJobCastImage], counts)
	}
}
