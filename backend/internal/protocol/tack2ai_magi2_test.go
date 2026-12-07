package protocol

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestTack2AIMAGI2Protocol(t *testing.T) {
	const id = "tack2ai-magi2-video"
	const header = "X-TD-Contract"
	const contract = "td.video.v1"
	ctx := context.Background()
	adapter := officialPackageAdapter(t, id+".yingce-plugin", id)
	image := MediaReference{Kind: "image", URL: "https://example.com/image.png"}
	start := MediaReference{Kind: "image", Role: "first_frame", URL: image.URL}
	end := MediaReference{Kind: "image", Role: "last_frame", URL: "https://example.com/end.png"}
	audio := MediaReference{Kind: "audio", URL: "https://example.com/audio.mp3"}
	video := MediaReference{Kind: "video", URL: "https://example.com/video.mp4"}
	for _, test := range []struct {
		name, mode, override string
		inputs               []MediaReference
		types                []string
		wantError            string
	}{
		{name: "text", mode: "text_to_video"},
		{name: "image", mode: "image_to_video", inputs: []MediaReference{image}, types: []string{"reference_image"}},
		{name: "single start", mode: "image_to_video", inputs: []MediaReference{start}, types: []string{"reference_image"}},
		{name: "frames", mode: "first_last_frame", inputs: []MediaReference{start, end}, types: []string{"first_frame", "last_frame"}},
		{name: "multi", mode: "multi_ref", inputs: []MediaReference{image, video, audio}, types: []string{"reference_image", "reference_video", "reference_audio"}},
		{name: "explicit multi", mode: "multi_ref", override: "multi_ref", inputs: []MediaReference{image}, types: []string{"reference_image"}},
		{name: "only end frame", inputs: []MediaReference{end}, wantError: "素材与模式不匹配"},
		{name: "frames mixed with references", inputs: []MediaReference{start, end, audio}, wantError: "素材与模式不匹配"},
		{name: "too many videos", inputs: []MediaReference{video, video, video, video, video, video}, wantError: "reference_video 最多"},
		{name: "inline input", inputs: []MediaReference{{Kind: "image", DataURL: "data:image/png;base64,AA=="}}, wantError: "HTTP(S)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := GenerationRequest{Capability: CapabilityVideo, Model: "MAGI-2", Prompt: "沿河慢慢航拍", Inputs: test.inputs}
			if test.override != "" {
				request.ProviderOptions = map[string]map[string]any{id: {"mode": test.override}}
			}
			create, err := adapter.BuildCreate(ctx, RequestContext{Request: request})
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("create error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if create.Method != "POST" || create.Path != "/v1/videos" || create.Headers[header] != contract {
				t.Fatalf("create = %#v", create)
			}
			var body struct {
				Model, Prompt, Mode, Ratio, Resolution string
				Duration                               int
				Input                                  *struct{ Media []struct{ Type, URL string } }
			}
			encoded, err := json.Marshal(create.Body)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &body); err != nil {
				t.Fatal(err)
			}
			if body.Model != request.Model || body.Prompt != request.Prompt || body.Mode != test.mode || body.Ratio != "16:9" || body.Resolution != "1080p" || body.Duration != 5 {
				t.Fatalf("body = %s", create.Body)
			}
			if len(test.types) == 0 && body.Input == nil {
				return
			}
			if body.Input == nil || len(body.Input.Media) != len(test.types) {
				t.Fatalf("media = %s", create.Body)
			}
			for i, kind := range test.types {
				if item := body.Input.Media[i]; item.Type != kind || item.URL != test.inputs[i].URL {
					t.Fatalf("media[%d] = %#v", i, item)
				}
			}
		})
	}
	created, err := adapter.ParseCreate(ctx, []byte(`{"task_id":"task-1","status":"queued"}`))
	if err != nil || created.TaskID != "task-1" || created.Status != StatusPending {
		t.Fatalf("created = %#v, %v", created, err)
	}
	pollContext := PollContext{TaskID: created.TaskID}
	poll, err := adapter.BuildPoll(ctx, pollContext)
	if err != nil || poll.Method != "GET" || poll.Path != "/v1/tasks/task-1" || poll.Headers[header] != contract {
		t.Fatalf("poll = %#v, %v", poll, err)
	}
	for status, expected := range map[string]Status{"processing": StatusProcessing, "unknown": StatusPending, "failed": StatusFailed, "cancelled": StatusCancelled, "succeeded": StatusSucceeded} {
		state, err := adapter.ParsePoll(ctx, pollContext, []byte(`{"status":"`+status+`"}`))
		if err != nil || state.Status != expected || state.Result != nil {
			t.Fatalf("%s = %#v, %v", status, state, err)
		}
	}
	result, err := adapter.(ResultAdapter).BuildResult(ctx, pollContext)
	if err != nil || result.Method != "GET" || result.Path != "/v1/tasks/task-1/artifacts" || result.Headers[header] != contract {
		t.Fatalf("result = %#v, %v", result, err)
	}
	for _, jsonBody := range []string{`{"artifacts":[{}, {"content_url":"/v1/videos/task-1/content"}]}`, `{"artifacts":[],"legacy_content_url":"/v1/videos/task-1/content"}`} {
		state, err := adapter.ParsePoll(ctx, pollContext, []byte(jsonBody))
		if err != nil || state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != "/v1/videos/task-1/content" {
			t.Fatalf("artifacts = %#v, %v", state, err)
		}
	}
}
