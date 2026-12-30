package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestProcessCanvasGenerationTaskRejectsMalformedInput(t *testing.T) {
	_, err := (&Service{}).processCanvasGenerationTask(context.Background(), "user", "", "canvas_text", "", "{")
	if err == nil || !strings.Contains(err.Error(), "任务输入解析失败") {
		t.Fatalf("processCanvasGenerationTask() error = %v", err)
	}
}

func TestProcessCanvasGenerationTaskRejectsEmptyPrompt(t *testing.T) {
	_, err := (&Service{}).processCanvasGenerationTask(context.Background(), "user", "", "canvas_text", "", `{"mode":"text","prompt":"   "}`)
	if err == nil || err.Error() != "prompt is required" {
		t.Fatalf("processCanvasGenerationTask() error = %v", err)
	}
}

func TestProcessCanvasGenerationTaskRejectsMalformedMetadata(t *testing.T) {
	raw, err := json.Marshal(canvasGenerationInput{
		Mode:     "text",
		Prompt:   "hello",
		Metadata: map[string]interface{}{metadataKeyEdit: 123},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = (&Service{}).processCanvasGenerationTask(context.Background(), "user", "", "canvas_text", "", string(raw))
	if err == nil || !strings.Contains(err.Error(), "生成任务 metadata 解析失败") {
		t.Fatalf("processCanvasGenerationTask() error = %v", err)
	}
}

func TestParseCanvasGenerationTaskInputInfersVideoModeAndFallbackPrompt(t *testing.T) {
	input, err := parseCanvasGenerationTaskInput("video_generate", "fallback prompt", `{"mode":"","prompt":""}`)
	if err != nil {
		t.Fatal(err)
	}
	if input.Mode != "video" || input.Prompt != "fallback prompt" {
		t.Fatalf("parsed input = %+v", input)
	}
	if _, err := parseCanvasGenerationTaskInput("canvas_text", "", "[]"); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}
