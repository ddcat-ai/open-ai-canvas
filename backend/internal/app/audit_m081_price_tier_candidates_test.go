package app

import (
	"testing"

	"yingce/backend/internal/model"
)

// TestPriceTierCandidatesFilterDisabledAndUnconfigured 证明价格档候选只保留启用且已定价的档位。
func TestPriceTierCandidatesFilterDisabledAndUnconfigured(t *testing.T) {
	channelModel := model.ChannelModel{PriceTiers: []model.ChannelModelPriceTier{
		{ID: "disabled", SelectorJSON: `{"operation":"text_to_image","quality":"2k"}`, Enabled: false, PriceConfigured: true},
		{ID: "unconfigured", SelectorJSON: `{"operation":"text_to_image","quality":"2k"}`, Enabled: true, PriceConfigured: false},
		{ID: "active", SelectorJSON: `{"operation":"text_to_image","quality":"2k"}`, Enabled: true, PriceConfigured: true},
	}}
	intent := ModelRequestIntent{Capability: "image", Operation: "text_to_image", Options: map[string]any{"quality": "2k"}}
	requested, candidates := priceTierCandidates(channelModel, intent)
	if len(candidates) != 1 || candidates[0].tier == nil || candidates[0].tier.ID != "active" {
		t.Fatalf("candidates = %#v, want only active tier", candidates)
	}
	if requested["quality"] != "2k" || requested["operation"] != "text_to_image" {
		t.Fatalf("requested selector = %#v", requested)
	}
	if tier := channelModelPriceTierForIntent(channelModel, intent); tier == nil || tier.ID != "active" {
		t.Fatalf("channelModelPriceTierForIntent = %#v, want active", tier)
	}
	if !channelModelHasCompatiblePriceTier(channelModel, intent) {
		t.Fatal("channelModelHasCompatiblePriceTier = false, want true")
	}
}
