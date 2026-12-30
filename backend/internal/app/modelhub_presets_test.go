package app

import (
	"context"
	"slices"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestModelHubVideoPresetsNormalizeCleanly(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		model        string
		minDuration  int
		maxDuration  int
		maxImages    int
		maxVideos    int
		maxAudios    int
		defaultRes   string
		hasReference bool
	}{
		{"seedance-2.6", 4, 30, 30, 10, 10, "720p", true},
		{"seedance-2.6-flash", 4, 30, 10, 5, 5, "720p", true},
		{"seedance-2.5", 4, 30, 30, 10, 10, "720p", true},
		{"seedance-2.5-flash", 4, 30, 10, 5, 5, "720p", true},
		{"seedance-2.0", 4, 15, 9, 3, 3, "720p", true},
		{"seedance-2.0-fast", 4, 15, 9, 3, 3, "720p", true},
		{"seedance-2.0-mini", 4, 15, 9, 3, 3, "720p", true},
		{"happywan", 4, 45, 30, 10, 10, "720p", true},
		{"happywan-prime", 4, 45, 30, 10, 10, "720p", true},
		{"kling-4.5-preview", 4, 45, 2, 0, 0, "1080p", false},
	}

	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			raw := DefaultModelCapabilityConfigForModel("modelhub-video", tc.model)
			normalized, err := NormalizeModelCapabilityConfigForModel("video", "modelhub-video", tc.model, raw, center.registry)
			if err != nil {
				t.Fatalf("normalize %s: %v", tc.model, err)
			}
			v := normalized.Video
			if v == nil {
				t.Fatalf("%s missing video config", tc.model)
			}
			if v.Duration.Min != tc.minDuration || v.Duration.Max != tc.maxDuration {
				t.Fatalf("%s duration = %d..%d, want %d..%d", tc.model, v.Duration.Min, v.Duration.Max, tc.minDuration, tc.maxDuration)
			}
			if v.References.MaxImages != tc.maxImages || v.References.MaxVideos != tc.maxVideos || v.References.MaxAudios != tc.maxAudios {
				t.Fatalf("%s refs = %d/%d/%d, want %d/%d/%d", tc.model, v.References.MaxImages, v.References.MaxVideos, v.References.MaxAudios, tc.maxImages, tc.maxVideos, tc.maxAudios)
			}
			if v.DefaultResolution != tc.defaultRes || !v.GenerateAudio.Supported || !v.GenerateAudio.Default {
				t.Fatalf("%s defaultRes=%s generateAudio=%+v", tc.model, v.DefaultResolution, v.GenerateAudio)
			}
			if gotRef := slices.Contains(v.Operations, "reference_to_video"); gotRef != tc.hasReference {
				t.Fatalf("%s reference_to_video = %v, want %v", tc.model, gotRef, tc.hasReference)
			}
		})
	}
}

func TestModelHubImageSystemChannelRatioEndToEnd(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	adapter, ok := center.registry.Resolve("modelhub-image")
	if !ok {
		t.Fatal("modelhub-image not registered")
	}
	raw := DefaultModelCapabilityConfigForModel("modelhub-image", "gpt-image-2.6-flare")
	raw.Image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}
	raw.Image.Quality = ImageQualityConfig{Supported: true, Values: []string{"low", "medium", "high"}, Default: "medium"}
	raw.Image.MaxOutputs = 4
	normalized, err := NormalizeModelCapabilityConfigForModel("image", "modelhub-image", "gpt-image-2.6-flare", raw, center.registry)
	if err != nil {
		t.Fatalf("normalize modelhub-image: %v", err)
	}
	if normalized.Image == nil || normalized.Image.Size.Parameter != "aspect_ratio" {
		t.Fatalf("normalized image size = %#v", normalized.Image)
	}
	cfg := providerConfig{
		Model:           "gpt-image-2.6-flare",
		InterfaceType:   "modelhub-image",
		Size:            "1:1",
		ImageResolution: "2k",
		Quality:         "high",
		Count:           "2",
	}
	if err := applyImageParameterValues(&cfg, normalized.Image); err != nil {
		t.Fatalf("applyImageParameterValues: %v", err)
	}
	req := protocolRequestFromInput(canvasGenerationInput{
		Mode:   "image",
		Prompt: "极简陶瓷花瓶",
		Config: cfg,
	})
	spec, err := adapter.BuildCreate(context.Background(), protocol.RequestContext{Request: req})
	if err != nil {
		t.Fatalf("BuildCreate failed: %v", err)
	}
	body, ok := spec.Body.(map[string]any)
	if !ok {
		t.Fatalf("unexpected body type: %T", spec.Body)
	}
	if body["ratio"] != "1:1" || body["resolution"] != "2k" || body["quality"] != "high" || body["image_count"] != 2 {
		t.Fatalf("unexpected outbound body: %#v", body)
	}
	for _, leaked := range []string{"size", "n", "background"} {
		if _, exists := body[leaked]; exists {
			t.Fatalf("outbound body leaked OpenAI field %q: %#v", leaked, body)
		}
	}

	// Default unmodified capability profile (1:1 text-to-image) must also succeed end-to-end.
	defaultNorm, err := NormalizeModelCapabilityConfigForModel("image", "modelhub-image", "seedream-5.5", DefaultModelCapabilityConfigForModel("modelhub-image", "seedream-5.5"), center.registry)
	if err != nil {
		t.Fatalf("normalize default seedream-5.5: %v", err)
	}
	defaultCfg := providerConfig{Model: "seedream-5.5", InterfaceType: "modelhub-image", Size: "1:1"}
	if err := applyImageParameterValues(&defaultCfg, defaultNorm.Image); err != nil {
		t.Fatalf("apply default image parameters: %v", err)
	}
	defaultSpec, err := adapter.BuildCreate(context.Background(), protocol.RequestContext{
		Request: protocolRequestFromInput(canvasGenerationInput{Mode: "image", Prompt: "极简陶瓷花瓶", Config: defaultCfg}),
	})
	if err != nil {
		t.Fatalf("default 1:1 BuildCreate failed: %v", err)
	}
	defaultBody := defaultSpec.Body.(map[string]any)
	if defaultBody["ratio"] != "1:1" {
		t.Fatalf("default body = %#v", defaultBody)
	}
	for _, leaked := range []string{"size", "n", "background"} {
		if _, exists := defaultBody[leaked]; exists {
			t.Fatalf("default body leaked OpenAI field %q: %#v", leaked, defaultBody)
		}
	}
}
