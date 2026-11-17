package app

import (
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/viralvideo"
)

func viralTestProject(t *testing.T) (*Service, *model.VideoReplicationProject, *gorm.DB) {
	t.Helper()
	svc, project, db := videoReplicationAcceptanceProject(t, VideoReplicationParameters{}, 1)
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"ecommerceEnabled":true,"ecommerceVideoEnabled":true,"videoWorkbenchEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	state := viralvideo.DefaultState()
	state.Brief = viralvideo.Brief{Name: "玻璃杯", Category: "杯具", Features: []string{"透明杯身"}}
	state.Confirmed, state.Stage = true, "scripts"
	state.Scripts = []viralvideo.Script{{ID: "script_a", Title: "晨间玻璃杯", Hook: "清晨的光线", Shots: []viralvideo.Shot{{ID: "s1", Seconds: 15, Action: "将玻璃杯放在桌上"}}}}
	state.SelectedScriptID = "script_a"
	if err := db.Where("project_id = ? AND category = ?", project.ID, model.VideoReplicationAssetReferenceVideo).Delete(&model.VideoReplicationAsset{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.VideoReplicationAsset{}).Where("project_id = ?", project.ID).Update("mime_type", "image/png").Error; err != nil {
		t.Fatal(err)
	}
	assets, err := svc.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	state.AssetDigest = videoReplicationMediaDigest(assets)
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"video_type": VideoReplicationTypeViral, "analysis_json": viralAnalysisJSON(state)}); err != nil {
		t.Fatal(err)
	}
	project, err = svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	return svc, project, db
}

func TestViralDraftOwnershipRevisionAndRecovery(t *testing.T) {
	svc, project, _ := viralTestProject(t)
	state := viralState(project)
	title := "可恢复的策划"
	if _, err := svc.UpdateViralVideoDraft("another-user", project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Title: &title}); err == nil {
		t.Fatal("cross-account edit accepted")
	}
	view, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Title: &title, Script: &state.Scripts[0]})
	if err != nil {
		t.Fatal(err)
	}
	if view.Title != title || view.StoryboardRevision != project.StoryboardRevision+1 || view.Analysis.Viral.Scripts[0].Shots[0].Action != state.Scripts[0].Shots[0].Action {
		t.Fatalf("draft did not survive save: %+v", view)
	}
	if _, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Title: &title}); err == nil {
		t.Fatal("stale revision overwrote newer draft")
	}
	stored, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	changed := state.Brief
	changed.Name = "新商品"
	view, err = svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: stored.StoryboardRevision, Brief: &changed})
	if err != nil {
		t.Fatal(err)
	}
	if view.Analysis.Viral.Confirmed || len(view.Analysis.Viral.Scripts) != 0 || view.Storyboard != nil {
		t.Fatalf("changed facts kept executable draft: %+v", view.Analysis.Viral)
	}
}

func TestViralEditGuardAndFeatureFlag(t *testing.T) {
	svc, project, _ := viralTestProject(t)
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"status": model.VideoReplicationStatusGenerating}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision}); err == nil {
		t.Fatal("edited an executing snapshot")
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"viralDisabled":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := svc.requireViralVideo(); err == nil {
		t.Fatal("disabled feature accepted")
	}
}

func TestViralPromptProjectionKeepsBusinessScriptAndStoredExecution(t *testing.T) {
	svc, project, db := viralTestProject(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	secret := "internal-execution-prompt-marker"
	board := VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "shot_0", DurationSec: 15, Prompt: secret}}}
	encoded, _ := json.Marshal(board)
	project.StoryboardJSON = string(encoded)
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"storyboard_json": project.StoryboardJSON}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoReplicationShotRun{ID: newID(), ProjectID: project.ID, UserID: project.UserID, ShotID: "shot_0", Status: model.VideoReplicationRunFailed, Prompt: secret}).Error; err != nil {
		t.Fatal(err)
	}
	view, err := svc.videoReplicationView(project)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(view)
	if strings.Contains(string(body), secret) || !strings.Contains(string(body), "将玻璃杯放在桌上") {
		t.Fatalf("wrong user projection: %s", body)
	}
	stored, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || !strings.Contains(stored.StoryboardJSON, secret) {
		t.Fatal("projection changed stored execution")
	}
	admin, err := svc.AdminVideoReplicationProject(&model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Storyboard.Shots[0].Prompt != secret || admin.Runs[0].Prompt != secret {
		t.Fatal("admin diagnostics lost execution inputs")
	}
}

func TestViralAssetRequirementsAllowNoVideoAndRejectInvalidVoices(t *testing.T) {
	assets := []model.VideoReplicationAsset{{ID: "image", Category: model.VideoReplicationAssetProductImage, MimeType: "image/png"}}
	if err := viralRequirement(assets); err != nil {
		t.Fatalf("optional video became mandatory: %v", err)
	}
	assets = append(assets, model.VideoReplicationAsset{ID: "voice", Category: model.VideoReplicationAssetVoiceAudio, MimeType: "audio/mpeg", DurationMs: 15001})
	if err := viralRequirement(assets); err == nil {
		t.Fatal("overlong voice accepted")
	}
}

func TestViralMaterialChangeClearsOldRecognitionAndScripts(t *testing.T) {
	svc, project, db := viralTestProject(t)
	assets, err := svc.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil || len(assets) == 0 {
		t.Fatalf("assets: %v", err)
	}
	image := assets[0]
	image.ID, image.Name = newID(), "新商品图"
	if err := db.Create(&image).Error; err != nil {
		t.Fatal(err)
	}
	state := viralState(project)
	state.ReferenceContext = "旧参考视频信息"
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.DeleteVideoReplicationAsset(project.UserID, project.ID, assets[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	current := view.Analysis.Viral
	if current.Confirmed || len(current.Scripts) != 0 || current.ReferenceContext != "" || current.AssetDigest != "" || view.Plan != nil || view.Storyboard != nil {
		t.Fatalf("material change retained stale snapshot: %+v", current)
	}
	if _, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Confirmed: true}); err == nil {
		t.Fatal("new material confirmed using old recognition")
	}
}

func TestViralAdminTogglePersists(t *testing.T) {
	svc, _ := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if _, err := svc.UpdateVideoReplicationSetting(admin, VideoReplicationSetting{ViralDisabled: true}); err != nil {
		t.Fatal(err)
	}
	setting, err := svc.videoReplicationSetting()
	if err != nil || !setting.ViralDisabled {
		t.Fatalf("viral switch lost after save: %+v %v", setting, err)
	}
}
