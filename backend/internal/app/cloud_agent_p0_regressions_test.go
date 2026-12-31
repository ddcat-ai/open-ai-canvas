package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/model"
)

func TestCloudAgentModelListCompactsLargeCatalogAndBoundsEventPayload(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceVolcengineArkImage), "seedream-compact")
	profile.Image.Size = ImageSizeConfig{
		Parameter: "size",
		Values:    []string{"1024x1024", "16:9", "9:16"},
		Default:   "1024x1024",
		Presets:   kemeiSeedreamImagePresets(),
	}
	encodedProfile := mustEncodeModelCapabilityConfig(t, profile)
	for i := 0; i < 80; i++ {
		id := fmt.Sprintf("bulk-img-%03d", i)
		cm := &model.ChannelModel{
			ID:                    id,
			ChannelID:             "channel",
			ModelKey:              id,
			DisplayName:           fmt.Sprintf("测试图片模型 %d", i),
			Capability:            "image",
			Protocol:              model.ChannelInterfaceVolcengineArkImage,
			CapabilityConfigJSON:  encodedProfile,
			BillingMode:           "fixed_request",
			UnitPriceMicrocredits: 100_000,
			PriceConfigured:       true,
			Enabled:               true,
		}
		if err := db.Create(cm).Error; err != nil {
			t.Fatal(err)
		}
		tier := &model.ChannelModelPriceTier{
			ID:                    "tier-" + id,
			ChannelModelID:        id,
			SelectorKey:           "{}",
			SelectorJSON:          "{}",
			BillingMode:           "fixed_request",
			UnitPriceMicrocredits: 100_000,
			PriceConfigured:       true,
			Enabled:               true,
		}
		if err := db.Create(tier).Error; err != nil {
			t.Fatal(err)
		}
	}

	result, err := s.cloudAgentModelList(testGroupUserID(s), &ModelRequestIntent{Capability: "image", Inputs: map[string]int{}, Options: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"presets"`) {
		t.Fatal("compacted model_list should strip redundant presets arrays")
	}
	// Simulate an oversized tool result hitting cloudAgentToolResult and verify event stays within limit.
	call := cloudAgentCall{ID: "call-1"}
	call.Function.Name = "model_list"
	call.Function.Arguments = `{"mode":"image","referenceNodeIds":[]}`
	state := &cloudAgentRuntime{
		Decisions: map[string]string{},
		Events:    []CloudAgentEvent{},
		Calls:     []cloudAgentCall{call},
	}
	cloudAgentToolResult("run-1", state, call, result, nil)
	if len(state.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(state.Events))
	}
	eventRaw, err := json.Marshal(state.Events[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventRaw) > cloudAgentEventPayloadLimit {
		t.Fatalf("tool_completed event payload = %d bytes, exceeds limit %d", len(eventRaw), cloudAgentEventPayloadLimit)
	}
}

func TestCloudAgentSupportsImageUsageBillingMode(t *testing.T) {
	s, db, a := agentMediaFixture(t)
	pricing := &model.ImagePricing{
		OutputTiers: []model.ImagePriceTier{{MaxPixels: 0, UnitPriceMicrocredits: 100_000}},
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceGeminiImage), "gemini-nano-banana-3")
	cm := &model.ChannelModel{
		ID:                   "img-usage-cm",
		ChannelID:            "channel",
		ModelKey:             "gemini-nano-banana-3",
		DisplayName:          "Nano Banana 3",
		Capability:           "image",
		Protocol:             model.ChannelInterfaceGeminiImage,
		CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile),
		BillingMode:          imagebilling.Mode,
		PriceConfigured:      true,
		Enabled:              true,
	}
	if err := db.Create(cm).Error; err != nil {
		t.Fatal(err)
	}
	tier := &model.ChannelModelPriceTier{
		ID:              "img-usage-tier",
		ChannelModelID:  cm.ID,
		SelectorKey:     "{}",
		SelectorJSON:    "{}",
		BillingMode:     imagebilling.Mode,
		ImagePricing:    pricing,
		PriceConfigured: true,
		Enabled:         true,
	}
	if err := db.Create(tier).Error; err != nil {
		t.Fatal(err)
	}

	a.Mode, a.ChannelModelKey, a.NodeID = "image", "gemini-nano-banana-3", "img-usage-node"
	a.Duration, a.VideoGenerateAudio, a.Size, a.Quality = 0, nil, "1:1", ""
	a.Prompt, a.SourceNodeID, a.ReferenceNodeIDs = "一只猫", "", nil
	run, state := agentMediaRun(t, s, a, "request_approval")
	req, _, err := s.prepareCloudAgentMedia(run, &state, agentMediaCall(a))
	if err != nil {
		t.Fatalf("prepareCloudAgentMedia failed: %v", err)
	}
	req.admission = &taskAdmission{ID: "agent-img-usage-test", MaxCharge: 1_000_000, AgentRunID: run.ID}
	req.creationPrepare = &creationTaskPreparation{}
	if _, err := s.CreateTask("user", req); err != nil {
		t.Fatalf("Agent CreateTask rejected image_usage billing mode: %v", err)
	}
}

func TestCloudAgentMediaSizeAllowsSameFramePixelToRatioNormalization(t *testing.T) {
	// 1024x1024 normalized to 1:1 on an aspect_ratio model must pass.
	if err := validateCloudAgentResolvedMediaOptions(
		map[string]any{"size": "1024x1024"},
		map[string]any{"mode": "image", "capabilityOptions": map[string]any{"size": "1:1"}, "config": map[string]any{"size": "1:1"}},
	); err != nil {
		t.Fatalf("1024x1024 -> 1:1 should be accepted as same frame: %v", err)
	}
	// 1280x720 normalized to 16:9 must pass.
	if err := validateCloudAgentResolvedMediaOptions(
		map[string]any{"size": "1280x720"},
		map[string]any{"mode": "image", "capabilityOptions": map[string]any{"size": "16:9"}, "config": map[string]any{"size": "16:9"}},
	); err != nil {
		t.Fatalf("1280x720 -> 16:9 should be accepted as same frame: %v", err)
	}
	// Genuine aspect mismatch (1024x1024 -> 16:9) must still fail.
	if err := validateCloudAgentResolvedMediaOptions(
		map[string]any{"size": "1024x1024"},
		map[string]any{"mode": "image", "capabilityOptions": map[string]any{"size": "16:9"}, "config": map[string]any{"size": "16:9"}},
	); err == nil {
		t.Fatal("1024x1024 -> 16:9 should still be rejected")
	}
	// Genuine pixel-to-pixel mismatch (1024x1024 -> 512x512) must still fail.
	if err := validateCloudAgentResolvedMediaOptions(
		map[string]any{"size": "1024x1024"},
		map[string]any{"mode": "image", "capabilityOptions": map[string]any{"size": "512x512"}, "config": map[string]any{"size": "512x512"}},
	); err == nil {
		t.Fatal("1024x1024 -> 512x512 should still be rejected")
	}
}

func TestCloudAgentStepBudgetExhaustedReturnsFriendlyUserMessage(t *testing.T) {
	msg := cloudAgentUserFailureMessage("run-123", errors.New("step budget exhausted"))
	if strings.Contains(msg, "Agent 执行中断") || strings.Contains(msg, "诊断号") {
		t.Fatalf("step budget exhausted rendered as internal failure: %q", msg)
	}
	if !strings.Contains(msg, "步数上限") || !strings.Contains(msg, "继续") {
		t.Fatalf("unexpected step budget message: %q", msg)
	}
	if got := cloudAgentUserFailureMessage("run-123", errCloudAgentStepBudgetExhausted); got != errCloudAgentStepBudgetExhausted.Message {
		t.Fatalf("sentinel error message = %q, want %q", got, errCloudAgentStepBudgetExhausted.Message)
	}
}

func TestMaxOutputTokensReadsTextOptions(t *testing.T) {
	if got := maxOutputTokens(map[string]any{"textOptions": map[string]any{"maxOutputTokens": 2048}}); got != 2048 {
		t.Fatalf("maxOutputTokens(textOptions) = %d, want 2048", got)
	}
}
