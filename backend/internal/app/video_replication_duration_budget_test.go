package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
)

func TestVideoDurationBudgetUsesStoredModel(t *testing.T) {
	outboundtest.PublicDNS(t, "example.com")
	svc, db := mockEcommerceAgentService(t)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{ID: "budget-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Budget", BaseURL: "https://example.com", APIKey: "test", APIFormat: "openai"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	selected := model.ChannelModel{ID: "budget-model", ChannelID: channel.ID, ModelKey: "wan3.0-video", ProviderModelKey: "wan3.0-video", Capability: "video", Protocol: model.ChannelInterfaceNewAPIChannel1, Enabled: true, PriceConfigured: true}
	for _, mode := range []string{"independent", "combined", ""} {
		cfg := DefaultModelCapabilityConfigForModel(string(selected.Protocol), selected.ModelKey)
		cfg.Video.References.DurationBudgetMode = mode
		selected.CapabilityConfigJSON = mustEncodeModelCapabilityConfig(t, cfg)
		if err := svc.repo.SaveChannelModel(&selected); err != nil {
			t.Fatal(err)
		}
		params := VideoReplicationParameters{ChannelID: channel.ID, Model: selected.ModelKey, ReferenceMode: "reference", MaxReferenceVideos: 1, ReferenceDurationBudgetMode: "independent"}
		if !svc.applyVideoReplicationModelLimits("owner", &params) {
			t.Fatal("stored profile not resolved")
		}
		if params.ReferenceDurationBudgetMode != mode || params.MaxReferenceAudioSeconds != 15 {
			t.Fatalf("stored model not authoritative: %+v", params)
		}
	}
}

func TestVideoReplicationIndependentDurationBudget(t *testing.T) {
	allowed := []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	params := VideoReplicationParameters{SegmentSeconds: 15, MaxReferenceVideoSeconds: 15, MaxReferenceAudioSeconds: 15, MaxReferenceVideos: 1, ReferenceMode: "reference", AudioMode: "replace", ShotSeconds: allowed, ReferenceDurationBudgetMode: "independent"}
	limit := videoReplicationVoiceSegmentSeconds(params, 1)
	segments := videoReplicationAutoSegments(VideoReplicationVideoAnalysis{DurationMs: 12000}, limit, allowed)
	if limit != 15 || len(segments) != 1 || segments[0].Seconds != 12 {
		t.Fatalf("independent 12s plan: limit=%d segments=%+v", limit, segments)
	}
	if budget := videoReplicationVoiceBudgetMs(params, 12); budget != 15000 || budget < 5700 {
		t.Fatalf("5.7s audio must retain independent 15s budget, got %d", budget)
	}
	params.AudioMode = "keep"
	if got := videoReplicationVoiceBudgetMs(params, 9); got != 15000 {
		t.Fatalf("auto source voice was reduced to %d", got)
	}
	params.MaxReferenceAudioSeconds = 3
	if got := videoReplicationVoiceBudgetMs(params, 12); got != 3000 {
		t.Fatalf("audio clipping must respect audio cap: %d", got)
	}
	params.MaxReferenceAudioSeconds = 0
	if got := videoReplicationVoiceBudgetMs(params, 12); got != -1 {
		t.Fatalf("undeclared audio cap: %d", got)
	}
	for _, mode := range []string{"", "combined"} {
		params.ReferenceDurationBudgetMode = mode
		params.AudioMode = "replace"
		limit = videoReplicationVoiceSegmentSeconds(params, 1)
		segments = videoReplicationAutoSegments(VideoReplicationVideoAnalysis{DurationMs: 12000}, limit, allowed)
		if limit != 10 || len(segments) != 2 || segments[0].Seconds != 8 || segments[1].Seconds != 4 {
			t.Fatalf("legacy combined behavior changed: %q limit=%d segments=%+v", mode, limit, segments)
		}
		if got := videoReplicationVoiceBudgetMs(params, 9); got != 5700 {
			t.Fatalf("combined 9s source voice budget=%d", got)
		}
	}
}

func TestVideoDurationBudgetCapabilityRoundTrip(t *testing.T) {
	for _, mode := range []string{"", "combined", "independent"} {
		cfg := DefaultModelCapabilityConfigForModel("newapi-channel-1", "seedance")
		cfg.Video.References.DurationBudgetMode = mode
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var parsed ModelCapabilityConfig
		if err = json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		if err = validateVideoCapabilityConfig(parsed.Video); err != nil {
			t.Fatal(err)
		}
		normalized, err := NormalizeModelCapabilityConfigForModel("video", "newapi-channel-1", "wan3.0-video", &parsed)
		if err != nil || normalized.Video.References.DurationBudgetMode != mode {
			t.Fatalf("normalization overwrote saved mode %q: %v", mode, err)
		}
		if parsed.Video.References.DurationBudgetMode != mode {
			t.Fatalf("app config lost %q", mode)
		}
		var provider struct {
			Video *generation.VideoCapabilityConfig `json:"video"`
		}
		if err = json.Unmarshal(raw, &provider); err != nil {
			t.Fatal(err)
		}
		if provider.Video.References.DurationBudgetMode != mode {
			t.Fatalf("provider projection lost %q", mode)
		}
	}
	cfg := DefaultModelCapabilityConfigForModel("newapi-channel-1", "seedance")
	cfg.Video.References.DurationBudgetMode = "unknown"
	if validateVideoCapabilityConfig(cfg.Video) == nil {
		t.Fatal("unknown budget mode accepted")
	}
	for _, entry := range []struct{ protocol, model string }{{"dashscope-wan3-video", ""}, {"custom-wan", "wan3.0-video"}, {"custom-wan", "wan3.0-video-prime"}} {
		if got := DefaultModelCapabilityConfigForModel(entry.protocol, entry.model).Video.References.DurationBudgetMode; got != "independent" {
			t.Fatalf("Wan defaults=%q for %+v", got, entry)
		}
	}
	if got := DefaultModelCapabilityConfigForModel("newapi-channel-1", "doubao-seedance-2-5").Video.References.DurationBudgetMode; got != "" {
		t.Fatalf("Seedance default changed: %q", got)
	}
}
