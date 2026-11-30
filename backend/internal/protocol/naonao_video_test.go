package protocol

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const naonaoVideoPackage = "naonao.yingce-plugin"

func TestNaonaoVideoPackageUsesChannelURL(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", naonaoVideoPackage))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if metadata := pkg.Manifest.Metadata; metadata.ID != "naonao" || metadata.Name != "闹闹API" {
		t.Fatalf("unexpected plugin identity: %s, %s", metadata.ID, metadata.Name)
	}
	for name, content := range pkg.Files {
		if bytes.Contains(content, []byte("https://")) || bytes.Contains(content, []byte("http://")) {
			t.Fatalf("%s contains an embedded URL", name)
		}
	}
}

func TestNaonaoVideoTextCreate(t *testing.T) {
	adapter := officialPackageAdapter(t, naonaoVideoPackage, "naonao")
	request := GenerationRequest{
		Model: "video-text-example", Operation: "text_to_video", Prompt: "晨光下驶过山路的汽车",
		Output: OutputOptions{Duration: 5, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: true},
	}
	spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" || spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" || len(spec.Files) != 0 {
		t.Fatalf("unexpected create operation: %+v", spec)
	}
	want := map[string]any{
		"model": request.Model, "content": []any{map[string]any{"type": "text", "text": request.Prompt}},
		"ratio": "16:9", "seconds": float64(5), "resolution": "720p", "generate_audio": true, "watermark": false,
	}
	if got := manifestTestBody(t, spec); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %#v, want %#v", got, want)
	}
}

func TestNaonaoVideoReferenceCreate(t *testing.T) {
	adapter := officialPackageAdapter(t, naonaoVideoPackage, "naonao")
	actor := MediaReference{ID: "actor", Kind: "image", Role: "reference_image", URL: "https://cdn.example.org/actor.jpg?signature=one%2Ftwo", Order: 1}
	scene := MediaReference{ID: "scene", Kind: "image", Role: "reference_image", URL: "https://cdn.example.org/scene.jpg", Order: 2}
	pan := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example.org/pan.mp4", Order: 1}
	closeup := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example.org/closeup.mp4", Order: 2}
	voice := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://cdn.example.org/voice.mp3", Order: 1}
	steps := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://cdn.example.org/steps.mp3", Order: 2}
	for _, model := range []string{"video-reference-example", "partner/Video-Next-Preview"} {
		t.Run(model, func(t *testing.T) {
			request := GenerationRequest{
				Model: model, Operation: "reference_to_video", Prompt: "参考图1的旅人走过参考图2的街道，口播贴[@音频一]",
				Images: []MediaReference{scene, actor}, Videos: []MediaReference{closeup, pan}, Audios: []MediaReference{steps, voice},
				Output: OutputOptions{Duration: 8, AspectRatio: "9:16", Resolution: "1080p", Watermark: true},
			}
			spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]any{
				"model": model, "ratio": "9:16", "seconds": float64(8), "resolution": "1080p", "generate_audio": false, "watermark": true,
				"content": []any{
					map[string]any{"type": "text", "text": request.Prompt},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": actor.URL}, "role": "reference_image"},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": scene.URL}, "role": "reference_image"},
					map[string]any{"type": "video_url", "video_url": map[string]any{"url": pan.URL}},
					map[string]any{"type": "video_url", "video_url": map[string]any{"url": closeup.URL}},
					map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": voice.URL}},
					map[string]any{"type": "audio_url", "audio_url": map[string]any{"url": steps.URL}},
				},
			}
			if got := manifestTestBody(t, spec); !reflect.DeepEqual(got, want) {
				t.Fatalf("body = %#v, want %#v", got, want)
			}
			rule := adapter.Metadata().VideoReferences
			if rule == nil {
				t.Fatal("missing video reference contract")
			}
			bound, err := rule.Bind(request, &spec)
			if err != nil || !reflect.DeepEqual(bound.Tokens, map[string]string{"actor": "[@图1]", "scene": "[@图2]"}) {
				t.Fatalf("reference tokens = %v, err = %v", bound.Tokens, err)
			}
		})
	}
}

func TestNaonaoVideoRejectsExplicitFrames(t *testing.T) {
	adapter := officialPackageAdapter(t, naonaoVideoPackage, "naonao")
	for _, role := range []string{"first_frame", "last_frame"} {
		t.Run(role, func(t *testing.T) {
			request := GenerationRequest{
				Model: "video-reference-example", Operation: "reference_to_video", Prompt: "人物进入画面",
				Images: []MediaReference{{Kind: "image", Role: role, URL: "https://cdn.example.org/frame.png"}},
				Output: OutputOptions{Duration: 5, AspectRatio: "16:9", Resolution: "720p"},
			}
			if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request}); err == nil {
				t.Fatal("accepted an explicit frame role")
			}
		})
	}
}

func TestNaonaoVideoAsyncLifecycle(t *testing.T) {
	adapter := officialPackageAdapter(t, naonaoVideoPackage, "naonao")
	for _, receipt := range []string{`{"id":"task_1","status":"queued"}`, `{"task_id":"task_1","status":"queued"}`} {
		created, err := adapter.ParseCreate(t.Context(), []byte(receipt))
		if err != nil || created.TaskID != "task_1" || created.Status != StatusPending {
			t.Fatalf("receipt %s: state = %+v, err = %v", receipt, created, err)
		}
	}
	poll := PollContext{TaskID: "task_1"}
	spec, err := adapter.BuildPoll(t.Context(), poll)
	if err != nil || spec.Method != "GET" || spec.Path != "/v1/videos/task_1" || spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" {
		t.Fatalf("poll = %+v, err = %v", spec, err)
	}
	if result, ok := adapter.(ResultCapability); ok && result.ResultAvailable() {
		t.Fatal("unexpected dedicated result endpoint")
	}
	for _, scenario := range []struct {
		name    string
		body    string
		status  Status
		url     string
		message string
	}{
		{name: "processing", body: `{"id":"task_1","status":"in_progress"}`, status: StatusProcessing},
		{name: "completed with url", body: `{"status":"completed","url":"https://cdn.example.org/final.mp4?signature=one%2Ftwo"}`, status: StatusSucceeded, url: "https://cdn.example.org/final.mp4?signature=one%2Ftwo"},
		{name: "completed with video_url", body: `{"task_id":"task_1","status":"completed","video_url":"https://cdn.example.org/final.mp4"}`, status: StatusSucceeded, url: "https://cdn.example.org/final.mp4"},
		{name: "failed", body: `{"id":"task_1","status":"failed","error":{"code":"invalid_reference","message":"参考素材不可用"}}`, status: StatusFailed, message: "参考素材不可用"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, err := adapter.ParsePoll(t.Context(), poll, []byte(scenario.body))
			if err != nil || state.TaskID != poll.TaskID || state.Status != scenario.status || state.Message != scenario.message {
				t.Fatalf("state = %+v, err = %v", state, err)
			}
			if scenario.url == "" {
				if state.Result != nil {
					t.Fatalf("unexpected result: %+v", state.Result)
				}
				return
			}
			if state.Result == nil || len(state.Result.Videos) != 1 {
				t.Fatalf("expected one video result, got %+v", state.Result)
			}
			if video := state.Result.Videos[0]; video.URL != scenario.url || !video.Ephemeral {
				t.Fatalf("unexpected result video: %+v", video)
			}
		})
	}
}
