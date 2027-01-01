package protocol

import (
	"context"
	"reflect"
	"testing"
)

func yingxiVideoRequest() GenerationRequest {
	return GenerationRequest{
		Capability:  CapabilityVideo,
		Model:       "seedance-2.0",
		Prompt:      "雨夜霓虹街头，主角缓缓转身",
		Duration:    5,
		AspectRatio: "16:9",
		Resolution:  "720p",
	}
}

func TestYingxiVideoCreateBody(t *testing.T) {
	adapter := officialPackageAdapter(t, "yingxi-video.yingce-plugin", "yingxi-video")
	for _, tc := range []struct {
		name   string
		change func(*GenerationRequest)
		want   map[string]any
	}{
		{
			name:   "text to video",
			change: func(*GenerationRequest) {},
			want: map[string]any{
				"model":        "seedance-2.0",
				"prompt":       "雨夜霓虹街头，主角缓缓转身",
				"seconds":      float64(5),
				"aspect_ratio": "16:9",
				"resolution":   "720p",
			},
		},
		{
			name: "zero duration omitted and provider options preserved including false and zero seed",
			change: func(r *GenerationRequest) {
				r.Duration = 0
				r.AspectRatio = ""
				r.Resolution = ""
				r.ProviderOptions = map[string]map[string]any{
					"yingxi-video": {
						"generate_audio": true,
						"watermark":      false,
						"prompt_extend":  false,
						"seed":           0,
					},
				}
			},
			want: map[string]any{
				"model":          "seedance-2.0",
				"prompt":         "雨夜霓虹街头，主角缓缓转身",
				"generate_audio": true,
				"watermark":      false,
				"prompt_extend":  false,
				"seed":           float64(0),
			},
		},
		{
			name: "sorted multimodal references",
			change: func(r *GenerationRequest) {
				r.Images = []MediaReference{
					{Kind: "image", Order: 2, URL: "https://cdn.example/ref2.png?sig=b"},
					{Kind: "image", Order: 1, URL: "https://cdn.example/ref1.png?sig=a"},
				}
				r.Videos = []MediaReference{{Kind: "video", Order: 1, URL: "https://cdn.example/motion.mp4"}}
				r.Audios = []MediaReference{{Kind: "audio", Order: 1, URL: "https://cdn.example/voice.mp3"}}
			},
			want: map[string]any{
				"model":        "seedance-2.0",
				"prompt":       "雨夜霓虹街头，主角缓缓转身",
				"seconds":      float64(5),
				"aspect_ratio": "16:9",
				"resolution":   "720p",
				"images":       []any{"https://cdn.example/ref1.png?sig=a", "https://cdn.example/ref2.png?sig=b"},
				"videos":       []any{"https://cdn.example/motion.mp4"},
				"audios":       []any{"https://cdn.example/voice.mp3"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := yingxiVideoRequest()
			tc.change(&req)
			create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			if create.Method != "POST" || create.Path != "/v1/videos" {
				t.Fatalf("create = %#v", create)
			}
			if body := manifestTestBody(t, create); !reflect.DeepEqual(body, tc.want) {
				t.Fatalf("body = %#v, want %#v", body, tc.want)
			}
		})
	}
}

func TestYingxiVideoRejectsNegativeDuration(t *testing.T) {
	adapter := officialPackageAdapter(t, "yingxi-video.yingce-plugin", "yingxi-video")
	req := yingxiVideoRequest()
	req.Duration = -1
	if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
		t.Fatal("negative duration must be rejected")
	}
}

func TestYingxiVideoParsesPollStatesAndMultiOutputs(t *testing.T) {
	adapter := officialPackageAdapter(t, "yingxi-video.yingce-plugin", "yingxi-video")
	for _, tc := range []struct {
		name        string
		payload     string
		wantStatus  Status
		wantMessage string
		wantVideos  []string
	}{
		{
			name:       "queued",
			payload:    `{"id":"vid_1","status":"queued"}`,
			wantStatus: StatusPending,
		},
		{
			name:       "in_progress",
			payload:    `{"id":"vid_1","status":"in_progress","progress":60}`,
			wantStatus: StatusProcessing,
		},
		{
			name:       "completed filters video outputs only",
			payload:    `{"id":"vid_1","status":"completed","outputs":[{"type":"image","content_url":"https://cdn.example/cover.jpg"},{"type":"video","content_url":"https://cdn.example/out1.mp4?sig=1"},{"type":"audio","content_url":"https://cdn.example/out.mp3"},{"type":"video","content_url":"https://cdn.example/out2.mp4?sig=2"}]}`,
			wantStatus: StatusSucceeded,
			wantVideos: []string{"https://cdn.example/out1.mp4?sig=1", "https://cdn.example/out2.mp4?sig=2"},
		},
		{
			name:        "failed",
			payload:     `{"id":"vid_1","status":"failed","error":{"code":"upstream_error","message":"生成失败"}}`,
			wantStatus:  StatusFailed,
			wantMessage: "生成失败",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "vid_1"}, []byte(tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if state.Status != tc.wantStatus || state.Message != tc.wantMessage {
				t.Fatalf("state = %#v, want status=%v msg=%q", state, tc.wantStatus, tc.wantMessage)
			}
			if len(tc.wantVideos) > 0 {
				if state.Result == nil || len(state.Result.Videos) != len(tc.wantVideos) {
					t.Fatalf("result = %#v, want %d videos", state.Result, len(tc.wantVideos))
				}
				for i, wantURL := range tc.wantVideos {
					if state.Result.Videos[i].URL != wantURL || !state.Result.Videos[i].Ephemeral {
						t.Fatalf("video[%d] = %#v, want url=%q ephemeral=true", i, state.Result.Videos[i], wantURL)
					}
				}
			}
		})
	}
}
