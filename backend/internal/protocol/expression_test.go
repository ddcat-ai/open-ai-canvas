package protocol

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func TestManifestSelectionSource(t *testing.T) {
	env := map[string]any{"response": map[string]any{
		"usage": map[string]any{"output_video_tokens": 42},
		"empty": map[string]any{},
		"data":  []any{map[string]any{"usage": map[string]any{"output_video_tokens": 42}}, map[string]any{"usage": map[string]any{"output_video_tokens": 42}}},
	}}
	const source = "response.usage"
	const second = "response.data.1.usage"
	list := []any{"${response.missing}", "${response.data.0.usage}", "${response.data.1.usage}"}
	for _, tc := range []struct {
		name string
		expr any
		want string
	}{
		{"default", map[string]any{"$default": []any{"${response.empty}", "${response.usage}"}}, source},
		{"conditional", map[string]any{"$if": map[string]any{"condition": false, "else": map[string]any{"$ref": ".response.usage."}}}, source},
		{"switch", map[string]any{"$switch": map[string]any{"default": "${response.usage}"}}, source},
		{"constructed", map[string]any{"$coalesce": []any{"${response.empty}", map[string]any{"tokens": "${response.usage.output_video_tokens}"}}}, ""},
		{"literal", map[string]any{"$literal": map[string]any{"$ref": source}}, ""},
		{"first", map[string]any{"$first": list}, "response.data.0.usage"},
		{"last", map[string]any{"$last": list}, second},
		{"after-nil", map[string]any{"$at": []any{list, 1}}, second},
		{"nested", map[string]any{"$first": map[string]any{"$default": []any{nil, list}}}, "response.data.0.usage"},
		{"scalar", map[string]any{"$last": "${response.usage}"}, source},
		{"constructed-identical", map[string]any{"$first": []any{map[string]any{"output_video_tokens": "${response.usage.output_video_tokens}"}}}, ""},
		{"selected-alias", map[string]any{"$last": map[string]any{"$map": map[string]any{"from": "${response.data}", "in": "${item.usage}"}}}, second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := evaluateManifestValue(tc.expr, env)
			got := manifestUsageSource(manifestObject(env["response"]), manifestObject(value))
			if err != nil || len(manifestObject(value)) == 0 || got != tc.want {
				t.Fatalf("source=%q value=%v err=%v", got, value, err)
			}
		})
	}
}

func TestEvaluateManifestSplitToFloatDivide(t *testing.T) {
	env := map[string]any{"request": map[string]any{"aspectRatio": "1280x720"}}
	parts, err := evaluateManifestValue(map[string]any{"$split": []any{map[string]any{"$ref": "request.aspectRatio"}, "x"}}, env)
	if err != nil {
		t.Fatal(err)
	}
	items, ok := parts.([]any)
	if !ok || len(items) != 2 || items[0] != "1280" || items[1] != "720" {
		t.Fatalf("split = %#v", parts)
	}
	width, err := evaluateManifestValue(map[string]any{"$toFloat": map[string]any{"$at": []any{parts, 0}}}, env)
	if err != nil {
		t.Fatal(err)
	}
	height, err := evaluateManifestValue(map[string]any{"$toFloat": map[string]any{"$at": []any{parts, 1}}}, env)
	if err != nil {
		t.Fatal(err)
	}
	ratio, err := evaluateManifestValue(map[string]any{"$divide": []any{width, height}}, env)
	if err != nil {
		t.Fatal(err)
	}
	if got := manifestFloat(ratio); got < 1.77 || got > 1.78 {
		t.Fatalf("ratio = %v", got)
	}
}

func TestEvaluateManifestDivideRejectsZero(t *testing.T) {
	_, err := evaluateManifestValue(map[string]any{"$divide": []any{10, 0}}, map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "denominator") {
		t.Fatalf("error = %v", err)
	}
}

func TestEvaluateManifestToFloatLeavesInvalidInputEmpty(t *testing.T) {
	value, err := evaluateManifestValue(map[string]any{
		"$coalesce": []any{
			map[string]any{"$toFloat": "not-a-number"},
			1,
		},
	}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got := manifestFloat(value); got != 1 {
		t.Fatalf("coalesced float = %v", got)
	}
}

func TestBinaryPayloadCreateResultAudio(t *testing.T) {
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"audio-bin","version":"1.0.0","name":"Audio Bin","author":"Test","documentation":"# Audio",
		"contributes":{"providers":[{
			"id":"openai-audio","label":"OpenAI Audio","capabilities":["audio"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/v1/audio/speech","body":{"model":{"$ref":"request.model"},"input":{"$ref":"request.prompt"}}},
			"response":{"binaryPayload":true,"resultKind":"audio","status":"succeeded"}
		}]}
	}`)
	adapter, err := LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("ID3fake-mp3-bytes")
	result, err := adapter.ParseCreate(context.Background(), payload)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSucceeded || result.Result == nil || len(result.Result.Audios) != 1 {
		t.Fatalf("result = %#v", result)
	}
	audio := result.Result.Audios[0]
	if !strings.HasPrefix(audio.DataURL, "data:") || !strings.Contains(audio.DataURL, base64.StdEncoding.EncodeToString(payload)) {
		t.Fatalf("audio dataUrl = %q", audio.DataURL)
	}
}

func TestBinaryPayloadCreateResultRejectsEmpty(t *testing.T) {
	_, err := binaryPayloadCreateResult("audio", nil)
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("error = %v", err)
	}
}
