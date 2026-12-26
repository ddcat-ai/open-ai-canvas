package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestProviderResponseBusinessFailureTopLevelStringError(t *testing.T) {
	code, message, failed := providerResponseBusinessFailure([]byte(`{"error":"rate limited"}`))
	if !failed {
		t.Fatal(`{"error":"rate limited"} must be recognized as a business failure`)
	}
	if !strings.Contains(message, "rate limited") {
		t.Fatalf("message = %q, want rate limited", message)
	}
	_ = code
}

func TestProviderResponseBusinessFailureIgnoresBooleanCode(t *testing.T) {
	if _, _, failed := providerResponseBusinessFailure([]byte(`{"code":false,"data":{"ok":true}}`)); failed {
		t.Fatal(`{"code":false,"data":{}} must not be treated as a failure`)
	}
	if _, _, failed := providerResponseBusinessFailure([]byte(`{"code":0,"data":{"ok":true}}`)); failed {
		t.Fatal("code 0 must not be treated as a failure")
	}
}

func TestValidateImageTaskRejectsNonIntegerAndNonPositiveCount(t *testing.T) {
	profile := DefaultImageCapabilityConfig(string(model.ChannelInterfaceOpenAIImage), "gpt-image-1")
	profile.MaxOutputs = 4
	base := canvasGenerationInput{
		Mode: "image", Prompt: "test",
		Config: providerConfig{InterfaceType: string(model.ChannelInterfaceOpenAIImage), Model: "gpt-image-1", Size: "1024x1024", Quality: "auto", Count: "1"},
	}
	if err := validateImageTask(profile, base); err != nil {
		t.Fatalf("baseline validateImageTask() error = %v", err)
	}
	for _, count := range []string{"1e3", " 1000.0 ", "0", "-2", "5"} {
		input := base
		input.Config.Count = count
		if err := validateImageTask(profile, input); err == nil {
			t.Fatalf("validateImageTask() accepted count %q", count)
		}
	}
}

func TestArkPrivateAssetResponseFieldIgnoresNonScalar(t *testing.T) {
	if got := arkPrivateAssetResponseField(map[string]interface{}{"Id": map[string]interface{}{"x": 1}}, "Id"); got != "" {
		t.Fatalf("non-scalar Id = %q, want empty", got)
	}
	if got := arkPrivateAssetResponseField(map[string]interface{}{"Id": "asset-1"}, "Id"); got != "asset-1" {
		t.Fatalf("string Id = %q, want asset-1", got)
	}
	if got := arkPrivateAssetResponseField(map[string]interface{}{"Id": float64(42)}, "Id"); got != "42" {
		t.Fatalf("numeric Id = %q, want 42", got)
	}
	if got := arkPrivateAssetResponseField(map[string]interface{}{"Id": true}, "Id"); got != "" {
		t.Fatalf("boolean Id = %q, want empty", got)
	}
}

func TestValidateJiMengResponseFiltersSensitiveMessage(t *testing.T) {
	err := validateJiMengResponse(jiMengResponse{Code: 40001, Message: "invalid api key sk-abc123", RequestID: "req-1"})
	if err == nil {
		t.Fatal("validateJiMengResponse() error = nil")
	}
	if strings.Contains(err.Error(), "sk-abc123") || strings.Contains(err.Error(), "api key") {
		t.Fatalf("sensitive message leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "req-1") {
		t.Fatalf("request id must be kept: %v", err)
	}
}

func TestWriteMediaPartRejectsControlCharactersInMIME(t *testing.T) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	media := providerMedia{DataURL: "data:image/png\r\nX-Injected: yes;base64,aW1hZ2U="}
	if err := writeMediaPart(writer, "image", media); err == nil {
		t.Fatal("writeMediaPart() accepted a MIME with CR/LF")
	}
	_ = writer.Close()
	if strings.Contains(buffer.String(), "X-Injected") {
		t.Fatalf("injected header reached multipart body: %q", buffer.String())
	}

	var okBuffer bytes.Buffer
	okWriter := multipart.NewWriter(&okBuffer)
	if err := writeMediaPart(okWriter, "image", providerMedia{DataURL: "data:image/png;base64,aW1hZ2U="}); err != nil {
		t.Fatalf("valid media part rejected: %v", err)
	}
	_ = okWriter.Close()
}

func TestProviderBusinessFailureCodeParsesJSONNumber(t *testing.T) {
	payload := map[string]any{"code": json.Number("40001")}
	if code := providerBusinessFailureCode(payload["code"]); code != "40001" {
		t.Fatalf("providerBusinessFailureCode(json.Number) = %q", code)
	}
	if code := providerBusinessFailureCode(false); code != "" {
		t.Fatalf("providerBusinessFailureCode(bool) = %q, want empty", code)
	}
}
