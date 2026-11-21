package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func wagaaiMidjourneyAdapter(t *testing.T) Adapter {
	t.Helper()
	return officialPackageAdapter(t, "wagaai-midjourney.yingce-plugin", "wagaai-midjourney")
}

func wagaaiMidjourneyRequest() GenerationRequest {
	return GenerationRequest{Capability: CapabilityImage, Model: "mj_imagine", Prompt: "A quiet mountain lake", ImageCount: 1}
}

func TestWagaaiMidjourneyPackageMatchesSource(t *testing.T) {
	packageRoot := filepath.Join("..", "..", "..", "plugin-packages")
	archive, err := os.ReadFile(filepath.Join(packageRoot, "wagaai-midjourney.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(archive)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(packageRoot, "wagaai-midjourney", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pkg.ManifestRaw, source) {
		t.Fatal("packaged manifest differs from source")
	}
	for _, provider := range pkg.Manifest.Contributes.Providers {
		for _, parameter := range provider.ImageParameters {
			for _, value := range parameter.Values {
				if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
					t.Fatalf("parameter %s contains a blank enum option", parameter.Name)
				}
			}
		}
	}
}

func TestWagaaiMidjourneyDefaultsAndReferenceOrder(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for count := 0; count <= 4; count++ {
		t.Run(fmt.Sprintf("%d references", count), func(t *testing.T) {
			request := wagaaiMidjourneyRequest()
			for index := count; index > 0; index-- {
				request.Images = append(request.Images, MediaReference{
					URL:   fmt.Sprintf("https://example.com/reference-%d.png", index),
					Role:  "reference_image",
					Order: index,
				})
			}
			spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, spec)
			if spec.Method != "POST" || spec.Path != "/v1/media/generate" || spec.ContentType != "application/json" {
				t.Fatalf("create request = %#v", spec)
			}
			if spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" {
				t.Fatalf("auth = %#v", spec.Auth)
			}
			if len(body) != 3 || body["model"] != "mj_imagine" || body["prompt"] != request.Prompt {
				t.Fatalf("create body = %#v", body)
			}
			params, ok := body["params"].(map[string]any)
			if !ok {
				t.Fatalf("params = %#v", body["params"])
			}
			for name, expected := range map[string]any{
				"aspectRatio": "1:1", "botType": "MID_JOURNEY", "n": float64(1),
				"quality": "1", "stylize": "100", "chaos": "0",
			} {
				if params[name] != expected {
					t.Fatalf("params.%s = %#v, want %#v", name, params[name], expected)
				}
			}
			if style, exists := params["style"]; exists && style != "" {
				t.Fatalf("default style = %#v", style)
			}
			images, _ := params["images"].([]any)
			if len(images) != count {
				t.Fatalf("images = %#v, want %d", images, count)
			}
			for index, image := range images {
				expected := fmt.Sprintf("https://example.com/reference-%d.png", index+1)
				if image != expected {
					t.Fatalf("images[%d] = %#v, want %q", index, image, expected)
				}
			}
			for _, key := range []string{"size", "resolution", "response_format", "mask", "notify_url", "seed"} {
				if _, exists := params[key]; exists {
					t.Fatalf("unsupported params.%s emitted: %#v", key, params)
				}
			}
		})
	}
}

func TestWagaaiMidjourneyImageParameterBindingsAndWebhook(t *testing.T) {
	request := wagaaiMidjourneyRequest()
	request.ImageParameters = map[string]any{
		"size": "21:9", "count": 1, "quality": "0.25", "botType": "NIJI_JOURNEY",
		"stylize": "0", "chaos": "100", "raw": true,
	}
	request.ProviderOptions = map[string]map[string]any{
		"wagaai-midjourney": {"notify_url": "https://example.com/midjourney-hook"},
	}
	spec, err := wagaaiMidjourneyAdapter(t).BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)
	if len(body) != 4 || body["notify_url"] != "https://example.com/midjourney-hook" {
		t.Fatalf("webhook must be a top-level field: %#v", body)
	}
	params := body["params"].(map[string]any)
	for name, expected := range map[string]any{
		"aspectRatio": "21:9", "n": float64(1), "quality": "0.25", "botType": "NIJI_JOURNEY",
		"stylize": "0", "chaos": "100", "style": "raw",
	} {
		if params[name] != expected {
			t.Fatalf("bound params.%s = %#v, want %#v", name, params[name], expected)
		}
	}
	if _, exists := params["notify_url"]; exists {
		t.Fatalf("webhook leaked into params: %#v", params)
	}
}

func TestWagaaiMidjourneySupportedEnumValues(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for name, values := range map[string][]string{
		"size":    {"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9"},
		"quality": {"0.25", "0.5", "1", "2"},
		"botType": {"MID_JOURNEY", "NIJI_JOURNEY"},
		"stylize": {"0", "50", "100", "250", "500", "750", "1000"},
		"chaos":   {"0", "25", "50", "75", "100"},
	} {
		for _, value := range values {
			t.Run(name+"="+value, func(t *testing.T) {
				request := wagaaiMidjourneyRequest()
				request.ImageParameters = map[string]any{name: value}
				if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request}); err != nil {
					t.Fatalf("documented enum value rejected: %v", err)
				}
			})
		}
	}
}

func TestWagaaiMidjourneyRawStyleControlAndDirectOptions(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	var foundRaw bool
	for _, parameter := range adapter.Metadata().ImageParameters {
		if parameter.Name == "style" {
			t.Fatal("style must use the raw boolean control instead of a blank enum option")
		}
		if parameter.Name == "raw" {
			foundRaw = true
			if parameter.Type != "boolean" || parameter.Binding != "providerOptions.wagaai-midjourney.raw" ||
				parameter.Default != false || len(parameter.Values) != 0 {
				t.Fatalf("raw control = %#v", parameter)
			}
		}
	}
	if !foundRaw {
		t.Fatal("raw boolean control is missing")
	}
	for _, tc := range []struct {
		name            string
		imageParameters map[string]any
		providerOptions map[string]any
		expectedStyle   string
	}{
		{"default", nil, nil, ""},
		{"enabled", map[string]any{"raw": true}, nil, "raw"},
		{"disabled", map[string]any{"raw": false}, nil, ""},
		{"direct style", nil, map[string]any{"style": "raw"}, "raw"},
		{"direct empty style", nil, map[string]any{"style": ""}, ""},
		{"false overrides stale style", map[string]any{"raw": false}, map[string]any{"style": "raw"}, ""},
		{"true overrides empty style", map[string]any{"raw": true}, map[string]any{"style": ""}, "raw"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := wagaaiMidjourneyRequest()
			request.ImageParameters = tc.imageParameters
			if tc.providerOptions != nil {
				request.ProviderOptions = map[string]map[string]any{"wagaai-midjourney": tc.providerOptions}
			}
			spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
			if err != nil {
				t.Fatal(err)
			}
			params := manifestTestBody(t, spec)["params"].(map[string]any)
			style, exists := params["style"]
			if tc.expectedStyle == "" {
				if exists && style != "" {
					t.Fatalf("default style = %#v", style)
				}
			} else if style != tc.expectedStyle {
				t.Fatalf("style = %#v, want %q", style, tc.expectedStyle)
			}
			if _, exists := params["raw"]; exists {
				t.Fatalf("host boolean control leaked into provider params: %#v", params)
			}
		})
	}
}

func TestWagaaiMidjourneyRejectsUnsupportedInputs(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	tests := []struct {
		name   string
		change func(*GenerationRequest)
	}{
		{"different model", func(r *GenerationRequest) { r.Model = "midjourney-v8.1" }},
		{"blank prompt", func(r *GenerationRequest) { r.Prompt = " \t\n" }},
		{"multiple submissions", func(r *GenerationRequest) { r.ImageCount = 2 }},
		{"unsupported ratio", func(r *GenerationRequest) { r.AspectRatio = "14:1" }},
		{"pixel ratio", func(r *GenerationRequest) { r.AspectRatio = "2048x2048" }},
		{"unsupported quality", func(r *GenerationRequest) { r.Quality = "high" }},
		{"wrong quality type", func(r *GenerationRequest) { r.ImageParameters = map[string]any{"quality": 1} }},
		{"wrong raw type", func(r *GenerationRequest) { r.ImageParameters = map[string]any{"raw": "true"} }},
		{"unknown image parameter", func(r *GenerationRequest) { r.ImageParameters = map[string]any{"seed": 42} }},
		{"five images", func(r *GenerationRequest) {
			for index := 0; index < 5; index++ {
				r.Images = append(r.Images, MediaReference{URL: fmt.Sprintf("https://example.com/%d.png", index)})
			}
		}},
		{"mask", func(r *GenerationRequest) {
			r.Images = []MediaReference{{URL: "https://example.com/mask.png", Role: "mask"}}
		}},
		{"inline image", func(r *GenerationRequest) {
			r.Images = []MediaReference{{DataURL: "data:image/png;base64,aA=="}}
		}},
		{"video", func(r *GenerationRequest) {
			r.Videos = []MediaReference{{URL: "https://example.com/reference.mp4"}}
		}},
		{"audio", func(r *GenerationRequest) {
			r.Audios = []MediaReference{{URL: "https://example.com/reference.mp3"}}
		}},
	}
	for option, value := range map[string]any{"botType": "FAST", "stylize": "125", "chaos": "10", "style": "natural"} {
		tests = append(tests, struct {
			name   string
			change func(*GenerationRequest)
		}{"invalid " + option, func(r *GenerationRequest) {
			r.ProviderOptions = map[string]map[string]any{"wagaai-midjourney": {option: value}}
		}})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			request := wagaaiMidjourneyRequest()
			tc.change(&request)
			if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request}); err == nil {
				t.Fatalf("unsupported input accepted: %#v", request)
			}
		})
	}
}

func TestWagaaiMidjourneyNumericAndStringTaskIDsAndPollQuery(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, id := range []string{"123456", `"123456"`, `"task/with?reserved&chars"`} {
		t.Run(id, func(t *testing.T) {
			payload := []byte(`{"code":200,"data":{"task_id":` + id + `},"msg":"task created"}`)
			created, err := adapter.ParseCreate(context.Background(), payload)
			if err != nil {
				t.Fatal(err)
			}
			var decodedID any
			if err := json.Unmarshal([]byte(id), &decodedID); err != nil {
				t.Fatal(err)
			}
			expectedID := fmt.Sprint(decodedID)
			if created.TaskID != expectedID || created.Status != StatusPending || created.Result != nil {
				t.Fatalf("created = %#v, want pending %q", created, expectedID)
			}
			spec, err := adapter.BuildPoll(context.Background(), PollContext{
				Model: "mj_imagine", TaskID: created.TaskID, Request: wagaaiMidjourneyRequest(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if spec.Method != "GET" || spec.Path != "/v1/media/status" || spec.Body != nil {
				t.Fatalf("poll = %#v", spec)
			}
			if !reflect.DeepEqual(spec.Query, map[string][]string{"task_id": {expectedID}}) {
				t.Fatalf("poll query = %#v", spec.Query)
			}
		})
	}
}

func TestWagaaiMidjourneyStrictFinalFlagAndMachineState(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, tc := range []struct {
		name, payload string
		expected      Status
	}{
		{"pending", `{"task_id":123456,"is_final":false,"state":"pending","status":"failed"}`, StatusPending},
		{"running", `{"task_id":123456,"is_final":false,"state":"running","status":"failed"}`, StatusProcessing},
		{"early success", `{"task_id":123456,"is_final":false,"state":"success","result_url":"https://example.com/early.png"}`, ""},
		{"early url", `{"task_id":123456,"is_final":false,"state":"pending","result_url":"https://example.com/early.png"}`, StatusPending},
		{"string final flag", `{"task_id":123456,"is_final":"true","state":"success","result_url":"https://example.com/early.png"}`, ""},
		{"missing final flag", `{"task_id":123456,"state":"success","result_url":"https://example.com/early.png"}`, ""},
		{"early failed state", `{"task_id":123456,"is_final":false,"state":"failed","error":""}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			polled, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "123456"}, []byte(tc.payload))
			if err != nil || tc.expected != "" && polled.Status != tc.expected ||
				polled.Status != StatusPending && polled.Status != StatusProcessing ||
				polled.TaskID != "123456" || polled.Result != nil {
				t.Fatalf("polled = %#v, err = %v", polled, err)
			}
		})
	}
}

func TestWagaaiMidjourneySuccessfulFinalImageIgnoresDisplayStatus(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, display := range []string{"已完成", "处理中", "失败", "failed"} {
		t.Run(display, func(t *testing.T) {
			resultURL := "https://example.com/final.png"
			if display == "已完成" {
				resultURL = "https://example.com/output.mp4"
			}
			payload, err := json.Marshal(map[string]any{
				"task_id": 123456, "state": "success", "is_final": true,
				"status": display, "status_group": display, "progress": "100%",
				"result_url": resultURL, "result_type": "image", "error": "", "cost": 0.23,
			})
			if err != nil {
				t.Fatal(err)
			}
			polled, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "123456"}, payload)
			if err != nil || polled.Status != StatusSucceeded || polled.TaskID != "123456" {
				t.Fatalf("final result = %#v, err = %v", polled, err)
			}
			if polled.Result == nil || len(polled.Result.Images) != 1 || len(polled.Result.Videos) != 0 || len(polled.Result.Audios) != 0 {
				t.Fatalf("image result = %#v", polled.Result)
			}
			if polled.Result.Images[0].URL != resultURL {
				t.Fatalf("image = %#v", polled.Result.Images[0])
			}
			if !polled.Result.Images[0].Ephemeral {
				t.Fatal("result must be handed to host persistence")
			}
		})
	}
}

func TestWagaaiMidjourneyFailuresKeepProviderMessage(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, tc := range []struct{ name, payload, message string }{
		{"create error", `{"code":400,"data":null,"msg":"invalid reference image"}`, "invalid reference image"},
		{"create error with task", `{"code":500,"data":{"task_id":123456},"msg":"task rejected"}`, "task rejected"},
		{"final failure", `{"task_id":123456,"is_final":true,"state":"failed","status":"已完成","error":"provider rejected prompt","result_url":""}`, "provider rejected prompt"},
		{"failure with stale url", `{"task_id":123456,"is_final":true,"state":"failed","error":"generation failed","result_url":"https://example.com/stale.png"}`, "generation failed"},
		{"poll envelope failure", `{"code":401,"msg":"API key is invalid"}`, "API key is invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := adapter.ParseCreate(context.Background(), []byte(tc.payload))
			if err != nil {
				if !strings.Contains(err.Error(), tc.message) {
					t.Fatalf("error %q lost provider message %q", err, tc.message)
				}
				return
			}
			if result.Status != StatusFailed || result.Result != nil || !strings.Contains(result.Message, tc.message) {
				t.Fatalf("failure = %#v, want message %q", result, tc.message)
			}
		})
	}
}

func TestWagaaiMidjourneyCreateRequiresATaskID(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, payload := range []string{
		`{"code":200,"data":{},"msg":"task created"}`,
		`{"code":200,"data":null}`,
		`{"code":200,"data":{"task_id":""}}`,
	} {
		result, err := adapter.ParseCreate(context.Background(), []byte(payload))
		if err == nil && (result.Status != StatusFailed || result.Result != nil || result.Message == "") {
			t.Fatalf("missing task ID was not reported as failure: %#v", result)
		}
	}
}

func TestWagaaiMidjourneyFinalSuccessRequiresAnImageURL(t *testing.T) {
	adapter := wagaaiMidjourneyAdapter(t)
	for _, payload := range []string{
		`{"task_id":123456,"is_final":true,"state":"success","result_url":"","result_type":"image"}`,
		`{"task_id":123456,"is_final":true,"state":"success","result_type":"image"}`,
	} {
		result, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "123456"}, []byte(payload))
		if err == nil && (result.Status != StatusFailed || result.Result != nil || result.Message == "") {
			t.Fatalf("empty final output was not reported as failure: %#v", result)
		}
	}
}
