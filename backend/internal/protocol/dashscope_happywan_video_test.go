package protocol

import (
	"context"
	"strings"
	"testing"
)

func TestDashscopeHappywanVideoCreateAndLifecycle(t *testing.T) {
	adapter := officialPackageAdapter(t, "dashscope-happywan-video.yingce-plugin", "dashscope-happywan-video")
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "happywan-prime", Prompt: "图1 里的人物走进视频1 的场景，配上音频1 的环境声",
		Duration: 12, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: true, Watermark: true,
		Inputs: []MediaReference{
			{URL: "https://cdn.example/audio.mp3", Kind: "audio", Role: "reference_audio", Order: 3, Metadata: map[string]any{"durationMs": 15000}},
			{URL: "https://cdn.example/image.png", Kind: "image", Role: "reference_image", Order: 1},
			{URL: "https://cdn.example/video.mp4", Kind: "video", Role: "reference_video", Order: 2, Metadata: map[string]any{"durationMs": 20000}},
		},
		ProviderOptions: map[string]map[string]any{"dashscope-happywan-video": {
			"reference_task_type": "reference", "return_last_frame": true, "output_format": "mov",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/api/v1/services/aigc/video-generation/video-synthesis" || !create.OriginPath || create.Headers["X-DashScope-Async"] != "enable" {
		t.Fatalf("create = %#v", create)
	}
	body := manifestTestBody(t, create)
	input, _ := body["input"].(map[string]any)
	media, _ := input["media"].([]any)
	if input["prompt"] != "图1 里的人物走进视频1 的场景，配上音频1 的环境声" || len(media) != 3 {
		t.Fatalf("input = %#v", input)
	}
	first, _ := media[0].(map[string]any)
	second, _ := media[1].(map[string]any)
	third, _ := media[2].(map[string]any)
	if first["type"] != "reference_image" || first["url"] != "https://cdn.example/image.png" ||
		second["type"] != "reference_video" || second["url"] != "https://cdn.example/video.mp4" ||
		third["type"] != "reference_audio" || third["url"] != "https://cdn.example/audio.mp3" {
		t.Fatalf("media = %#v", media)
	}
	parameters, _ := body["parameters"].(map[string]any)
	if parameters["reference_task_type"] != "reference" || parameters["resolution"] != "720P" || parameters["ratio"] != "16:9" ||
		parameters["duration"] != float64(12) || parameters["audio"] != true || parameters["return_last_frame"] != true ||
		parameters["output_format"] != "mov" || parameters["watermark"] != true {
		t.Fatalf("parameters = %#v", parameters)
	}

	keyframes, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "happywan", Prompt: "首尾帧",
		Images: []MediaReference{
			{URL: "https://cdn.example/last.png", Role: "last_frame", Order: 2},
			{URL: "https://cdn.example/first.png", Role: "first_frame", Order: 1},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	keyBody := manifestTestBody(t, keyframes)
	keyMedia, _ := keyBody["input"].(map[string]any)["media"].([]any)
	if len(keyMedia) != 2 || keyMedia[0].(map[string]any)["type"] != "first_frame" || keyMedia[1].(map[string]any)["type"] != "last_frame" {
		t.Fatalf("keyframes = %#v", keyMedia)
	}
	keyParameters, _ := keyBody["parameters"].(map[string]any)
	for _, omitted := range []string{"reference_task_type", "resolution", "ratio", "duration", "return_last_frame", "output_format"} {
		if _, exists := keyParameters[omitted]; exists {
			t.Fatalf("parameters unexpectedly contain %q: %#v", omitted, keyParameters)
		}
	}

	if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "happyhorse-1.1-t2v", Prompt: "x"}}); err == nil {
		t.Fatal("unsupported model accepted")
	}

	edit, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model: "happywan", AspectRatio: "adaptive", Duration: -1,
		Inputs:          []MediaReference{{URL: "https://cdn.example/base.mp4", Kind: "video", Role: "reference_video"}},
		ProviderOptions: map[string]map[string]any{"dashscope-happywan-video": {"reference_task_type": "edit"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	editParameters, _ := manifestTestBody(t, edit)["parameters"].(map[string]any)
	if editParameters["reference_task_type"] != "edit" || editParameters["ratio"] != "adaptive" || editParameters["duration"] != float64(-1) {
		t.Fatalf("edit parameters = %#v", editParameters)
	}

	created, err := adapter.ParseCreate(context.Background(), []byte(`{"output":{"task_id":"happy-task-1","task_status":"PENDING"}}`))
	if err != nil || created.TaskID != "happy-task-1" || created.Status != StatusPending {
		t.Fatalf("create result = %#v err=%v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || poll.Path != "/api/v1/tasks/happy-task-1" || !poll.OriginPath {
		t.Fatalf("poll = %#v err=%v", poll, err)
	}
	succeeded, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"output":{"task_id":"happy-task-1","task_status":"SUCCEEDED","video_url":"https://dashscope-result.example/happy.mp4"},"usage":{"video_count":1,"duration":12,"output_video_duration":12,"fps":24,"SR":720,"ratio":"16:9"}}`))
	if err != nil || succeeded.Status != StatusSucceeded || len(succeeded.Result.Videos) != 1 || !succeeded.Result.Videos[0].Ephemeral {
		t.Fatalf("success = %#v err=%v", succeeded, err)
	}
	unknown, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"output":{"task_id":"happy-task-1","task_status":"UNKNOWN"}}`))
	if err != nil || unknown.Status != StatusFailed || !strings.Contains(unknown.Message, "24") {
		t.Fatalf("unknown = %#v err=%v", unknown, err)
	}
	failed, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(`{"output":{"task_id":"happy-task-1","task_status":"FAILED","code":"InvalidParameter","message":"素材组合不合法"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "素材组合不合法" {
		t.Fatalf("failed = %#v err=%v", failed, err)
	}
}

func TestDashscopeHappywanOfficialInputModes(t *testing.T) {
	const provider = "dashscope-happywan-video"
	adapter := officialPackageAdapter(t, provider+".yingce-plugin", provider)
	image := MediaReference{Kind: "image", Role: "reference_image", URL: "https://media.example/item.jpg"}
	first, last := image, image
	first.Role, last.Role = "first_frame", "last_frame"
	audio := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://media.example/sound.mp3", Metadata: map[string]any{"durationMs": 8000}}
	video := MediaReference{Kind: "video", Role: "reference_video", URL: "https://media.example/clip.mp4", Metadata: map[string]any{"durationMs": 10000}}
	many := func(value MediaReference, count int) []MediaReference {
		items := make([]MediaReference, count)
		for index := range items {
			items[index] = value
		}
		return items
	}
	options := func(values map[string]any) map[string]map[string]any {
		return map[string]map[string]any{provider: values}
	}

	for _, tc := range []struct {
		name      string
		request   GenerationRequest
		wantError string
	}{
		{"first frame only", GenerationRequest{Inputs: []MediaReference{first}}, ""},
		{"last frame only", GenerationRequest{Inputs: []MediaReference{last}}, ""},
		{"first and last", GenerationRequest{Inputs: []MediaReference{first, last}}, ""},
		{"frame with reference", GenerationRequest{Inputs: []MediaReference{first, image}}, "不能与参考"},
		{"too many images", GenerationRequest{Inputs: many(image, 51)}, "参考图片上限"},
		{"too many videos", GenerationRequest{Inputs: many(video, 11)}, "参考视频上限"},
		{"too many audios", GenerationRequest{Inputs: many(audio, 11)}, "参考音频上限"},
		{"video too long", GenerationRequest{Inputs: []MediaReference{{Kind: "video", Role: "reference_video", URL: video.URL, Metadata: map[string]any{"durationMs": 46000}}}}, "参考视频总时长"},
		{"audio too long", GenerationRequest{Inputs: []MediaReference{{Kind: "audio", Role: "reference_audio", URL: audio.URL, Metadata: map[string]any{"durationMs": 46000}}}}, "参考音频总时长"},
		{"duration one", GenerationRequest{Prompt: "x", Duration: 1}, "2～45"},
		{"resolution 4k", GenerationRequest{Prompt: "x", Resolution: "4k"}, "480P"},
		{"bad ratio", GenerationRequest{Prompt: "x", AspectRatio: "2:1"}, "画幅"},
		{"unsupported role", GenerationRequest{Inputs: []MediaReference{{Kind: "image", Role: "mask", URL: image.URL}}}, "不支持的输入角色"},
		{"prompt too long", GenerationRequest{Prompt: strings.Repeat("字", 25001)}, "25000"},
		{"reference without media", GenerationRequest{Prompt: "x", ProviderOptions: options(map[string]any{"reference_task_type": "reference"})}, "至少一项参考素材"},
		{"edit without video", GenerationRequest{AspectRatio: "adaptive", Duration: -1, Inputs: []MediaReference{image}, ProviderOptions: options(map[string]any{"reference_task_type": "edit"})}, "必须包含参考视频"},
		{"edit with fixed ratio", GenerationRequest{AspectRatio: "16:9", Duration: -1, Inputs: []MediaReference{video}, ProviderOptions: options(map[string]any{"reference_task_type": "edit"})}, "ratio 必须为 adaptive"},
		{"edit with fixed duration", GenerationRequest{AspectRatio: "adaptive", Duration: 5, Inputs: []MediaReference{video}, ProviderOptions: options(map[string]any{"reference_task_type": "edit"})}, "duration 必须为 -1"},
		{"extend with image", GenerationRequest{AspectRatio: "adaptive", Inputs: []MediaReference{video, image}, ProviderOptions: options(map[string]any{"reference_task_type": "extend"})}, "延长任务只接受参考视频"},
		{"extend with fixed ratio", GenerationRequest{AspectRatio: "16:9", Inputs: []MediaReference{video}, ProviderOptions: options(map[string]any{"reference_task_type": "extend"})}, "ratio 必须为 adaptive"},
		{"bad output format", GenerationRequest{Prompt: "x", ProviderOptions: options(map[string]any{"output_format": "avi"})}, "output_format"},
		{"reference image and audio", GenerationRequest{Inputs: []MediaReference{image, audio}, ProviderOptions: options(map[string]any{"reference_task_type": "reference"})}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := tc.request
			request.Model = "happywan"
			if request.Prompt == "" && len(request.Inputs) == 0 {
				request.Prompt = "x"
			}
			create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("got %v; want %s", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, create)
			if request.Inputs != nil && len(request.Inputs) > 0 {
				media, _ := body["input"].(map[string]any)["media"].([]any)
				if len(media) != len(request.Inputs) {
					t.Fatalf("media = %#v", media)
				}
			}
		})
	}
}
