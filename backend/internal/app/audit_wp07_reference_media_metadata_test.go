package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestStoredReferenceVideoMetadataDrivesTokenBilling(t *testing.T) {
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "ref-video", UserID: "quote-user", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", MimeType: "video/mp4", Size: 4096, DurationMs: 15_000}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("reference_video_billing", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", channelModel.ID).Update("reference_video_output_token_price_microcredits", 32_000_000).Error; err != nil {
		t.Fatal(err)
	}
	intent := ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}}
	input := quoteInput(intent, channelModel.ModelKey)
	input["config"].(map[string]any)["channelId"] = channel.ID
	resolved, err := svc.resolveSystemChannelModelSelection(testGroupAccess(svc), input, "canvas_video", "")
	if err != nil {
		t.Fatal(err)
	}
	// 客户端把时长压到 1ms；必须按资源库记录的 15 秒计算。
	resolved["referenceVideos"] = []any{map[string]any{"storageKey": "resource:ref-video", "bytes": 1, "durationMs": 1}}
	if err := svc.applyStoredReferenceMediaMetadata("quote-user", resolved); err != nil {
		t.Fatalf("applyStoredReferenceMediaMetadata() error = %v", err)
	}
	media := resolved["referenceVideos"].([]any)[0].(map[string]any)
	if media["durationMs"] != int64(15_000) || media["bytes"] != int64(4096) {
		t.Fatalf("metadata not rewritten from stored resource: %#v", media)
	}
	order, err := svc.taskBillingOrder("quote-user", &model.Task{ID: "video-task", Type: "canvas_video"}, resolved)
	if err != nil {
		t.Fatalf("taskBillingOrder() error = %v", err)
	}
	// (5s 生成 + 15s 参考) * 1280 * 720 * 24 / 1024 = 432000 tokens。
	if order.VideoFormulaTokens != 432_000 || order.ReferenceVideoMillis != 15_000 || !order.ReferenceVideoBilled {
		t.Fatalf("order formula=%d millis=%d billed=%v, want 432000/15000/true", order.VideoFormulaTokens, order.ReferenceVideoMillis, order.ReferenceVideoBilled)
	}
}

func TestStoredReferenceVideoMetadataCannotBeForgedBelowSizeLimit(t *testing.T) {
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceVolcengineArkVideo), "doubao-seedance-1-5-pro-251215")
	profile.Video.References.MaxVideoBytes = 1024
	profile.Video.Duration.Default = 5
	svc, db, channel, channelModel := createSystemChannelSelectionFixture(t, "video", model.ChannelInterfaceVolcengineArkVideo, profile, []model.ChannelModelPriceTier{
		{ID: "video-tier", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true},
	})
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "big-video", UserID: "user", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", MimeType: "video/mp4", Size: 4096, DurationMs: 15_000}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	input := map[string]any{
		"mode": "video", "prompt": "test",
		"config":          map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
		"referenceVideos": []any{map[string]any{"storageKey": "resource:big-video", "bytes": 1, "durationMs": 1}},
	}
	if err := svc.applyStoredReferenceMediaMetadata("user", input); err != nil {
		t.Fatalf("applyStoredReferenceMediaMetadata() error = %v", err)
	}
	if err := svc.ValidateTaskCapability(input); err == nil || !strings.Contains(err.Error(), "大小限制") {
		t.Fatalf("forged bytes must not bypass size limit, got %v", err)
	}
}
