package protocol

// Runs in open-ai-canvas backend/internal/protocol, next to the official
// plugins' tests, against plugin-packages/haryai.yingce-plugin.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const haryaiPackage = "haryai.yingce-plugin"
const haryaiProvider = "haryai-video"
const haryaiHappyWan = "haryai-happywan"
const haryaiWan = "haryai-wan"
const haryaiKling = "haryai-kling-preview"

func TestHaryAIPackageIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", haryaiPackage))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Metadata.ID != "haryai" || len(pkg.Manifest.Contributes.Providers) != 4 {
		t.Fatalf("manifest = %#v", pkg.Manifest.Metadata)
	}
	for i, id := range []string{haryaiProvider, haryaiHappyWan, haryaiWan, haryaiKling} {
		provider := pkg.Manifest.Contributes.Providers[i]
		if provider.ID != id || provider.BaseURL != "https://api.haryai.com" || provider.Auth.Type != "bearer" || provider.Auth.Field != "apiKey" {
			t.Fatalf("provider = %#v", provider)
		}
		if provider.RequiresPublicMediaURLs {
			t.Fatalf("%s: references must be allowed inline", id)
		}
	}
}

// Images without a frame role (none, or reference_image) go as frames by
// order: the gateway refuses reference_image on Kling.
func TestHaryAIKlingFramesByOrder(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiKling)
	for _, tc := range []struct {
		images []MediaReference
		roles  []string
	}{
		{[]MediaReference{{URL: "https://cdn.example.org/a.png", Order: 1}, {URL: "https://cdn.example.org/b.png", Order: 2}}, []string{"first_frame", "last_frame"}},
		{[]MediaReference{{URL: "https://cdn.example.org/a.png", Role: "reference_image", Order: 1}}, []string{"first_frame"}},
	} {
		request := GenerationRequest{Model: "kling-4.5-preview", Prompt: "A paper boat.", Resolution: "480p", Duration: 3, Images: tc.images}
		create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
		if err != nil {
			t.Fatal(err)
		}
		content := manifestTestBody(t, create)["content"].([]any)
		if len(content) != 1+len(tc.roles) {
			t.Fatalf("content = %#v", content)
		}
		for i, role := range tc.roles {
			if got := content[i+1].(map[string]any)["role"]; got != role {
				t.Fatalf("image %d role = %v, want %s (%#v)", i, got, role, content)
			}
		}
	}
	three := GenerationRequest{Model: "kling-4.5-preview-cn", Prompt: "A paper boat.", Resolution: "480p", Duration: 3, Images: []MediaReference{
		{URL: "https://cdn.example.org/a.png", Order: 1}, {URL: "https://cdn.example.org/b.png", Order: 2}, {URL: "https://cdn.example.org/c.png", Order: 3},
	}}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: three}); err == nil {
		t.Fatal("three images were accepted")
	}
}

func TestHaryAIKlingRequests(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiKling)
	const firstFrame = "data:image/png;base64,iVBORw0KGgo="
	const lastFrame = "https://cdn.example.org/last.png"
	for _, model := range []string{"kling-4.5-preview-cn", "kling-4.5-preview"} {
		for _, tc := range []struct {
			resolution string
			images     []MediaReference
		}{
			{"480p", nil},
			{"1080p", []MediaReference{
				{URL: lastFrame, Role: "last_frame", Order: 2},
				{DataURL: firstFrame, Role: "first_frame", Order: 1},
			}},
		} {
			request := GenerationRequest{
				Model: model, Prompt: "A paper boat sails on a pond.",
				Resolution: tc.resolution, Duration: 3, AspectRatio: "16:9", Images: tc.images,
			}
			create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
			if err != nil {
				t.Fatal(err)
			}
			if create.Method != "POST" || create.Path != "/api/v3/contents/generations/tasks" {
				t.Fatalf("create = %#v", create)
			}
			body := manifestTestBody(t, create)
			captured, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("Kling request %s", captured)
			if body["model"] != model || body["resolution"] != tc.resolution || body["duration"] != float64(3) {
				t.Fatalf("body = %#v", body)
			}
			if _, present := body["generate_audio"]; present {
				t.Fatalf("unexpected audio switch: %#v", body)
			}
			content := body["content"].([]any)
			if len(content) != 1+len(tc.images) || content[0].(map[string]any)["text"] != request.Prompt {
				t.Fatalf("content = %#v", content)
			}
			for index, frame := range []struct{ role, url string }{{"first_frame", firstFrame}, {"last_frame", lastFrame}} {
				if len(tc.images) == 0 {
					break
				}
				part := content[index+1].(map[string]any)
				if part["role"] != frame.role || part["image_url"].(map[string]any)["url"] != frame.url {
					t.Fatalf("frame = %#v", part)
				}
			}
		}
	}
	created, err := adapter.ParseCreate(t.Context(), []byte(`{"id":"task_kling"}`))
	if err != nil || created.TaskID != "task_kling" {
		t.Fatalf("created = %#v, err = %v", created, err)
	}
	state, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, []byte(`{"id":"task_kling","status":"succeeded","content":{"video_url":"https://api.haryai.com/v1/tasks/task_kling/artifacts/video/content"},"usage":{"output_duration":3}}`))
	if err != nil || state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 {
		t.Fatalf("state = %#v, err = %v", state, err)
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

// HappyWan in Alibaba's DashScope format, as the gateway's HappyWan plugin
// (hongqiao-newapi plugins/tasks/happywan) takes it.
func haryaiHappyWanBody(t *testing.T, request GenerationRequest) (RequestSpec, map[string]any) {
	t.Helper()
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiHappyWan)
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	return create, manifestTestBody(t, create)
}

func TestHaryAIHappyWanUnlock(t *testing.T) {
	_, body := haryaiHappyWanBody(t, GenerationRequest{Model: "happywan-unlock", Prompt: "a cat", Duration: 5, Resolution: "720p"})
	if body["model"] != "happywan-unlock" {
		t.Fatalf("body = %#v", body)
	}
}

func TestHaryAIHappyWanReferencesInline(t *testing.T) {
	image := "data:image/png;base64,iVBORw0KGgo="
	video := "data:video/mp4;base64,AAAAIGZ0eXBpc29t"
	audio := "data:audio/mpeg;base64,SUQzBAAAAAAA"
	create, body := haryaiHappyWanBody(t, GenerationRequest{
		Model:  "happywan",
		Prompt: "图1 里的人物走进视频1 的场景，配上音频1 的环境声",
		Inputs: []MediaReference{
			// Canvas resources: 影策's own URL beside the inlined bytes.
			{URL: "http://47.100.97.117:3000/api/public/resources/a/file", DataURL: audio, Kind: "audio", Role: "reference_audio", Order: 3, Metadata: map[string]any{"durationMs": 8000}},
			{URL: "http://47.100.97.117:3000/api/public/resources/i/file", DataURL: image, Kind: "image", Role: "reference_image", Order: 1},
			{URL: "http://47.100.97.117:3000/api/public/resources/v/file", DataURL: video, Kind: "video", Role: "reference_video", Order: 2, Metadata: map[string]any{"durationMs": 5000}},
			// A public URL with no bytes goes as is.
			{URL: "https://cdn.example/second.png", Kind: "image", Role: "reference_image", Order: 4},
		},
		Duration: 10, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: true,
	})
	if create.Method != "POST" || create.Path != "/api/v1/services/aigc/video-generation/video-synthesis" || create.Headers["X-DashScope-Async"] != "enable" {
		t.Fatalf("create = %#v", create)
	}
	input := body["input"].(map[string]any)
	media := input["media"].([]any)
	want := [][2]string{{"reference_image", image}, {"reference_video", video}, {"reference_audio", audio}, {"reference_image", "https://cdn.example/second.png"}}
	if body["model"] != "happywan" || input["prompt"] != "图1 里的人物走进视频1 的场景，配上音频1 的环境声" || len(media) != len(want) {
		t.Fatalf("body = %#v", body)
	}
	for i, w := range want {
		item := media[i].(map[string]any)
		if item["type"] != w[0] || item["url"] != w[1] {
			t.Fatalf("media[%d] = %#v, want %v", i, item, w)
		}
	}
	parameters := body["parameters"].(map[string]any)
	if parameters["resolution"] != "720P" || parameters["ratio"] != "16:9" || parameters["duration"] != float64(10) || parameters["audio"] != true || parameters["watermark"] != false {
		t.Fatalf("parameters = %#v", parameters)
	}
	if _, ok := parameters["reference_task_type"]; ok {
		t.Fatalf("parameters = %#v", parameters)
	}
}

func TestHaryAIHappyWanFramesAndChecks(t *testing.T) {
	_, body := haryaiHappyWanBody(t, GenerationRequest{
		Model: "happywan", Prompt: "首尾帧之间转身", Duration: 5,
		Images: []MediaReference{
			{URL: "https://cdn.example/last.png", Role: "last_frame", Order: 2},
			{URL: "https://cdn.example/first.png", DataURL: "data:image/jpeg;base64,/9j/4AAQ", Role: "first_frame", Order: 1},
		},
	})
	media := body["input"].(map[string]any)["media"].([]any)
	if len(media) != 2 || media[0].(map[string]any)["type"] != "first_frame" || media[0].(map[string]any)["url"] != "data:image/jpeg;base64,/9j/4AAQ" ||
		media[1].(map[string]any)["type"] != "last_frame" || media[1].(map[string]any)["url"] != "https://cdn.example/last.png" {
		t.Fatalf("media = %#v", media)
	}

	adapter := officialPackageAdapter(t, haryaiPackage, haryaiHappyWan)
	video := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example/v.mp4", Metadata: map[string]any{"durationMs": 5000}}
	for _, tc := range []struct {
		name    string
		request GenerationRequest
		want    string
	}{
		{"another model", GenerationRequest{Model: "happywan-prime", Prompt: "x"}, "模型名应为 happywan"},
		{"no prompt with media", GenerationRequest{Model: "happywan", Inputs: []MediaReference{video}}, "需要提示词"},
		{"edit without a video", GenerationRequest{Model: "happywan", Prompt: "x", Operation: "inpaint"}, "编辑任务必须包含参考视频"},
		{"extend with an image", GenerationRequest{Model: "happywan", Prompt: "x", Operation: "extend", Inputs: []MediaReference{video, {Kind: "image", Role: "reference_image", URL: "https://cdn.example/i.png"}}}, "延长任务只接受参考视频"},
		{"46 seconds", GenerationRequest{Model: "happywan", Prompt: "x", Duration: 46}, "2～45"},
	} {
		if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: tc.request}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestHaryAIHappyWanEditAndExtend(t *testing.T) {
	video := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example/v.mp4", DataURL: "data:video/mp4;base64,AAAAIGZ0eXBpc29t", Metadata: map[string]any{"durationMs": 5000}}
	for _, tc := range []struct {
		operation string
		options   map[string]any
		task      string
		duration  float64
	}{
		// 影策's video edit operations (canvas 视频续写, 局部修改, …); the canvas's ratio and duration don't apply.
		{"extend", nil, "extend", 8},
		{"inpaint", nil, "edit", -1},
		{"replace_element", nil, "edit", -1},
		{"camera_motion", nil, "edit", -1},
		{"style_transfer", nil, "edit", -1},
		// The request's own task type wins.
		{"inpaint", map[string]any{"reference_task_type": "extend"}, "extend", 8},
	} {
		request := GenerationRequest{Model: "happywan", Prompt: "接着往下拍", Operation: tc.operation, Duration: 8, AspectRatio: "16:9", Resolution: "1080p", Inputs: []MediaReference{video}}
		if tc.options != nil {
			request.ProviderOptions = map[string]map[string]any{haryaiHappyWan: tc.options}
		}
		_, body := haryaiHappyWanBody(t, request)
		parameters := body["parameters"].(map[string]any)
		if parameters["reference_task_type"] != tc.task || parameters["ratio"] != "adaptive" || parameters["duration"] != tc.duration || parameters["resolution"] != "1080P" {
			t.Fatalf("%s: parameters = %#v", tc.operation, parameters)
		}
		media := body["input"].(map[string]any)["media"].([]any)
		if len(media) != 1 || media[0].(map[string]any)["url"] != video.DataURL {
			t.Fatalf("%s: media = %#v", tc.operation, media)
		}
	}
	// A reference-to-video request leaves the task type to HappyWan (auto).
	_, body := haryaiHappyWanBody(t, GenerationRequest{Model: "happywan", Prompt: "x", Operation: "reference_to_video", AspectRatio: "9:16", Duration: 5, Inputs: []MediaReference{video}})
	parameters := body["parameters"].(map[string]any)
	if _, ok := parameters["reference_task_type"]; ok || parameters["ratio"] != "9:16" {
		t.Fatalf("parameters = %#v", parameters)
	}
}

// Wan 3.0: the same DashScope request, only with the fields the gateway takes for it.
func TestHaryAIWan(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiWan)
	video := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example/v.mp4", DataURL: "data:video/mp4;base64,AAAAIGZ0eXBpc29t", Metadata: map[string]any{"durationMs": 5000}}
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "wan3.0-video", Prompt: "x", Operation: "reference_to_video", AspectRatio: "9:16", Duration: 30, Resolution: "720p", Inputs: []MediaReference{video},
		ProviderOptions: map[string]map[string]any{haryaiWan: {"seed": 7, "prompt_extend": false, "reference_task_type": "edit"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	parameters := body["parameters"].(map[string]any)
	media := body["input"].(map[string]any)["media"].([]any)
	if body["model"] != "wan3.0-video" || parameters["ratio"] != "9:16" || parameters["duration"] != float64(30) || parameters["resolution"] != "720P" ||
		parameters["seed"] != float64(7) || parameters["prompt_extend"] != false || len(media) != 1 || media[0].(map[string]any)["url"] != video.DataURL {
		t.Fatalf("body = %#v", body)
	}
	plain, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "wan3.0-video", Prompt: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"resolution": true, "ratio": true, "duration": true, "audio": true, "watermark": true, "seed": true, "prompt_extend": true}
	for _, parameters := range []map[string]any{parameters, manifestTestBody(t, plain)["parameters"].(map[string]any)} {
		for key, value := range parameters {
			if !allowed[key] || value == nil {
				t.Fatalf("parameters.%s = %#v", key, value)
			}
		}
	}
	// Edit and extend: the reference video and the prompt, no task type.
	for _, operation := range []string{"extend", "inpaint", "style_transfer"} {
		create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "wan3.0-video", Prompt: "x", Operation: operation, Duration: 5, Inputs: []MediaReference{video}}})
		if err != nil {
			t.Fatalf("%s: %v", operation, err)
		}
		body := manifestTestBody(t, create)
		media := body["input"].(map[string]any)["media"].([]any)
		if len(media) != 1 || media[0].(map[string]any)["type"] != "reference_video" {
			t.Fatalf("%s: media = %#v", operation, media)
		}
		for key := range body["parameters"].(map[string]any) {
			if !allowed[key] {
				t.Fatalf("%s: parameters.%s", operation, key)
			}
		}
	}
	images := make([]MediaReference, 11)
	for i := range images {
		images[i] = MediaReference{Kind: "image", Role: "reference_image", URL: "https://cdn.example/i.png", Order: i}
	}
	for _, tc := range []struct {
		name    string
		request GenerationRequest
		want    string
	}{
		{"happywan", GenerationRequest{Model: "happywan", Prompt: "x"}, "模型名应为 wan3.0-video"},
		{"no prompt", GenerationRequest{Model: "wan3.0-video", Inputs: []MediaReference{video}}, "需要提示词"},
		{"31 seconds", GenerationRequest{Model: "wan3.0-video", Prompt: "x", Duration: 31}, "2～30"},
		{"11 images", GenerationRequest{Model: "wan3.0-video", Prompt: "x", Inputs: images}, "上限为 10 张"},
		{"extend without a video", GenerationRequest{Model: "wan3.0-video", Prompt: "x", Operation: "extend"}, "必须包含参考视频"},
		{"inpaint without a video", GenerationRequest{Model: "wan3.0-video", Prompt: "x", Operation: "inpaint", Inputs: images[:1]}, "必须包含参考视频"},
	} {
		if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: tc.request}); err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "Wan 3.0") {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestHaryAIHappyWanParsesGatewayTask(t *testing.T) {
	adapter := officialPackageAdapter(t, haryaiPackage, haryaiHappyWan)
	// The gateway's DashScope replies (hongqiao-newapi plugins/tasks/happywan
	// native.taskCreated and native.taskStatus), task ids already public.
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"request_id":"7b1e2c3d-0000-4000-8000-000000000001","output":{"task_id":"task_Hw8kQ2mZ4nV6xR1tY3uP5sL7","task_status":"PENDING"}}`))
	if err != nil || created.TaskID != "task_Hw8kQ2mZ4nV6xR1tY3uP5sL7" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err=%v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || poll.Method != "GET" || poll.Path != "/api/v1/tasks/"+created.TaskID {
		t.Fatalf("poll = %#v, err=%v", poll, err)
	}
	running, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"request_id":"7b1e2c3d-0000-4000-8000-000000000002","output":{"task_id":"task_Hw8kQ2mZ4nV6xR1tY3uP5sL7","task_status":"RUNNING","submit_time":"2026-12-10 10:00:00.000"}}`))
	if err != nil || running.Status != StatusProcessing {
		t.Fatalf("running = %#v, err=%v", running, err)
	}
	video := "https://api.haryai.com/v1/tasks/task_Hw8kQ2mZ4nV6xR1tY3uP5sL7/artifacts/video/content?access=v1.aBcD"
	done, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"request_id":"7b1e2c3d-0000-4000-8000-000000000003","output":{"task_id":"task_Hw8kQ2mZ4nV6xR1tY3uP5sL7","task_status":"SUCCEEDED","submit_time":"2026-12-10 10:00:00.000","scheduled_time":"2026-12-10 10:00:01.000","end_time":"2026-12-10 10:02:30.000","orig_prompt":"图1 里的人物走进视频1 的场景","video_url":"`+video+`"},"usage":{"duration":15,"input_video_duration":5,"output_video_duration":10,"video_count":1,"SR":720,"ratio":"16:9"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != StatusSucceeded || done.Result == nil || len(done.Result.Videos) != 1 || done.Result.Videos[0].URL != video || !done.Result.Videos[0].Ephemeral {
		t.Fatalf("done = %#v", done)
	}
	failed, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"request_id":"r","output":{"task_id":"task_Hw8kQ2mZ4nV6xR1tY3uP5sL7","task_status":"FAILED","code":"DataInspectionFailed","message":"Input data may contain inappropriate content."}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "Input data may contain inappropriate content." {
		t.Fatalf("failed = %#v, err=%v", failed, err)
	}
	unknown, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"request_id":"","output":{"task_id":"task_Hw8kQ2mZ4nV6xR1tY3uP5sL7","task_status":"UNKNOWN"}}`))
	if err != nil || unknown.Status != StatusFailed {
		t.Fatalf("unknown = %#v, err=%v", unknown, err)
	}
}
