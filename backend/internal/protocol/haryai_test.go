package protocol

// Runs in open-ai-canvas backend/internal/protocol, next to the official
// plugins' tests, against plugin-packages/haryai.yingce-plugin.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const haryaiPackage = "haryai.yingce-plugin"
const haryaiProvider = "haryai-video"

func TestHaryAIPackageIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", haryaiPackage))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Metadata.ID != "haryai" || len(pkg.Manifest.Contributes.Providers) != 1 {
		t.Fatalf("manifest = %#v", pkg.Manifest.Metadata)
	}
	provider := pkg.Manifest.Contributes.Providers[0]
	if provider.ID != haryaiProvider || provider.BaseURL != "https://api.haryai.com" || provider.Auth.Type != "bearer" || provider.Auth.Field != "apiKey" {
		t.Fatalf("provider = %#v", provider)
	}
	if provider.RequiresPublicMediaURLs {
		t.Fatal("references must be allowed inline")
	}
}

func TestHaryAISendsReferencesInline(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiProvider)
	inline := "data:image/png;base64,iVBORw0KGgo="
	request := GenerationRequest{
		Model:  "doubao-seedance-2-5-flash-261115",
		Prompt: "参考图1 里的人走进咖啡馆",
		Images: []MediaReference{
			// A canvas resource: 影策 keeps its own URL beside the inlined bytes.
			{URL: "http://47.100.97.117:3000/api/public/resources/x/file", DataURL: inline, Role: "reference_image", Order: 1},
			// A public URL with no bytes goes as is.
			{URL: "https://cdn.example/second.png", Role: "reference_image", Order: 2},
		},
		Duration:   4,
		Resolution: "480p",
		ProviderOptions: map[string]map[string]any{haryaiProvider: {
			"draft": true,
		}},
	}
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/api/v3/contents/generations/tasks" {
		t.Fatalf("create = %#v", create)
	}
	body := manifestTestBody(t, create)
	content := body["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("content = %#v", content)
	}
	first := content[1].(map[string]any)["image_url"].(map[string]any)["url"]
	second := content[2].(map[string]any)["image_url"].(map[string]any)["url"]
	if first != inline || second != "https://cdn.example/second.png" {
		t.Fatalf("references = %v, %v", first, second)
	}
	if body["duration"] != float64(4) || body["resolution"] != "480p" || body["draft"] != true {
		t.Fatalf("body = %#v", body)
	}
}

func TestHaryAIParsesGatewayTask(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiProvider)
	// The gateway's create and query replies (hongqiao-newapi plugins/tasks/tokenmart arkTask).
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"task_BjFVIBUh4Mgh9KTKo6xD5tTk8YlnO0uC"}`))
	if err != nil || created.TaskID != "task_BjFVIBUh4Mgh9KTKo6xD5tTk8YlnO0uC" {
		t.Fatalf("created = %#v, err=%v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || poll.Method != "GET" || poll.Path != "/api/v3/contents/generations/tasks/"+created.TaskID {
		t.Fatalf("poll = %#v, err=%v", poll, err)
	}
	video := "https://api.haryai.com/v1/tasks/task_BjFVIBUh4Mgh9KTKo6xD5tTk8YlnO0uC/artifacts/video/content"
	state, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"id":"task_BjFVIBUh4Mgh9KTKo6xD5tTk8YlnO0uC","model":"dreamina-seedance-2-5-flash-261115","status":"succeeded","content":{"video_url":"`+video+`"},"usage":{"completion_tokens":115290,"total_tokens":115290}}`))
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != video || !state.Result.Videos[0].Ephemeral {
		t.Fatalf("state = %#v", state)
	}
	failed, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"id":"task_x","status":"failed","error":{"code":"InternalServiceError","message":"Timeout while downloading url"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "Timeout while downloading url" {
		t.Fatalf("failed = %#v, err=%v", failed, err)
	}
}
