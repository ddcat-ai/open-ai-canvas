package app

import (
	"reflect"
	"testing"

	"yingce/backend/internal/model"
)

// TestParseDramaSettingsStrictRejectsCorruptJSON 证明严格解析把损坏的设置 JSON 作为错误返回，
// 而普通解析在解析失败时保守地停在手动放行，不会回落成自动生图。
func TestParseDramaSettingsStrictRejectsCorruptJSON(t *testing.T) {
	if _, err := parseDramaSettingsStrict("{corrupt"); err == nil {
		t.Fatal("corrupt settings JSON must return an error")
	}
	valid := encodeDramaSettings(DramaSettings{MediaMode: DramaMediaManual, ReviewMode: DramaReviewAuto})
	settings, err := parseDramaSettingsStrict(valid)
	if err != nil {
		t.Fatalf("valid settings must parse: %v", err)
	}
	if !reflect.DeepEqual(settings, parseDramaSettings(valid)) {
		t.Fatalf("strict parse must match parseDramaSettings: %+v", settings)
	}
	if got := parseDramaSettings("{corrupt").MediaMode; got != DramaMediaManual {
		t.Fatalf("corrupt settings must not normalize to auto media: %q", got)
	}
}

// TestDramaCorruptSettingsDoNotEnableAutoMedia 证明已存设置 JSON 损坏时调度不会按零值归一成自动生图：
// 用户确认过提示词但尚未放行素材的集，设置损坏后仍不能提交任何计费媒体作业。
func TestDramaCorruptSettingsDoNotEnableAutoMedia(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewEvery, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)
	summary, err := svc.DramaSummary("usr-drama", project)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Episodes) == 0 || fake.byKind["video"] != 0 {
		t.Fatalf("manual media must hold before release: %+v %v", summary.Episodes, fake.byKind)
	}
	if _, err := svc.ApproveDramaEpisode("usr-drama", project, summary.Episodes[0].ID, ApproveDramaEpisodeRequest{}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project, 20)
	if fake.byKind["video"] != 0 {
		t.Fatalf("manual media must still hold after prompt approval: %v", fake.byKind)
	}
	if err := fake.db.Model(&model.DramaProduction{}).Where("project_id = ?", project).Update("settings_json", "{corrupt").Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project, 1)
	var mediaJobs int64
	if err := fake.db.Model(&model.DramaJob{}).Where("project_id = ? AND kind IN ?", project, []string{model.DramaJobSegmentVideo, model.DramaJobCastImage}).Count(&mediaJobs).Error; err != nil {
		t.Fatal(err)
	}
	if mediaJobs != 0 || fake.byKind["video"] != 0 {
		t.Fatalf("corrupt settings must not enable auto media: jobs=%d dispatched=%v", mediaJobs, fake.byKind)
	}
}
