package app

import (
	"slices"
	"testing"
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
