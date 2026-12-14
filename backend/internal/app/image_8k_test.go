package app

import (
	"testing"

	"yingce/backend/internal/protocol"
)

func TestImage8KPresetSaveAndAdmission(t *testing.T) {
	for _, parameters := range []bool{false, true} {
		profile := DefaultImageCapabilityConfig("openai-image", "gpt-image-2")
		profile.Size = ImageSizeConfig{Parameter: "size", Values: []string{"3840x2160", "7680x4320"}, Default: "3840x2160", Presets: []ImageSizePreset{
			{Tier: "4k", Ratio: "16:9", Width: 3840, Height: 2160, Size: "3840x2160"},
			{Tier: "8k", Ratio: "16:9", Width: 7680, Height: 4320, Size: "7680x4320"},
		}}
		profile.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"4k", "8k"}, Default: "4k"}
		if parameters {
			profile.Parameters = []protocol.ImageParameter{
				{Name: "size", Label: "Size", Type: "string", Values: []any{"3840x2160", "7680x4320"}, Default: "3840x2160", Binding: "aspectRatio", Encoding: "pixels"},
				{Name: "imageResolution", Label: "Resolution", Type: "string", Values: []any{"4k", "8k"}, Default: "4k", Binding: "resolution"},
			}
		}
		saved, err := NormalizeModelCapabilityConfigForModel("image", "openai-image", "gpt-image-2", &ModelCapabilityConfig{Image: profile})
		if err != nil {
			t.Fatal(err)
		}
		if err := validateImageSizePresetRequirement("image", "openai-image", saved); err != nil {
			t.Fatal(err)
		}
		input := canvasGenerationInput{Config: providerConfig{Model: "gpt-image-2", InterfaceType: "openai-image", Size: "16:9", ImageResolution: "8k"}}
		if parameters {
			input.Config.ImageResolution = ""
			input.Config.ImageParameters = map[string]any{"imageResolution": "8k"}
		}
		if err := validateImageTaskWithResolvedSize(nil, &input, saved.Image); err != nil || input.Config.Size != "7680x4320" {
			t.Fatalf("parameters=%v size=%q err=%v", parameters, input.Config.Size, err)
		}
		for _, tier := range []string{"4k", ""} {
			input.Config.ImageResolution, input.Config.ImageParameters = tier, nil
			if err := validateImageTaskWithResolvedSize(nil, &input, saved.Image); err == nil {
				t.Fatalf("8k accepted at %q", tier)
			}
		}
		saved.Image.Size.Presets = saved.Image.Size.Presets[1:]
		saved.Image.Size.Presets[0].Tier = "4k"
		if err := validateImageCapabilityConfig(saved.Image); err == nil {
			t.Fatal("saved 8k pixels under 4k")
		}
	}
}

func TestImage8KCustomLimits(t *testing.T) {
	profile := DefaultImageCapabilityConfig("openai-image", "gpt-image-2")
	check := func(size, resolution string, valid bool) {
		t.Helper()
		err := validateImageTask(profile, canvasGenerationInput{Config: providerConfig{Model: "gpt-image-2", Size: size, ImageResolution: resolution}})
		if (err == nil) != valid {
			t.Fatalf("size=%s resolution=%s expected valid=%v err=%v", size, resolution, valid, err)
		}
	}
	check("7680x4320", "8k", false)
	check("7680x4320", "", false)
	profile.Size.Presets = append(profile.Size.Presets, ImageSizePreset{Tier: "8k", Ratio: "16:9", Size: "7680x4320", Width: 7680, Height: 4320})
	check("7680x4320", "", true)
	check("7680x4320", "4k", false)
	profile.Size.Presets = nil
	profile.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"4k", "8k"}, Default: "4k"}
	check("8192x4096", "8k", true)
	check("4320x7680", "8k", true)
	for _, size := range []string{"8208x4096", "8192x4112", "7680x4321", "7680x1024", "640x640"} {
		check(size, "8k", false)
	}
}

func TestImage8KExplicitPixelOnlyParameters(t *testing.T) {
	profile := DefaultImageCapabilityConfig("openai-image", "gpt-image-2")
	profile.Parameters = []protocol.ImageParameter{{Name: "size", Label: "Size", Type: "string", Values: []any{"7680x4320", "max"}, Default: "7680x4320", Binding: "aspectRatio", Encoding: "pixels"}}
	profile.Size.Presets = []ImageSizePreset{{Tier: "8k", Ratio: "16:9", Size: "7680x4320", Width: 7680, Height: 4320}}
	projectImageParameters(profile)
	for _, size := range []string{"7680x4320", "max"} {
		config := providerConfig{Size: size, Model: "gpt-image-2"}
		if err := applyImageParameterValues(&config, profile); err != nil {
			t.Fatal(err)
		}
	}
	config := providerConfig{Size: "7680x4320", ImageResolution: "4k"}
	if err := applyImageParameterValues(&config, profile); err == nil {
		t.Fatal("4k request accepted 8k pixels")
	}
	profile.Size.Presets[0] = ImageSizePreset{Tier: "8k", Ratio: "1:1", Size: "6144x6144", Width: 6144, Height: 6144}
	profile.Size.Values = []string{"6144x6144"}
	profile.Size.Default = "6144x6144"
	if err := validateImageCapabilityConfig(profile); err == nil {
		t.Fatal("8k preset exceeded pixel budget")
	}
}
