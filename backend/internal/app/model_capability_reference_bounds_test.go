package app

import (
	"math"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestValidateReferenceImageBoundsConfigRejectsInvalidBounds(t *testing.T) {
	if err := validateReferenceImageBoundsConfig(-1, 0, 0, 0, 0, 0); err == nil {
		t.Fatal("expected negative min width to fail")
	}
	if err := validateReferenceImageBoundsConfig(1024, 0, 512, 0, 0, 0); err == nil {
		t.Fatal("expected min width > max width to fail")
	}
	if err := validateReferenceImageBoundsConfig(0, 0, 0, 0, 3.0, 2.0); err == nil {
		t.Fatal("expected min aspect ratio > max aspect ratio to fail")
	}
	if err := validateReferenceImageBoundsConfig(0, 0, 0, 0, math.NaN(), 2.0); err == nil {
		t.Fatal("expected NaN aspect ratio to fail")
	}
	if err := validateReferenceImageBoundsConfig(256, 256, 4096, 4096, 0.4, 2.5); err != nil {
		t.Fatalf("expected valid bounds to pass, got %v", err)
	}
}

func TestValidateImageAndVideoTaskEnforceReferenceBoundsAndAspectRatio(t *testing.T) {
	imageProfile := &ImageCapabilityConfig{
		References: ImageReferenceConfig{
			PromptMaxChars:      2000,
			MaxImages:           4,
			MinImageWidth:       300,
			MinImageHeight:      300,
			MaxImageWidth:       4096,
			MaxImageHeight:      4096,
			MinImageAspectRatio: 0.4,
			MaxImageAspectRatio: 2.5,
		},
		Size:       ImageSizeConfig{Parameter: "none", Default: "auto"},
		MaxOutputs: 4,
	}

	// Unknown dimensions are allowed so legacy unprobed images are not rejected.
	if err := validateImageTask(imageProfile, canvasGenerationInput{
		Prompt:          "portrait",
		ReferenceImages: []providerMedia{{Width: 0, Height: 0}},
	}); err != nil {
		t.Fatalf("unknown image dimensions should pass: %v", err)
	}

	// Valid 16:9 image passes both pixel and aspect-ratio checks.
	if err := validateImageTask(imageProfile, canvasGenerationInput{
		Prompt:          "portrait",
		ReferenceImages: []providerMedia{{Width: 1600, Height: 900}},
	}); err != nil {
		t.Fatalf("valid reference image should pass: %v", err)
	}

	// Too small pixel dimensions rejected with actionable message.
	if err := validateImageTask(imageProfile, canvasGenerationInput{
		Prompt:          "portrait",
		ReferenceImages: []providerMedia{{Width: 200, Height: 200}},
	}); err == nil || !strings.Contains(err.Error(), "200×200") {
		t.Fatalf("expected pixel size error, got %v", err)
	}

	// Extreme panoramic aspect ratio rejected with aspect-ratio message.
	if err := validateImageTask(imageProfile, canvasGenerationInput{
		Prompt:          "panorama",
		ReferenceImages: []providerMedia{{Width: 3000, Height: 600}},
	}); err == nil || !strings.Contains(err.Error(), "宽高比") {
		t.Fatalf("expected aspect ratio error, got %v", err)
	}

	videoProfile := &VideoCapabilityConfig{
		References: VideoReferenceConfig{
			PromptMaxChars:      2000,
			MaxImages:           2,
			MinImageAspectRatio: 0.4,
			MaxImageAspectRatio: 2.5,
		},
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		Ratios:            []string{"16:9"},
		DefaultRatio:      "16:9",
		Resolutions:       []string{"720p"},
		DefaultResolution: "720p",
		Operations:        []string{"image_to_video"},
		DefaultOperation:  "image_to_video",
	}
	if err := validateRegularVideoTask(videoProfile, canvasGenerationInput{
		Prompt:          "motion",
		Config:          providerConfig{VideoSeconds: "5", Size: "16:9", VQuality: "720p"},
		ReferenceImages: []providerMedia{{Width: 400, Height: 1600}},
	}); err == nil || !strings.Contains(err.Error(), "宽高比") {
		t.Fatalf("expected video reference aspect ratio error, got %v", err)
	}
}

func TestBuildAdminChannelModelHealthExcludesInvalidReferenceMedia(t *testing.T) {
	now := time.Now().UTC()
	logs := []model.ApiCallLog{
		{ChannelID: "ch-1", Model: "img-pro", Status: model.ApiCallStatusFailed, ErrorCode: "invalid_reference_media", CreatedAt: now.Add(-time.Minute)},
		{ChannelID: "ch-1", Model: "img-pro", Status: model.ApiCallStatusSucceeded, DurationMs: 1200, CreatedAt: now.Add(-2 * time.Minute)},
	}
	report := buildAdminChannelModelHealth(logs, now)
	if len(report.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(report.Items))
	}
	item := report.Items[0]
	if item.Requests24h != 1 || item.Succeeded24h != 1 || item.Failed24h != 0 || len(item.RecentResults) != 1 || !item.RecentResults[0] {
		t.Fatalf("invalid_reference_media should not count against channel health: %+v", item)
	}
}
