package protocol

import (
	"context"
	"encoding/json"
	"testing"
)

func TestNewAPIChannel1PrefersGatewayContentURL(t *testing.T) {
	adapter := officialPackageAdapter(t, "newapi-media-task-v1.yingce-plugin", "newapi-channel-1")
	const gateway = "https://gateway.example/v1/videos/video-1/content"
	const cdn = "https://cdn.example/video.mp4?private-signature=fixture"
	for _, tc := range []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{"root_content_url", map[string]any{"id": "video-1", "status": "completed", "content_url": gateway, "video_url": cdn, "result_url": cdn, "download_url": cdn, "files": []any{map[string]any{"url": cdn}}}, gateway},
		{"camel_content_url", map[string]any{"id": "video-1", "status": "completed", "contentUrl": gateway, "video_url": cdn}, gateway},
		{"nested_content_url", map[string]any{"status": "completed", "data": map[string]any{"content_url": gateway}, "video_url": cdn}, gateway},
		{"nested_camel_content_url", map[string]any{"status": "completed", "data": map[string]any{"contentUrl": gateway}, "video_url": cdn}, gateway},
		{"empty_content_preserves_video", map[string]any{"status": "completed", "content_url": "", "video_url": cdn}, cdn},
		{"old_video_only", map[string]any{"status": "completed", "video_url": cdn}, cdn},
		{"old_nested_video", map[string]any{"status": "completed", "data": map[string]any{"video_url": cdn}}, cdn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			created, err := adapter.ParseCreate(context.Background(), raw)
			if err != nil {
				t.Fatal(err)
			}
			polled, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "video-1"}, raw)
			if err != nil {
				t.Fatal(err)
			}
			for _, result := range []*Result{created.Result, polled.Result} {
				if result == nil || len(result.Videos) != 1 || result.Videos[0].URL != tc.want || !result.Videos[0].Ephemeral {
					t.Fatalf("unexpected video result: %+v", result)
				}
			}
		})
	}
	failed, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "video-1"}, []byte(`{"status":"failed","error":{"code":"VIDEO_INPUT_REJECTED","message":"invalid video"},"content_url":"https://gateway.example/v1/videos/video-1/content"}`))
	if err == nil && failed.Status != StatusFailed {
		t.Fatalf("content URL hid upstream failure: %+v", failed)
	}
}
