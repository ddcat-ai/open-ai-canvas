package protocol

import (
	"context"
	"testing"
)

func TestYoukouWan3VideoContract(t *testing.T) {
	adapter := officialPackageAdapter(t, "youkou-wan3-video.yingce-plugin", "youkou-wan3-video")
	if len(adapter.Metadata().Categories) != 1 || adapter.Metadata().Categories[0] != CapabilityVideo {
		t.Fatalf("capabilities = %#v", adapter.Metadata().Categories)
	}

	image := MediaReference{
		ID:       "image-1",
		Kind:     "image",
		Name:     "reference.png",
		MIMEType: "image/png",
		DataURL:  "data:image/png;base64,iVBORw0KGgo=",
	}
	uploader, ok := adapter.(MediaUploadAdapter)
	if !ok {
		t.Fatal("adapter does not expose media upload")
	}
	upload, err := uploader.BuildUpload(context.Background(), RequestContext{
		BaseURL: "https://api.youkou.cc/v1",
		Request: GenerationRequest{Capability: CapabilityVideo, Model: "阿里云 Wan 3.0"},
	}, image)
	if err != nil {
		t.Fatal(err)
	}
	if upload.Method != "POST" || upload.Path != "/media/uploads" || upload.ContentType != "multipart/form-data" || len(upload.Files) != 1 {
		t.Fatalf("upload spec = %#v", upload)
	}
	mediaID, err := uploader.ParseUpload(context.Background(), []byte(`{"media_id":"med_0123456789abcdef0123456789abcdef"}`))
	if err != nil || mediaID != "med_0123456789abcdef0123456789abcdef" {
		t.Fatalf("uploaded media id = %q err = %v", mediaID, err)
	}

	image.Metadata = map[string]any{MediaUploadIDKey: mediaID}
	video := MediaReference{
		ID:       "video-1",
		Kind:     "video",
		Name:     "reference.mp4",
		MIMEType: "video/mp4",
		URL:      "https://example.test/reference.mp4",
		Metadata: map[string]any{MediaUploadIDKey: mediaID},
	}
	audio := MediaReference{
		ID:       "audio-1",
		Kind:     "audio",
		Name:     "reference.mp3",
		MIMEType: "audio/mpeg",
		URL:      "https://example.test/reference.mp3",
		Metadata: map[string]any{MediaUploadIDKey: mediaID},
	}
	request := GenerationRequest{
		Capability:  CapabilityVideo,
		Model:       "阿里云 Wan 3.0",
		Prompt:      "测试视频",
		Images:      []MediaReference{image},
		Videos:      []MediaReference{video},
		Audios:      []MediaReference{audio},
		Duration:    8,
		Resolution:  "720P",
		AspectRatio: "16:9",
		Extra:       map[string]any{"idempotencyKey": "youkou-task-key-1"},
	}
	create, err := adapter.BuildCreate(context.Background(), RequestContext{
		BaseURL: "https://api.youkou.cc/v1",
		Request: request,
	})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/videos" || create.Headers["Idempotency-Key"] != "youkou-task-key-1" {
		t.Fatalf("create spec = %#v", create)
	}
	body, ok := create.Body.(map[string]any)
	if !ok {
		t.Fatalf("create body = %#v", create.Body)
	}
	if body["model"] != "阿里云 Wan 3.0" || body["prompt"] != "测试视频" || body["seconds"] != 8 || body["resolution"] != "720P" || body["aspect_ratio"] != "16:9" {
		t.Fatalf("create body = %#v", body)
	}
	assertYoukouMediaIDs(t, body["input_images"], mediaID)
	assertYoukouMediaIDs(t, body["input_videos"], mediaID)
	assertYoukouMediaIDs(t, body["input_audios"], mediaID)

	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"123","status":"queued"}`))
	if err != nil || created.TaskID != "123" || created.Status != StatusPending {
		t.Fatalf("created = %#v err = %v", created, err)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{BaseURL: "https://api.youkou.cc/v1", TaskID: "123"})
	if err != nil || poll.Method != "GET" || poll.Path != "/tasks/123" {
		t.Fatalf("poll = %#v err = %v", poll, err)
	}
	polled, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: "123"}, []byte(`{"id":"123","status":"completed","content_url":"/v1/tasks/123/content"}`))
	if err != nil || polled.Status != StatusSucceeded || polled.TaskID != "123" {
		t.Fatalf("polled = %#v err = %v", polled, err)
	}
	resultAdapter, ok := adapter.(ResultAdapter)
	if !ok || !adapter.(ResultCapability).ResultAvailable() {
		t.Fatal("adapter does not expose result download")
	}
	result, err := resultAdapter.BuildResult(context.Background(), PollContext{BaseURL: "https://api.youkou.cc/v1", TaskID: "123"})
	if err != nil || result.Method != "GET" || result.Path != "/tasks/123/content" {
		t.Fatalf("result = %#v err = %v", result, err)
	}
}

func assertYoukouMediaIDs(t *testing.T, value any, want string) {
	t.Helper()
	items, ok := value.([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("media array = %#v", value)
	}
	item, ok := items[0].(map[string]any)
	if !ok || item["media_id"] != want {
		t.Fatalf("media item = %#v", items[0])
	}
}
