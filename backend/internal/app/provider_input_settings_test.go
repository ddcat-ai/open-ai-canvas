package app

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func layeredTestCapability() *ImageCapabilityConfig {
	return &ImageCapabilityConfig{
		LayeredGeneration: ImageLayeringCapabilityConfig{
			Supported:     true,
			MinLayers:     3,
			MaxLayers:     6,
			DefaultLayers: 4,
		},
	}
}

func TestParseCanvasGenerationSettingsRejectsLayeredGenerationWithoutEnabled(t *testing.T) {
	_, err := parseCanvasGenerationSettings(map[string]any{
		"layeredGeneration": map[string]any{"layerCount": float64(3)},
	})
	if err == nil || !strings.Contains(err.Error(), "缺少 enabled") {
		t.Fatalf("parseCanvasGenerationSettings() error = %v, want missing enabled", err)
	}
}

func TestParseCanvasGenerationSettingsRejectsLayeredGenerationLayerCount(t *testing.T) {
	for name, layerCount := range map[string]any{
		"missing":  nil,
		"text":     "three",
		"zero":     float64(0),
		"negative": float64(-1),
	} {
		t.Run(name, func(t *testing.T) {
			fields := map[string]any{"enabled": true}
			if layerCount != nil {
				fields["layerCount"] = layerCount
			}
			_, err := parseCanvasGenerationSettings(map[string]any{"layeredGeneration": fields})
			if err == nil || !strings.Contains(err.Error(), "layerCount") {
				t.Fatalf("parseCanvasGenerationSettings() error = %v, want layerCount error", err)
			}
		})
	}
}

func TestLayerGenerationsFromSettingsRejectOutOfRangeCount(t *testing.T) {
	input := canvasGenerationInput{
		Mode:            "image",
		ImageCapability: layeredTestCapability(),
		Metadata: map[string]any{"layeredGeneration": map[string]any{
			"enabled":    true,
			"layerCount": float64(2),
		}},
	}
	if _, layered, err := layeredGenerationRequest(input); err == nil || layered || !strings.Contains(err.Error(), "图层数") {
		t.Fatalf("layeredGenerationRequest() layered=%v err=%v, want range rejection", layered, err)
	}
}

func TestParseCanvasGenerationSettingsRejectsLayeredDescriptionsType(t *testing.T) {
	_, err := parseCanvasGenerationSettings(map[string]any{
		"layeredGeneration": map[string]any{
			"enabled":           true,
			"layerCount":        float64(3),
			"layerDescriptions": "背景,主体,前景",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "layerDescriptions") {
		t.Fatalf("parseCanvasGenerationSettings() error = %v, want layerDescriptions type error", err)
	}

	_, err = parseCanvasGenerationSettings(map[string]any{
		"layeredGeneration": map[string]any{
			"enabled":           true,
			"layerCount":        float64(3),
			"layerDescriptions": []any{"背景", float64(1), "前景"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "第 2 层描述必须是文本") {
		t.Fatalf("parseCanvasGenerationSettings() error = %v, want non-string layer description", err)
	}
}

func TestLayeredGenerationParsesLegacyMetadataJSON(t *testing.T) {
	raw := `{"mode":"image","metadata":{"layeredGeneration":{"enabled":true,"layerCount":3,"layerDescriptions":["背景","主体","前景"]}}}`
	var input canvasGenerationInput
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	input.ImageCapability = layeredTestCapability()
	if !hasLayeredGenerationInput(input) {
		t.Fatal("hasLayeredGenerationInput() = false, want true")
	}
	plan, layered, err := layeredGenerationRequest(input)
	if err != nil || !layered {
		t.Fatalf("layeredGenerationRequest() = %#v, %v, %v", plan, layered, err)
	}
	if plan.LayerCount != 3 || len(plan.LayerDescriptions) != 3 || plan.LayerDescriptions[0] != "背景" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestParseCanvasGenerationSettingsParsesKnownKeys(t *testing.T) {
	settings, err := parseCanvasGenerationSettings(map[string]any{
		"promptTemplateOperation":   "storyboard_first_frame",
		"promptTemplateVariables":   map[string]any{"continuityFromPreviousShot": " 窗边逆光 "},
		"styleProfileJson":          `{"schemaVersion":1}`,
		"videoEditOperation":        "image_to_video",
		"videoOperation":            "reference_to_video",
		"videoStartFrameNodeId":     "start",
		"videoEndFrameNodeId":       "end",
		"videoDraft":                true,
		"videoDraftProviderTaskId":  "task-1",
		"resolvedCharacterVersions": []string{"asset:version"},
		"resolvedCharacterVoiceKey": "voice-1",
		"edit":                      "layer-planning",
		"unknownPassthroughKey":     map[string]any{"keep": true},
	})
	if err != nil {
		t.Fatalf("parseCanvasGenerationSettings() error = %v", err)
	}
	if settings.PromptTemplate.Operation != "storyboard_first_frame" || settings.PromptTemplate.Variables["continuityFromPreviousShot"] != "窗边逆光" {
		t.Fatalf("prompt template settings = %#v", settings.PromptTemplate)
	}
	if settings.Style.ProfileJSON != `{"schemaVersion":1}` {
		t.Fatalf("style settings = %#v", settings.Style)
	}
	if settings.Video.EditOperation != "image_to_video" || settings.Video.Operation != "reference_to_video" ||
		settings.Video.StartFrameNodeID != "start" || settings.Video.EndFrameNodeID != "end" ||
		!settings.Video.Draft || settings.Video.DraftProviderTaskID != "task-1" {
		t.Fatalf("video settings = %#v", settings.Video)
	}
	if len(settings.Audio.ResolvedCharacterVersions) != 1 || settings.Audio.ResolvedCharacterVoiceKey != "voice-1" {
		t.Fatalf("audio settings = %#v", settings.Audio)
	}
	if settings.Edit != "layer-planning" {
		t.Fatalf("edit = %q", settings.Edit)
	}
}

func TestParseCanvasGenerationSettingsRejectsWrongKnownKeyTypes(t *testing.T) {
	for name, metadata := range map[string]map[string]any{
		"videoOperation":    {"videoOperation": float64(1)},
		"videoDraft":        {"videoDraft": "yes"},
		"promptVariables":   {"promptTemplateVariables": "continuity=1"},
		"characterVersions": {"resolvedCharacterVersions": "asset:version"},
		"layeredObject":     {"layeredGeneration": "enabled"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseCanvasGenerationSettings(metadata); err == nil {
				t.Fatalf("parseCanvasGenerationSettings(%#v) accepted invalid type", metadata)
			}
		})
	}
}

func TestParseLayeredGenerationCountEdgeCases(t *testing.T) {
	valid := []struct {
		name string
		in   any
		want int
	}{
		{"int", int(4), 4},
		{"int64", int64(5), 5},
		{"float64Whole", float64(3), 3},
		{"jsonNumber", json.Number("6"), 6},
		{"string", " 4 ", 4},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			got, err := parseLayeredGenerationCount(tc.in)
			if err != nil || got != tc.want {
				t.Fatalf("parseLayeredGenerationCount(%#v) = %d, %v; want %d, nil", tc.in, got, err, tc.want)
			}
		})
	}

	invalid := map[string]any{
		"fraction":   float64(3.5),
		"nan":        math.NaN(),
		"posInf":     math.Inf(1),
		"negInf":     math.Inf(-1),
		"bool":       true,
		"jsonFloat":  json.Number("3.5"),
		"emptyStr":   "   ",
		"nonNumeric": "abc",
	}
	for name, in := range invalid {
		t.Run("invalid/"+name, func(t *testing.T) {
			if got, err := parseLayeredGenerationCount(in); err == nil {
				t.Fatalf("parseLayeredGenerationCount(%#v) = %d, nil; want error", in, got)
			}
		})
	}
}

func TestParsePromptTemplateSettingsNilValueBecomesEmptyString(t *testing.T) {
	settings, err := parseCanvasGenerationSettings(map[string]any{
		"promptTemplateVariables": map[string]any{
			"missing": nil,
			"present": " 窗边逆光 ",
		},
	})
	if err != nil {
		t.Fatalf("parseCanvasGenerationSettings() error = %v", err)
	}
	if got := settings.PromptTemplate.Variables["missing"]; got != "" {
		t.Fatalf("nil prompt variable = %q, want empty string", got)
	}
	if got := settings.PromptTemplate.Variables["present"]; got != "窗边逆光" {
		t.Fatalf("present prompt variable = %q, want 窗边逆光", got)
	}
}

func TestProviderSharedHelpers(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("hello"))
	mime, encoded, ok := parseBase64DataURL("data:image/png;BASE64," + payload)
	if !ok || mime != "image/png" || encoded != payload {
		t.Fatalf("parseBase64DataURL() = (%q, %q, %v)", mime, encoded, ok)
	}
	if _, _, ok := parseBase64DataURL("https://example.com/a.png"); ok {
		t.Fatal("parseBase64DataURL() accepted non-data URL")
	}
	if _, _, ok := parseBase64DataURL("data:;base64," + payload); ok {
		t.Fatal("parseBase64DataURL() accepted empty MIME type")
	}

	decodedMime, decoded, err := decodeProviderDataURL("data:audio/mpeg;base64," + payload)
	if err != nil || decodedMime != "audio/mpeg" || string(decoded) != "hello" {
		t.Fatalf("decodeProviderDataURL() = (%q, %q, %v)", decodedMime, string(decoded), err)
	}
	if _, _, err := decodeProviderDataURL("not-a-data-url"); err == nil {
		t.Fatal("decodeProviderDataURL() accepted invalid data URL")
	}

	nested := map[string]any{"data": map[string]any{"task_id": " task-99 "}}
	if got, err := extractJSONTaskID(nested, "id", "task_id"); err != nil || got != "task-99" {
		t.Fatalf("extractJSONTaskID(nested) = (%q, %v), want (task-99, nil)", got, err)
	}
	if unwrapped := unwrapDataObject(nested); unwrapped["task_id"] != " task-99 " {
		t.Fatalf("unwrapDataObject(nested) = %#v", unwrapped)
	}

	fields := openAIImageOptionalFields(canvasGenerationInput{
		Config: providerConfig{
			Size:                  "1024x1024",
			Quality:               "auto",
			TransparentBackground: "true",
		},
	})
	if len(fields) == 0 {
		t.Fatalf("openAIImageOptionalFields(nil capability) returned empty fields, want size field")
	}
	foundSize := false
	for _, field := range fields {
		if field.key == "size" && field.value == "1024x1024" {
			foundSize = true
		}
		if field.key == "quality" {
			t.Fatalf("openAIImageOptionalFields() should skip auto quality, got %#v", fields)
		}
	}
	if !foundSize {
		t.Fatalf("openAIImageOptionalFields() missing size=1024x1024: %#v", fields)
	}
}
