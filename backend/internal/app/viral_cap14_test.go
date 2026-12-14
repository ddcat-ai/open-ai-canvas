package app

import (
	"slices"
	"testing"
)

func TestViralFourteenSecondModelReplansOldDraft(t *testing.T) {
	profile := &VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "range", Min: 4, Max: 14, Step: 1}, References: VideoReferenceConfig{MaxImages: 9, MaxVideos: 3, MaxAudios: 3}}
	allowed := viralAllowedSegmentSeconds(viralVideoSeconds(profile))
	script := ViralScript{ExtendedSeconds: 30, SegmentSeconds: []int{15, 15}, Shots: []ViralScriptShot{{End: 15}, {Start: 15, End: 30}}}
	if got := viralGenerationSegmentsForScript(30, allowed, script); len(got) != 3 || slices.Max(got) > 14 {
		t.Fatalf("old segments reused: %v", got)
	}
	for total := 4; total <= 120; total++ {
		parts := viralGenerationSegments(total, allowed)
		sum := 0
		for _, v := range parts {
			if v < 4 || v > 14 {
				t.Fatalf("%d: %v", total, parts)
			}
			sum += v
		}
		if sum != total || len(parts) != (total+13)/14 {
			t.Fatalf("%d: %v", total, parts)
		}
	}
	if viralTailFrameFits(3, 9, 9, 6, 0) || !viralTailFrameFits(3, 8, 9, 6, 0) {
		t.Fatal("tail frame must share the image budget")
	}
}

func TestViralFourteenSecondReferenceLimits(t *testing.T) {
	p := &VideoCapabilityConfig{Operations: []string{"reference_to_video"}, Duration: VideoDurationConfig{Selection: "range", Min: 4, Max: 14, Step: 1}, References: VideoReferenceConfig{MaxImages: 9, MaxAudios: 3, MaxVideos: 3}}
	for _, tc := range []struct {
		images, audios, videos int
		seconds                string
		ok                     bool
	}{
		{9, 3, 3, "14", true}, {10, 3, 3, "14", false}, {9, 4, 3, "14", false}, {9, 3, 4, "14", false}, {9, 3, 3, "15", false},
	} {
		in := canvasGenerationInput{Metadata: map[string]any{"videoOperation": "reference_to_video"}, ReferenceImages: make([]providerMedia, tc.images), ReferenceAudios: make([]providerMedia, tc.audios), ReferenceVideos: make([]providerMedia, tc.videos)}
		in.Config.VideoSeconds = tc.seconds
		if err := validateVideoTask(p, in); (err == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestViralFourteenSecondQuote(t *testing.T) {
	allowed := viralVideoSeconds(&VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "range", Min: 4, Max: 14, Step: 1}})
	s, db, params, images := newViralBillingFixture(t, "fixed_request", allowed)
	if err := db.Table("channel_model_price_tiers").Where("id = ?", "viral-billing-price").Update("unit_price_microcredits", 800000).Error; err != nil {
		t.Fatal(err)
	}
	script := ViralScript{ExtendedSeconds: 30, SegmentSeconds: []int{15, 15}, Shots: []ViralScriptShot{{End: 15}, {Start: 15, End: 30}}}
	_, segments, err := viralAutoFitScript(script, nil, allowed, 30)
	if err != nil || len(segments) != 3 {
		t.Fatalf("segments=%v err=%v", segments, err)
	}
	var shots []VideoReplicationShot
	for _, part := range segments {
		shots = append(shots, VideoReplicationShot{DurationSec: part.Seconds, Prompt: "展示商品"})
	}
	quote, err := s.quoteViralVideo("user", params, shots, images, nil)
	if err != nil || quote != 2.4 {
		t.Fatalf("quote=%v err=%v", quote, err)
	}
}
