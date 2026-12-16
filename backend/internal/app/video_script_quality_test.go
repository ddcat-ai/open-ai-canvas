package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestSyncVideoReplicationPreservesViralRunFailure(t *testing.T) {
	svc, db, _ := executionFixture(t)
	now := time.Now()
	paramsJSON, _ := json.Marshal(VideoReplicationParameters{
		Workspace:   "script",
		ViralSource: "draft-1",
		Auto:        true,
		Model:       "happywan-m3-480p",
	})
	storyboardJSON, _ := json.Marshal(VideoReplicationStoryboard{
		Shots: []VideoReplicationShot{{ID: "seg-1", Index: 0, DurationSec: 15, Title: "片段 1", Prompt: "测试"}},
	})
	plan := VideoReplicationPlan{
		Strategy:           VideoReplicationStrategyNative,
		Model:              "happywan-m3-480p",
		TargetSeconds:      15,
		TaskCount:          1,
		Continuity:         viralContinuityIndependent,
		StoryboardRevision: 1,
		ConfirmedAt:        now,
	}
	project := &model.VideoReplicationProject{
		ID:                 "viral-fail-1",
		UserID:             "user",
		Title:              "剧本测试",
		VideoType:          "",
		Status:             model.VideoReplicationStatusGenerating,
		Stage:              "完整视频生成中",
		ParametersJSON:     string(paramsJSON),
		StoryboardJSON:     string(storyboardJSON),
		StoryboardRevision: 1,
		PlanConfirmedAt:    &now,
	}
	plan.Digest = videoReplicationDigest(project)
	planJSON, _ := json.Marshal(plan)
	project.PlanJSON = string(planJSON)
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	run := &model.VideoReplicationShotRun{
		ID:             "run-fail-1",
		ProjectID:      project.ID,
		UserID:         "user",
		ShotID:         videoReplicationNativeShotID,
		Kind:           "video",
		IdempotencyKey: "k1",
		Status:         model.VideoReplicationRunFailed,
		Error:          "模型服务鉴权失败，请检查 API Key 和模型权限",
	}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.syncVideoReplication(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc.repo.VideoReplicationProject("user", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != model.VideoReplicationStatusFailed {
		t.Fatalf("status = %q, want failed", reloaded.Status)
	}
	if strings.Contains(reloaded.Error, "请先上传参考视频") || strings.Contains(reloaded.Stage, "请先上传参考视频") {
		t.Fatalf("viral failure overwritten with reference video error: stage=%q error=%q", reloaded.Stage, reloaded.Error)
	}
	if !strings.Contains(reloaded.Error, "模型服务鉴权失败") {
		t.Fatalf("real upstream failure lost: error=%q", reloaded.Error)
	}
}

func TestResolveVideoReplicationProviderDisabledModelReturnsBadRequest(t *testing.T) {
	svc, db, _ := executionFixture(t)
	if err := db.Create(&model.ModelChannel{
		ID: "ch-disabled-test", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Test", BaseURL: "https://example.com", APIFormat: "openai",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{
		ID: "cm-disabled-test", ChannelID: "ch-disabled-test", ModelKey: "happywan-s-stable", DisplayName: "HappyWan", Capability: "video", Protocol: model.ChannelInterfaceChatCompletion, Enabled: false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.resolveVideoReplicationProvider("user", EcommerceAgentModelRef{ChannelID: "ch-disabled-test", ModelKey: "happywan-s-stable"}, "video")
	if err == nil {
		t.Fatal("expected error for disabled model")
	}
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("expected HTTP 400 AppError, got %T: %v", err, err)
	}
}

func TestValidateVideoReferenceImageDimensions(t *testing.T) {
	tinyIcon := []model.VideoReplicationAsset{{Name: "图标", Category: model.VideoReplicationAssetProductImage, Width: 48, Height: 48}}
	if err := validateVideoReferenceImageDimensions(tinyIcon, "seedance", "seedance2.5-yx-ml"); err == nil {
		t.Fatal("expected 48x48 tiny icon to be rejected")
	}
	smallThumbnail := []model.VideoReplicationAsset{{Name: "商品图01", Category: model.VideoReplicationAssetProductImage, Width: 284, Height: 197}}
	if err := validateVideoReferenceImageDimensions(smallThumbnail, "seedance", "seedance2.5-yx-ml"); err != nil {
		t.Fatalf("284x197 thumbnail should be admitted for automatic lossless upscaling: %v", err)
	}
	threeView := []model.VideoReplicationAsset{{Name: "商品三视图", Category: model.VideoReplicationAssetProductImage, Width: 2172, Height: 724}}
	if err := validateVideoReferenceImageDimensions(threeView, "seedance", "seedance2.0-fast-Y"); err != nil {
		t.Fatalf("2172x724 three-view sheet should be admitted for automatic aspect-ratio padding: %v", err)
	}
	unknown := []model.VideoReplicationAsset{{Name: "商品图01", Category: model.VideoReplicationAssetProductImage, Width: 0, Height: 0}}
	if err := validateVideoReferenceImageDimensions(unknown, "seedance", "seedance2.0-fast-Y"); err != nil {
		t.Fatalf("unknown dimensions should not block: %v", err)
	}
}

func TestVideoReplicationEditPromptAntiCoexistenceAndLightingScope(t *testing.T) {
	refs := []map[string]string{{"category": model.VideoReplicationAssetProductImage, "resourceId": "r1"}}
	prompt := videoReplicationEditPrompt(
		VideoReplicationTypeProduct,
		VideoReplicationParameters{ReplaceMode: "product", SubjectHint: "瓢虫玩具", ProductName: "彩虹小马"},
		VideoReplicationShot{ProductPresence: videoReplicationPresenceHero},
		VideoReplicationStoryboard{SourceLook: "红色瓢虫投影灯", NewSubject: "白色独角兽玩偶"},
		"",
		refs,
	)
	for _, want := range []string{
		"清除旧品外观、Logo和旧图案，严禁新旧同框",
		"环境光和功能演示的受光位置",
		"沿用原片朝向、运动、接触和功能演示",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("edit prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "彻底清除旧品、Logo及灯光投影") || strings.Contains(prompt, "不含旧品灯光投影") {
		t.Fatal("old deletion rules must not erase the projected image")
	}
}

func TestNormalizeViralOutputReviewClampsMinorBoundaryOvershoot(t *testing.T) {
	fail := false
	res := viralOutputReviewResponse{
		Pass:     &fail,
		Coverage: viralOutputDimensions,
		Issues: []ViralOutputDeviation{{
			Dimension: "story", Start: 27.0, End: 30.5,
			Expected: "结尾定格商品", Observed: "结尾切黑屏", Suggestion: "补齐结尾画面",
		}},
	}
	normalizeViralOutputReview(&res, 30.04)
	if err := validateViralOutputReview(res, 30.04); err != nil {
		t.Fatalf("minor overshoot should clamp cleanly: %v", err)
	}
	if res.Issues[0].End != 30.04 {
		t.Fatalf("clamped end = %v, want 30.04", res.Issues[0].End)
	}
	far := viralOutputReviewResponse{
		Pass:     &fail,
		Coverage: viralOutputDimensions,
		Issues: []ViralOutputDeviation{{
			Dimension: "story", Start: 20.0, End: 22.0,
			Expected: "x", Observed: "y", Suggestion: "z",
		}},
	}
	normalizeViralOutputReview(&far, 15.0)
	if validateViralOutputReview(far, 15.0) == nil {
		t.Fatal("far out-of-range issue must still fail validation")
	}
}

func TestAddVideoReplicationAssetViralMultiVoiceAndDuration(t *testing.T) {
	svc, db, _ := executionFixture(t)
	paramsJSON, _ := json.Marshal(VideoReplicationParameters{
		Workspace:                "script",
		Viral:                    &ViralPlanOptions{Format: "drama-commerce"},
		MaxReferenceAudios:       4,
		MaxReferenceAudioSeconds: 30,
	})
	project := &model.VideoReplicationProject{
		ID: "viral-voice-1", UserID: "user", Title: "多音色测试", Status: model.VideoReplicationStatusDraft, ParametersJSON: string(paramsJSON),
	}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"v1", "v2"} {
		if err := db.Create(&model.Resource{
			ID: id, UserID: "user", Kind: "audio", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: id, MimeType: "audio/mpeg", Size: 1024, DurationMs: 12000,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddVideoReplicationAsset("user", project.ID, VideoReplicationAssetInput{Category: model.VideoReplicationAssetVoiceAudio, ResourceID: id, Name: id}); err != nil {
			t.Fatalf("failed adding voice %s: %v", id, err)
		}
	}
}

func TestResourceReferenceSnapshotBatchPathMatchesTaskAndLog(t *testing.T) {
	svc, db, _ := executionFixture(t)
	ids := []string{"res-b01", "res-b02", "res-b03", "res-b04", "res-b05", "res-b06", "res-b07", "res-b08"}
	if err := db.Create(&model.Task{
		ID: "task-match", UserID: "user", Status: model.TaskStatusSucceeded,
		InputJSON:  `{"references":[{"resourceId":"res-b03"}]}`,
		ResultJSON: `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{
		ID: "task-other", UserID: "user", Status: model.TaskStatusSucceeded,
		InputJSON:  `{"references":[{"resourceId":"res-unrelated"}]}`,
		ResultJSON: `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.TaskLog{
		ID: "log-match", UserID: "user", TaskID: "task-match",
		Message: "done", Payload: `{"resourceId":"res-b07"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		snap, err := svc.repo.ResourceReferenceSnapshot("user", "", ids)
		if err != nil {
			t.Fatal(err)
		}
		foundTask, foundLog := false, false
		for _, ref := range snap.Direct {
			if ref.Kind != "任务" {
				continue
			}
			if ref.ID != "task-match" || ref.ResourceID != "res-b03" || ref.TaskResourceRole != model.TaskResourceInput || !ref.BlocksAssetDelete() {
				t.Fatalf("unexpected task reference: %+v", ref)
			}
			foundTask = true
		}
		for _, doc := range snap.Documents {
			if doc.Kind == "任务" && doc.ID == "task-other" {
				t.Fatal("unrelated task included in batch snapshot")
			}
			if doc.Kind == "任务日志" && doc.ID == "log-match" {
				foundLog = true
			}
		}
		if !foundTask || !foundLog {
			t.Fatalf("batch snapshot mismatch: foundTask=%v foundLog=%v", foundTask, foundLog)
		}
	}
	check()
	if err := svc.repo.BackfillTaskResourceReferences(50); err != nil {
		t.Fatal(err)
	}
	check()
}
