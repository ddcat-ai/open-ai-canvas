package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestImage8KRouteAndSKU(t *testing.T) {
	prices := model.ChannelModel{PriceTiers: []model.ChannelModelPriceTier{
		{ID: "standard", SelectorJSON: `{"quality":"4k"}`, Enabled: true, PriceConfigured: true},
		{ID: "large", SelectorJSON: `{"quality":"8k"}`, Enabled: true, PriceConfigured: true},
	}}
	for _, options := range []map[string]any{
		{"size": "7680x4320"}, {"size": "5760x5760", "quality": "high"},
		{"size": "16:9", "imageResolution": "8K"}, {"quality": "8k"},
	} {
		intent := ModelRequestIntent{Capability: "image", Options: options}
		if tier := channelModelPriceTierForIntent(prices, intent); tier == nil || tier.ID != "large" {
			t.Fatalf("wrong price tier for %v: %+v", options, tier)
		}
		spec := CapabilitySpec{Capability: "image", Options: map[string]OptionConstraint{
			"size": {Values: []any{"*"}}, "quality": {Values: []any{"*"}}, "imageResolution": {Values: []any{"*"}},
		}}
		if MatchCapability(spec, intent).Matched {
			t.Fatalf("undeclared wildcard route accepted %v", options)
		}
		spec.Options["imageResolution"] = OptionConstraint{Values: []any{"4k", "8k"}}
		if m := MatchCapability(spec, intent); !m.Matched {
			t.Fatalf("declared 8K failed: %v", m.Reasons)
		}
	}
	for _, invalid := range []string{"8208x3072", "8192x8192", "9000x3000"} {
		if imageResolutionFromSize(invalid) != "" {
			t.Fatalf("unexpected price for oversize image %s", invalid)
		}
	}
}

func TestImage8KStandardAndCustomDimensions(t *testing.T) {
	for _, row := range openAIImageDefaultSizeTable {
		w, h, ok := canvasPixels(row.tierSizes[2])
		dims, found := workflowImageDimensions(row.ratio + "-8K")
		if !ok || !found || dims != [2]int{w * 2, h * 2} {
			t.Fatalf("%s produced %v", row.ratio, dims)
		}
		if imageResolutionTierForSize(int64(dims[0]), int64(dims[1])) != "8k" {
			t.Fatalf("missing 8K price for %v", dims)
		}
	}
	for _, ratio := range []float64{1.0 / 3, 3, 1.25, 1.9, 0.6} {
		w, h := image8KDimensions(ratio)
		if max(w, h) > 8192 || w*h > 33554432 || w%16 != 0 || h%16 != 0 || w*h <= 8294400 || max(w, h) > min(w, h)*3 {
			t.Fatalf("invalid custom size: %d x %d", w, h)
		}
	}
	if got := geminiImageConfigFor(providerConfig{ImageResolution: "8k", Size: "16:9"}); got == nil || got.ImageSize != "8K" || got.AspectRatio != "16:9" {
		t.Fatalf("image request lost 8K: %+v", got)
	}
	if _, _, err := grokImageRequestBody(canvasGenerationInput{Config: providerConfig{ImageResolution: "8k"}}); err == nil {
		t.Fatal("unsupported protocol silently downgraded 8K")
	}
	profile := &ImageCapabilityConfig{Resolution: ImageResolutionConfig{Supported: true, Values: []string{"8k"}}}
	if _, err := volcengineArkImageBody(canvasGenerationInput{ImageCapability: profile, Config: providerConfig{Size: "7680x4320"}}); err == nil {
		t.Fatal("Ark silently downsized the 8K image")
	}
}

func TestImageResolutionFromSizeSupportsSeedream15k(t *testing.T) {
	cases := map[string]string{
		"1024x1024": "1k",
		"1424x800":  "1k",
		"1536x1536": "1.5k",
		"2048x1152": "1.5k",
		"2352x1008": "1.5k",
		"2048x2048": "2k",
		"2816x1584": "2k",
		"3840x2160": "4k",
	}
	for size, want := range cases {
		if got := imageResolutionFromSize(size); got != want {
			t.Fatalf("imageResolutionFromSize(%q) = %q, want %q", size, got, want)
		}
	}
}

func TestNormalizeImagePriceQualityKeepsSeedream15k(t *testing.T) {
	if got := normalizeImagePriceQuality("", "1536x1536"); got != "1.5k" {
		t.Fatalf("normalizeImagePriceQuality(1536x1536) = %q, want 1.5k", got)
	}
	if got := normalizeImagePriceQuality("1.5k", ""); got != "1.5k" {
		t.Fatalf("normalizeImagePriceQuality(1.5k) = %q, want 1.5k", got)
	}
}

func TestIsImageResolutionTierAccepts15k(t *testing.T) {
	if !isImageResolutionTier("1.5K") {
		t.Fatal("isImageResolutionTier(1.5K) = false, want true")
	}
}

func TestMatchSKUSelectorMatchesSeedream15kFallback(t *testing.T) {
	// 只配置了 1K / 2K 的存量价格档，仍应命中 1.5K 请求。
	for _, expected := range []string{"1k", "2k"} {
		tier := map[string]string{"imageResolution": expected}
		requested := map[string]string{"imageResolution": "1.5k"}
		matched, _ := matchSKUSelector(tier, requested)
		if !matched {
			t.Fatalf("matchSKUSelector(%v, 1.5k) = false, want true", tier)
		}
	}
	// 精确命中 1.5K 档，且 4K 档不参与回退。
	if matched, _ := matchSKUSelector(map[string]string{"imageResolution": "1.5k"}, map[string]string{"imageResolution": "1.5k"}); !matched {
		t.Fatal("exact 1.5k selector should match")
	}
	if matched, _ := matchSKUSelector(map[string]string{"imageResolution": "4k"}, map[string]string{"imageResolution": "1.5k"}); matched {
		t.Fatal("4k selector must not fall back to 1.5k")
	}
}
