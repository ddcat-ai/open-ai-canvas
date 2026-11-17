package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viralvideo"
)

func TestViralPreviewFreezesServerCapabilitiesWithoutCreatingTasks(t *testing.T) {
	svc, db, channel, channelModel, profile := newVideoTokenQuoteFixture(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("preview or stale confirmation called the model")
		http.Error(w, "model calls forbidden in this test", http.StatusInternalServerError)
	}))
	defer server.Close()
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", channel.ID).Update("base_url", server.URL).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.VideoReplicationProject{}, &model.VideoReplicationAsset{}, &model.VideoReplicationShotRun{}, &model.VideoReplicationOutput{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"ecommerceEnabled":true,"ecommerceVideoEnabled":true,"videoWorkbenchEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	state := viralvideo.DefaultState()
	state.Brief = viralvideo.Brief{Name: "杯子", Category: "玻璃杯"}
	state.Confirmed, state.Stage = true, "scripts"
	state.Options.Seconds, state.Options.Count = 5, 1
	state.Scripts = []viralvideo.Script{{ID: "script_a", Title: "玻璃杯特写", Hook: "透过杯壁看光", Shots: []viralvideo.Shot{{ID: "s1", Seconds: 5, Action: "相机缓慢靠近玻璃杯"}}}}
	state.SelectedScriptID = "script_a"
	asset := model.VideoReplicationAsset{ID: "viral-image", ProjectID: "viral-preview", UserID: "quote-user", Category: model.VideoReplicationAssetProductImage, ResourceID: "product-resource", MimeType: "image/png", Name: "杯子图"}
	state.AssetDigest = videoReplicationMediaDigest([]model.VideoReplicationAsset{asset})
	params := VideoReplicationParameters{Model: channelModel.ModelKey, ChannelID: channel.ID, Ratio: "16:9", Resolution: "720p", GenerateAudio: true, MaxReferenceImages: 999, ShotSeconds: []int{120}}
	paramsJSON, _ := json.Marshal(params)
	project := &model.VideoReplicationProject{ID: asset.ProjectID, UserID: asset.UserID, VideoType: VideoReplicationTypeViral, Title: "测试预览", Status: model.VideoReplicationStatusDraft, StoryboardRevision: 1, ParametersJSON: string(paramsJSON), AnalysisJSON: viralAnalysisJSON(state)}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	preview, err := svc.PreviewViralVideo(project.UserID, project.ID, ViralVideoPreviewInput{Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Segments) != 1 || preview.Segments[0].Seconds != 5 || preview.Parameters.MaxReferenceImages == 999 {
		t.Fatalf("trusted client capability: %+v", preview)
	}
	wire, _ := json.Marshal(preview)
	var decoded map[string]any
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, exists := decoded["segments"].([]any)[0].(map[string]any)["prompt"]; exists {
		t.Fatal("preview exposed execution prompt")
	}
	profile.Video.References.MaxImages++
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("capability_config_json", mustEncodeModelCapabilityConfig(t, profile)).Error; err != nil {
		t.Fatal(err)
	}
	next, err := svc.PreviewViralVideo(project.UserID, project.ID, ViralVideoPreviewInput{Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	if next.Digest == preview.Digest {
		t.Fatal("preview ignored server capability change")
	}
	if _, err := svc.GenerateViralVideo(project.UserID, project.ID, ViralVideoGenerateInput{Revision: 1, PreviewDigest: preview.Digest, IdempotencyKey: "outdated-confirmation", BudgetCredits: 5}, "test"); err == nil {
		t.Fatal("outdated preview submitted generation")
	}
	assertVideoQuoteHasNoFinancialWrites(t, db)
}
