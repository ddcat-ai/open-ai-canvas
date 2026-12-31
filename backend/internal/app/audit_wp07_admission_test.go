package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCreateTextReplayTaskRejectsNonTextType(t *testing.T) {
	svc, _ := newMediaRecoveryTestService(t)
	_, err := svc.createTextReplayTask("user", CreateTaskRequest{Type: "canvas_image", Prompt: "x"}, map[string]any{"prompt": "x"})
	if err == nil || !strings.Contains(err.Error(), "文本回放任务只支持文本任务类型") {
		t.Fatalf("createTextReplayTask(canvas_image) error = %v", err)
	}
}

func TestCreateTaskRejectsNonReplayTextTaskType(t *testing.T) {
	svc, db, channel, channelModel := textVisionFixtureWithDB(t, 2)
	if err := db.Create(&model.User{ID: "user", Username: "user", Email: "user@example.com", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.CreateTask("user", CreateTaskRequest{
		Type: "text", Prompt: "hello",
		Input: map[string]any{
			"mode": "text", "prompt": "hello",
			"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "canvas_text") {
		t.Fatalf("CreateTask(type=text) error = %v, want rejection pointing at canvas_text", err)
	}
}

func TestPrepareWhisperWavUsesConfiguredFfmpegPath(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "ffmpeg-custom")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_FFMPEG_PATH", script)
	binary, err := renderFfmpegBinary()
	if err != nil || binary != script {
		t.Fatalf("renderFfmpegBinary() = %q, %v; want configured %q", binary, err, script)
	}
	wavPath, cleanup, err := prepareWhisperWav(context.Background(), strings.NewReader("audio-bytes"), "audio/mpeg", binary)
	if err != nil {
		t.Fatalf("prepareWhisperWav() error = %v", err)
	}
	if cleanup != nil {
		defer cleanup()
	}
	if wavPath == "" {
		t.Fatal("prepareWhisperWav() returned empty wav path")
	}
}

func TestValidateImageTaskChecksLayeredGenerationAtCreation(t *testing.T) {
	profile := DefaultImageCapabilityConfig(string(model.ChannelInterfaceOpenAIImage), "gpt-image-1")
	profile.LayeredGeneration = ImageLayeringCapabilityConfig{Supported: true, MinLayers: 3, MaxLayers: 4, DefaultLayers: 3}
	input := canvasGenerationInput{
		Mode: "image", Prompt: "test",
		Config:   providerConfig{InterfaceType: string(model.ChannelInterfaceOpenAIImage), Model: "gpt-image-1", Size: "1024x1024", Quality: "auto", Count: "1"},
		Layering: &canvasImageLayering{LayerCount: 5},
	}
	if err := validateImageTask(profile, input); err == nil || !strings.Contains(err.Error(), "图层数") {
		t.Fatalf("layerCount=5 error = %v, want capability range rejection", err)
	}
	input.Layering = &canvasImageLayering{LayerCount: 3}
	if err := validateImageTask(profile, input); err != nil {
		t.Fatalf("layerCount=3 rejected: %v", err)
	}
	input.Layering = &canvasImageLayering{LayerCount: 3, LayerDescriptions: []string{"a", "b"}}
	if err := validateImageTask(profile, input); err == nil || !strings.Contains(err.Error(), "3 项") {
		t.Fatalf("description count mismatch error = %v", err)
	}
}
