package protocol

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	seedance20Package          = "volcengine-ark-seedance.yingce-plugin"
	seedance20Provider         = "volcengine-ark-video"
	seedance20AgentPlanPackage = "volcengine-ark-agent-plan-seedance.yingce-plugin"
	seedance20AgentPlanID      = "volcengine-ark-agent-plan-video"
)

func TestOfficialVolcengineArkSeedance20PackagesIdentity(t *testing.T) {
	for _, tc := range []struct {
		pkgFile    string
		pkgID      string
		providerID string
		createPath string
	}{
		{seedance20Package, "volcengine-ark-seedance", seedance20Provider, "/api/v3/contents/generations/tasks"},
		{seedance20AgentPlanPackage, "volcengine-ark-agent-plan-seedance", seedance20AgentPlanID, "/api/plan/v3/contents/generations/tasks"},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", tc.pkgFile))
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := ParsePluginPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		if pkg.Manifest.Metadata.ID != tc.pkgID || pkg.Manifest.Metadata.Version != "2.0.2" {
			t.Fatalf("%s metadata = %#v", tc.pkgFile, pkg.Manifest.Metadata)
		}
		provider := pkg.Manifest.Contributes.Providers[0]
		if provider.ID != tc.providerID || provider.BaseURL != "https://ark.cn-beijing.volces.com" || provider.Auth.Type != "bearer" || !provider.RequiresPublicMediaURLs {
			t.Fatalf("%s provider = %#v", tc.pkgFile, provider)
		}
		if provider.Create.Path != tc.createPath {
			t.Fatalf("%s create path = %q, want %q", tc.pkgFile, provider.Create.Path, tc.createPath)
		}
	}
}

func TestOfficialVolcengineArkSeedance20OmitsBlankPromptAndAppliesDefaults(t *testing.T) {
	adapter := officialPackageAdapter(t, seedance20Package, seedance20Provider)
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:      "doubao-seedance-2-0-260128",
		Prompt:     "   ",
		Images:     []MediaReference{{URL: "https://cdn.example/start.png", Role: "first_frame"}},
		Resolution: "1080P",
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if body["ratio"] != "adaptive" || body["resolution"] != "1080p" || body["duration"] != float64(5) {
		t.Fatalf("defaults = %#v", body)
	}
	content, ok := body["content"].([]any)
	if !ok || len(content) != 1 {
		t.Fatalf("content = %#v", body["content"])
	}
	item, _ := content[0].(map[string]any)
	if item["type"] != "image_url" || item["role"] != "first_frame" {
		t.Fatalf("content[0] = %#v", item)
	}
}

func TestOfficialVolcengineArkSeedance20MapsOfficialExtendedParameters(t *testing.T) {
	adapter := officialPackageAdapter(t, seedance20Package, seedance20Provider)
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:         "doubao-seedance-2-0-260128",
		Prompt:        "科技展会现场镜头跟拍",
		AspectRatio:   "16:9",
		Resolution:    "720p",
		Duration:      8,
		GenerateAudio: true,
		Watermark:     false,
		ProviderOptions: map[string]map[string]any{seedance20Provider: {
			"seed":                    0,
			"camera_fixed":            false,
			"return_last_frame":       true,
			"web_search":              true,
			"service_tier":            "FLEX",
			"execution_expires_after": 7200,
			"priority":                1,
			"safety_identifier":       "uid_hash_123",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	for key, want := range map[string]any{
		"ratio":                   "16:9",
		"resolution":              "720p",
		"duration":                float64(8),
		"seed":                    float64(0),
		"camera_fixed":            false,
		"return_last_frame":       true,
		"service_tier":            "flex",
		"execution_expires_after": float64(7200),
		"priority":                float64(1),
		"safety_identifier":       "uid_hash_123",
	} {
		if body[key] != want {
			t.Fatalf("body[%s] = %#v, want %#v; body=%#v", key, body[key], want, body)
		}
	}
	wantTools := []any{map[string]any{"type": "web_search"}}
	if !reflect.DeepEqual(body["tools"], wantTools) {
		t.Fatalf("tools = %#v, want %#v", body["tools"], wantTools)
	}
}

func TestOfficialVolcengineArkSeedance20SupportsSmartDurationAndFramesPrecedence(t *testing.T) {
	adapter := officialPackageAdapter(t, seedance20Package, seedance20Provider)

	smartDirect, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:    "doubao-seedance-2-0-260128",
		Prompt:   "智能时长镜头",
		Duration: -1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := manifestTestBody(t, smartDirect)["duration"]; got != float64(-1) {
		t.Fatalf("direct duration=-1 got %#v", got)
	}

	smartExtra, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:  "doubao-seedance-2-0-260128",
		Prompt: "任务管线智能时长镜头",
		Extra:  map[string]any{"videoSeconds": "-1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := manifestTestBody(t, smartExtra)["duration"]; got != float64(-1) {
		t.Fatalf("extra.videoSeconds=-1 got %#v", got)
	}

	framesOnly, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:  "doubao-seedance-1-5-pro-251215",
		Prompt: "按帧数生成",
		ProviderOptions: map[string]map[string]any{seedance20Provider: {
			"frames": 121,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	framesBody := manifestTestBody(t, framesOnly)
	if _, hasDuration := framesBody["duration"]; hasDuration || framesBody["frames"] != float64(121) {
		t.Fatalf("frames body = %#v", framesBody)
	}
}

func TestOfficialVolcengineArkSeedance20ValidatesInputsAndServiceTier(t *testing.T) {
	adapter := officialPackageAdapter(t, seedance20Package, seedance20Provider)
	for _, tc := range []struct {
		name    string
		request GenerationRequest
		wantErr string
	}{
		{
			name:    "empty prompt and media",
			request: GenerationRequest{Model: "doubao-seedance-2-0-260128", Prompt: "   "},
			wantErr: "至少需要提供提示词或参考媒体",
		},
		{
			name: "audio without image or video",
			request: GenerationRequest{
				Model:  "doubao-seedance-2-0-260128",
				Prompt: "跟着音乐节奏",
				Audios: []MediaReference{{URL: "https://cdn.example/music.mp3"}},
			},
			wantErr: "不支持纯音频",
		},
		{
			name: "invalid service_tier",
			request: GenerationRequest{
				Model:  "doubao-seedance-2-0-260128",
				Prompt: "测试非法档位",
				ProviderOptions: map[string]map[string]any{seedance20Provider: {
					"service_tier": "turbo",
				}},
			},
			wantErr: "service_tier",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := adapter.BuildCreate(context.Background(), RequestContext{Request: tc.request})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestOfficialVolcengineArkSeedance20ExtractsVideoAndLastFrame(t *testing.T) {
	adapter := officialPackageAdapter(t, seedance20Package, seedance20Provider)
	polled, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "cgt-seedance20-1"}, []byte(`{
		"id": "cgt-seedance20-1",
		"status": "succeeded",
		"content": {
			"video_url": "https://tos.example/output.mp4",
			"last_frame_url": "https://tos.example/last-frame.png"
		},
		"usage": {
			"completion_tokens": 108000,
			"total_tokens": 108000,
			"tool_usage": {"web_search": 1}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if polled.Status != StatusSucceeded || polled.Result == nil {
		t.Fatalf("polled = %#v", polled)
	}
	if len(polled.Result.Videos) != 1 || polled.Result.Videos[0].URL != "https://tos.example/output.mp4" || !polled.Result.Videos[0].Ephemeral {
		t.Fatalf("videos = %#v", polled.Result.Videos)
	}
	if len(polled.Result.Images) != 1 || polled.Result.Images[0].URL != "https://tos.example/last-frame.png" {
		t.Fatalf("images = %#v", polled.Result.Images)
	}
}
