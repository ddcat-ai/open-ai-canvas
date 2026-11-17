package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/viralvideo"
)

func viralAuditFixture(t *testing.T) (*Service, *gorm.DB, *model.VideoReplicationProject) {
	t.Helper()
	svc, db, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("no provider request is authorized in this test")
		http.Error(w, "forbidden", 500)
	}))
	t.Cleanup(server.Close)
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Update("base_url", server.URL).Error; err != nil {
		t.Fatal(err)
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceMiniMaxVideo), "MiniMax-H3")
	durationSupported := true
	profile.Video.DurationSupported = &durationSupported
	profile.Video.Operations = []string{"reference_to_video", "image_to_video"}
	profile.Video.DefaultOperation = "reference_to_video"
	profile.Video.References.MaxImages = 2
	profile.Video.Ratios, profile.Video.DefaultRatio = []string{"16:9"}, "16:9"
	profile.Video.Resolutions, profile.Video.DefaultResolution = []string{"480P"}, "480P"
	profile.Video.Duration.Selection, profile.Video.Duration.Values, profile.Video.Duration.Default = "enum", []int{15, 90, 120}, 15
	profile.Video.Duration.Min, profile.Video.Duration.Max = 15, 120
	if _, err := NormalizeModelCapabilityConfigForModel("video", string(model.ChannelInterfaceMiniMaxVideo), "MiniMax-H3", profile); err != nil {
		t.Fatalf("test profile: %v", err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"ecommerceEnabled":true,"ecommerceVideoEnabled":true,"videoWorkbenchEnabled":true,"creditsEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.ChannelModel{ID: "viral-audit-model", ChannelID: "channel", ModelKey: "MiniMax-H3", Capability: "video", Protocol: model.ChannelInterfaceMiniMaxVideo, Enabled: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)},
		&model.ChannelModelPriceTier{ID: "viral-audit-price", ChannelModelID: "viral-audit-model", SelectorKey: `{}`, SelectorJSON: `{}`, BillingMode: "fixed_request", UnitPriceMicrocredits: 20, PriceConfigured: true, Enabled: true},
		&model.Resource{ID: "viral-image", UserID: "user", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	asset := model.VideoReplicationAsset{ID: "asset", ProjectID: "viral-audit", UserID: "user", Category: model.VideoReplicationAssetProductImage, ResourceID: "viral-image", MimeType: "image/png"}
	state := viralvideo.DefaultState()
	state.Brief = viralvideo.Brief{Name: "杯子", Category: "玻璃杯"}
	state.Confirmed, state.Stage, state.SelectedScriptID = true, "scripts", "a"
	state.Scripts = []viralvideo.Script{{ID: "a", Title: "晨间杯子", Hook: "晨光", Shots: []viralvideo.Shot{{ID: "shot", Seconds: 15, Action: "缓慢展示杯身"}}}}
	state.AssetDigest = videoReplicationMediaDigest([]model.VideoReplicationAsset{asset})
	params, _ := json.Marshal(VideoReplicationParameters{Model: "MiniMax-H3", ChannelID: "channel", Ratio: "16:9", Resolution: "480P"})
	project := &model.VideoReplicationProject{ID: asset.ProjectID, UserID: "user", VideoType: VideoReplicationTypeViral, Status: model.VideoReplicationStatusDraft, StoryboardRevision: 1, ParametersJSON: string(params), AnalysisJSON: viralAnalysisJSON(state)}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&asset).Error; err != nil {
		t.Fatal(err)
	}
	return svc, db, project
}

func TestViralAuditResumeFirstAfterCommittedIntent(t *testing.T) {
	svc, db, project := viralAuditFixture(t)
	preview, err := svc.PreviewViralVideo(project.UserID, project.ID, ViralVideoPreviewInput{Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	request := ViralVideoGenerateInput{Revision: 1, PreviewDigest: preview.Digest, IdempotencyKey: "crash-before-first-run", BudgetCredits: 1}
	callback := "viral_audit_crash_after_intent"
	if err := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register(callback, func(tx *gorm.DB) {
		values, _ := tx.Statement.Dest.(map[string]any)
		if values["stage"] == "正在提交原创视频" && tx.Error == nil && tx.RowsAffected == 1 {
			panic("after-intent")
		}
	}); err != nil {
		t.Fatal(err)
	}
	crashed := false
	func() {
		defer func() {
			if value := recover(); value != nil {
				if value != "after-intent" {
					panic(value)
				}
				crashed = true
			}
		}()
		_, _ = svc.GenerateViralVideo(project.UserID, project.ID, request, "")
	}()
	if err := db.Callback().Update().Remove(callback); err != nil {
		t.Fatal(err)
	}
	if !crashed {
		t.Fatal("fault point was not reached")
	}
	stored, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || stored.PlanJSON == "" || stored.Status != model.VideoReplicationStatusGenerating {
		t.Fatalf("intent was not durable: %+v %v", stored, err)
	}
	var count int64
	db.Model(&model.VideoReplicationShotRun{}).Count(&count)
	if count != 0 {
		t.Fatal("fault occurred after reserving the first run")
	}
	restarted := &Service{repo: repository.New(db), dataDir: svc.dataDir, disablePiRuntime: true}
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if index%2 == 0 {
				_, err := restarted.GenerateViralVideo(project.UserID, project.ID, request, "")
				results <- err
			} else {
				current, err := restarted.repo.VideoReplicationProject(project.UserID, project.ID)
				if err == nil {
					err = restarted.syncVideoReplication(context.Background(), current)
				}
				results <- err
			}
		}(i)
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []any{&model.VideoReplicationShotRun{}, &model.Task{}, &model.BillingOrder{}} {
		if err := db.Model(row).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("want exactly one %T; count=%d error=%v", row, count, err)
		}
	}
	stored, _ = svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if stored.Paused || stored.Status != model.VideoReplicationStatusGenerating {
		t.Fatalf("recovery downgraded the project: %+v", stored)
	}
	runs, _ := svc.repo.VideoReplicationRuns(project.UserID, project.ID)
	if runs[0].TaskID == "" || !strings.HasPrefix(runs[0].IdempotencyKey, request.IdempotencyKey+":") {
		t.Fatalf("wrong first run identity: %+v", runs)
	}
	// A task accepted before its run pointer was saved must be recovered, not billed again.
	if err := db.Model(&model.VideoReplicationShotRun{}).Where("id = ?", runs[0].ID).Updates(map[string]any{"task_id": "", "status": model.VideoReplicationRunSubmitting, "created_at": time.Now().Add(-2 * videoReplicationSubmitGrace)}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.VideoReplicationProject(project.UserID, project.ID); err != nil {
		t.Fatal(err)
	}
	recovered, _ := svc.repo.VideoReplicationRuns(project.UserID, project.ID)
	if recovered[0].TaskID != runs[0].TaskID {
		t.Fatal("accepted task was not restored")
	}
	for _, row := range []any{&model.VideoReplicationShotRun{}, &model.Task{}, &model.BillingOrder{}} {
		if err := db.Model(row).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("pointer recovery duplicated %T: count=%d error=%v", row, count, err)
		}
	}
}

func TestViralAuditLongDurationCapabilities(t *testing.T) {
	svc, db, project := viralAuditFixture(t)
	for _, durations := range [][]int{{90}, {120}, {60, 120}} {
		seconds := durations[len(durations)-1]
		var row model.ChannelModel
		if err := db.Where("id = ?", "viral-audit-model").First(&row).Error; err != nil {
			t.Fatal(err)
		}
		profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceMiniMaxVideo), "MiniMax-H3")
		if err := json.Unmarshal([]byte(row.CapabilityConfigJSON), &profile); err != nil {
			t.Fatal(err)
		}
		profile.Video.Duration.Values, profile.Video.Duration.Default = durations, durations[0]
		profile.Video.Duration.Min, profile.Video.Duration.Max = durations[0], seconds
		if err := db.Model(&row).Update("capability_config_json", mustEncodeModelCapabilityConfig(t, profile)).Error; err != nil {
			t.Fatal(err)
		}
		state := viralState(project)
		state.Options.Seconds = seconds
		state.Scripts[0].Shots = nil
		for i := 0; i < seconds/30; i++ {
			state.Scripts[0].Shots = append(state.Scripts[0].Shots, viralvideo.Shot{ID: fmt.Sprintf("shot-%d", i), Seconds: 30, Action: "展示商品"})
		}
		if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
			t.Fatal(err)
		}
		preview, err := svc.PreviewViralVideo(project.UserID, project.ID, ViralVideoPreviewInput{Revision: 1})
		if err != nil || len(preview.Segments) != 1 || preview.Segments[0].Seconds != seconds || preview.UsesTailFrame {
			t.Fatalf("%v capability was split, rejected or required a tail frame: %+v %v", durations, preview, err)
		}
	}
	for _, row := range []any{&model.VideoReplicationShotRun{}, &model.Task{}, &model.BillingOrder{}} {
		var count int64
		if err := db.Model(row).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("preview wrote %T: count=%d error=%v", row, count, err)
		}
	}
}

func TestViralAuditQueuedWorkerRechecksFeature(t *testing.T) {
	svc, project, db := viralTestProject(t)
	lease := time.Now().Add(time.Minute).UTC().Truncate(time.Microsecond)
	claimed, err := svc.repo.ClaimViralVideoAnalysis(project.UserID, project.ID, project.StoryboardRevision, lease, project.AnalysisJSON, "queued")
	if err != nil || !claimed {
		t.Fatal(err)
	}
	var modelLookups atomic.Int32
	callback := "viral_audit_model_lookup"
	if err := db.Callback().Query().Before("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "model_channels" || tx.Statement.Table == "channel_models" {
			modelLookups.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer db.Callback().Query().Remove(callback)
	for i := 0; i < cap(videoReplicationAnalysisSlots); i++ {
		videoReplicationAnalysisSlots <- struct{}{}
	}
	done := make(chan struct{})
	go func() {
		svc.runViralVideoAnalysis(project.UserID, project.ID, lease, "script", viralState(project), nil)
		close(done)
	}()
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"viralDisabled":true}`}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cap(videoReplicationAnalysisSlots); i++ {
		<-videoReplicationAnalysisSlots
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop")
	}
	stored, _ := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if stored.Status != model.VideoReplicationStatusFailed || !strings.Contains(stored.Error, "暂未开放") || modelLookups.Load() != 0 {
		t.Fatalf("disabled worker reached the model: status=%s error=%s lookups=%d", stored.Status, stored.Error, modelLookups.Load())
	}
}

func TestViralAuditManualFactsClearStaleContextAndSaveAllScripts(t *testing.T) {
	svc, project, _ := viralTestProject(t)
	state := viralState(project)
	state.AssetDigest, state.ReferenceContext, state.Confirmed = "stale", "旧参考视频", false
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
		t.Fatal(err)
	}
	state.Scripts = append(state.Scripts, state.Scripts[0])
	state.Scripts[1].ID = "b"
	state.Scripts[1].Title = "手工第二方案"
	selected := "b"
	view, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Brief: &state.Brief, Confirmed: true, ManualBrief: true, Scripts: &state.Scripts, SelectedScriptID: &selected})
	if err != nil {
		t.Fatal(err)
	}
	if view.Analysis.Viral.ReferenceContext != "" || view.Analysis.Viral.BriefSource != "manual" || !view.Analysis.Viral.Confirmed || len(view.Analysis.Viral.Scripts) != 2 || view.Analysis.Viral.Scripts[1].Source != "manual" {
		t.Fatalf("manual snapshot invalid: %+v", view.Analysis.Viral)
	}
	options := state.Options
	options.Scene = "室内"
	view, err = svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Brief: &state.Brief, Options: &options, Scripts: &state.Scripts, SelectedScriptID: &selected})
	if err != nil || !view.Analysis.Viral.Confirmed || len(view.Analysis.Viral.Scripts) != 2 {
		t.Fatalf("saving options with unchanged facts revoked confirmation: %+v %v", view, err)
	}
}
