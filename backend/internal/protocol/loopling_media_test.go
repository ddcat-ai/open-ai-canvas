package protocol

import (
	"context"
	"reflect"
	"testing"
)

func looplingRequest() GenerationRequest {
	return GenerationRequest{
		Capability: CapabilityVideo, Model: "seedance-2.6", Prompt: "海边日落，镜头缓慢推进",
		Duration: 5, AspectRatio: "16:9", Resolution: "720p", GenerateAudio: true,
		Extra: map[string]any{"idempotencyKey": "7c9e6679-7425-40de-944b-e07fc1f90ae7"},
	}
}

func looplingMedia(kind, role, uploadID string, order int) MediaReference {
	return MediaReference{Kind: kind, Role: role, Order: order, URL: "https://input.example/" + uploadID, Metadata: map[string]any{MediaUploadIDKey: uploadID}}
}

func TestLooplingVideoCreateBody(t *testing.T) {
	adapter := officialPackageAdapter(t, "loopling-video.yingce-plugin", "loopling-video")
	base := map[string]any{
		"model": "seedance-2.6", "prompt": "海边日落，镜头缓慢推进", "duration": float64(5),
		"aspect_ratio": "16:9", "resolution": "720p", "generate_audio": true,
		"metadata": map[string]any{"client": "open-ai-canvas"},
	}
	for _, test := range []struct {
		name   string
		change func(*GenerationRequest)
		want   map[string]any
	}{
		{"text", func(*GenerationRequest) {}, nil},
		{"silent", func(r *GenerationRequest) { r.GenerateAudio = false }, map[string]any{"generate_audio": false}},
		// 后台「测试模型」固定不要声音；没有静音选项的型号仍要能通过。
		{"silent on a model that always has sound", func(r *GenerationRequest) { r.Model, r.GenerateAudio = "kling-4.5", false }, map[string]any{"model": "kling-4.5", "generate_audio": true}},
		{"silent on magi-2.5", func(r *GenerationRequest) { r.Model, r.GenerateAudio = "magi-2.5", false }, map[string]any{"model": "magi-2.5", "generate_audio": true}},
		{"silent on muse-video-2", func(r *GenerationRequest) { r.Model, r.GenerateAudio = "muse-video-2", false }, map[string]any{"model": "muse-video-2", "generate_audio": true}},
		{"frames", func(r *GenerationRequest) {
			r.Images = []MediaReference{looplingMedia("image", "last_frame", "file_last", 2), looplingMedia("image", "first_frame", "file_first", 1)}
		}, map[string]any{"first_frame_url": "file_first", "last_frame_url": "file_last"}},
		// adaptive 跟随首帧；没有首帧时不发送画幅，由上游按 16:9 处理。
		{"adaptive with a frame", func(r *GenerationRequest) {
			r.AspectRatio = "adaptive"
			r.Images = []MediaReference{looplingMedia("image", "first_frame", "file_first", 1)}
		}, map[string]any{"first_frame_url": "file_first", "aspect_ratio": "adaptive"}},
		{"adaptive without a frame", func(r *GenerationRequest) { r.AspectRatio = "adaptive" }, map[string]any{"aspect_ratio": nil}},
		{"references", func(r *GenerationRequest) {
			r.Images = []MediaReference{looplingMedia("image", "reference_image", "file_b", 2), looplingMedia("image", "reference_image", "file_a", 1)}
			r.Videos = []MediaReference{looplingMedia("video", "reference_video", "file_v", 0)}
			r.Audios = []MediaReference{looplingMedia("audio", "reference_audio", "file_s", 0)}
		}, map[string]any{
			"reference_image_urls": []any{"file_a", "file_b"}, "reference_video_urls": []any{"file_v"}, "reference_audio_urls": []any{"file_s"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := looplingRequest()
			test.change(&request)
			create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
			if err != nil {
				t.Fatal(err)
			}
			if create.Method != "POST" || create.Path != "/v1/video/generations" || create.Headers["Idempotency-Key"] != request.Extra["idempotencyKey"] {
				t.Fatalf("create = %#v", create)
			}
			want := map[string]any{}
			for _, fields := range []map[string]any{base, test.want} {
				for name, value := range fields {
					if value == nil {
						delete(want, name)
						continue
					}
					want[name] = value
				}
			}
			if body := manifestTestBody(t, create); !reflect.DeepEqual(body, want) {
				t.Fatalf("body = %#v, want %#v", body, want)
			}
		})
	}
}

func TestLooplingVideoRejectsFramesMixedWithReferences(t *testing.T) {
	adapter := officialPackageAdapter(t, "loopling-video.yingce-plugin", "loopling-video")
	for _, mixed := range []MediaReference{
		looplingMedia("image", "reference_image", "file_ref", 1),
		looplingMedia("video", "reference_video", "file_ref", 0),
		looplingMedia("audio", "reference_audio", "file_ref", 0),
	} {
		request := looplingRequest()
		request.Images = []MediaReference{looplingMedia("image", "first_frame", "file_first", 0)}
		switch mixed.Kind {
		case "image":
			request.Images = append(request.Images, mixed)
		case "video":
			request.Videos = []MediaReference{mixed}
		default:
			request.Audios = []MediaReference{mixed}
		}
		if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request}); err == nil {
			t.Fatalf("first frame with %s must be rejected", mixed.Role)
		}
	}
}

func TestLooplingVideoParsesGenerationStates(t *testing.T) {
	adapter := officialPackageAdapter(t, "loopling-video.yingce-plugin", "loopling-video")
	for _, test := range []struct {
		name, payload, wantURL, wantMessage string
		wantStatus                          Status
	}{
		{name: "queued", payload: `{"id":"vgen_1","object":"video.generation","status":"queued","ink_reserved":14}`, wantStatus: StatusPending},
		{name: "running", payload: `{"id":"vgen_1","object":"video.generation","status":"running","progress":40,"running_late":false}`, wantStatus: StatusProcessing},
		{name: "succeeded", payload: `{"id":"vgen_1","object":"video.generation","status":"succeeded","video":{"url":"https://media.example/clip.mp4?sig=1","content_type":"video/mp4","duration_seconds":5}}`, wantStatus: StatusSucceeded, wantURL: "https://media.example/clip.mp4?sig=1"},
		{name: "failed", payload: `{"id":"vgen_1","object":"video.generation","status":"failed","ink_charged":0,"error":{"code":"content_rejected","message":"The prompt was rejected.","reason":"content_policy","retryable":false}}`, wantStatus: StatusFailed, wantMessage: "The prompt was rejected."},
		{name: "cancelled", payload: `{"id":"vgen_1","object":"video.generation","status":"cancelled","ink_charged":0}`, wantStatus: StatusCancelled},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "vgen_1"}, []byte(test.payload))
			if err != nil || state.Status != test.wantStatus || state.Message != test.wantMessage {
				t.Fatalf("state = %#v, err=%v", state, err)
			}
			if test.wantURL != "" && (state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != test.wantURL || !state.Result.Videos[0].Ephemeral) {
				t.Fatalf("result = %#v", state.Result)
			}
		})
	}
}
