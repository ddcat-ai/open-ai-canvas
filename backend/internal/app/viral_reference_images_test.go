package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
)

func TestViralLegacyReferenceBindingsFollowShots(t *testing.T) {
	shots := []ViralScriptShot{{Start: 0, End: 6}, {Start: 6, End: 12}}
	needs := []ViralReferenceNeed{
		{ID: "r1", Kind: "person", Name: "店员", ShotStarts: []float64{0, 6}},
		{ID: "r2", Kind: "scene", Name: "店铺", ShotStarts: []float64{6}},
	}
	binding := viralReferenceBindingText([]viralVideoReference{{need: needs[0], index: 2}, {need: needs[1], index: 3}}, shots, 4, 8)
	if !strings.Contains(binding, "店员 使用 @图片2") || !strings.Contains(binding, "店铺 使用 @图片3") {
		t.Fatalf("segment crossing a shot boundary must retain both references: %s", binding)
	}
	if !strings.Contains(binding, "@图片3 作为拍摄场地") || !strings.Contains(binding, "不沿用参考视频的场地") || strings.Contains(binding, "@图片2 作为拍摄场地") {
		t.Fatalf("only scene references become the shooting location: %s", binding)
	}
}

func TestViralCastAndSceneMaterialsMustBeUsed(t *testing.T) {
	for description, want := range map[string]bool{
		"【场景】现代简约卫生间": true, "【人物+商品】女士身穿橙色工装马甲": true, "【人物】女士白衬衫": true, "【道具】木质托盘": true,
		"【商品】橙色马甲正面": false, "【场景+商品】装修完成的卫生间": true, "瓶身标签特写": false, "【商品": false,
	} {
		if got := viralMaterialIsCastOrScene(description); got != want {
			t.Fatalf("viralMaterialIsCastOrScene(%q) = %v, want %v", description, got, want)
		}
	}
}

func TestViralConfirmedReferencesAndSwitchedModelReachRealTasks(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	outboundtest.PublicDNS(t, "models.example.com")
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Update("base_url", "https://models.example.com").Error; err != nil {
		t.Fatal(err)
	}
	videoProfile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceMiniMaxVideo), "MiniMax-H3")
	videoProfile.Video.Operations = []string{"text_to_video", "image_to_video", "reference_to_video"}
	videoProfile.Video.References.MaxImages = 4
	videoProfile.Video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{15}, Default: 15}
	videoProfile.Video.Resolutions = []string{"480P"}
	videoProfile.Video.DefaultResolution = "480P"
	models := []model.ChannelModel{
		{ID: "switched-video-model", ChannelID: "channel", ModelKey: "MiniMax-H3", Capability: "video", Protocol: model.ChannelInterfaceMiniMaxVideo, Enabled: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, videoProfile)},
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"imageWorkbenchEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		tier := model.ChannelModelPriceTier{ID: "price-" + m.ID, ChannelModelID: m.ID, SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true}
		if err := db.Create(&tier).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"product", "cast-image", "front-reference"} {
		if err := db.Create(&model.Resource{ID: id, UserID: "user", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady}).Error; err != nil {
			t.Fatal(err)
		}
	}
	params := VideoReplicationParameters{Model: "previous-model", TargetSeconds: 15, Viral: &ViralPlanOptions{Stage: "script", Confirmed: true}}
	parameterJSON, _ := json.Marshal(params)
	draft := &model.VideoReplicationProject{ID: newID(), UserID: "user", Title: "测试策划", ParametersJSON: string(parameterJSON), Status: model.VideoReplicationStatusAnalyzed}
	if err := s.repo.CreateVideoReplicationProject(draft); err != nil {
		t.Fatal(err)
	}
	for _, input := range []VideoReplicationAssetInput{
		{ResourceID: "product", Category: model.VideoReplicationAssetProductImage},
		{ResourceID: "front-reference", Category: model.VideoReplicationAssetViralReference},
	} {
		if _, err := s.AddVideoReplicationAsset("user", draft.ID, input); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddVideoReplicationAsset("user", draft.ID, VideoReplicationAssetInput{ResourceID: "product", Category: model.VideoReplicationAssetViralReference}); err == nil {
		t.Fatal("duplicate image was accepted in a different role")
	}
	assets, err := s.repo.VideoReplicationAssets("user", draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	script := ViralScript{ID: newID(), Title: "店员展示商品", Shots: []ViralScriptShot{{Start: 0, End: 15}, {Start: 15, End: 30}}, ReferenceNeeds: []ViralReferenceNeed{
		{ID: "r1", Kind: "person", Name: "店员", Description: "黑色短发，米色围裙", ShotStarts: []float64{0}},
		{ID: "r2", Kind: "prop", Name: "托盘", Description: "浅木托盘", ShotStarts: []float64{0}},
	}}
	batch := ViralScriptBatch{ID: newID(), Seconds: 30, Scripts: []ViralScript{script}, Inputs: &ViralScriptInputs{EcommerceAgentModelRef: EcommerceAgentModelRef{ModelKey: "previous-model"}, ModelFamily: "minimax", MediaDigest: viralMediaDigest(assets, params), Language: "英语"}}
	analysis, _ := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{ModelFamily: "minimax", Batches: []ViralScriptBatch{batch}}})
	if err := s.repo.UpdateVideoReplicationProject("user", draft.ID, map[string]any{"analysis_json": string(analysis)}); err != nil {
		t.Fatal(err)
	}
	run := &model.VideoReplicationShotRun{ID: newID(), UserID: "user", ProjectID: draft.ID, Kind: viralReferenceRunKind,
		ShotID: viralReferenceShotID(script.ID, "r1"), Version: 1, Status: model.VideoReplicationRunSucceeded,
		OutputResourceID: "cast-image", ParametersJSON: `{"resourceId":"cast-image","description":"画面里的角色穿蓝色夹克"}`}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	observations, err := s.ReadViralReferenceContext(context.Background(), "user", draft.ID, script.ID, ViralReferenceContextInput{ReferenceIDs: []string{"r1"}})
	if err != nil || observations["r1"] != "画面里的角色穿蓝色夹克" {
		t.Fatalf("preview did not recover the saved visual observation: %+v, %v", observations, err)
	}
	input := ViralGenerateInput{IdempotencyKey: "viral-qa-submit", ScriptID: script.ID, Model: "MiniMax-H3", ChannelID: "channel", Ratio: "16:9", Resolution: "480P", MaxReferenceImages: 4, ReferenceIDs: []string{"r1"}, Segments: []ViralGenerateSegment{{Seconds: 15, Prompt: "改过的提示词，@图片2 布景，店员展示 @图片1"}, {Seconds: 15, Prompt: "继续展示 @图片1"}}}
	if _, err := s.GenerateViralVideo("user", draft.ID, input, ""); err == nil || !strings.Contains(err.Error(), "请确认") {
		t.Fatalf("unconfirmed missing reference accepted: %v", err)
	}
	input.AllowMissingReferences = true
	provider, err := s.resolveVideoReplicationProvider("user", EcommerceAgentModelRef{ModelKey: input.Model, ChannelID: input.ChannelID}, "video")
	if err != nil {
		t.Fatal(err)
	}
	allowed := viralVideoSeconds(s.viralVideoProfile(provider))
	if !slices.Contains(allowed, 15) {
		t.Fatalf("fixture model must support 15-second videos: %v", allowed)
	}
	// A different segment ceiling in the same family must no longer force a replan.
	batch.Inputs.SegmentMaxSeconds = slices.Max(allowed) + 1
	batch.Inputs.ModelFamily = "seedance"
	mismatched, _ := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{ModelFamily: "seedance", Batches: []ViralScriptBatch{batch}}})
	if err := s.repo.UpdateVideoReplicationProject("user", draft.ID, map[string]any{"analysis_json": string(mismatched)}); err != nil {
		t.Fatal(err)
	}
	input.ModelLabel = "Seedance" // A submitted display label cannot forge the catalog family.
	if _, err := s.PrepareViralVideo("user", draft.ID, input); err != nil {
		t.Fatalf("different model family must reuse recognized material: %v", err)
	}
	batch.Inputs.ModelFamily = "minimax"
	analysis, _ = json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{ModelFamily: "minimax", Batches: []ViralScriptBatch{batch}}})
	if err := s.repo.UpdateVideoReplicationProject("user", draft.ID, map[string]any{"analysis_json": string(analysis)}); err != nil {
		t.Fatal(err)
	}
	incompatible := input
	incompatible.Resolution = "1080P"
	if prepared, err := s.PrepareViralVideo("user", draft.ID, incompatible); err != nil || prepared.Resolution != "480P" {
		t.Fatalf("resolution must follow current model before dispatch: %+v %v", prepared, err)
	}
	var projectCount int64
	if err := db.Model(&model.VideoReplicationProject{}).Count(&projectCount).Error; err != nil || projectCount != 1 {
		t.Fatalf("preflight must not create a video project: %d, %v", projectCount, err)
	}
	created, err := s.GenerateViralVideo("user", draft.ID, input, "")
	if err != nil || created.Status == model.VideoReplicationStatusFailed {
		t.Fatalf("switched model must be accepted: %+v, %v", created, err)
	}
	var runs []model.VideoReplicationShotRun
	if err := db.Where("project_id = ?", created.ID).Find(&runs).Error; err != nil || len(runs) != 1 {
		t.Fatalf("expected only the first segment to be submitted after all assets: %+v, %v", runs, err)
	}
	var task model.Task
	if err := db.First(&task, "type = ?", "canvas_video").Error; err != nil {
		t.Fatal(err)
	}
	if task.Model != "MiniMax-H3" || !strings.Contains(task.Prompt, "改过的提示词") || !strings.Contains(task.Prompt, "店员 使用 参考图3") || !strings.Contains(task.Prompt, "参考图2 布景") || strings.Contains(task.Prompt, "@图片") || !strings.Contains(task.Prompt, "画面里的角色穿蓝色夹克") || !strings.Contains(task.Prompt, "口播与对白统一使用英语") || !strings.Contains(task.InputJSON, "cast-image") || !strings.Contains(task.InputJSON, "front-reference") || !strings.Contains(task.InputJSON, "480P") {
		t.Fatalf("wrong model, media, or prompt at dispatch: %s %s %s", task.Model, task.Prompt, task.InputJSON)
	}
}
