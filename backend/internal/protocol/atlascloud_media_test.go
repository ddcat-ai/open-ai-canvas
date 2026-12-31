package protocol

// Runs next to the official plugins' tests, against
// plugin-packages/atlascloud-video.yingce-plugin and atlascloud-image.yingce-plugin.

import (
	"context"
	"testing"
)

func TestAtlasCloudMediaProfiles(t *testing.T) {
	for _, profile := range []struct{ packageName, providerID, createPath string }{
		{"atlascloud-video.yingce-plugin", "atlascloud-video", "/api/v1/model/generateVideo"},
		{"atlascloud-image.yingce-plugin", "atlascloud-image", "/api/v1/model/generateImage"},
	} {
		t.Run(profile.providerID, func(t *testing.T) {
			adapter := officialPackageAdapter(t, profile.packageName, profile.providerID)
			meta := adapter.Metadata()
			if meta.ID != profile.providerID {
				t.Fatalf("metadata = %#v", meta)
			}
			create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Model: "vendor/model", Prompt: "a clip"}})
			if err != nil {
				t.Fatal(err)
			}
			if create.Method != "POST" || create.Path != profile.createPath {
				t.Fatalf("create = %#v", create)
			}
			poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: "task-1"})
			if err != nil || poll.Method != "GET" || poll.Path != "/api/v1/model/prediction/task-1" {
				t.Fatalf("poll = %#v, err=%v", poll, err)
			}
		})
	}
}

func TestAtlasCloudVideoBuildsRequestBody(t *testing.T) {
	adapter := officialPackageAdapter(t, "atlascloud-video.yingce-plugin", "atlascloud-video")
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:       "bytedance/seedance-2.0-mini/image-to-video",
		Prompt:      "the camera pushes in",
		Images:      []MediaReference{{URL: "https://cdn.example/first.png", Role: "first_frame", Order: 1}},
		Duration:    5,
		AspectRatio: "16:9",
		Resolution:  "720p",
		ProviderOptions: map[string]map[string]any{"atlascloud-video": {
			"body": map[string]any{"ratio": "adaptive"},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if body["model"] != "bytedance/seedance-2.0-mini/image-to-video" || body["prompt"] != "the camera pushes in" {
		t.Fatalf("body = %#v", body)
	}
	if body["image"] != "https://cdn.example/first.png" || body["duration"] != float64(5) || body["aspect_ratio"] != "16:9" || body["resolution"] != "720p" || body["ratio"] != "adaptive" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["last_image"]; ok {
		t.Fatalf("empty fields must be omitted: %#v", body)
	}
}

func TestAtlasCloudParsesPredictionEnvelope(t *testing.T) {
	video := officialPackageAdapter(t, "atlascloud-video.yingce-plugin", "atlascloud-video")
	created, err := video.ParseCreate(context.Background(), []byte(`{"code":200,"message":"","data":{"id":"4b796c5fb4cf4e2484afaff23dff0649","model":"m","outputs":null,"urls":{"get":"https://api.atlascloud.ai/api/v1/model/prediction/4b796c5fb4cf4e2484afaff23dff0649"},"status":"processing","error":""}}`))
	if err != nil || created.TaskID != "4b796c5fb4cf4e2484afaff23dff0649" {
		t.Fatalf("created = %#v, err=%v", created, err)
	}
	tests := []struct {
		name, payload, wantURL, wantMessage string
		wantStatus                          Status
	}{
		{name: "processing", payload: `{"code":200,"message":"","data":{"id":"t1","outputs":null,"status":"processing","error":""}}`, wantStatus: StatusProcessing},
		{name: "completed", payload: `{"code":200,"message":"","data":{"id":"t1","outputs":["https://cdn.example/out.mp4"],"status":"completed","error":""}}`, wantStatus: StatusSucceeded, wantURL: "https://cdn.example/out.mp4"},
		{name: "failed", payload: `{"code":200,"message":"","data":{"id":"t1","outputs":null,"status":"failed","error":"content policy violation"}}`, wantStatus: StatusFailed, wantMessage: "content policy violation"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, err := video.ParsePoll(context.Background(), PollContext{TaskID: "t1"}, []byte(test.payload))
			if err != nil {
				t.Fatal(err)
			}
			if state.Status != test.wantStatus || state.Message != test.wantMessage {
				t.Fatalf("state = %#v", state)
			}
			if test.wantURL != "" && (state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != test.wantURL || !state.Result.Videos[0].Ephemeral) {
				t.Fatalf("result = %#v", state.Result)
			}
		})
	}
	image := officialPackageAdapter(t, "atlascloud-image.yingce-plugin", "atlascloud-image")
	state, err := image.ParsePoll(context.Background(), PollContext{TaskID: "t1"}, []byte(`{"code":200,"data":{"id":"t1","outputs":["https://cdn.example/out.png"],"status":"completed","error":""}}`))
	if err != nil || state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Images) != 1 || state.Result.Images[0].URL != "https://cdn.example/out.png" {
		t.Fatalf("image state = %#v, err=%v", state, err)
	}
}
