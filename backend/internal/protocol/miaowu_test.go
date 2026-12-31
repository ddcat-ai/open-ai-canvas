package protocol

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	miaowuPackage       = "miaowu.yingce-plugin"
	miaowuImageProvider = "miaowu-images"
	miaowuVideoProvider = "miaowu-videos"
)

func TestMiaowuPackageIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", miaowuPackage))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Metadata.ID != "miaowu" || len(pkg.Manifest.Contributes.Providers) != 2 {
		t.Fatalf("manifest = %#v, providers = %d", pkg.Manifest.Metadata, len(pkg.Manifest.Contributes.Providers))
	}
	expected := []struct {
		id         string
		capability Capability
	}{
		{miaowuImageProvider, CapabilityImage},
		{miaowuVideoProvider, CapabilityVideo},
	}
	for i, want := range expected {
		provider := pkg.Manifest.Contributes.Providers[i]
		if provider.ID != want.id || provider.BaseURL != "https://api.miaowuai.store" || provider.Auth.Type != "bearer" || provider.Auth.Field != "apiKey" {
			t.Fatalf("provider[%d] = %#v", i, provider)
		}
		if len(provider.Capabilities) != 1 || provider.Capabilities[0] != want.capability {
			t.Fatalf("provider[%d] capabilities = %#v, want [%s]", i, provider.Capabilities, want.capability)
		}
		if !provider.RequiresPublicMediaURLs {
			t.Fatalf("%s must declare requiresPublicMediaUrls=true", want.id)
		}
	}
	docs := pkg.Manifest.Metadata.Documentation
	for _, needle := range []string{
		"https://api.miaowuai.store/pricing",
		"/v1/images",
		"/v1/videos",
		"requiresPublicMediaUrls",
	} {
		if !strings.Contains(docs, needle) {
			t.Fatalf("documentation missing expected reference %q", needle)
		}
	}
}

func TestMiaowuImagesRequestValidationAndParsing(t *testing.T) {
	adapter := officialPackageAdapter(t, miaowuPackage, miaowuImageProvider)

	create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "GPT Image 2.6 Flare",
		Prompt:      "清晨阳光洒在窗台上的橘猫",
		AspectRatio: "16:9",
		Resolution:  "1080p",
		Images: []MediaReference{
			{URL: "https://cdn.example/ref-2.png", Role: "reference", Order: 2},
			{URL: "https://cdn.example/ref-1.png", Role: "reference", Order: 1},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != http.MethodPost || create.Path != "/v1/images" || create.ContentType != "application/json" {
		t.Fatalf("create = %#v", create)
	}
	body := manifestTestBody(t, create)
	if body["model"] != "GPT Image 2.6 Flare" || body["prompt"] != "清晨阳光洒在窗台上的橘猫" || body["ratio"] != "16:9" || body["resolution"] != "1080p" {
		t.Fatalf("body = %#v", body)
	}
	wantURLs := []any{"https://cdn.example/ref-1.png", "https://cdn.example/ref-2.png"}
	if !reflect.DeepEqual(body["image_urls"], wantURLs) {
		t.Fatalf("image_urls = %#v, want %#v", body["image_urls"], wantURLs)
	}

	minimal, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "nano-banana-3",
		Prompt: "a minimalist desk",
	}})
	if err != nil {
		t.Fatal(err)
	}
	minimalBody := manifestTestBody(t, minimal)
	for _, omitted := range []string{"ratio", "resolution", "image_urls"} {
		if _, exists := minimalBody[omitted]; exists {
			t.Fatalf("expected %q to be omitted from minimal body: %#v", omitted, minimalBody)
		}
	}

	poll, err := adapter.BuildPoll(t.Context(), PollContext{TaskID: "img_001"})
	if err != nil || poll.Method != http.MethodGet || poll.Path != "/v1/images/img_001" {
		t.Fatalf("poll = %#v, err=%v", poll, err)
	}
	resultAdapter, ok := adapter.(ResultAdapter)
	if !ok {
		t.Fatalf("expected %s adapter to implement ResultAdapter", miaowuImageProvider)
	}
	resultReq, err := resultAdapter.BuildResult(t.Context(), PollContext{TaskID: "img_001"})
	if err != nil || resultReq.Method != http.MethodGet || resultReq.Path != "/v1/images/img_001/content" || resultReq.Auth.Type != "bearer" {
		t.Fatalf("result = %#v, err=%v", resultReq, err)
	}

	created, err := adapter.ParseCreate(t.Context(), []byte(`{"id":"img_001","object":"image","model":"nano-banana-3","status":"queued"}`))
	if err != nil || created.TaskID != "img_001" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err=%v", created, err)
	}
	completed, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: "img_001"}, []byte(`{"id":"img_001","status":"completed","url":"https://cdn.example/out.png"}`))
	if err != nil || completed.Status != StatusSucceeded || completed.Result == nil || len(completed.Result.Images) != 1 || completed.Result.Images[0].URL != "https://cdn.example/out.png" || !completed.Result.Images[0].Ephemeral {
		t.Fatalf("completed = %#v, err=%v", completed, err)
	}
	failed, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: "img_001"}, []byte(`{"id":"img_001","status":"failed","error":{"code":"invalid_request","message":"unsupported ratio"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "unsupported ratio" {
		t.Fatalf("failed = %#v, err=%v", failed, err)
	}

	// Validations: blank prompt, mask role, and 15-image boundary.
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "nano-banana-3", Prompt: "   "}}); err == nil || !strings.Contains(err.Error(), "提示词不能为空") {
		t.Fatalf("blank prompt error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "nano-banana-3",
		Prompt: "edit",
		Images: []MediaReference{{URL: "https://cdn.example/mask.png", Role: "mask"}},
	}}); err == nil || !strings.Contains(err.Error(), "不支持蒙版") {
		t.Fatalf("mask error = %v", err)
	}
	refs15 := make([]MediaReference, 15)
	for i := range refs15 {
		refs15[i] = MediaReference{URL: "https://cdn.example/ref.png", Order: i + 1}
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "gpt-image-2.6-flare-xhigh", Prompt: "blend", Images: refs15}}); err != nil {
		t.Fatalf("15 images should be accepted: %v", err)
	}
	refs16 := append(refs15, MediaReference{URL: "https://cdn.example/ref16.png", Order: 16})
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "gpt-image-2.6-flare-xhigh", Prompt: "blend", Images: refs16}}); err == nil || !strings.Contains(err.Error(), "最多支持 15 张") {
		t.Fatalf("16 images error = %v", err)
	}
}

func TestMiaowuVideosRequestValidationAndParsing(t *testing.T) {
	adapter := officialPackageAdapter(t, miaowuPackage, miaowuVideoProvider)

	create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.6-deal",
		Prompt:      "参考图1中的主角在雨夜街头转身",
		Duration:    10,
		AspectRatio: "16:9",
		Resolution:  "720p",
		Images: []MediaReference{
			{URL: "https://cdn.example/img-2.png", Order: 2},
			{URL: "https://cdn.example/img-1.png", Order: 1},
		},
		Videos: []MediaReference{
			{URL: "https://cdn.example/vid-1.mp4", Order: 1},
		},
		Audios: []MediaReference{
			{URL: "https://cdn.example/aud-1.mp3", Order: 1},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != http.MethodPost || create.Path != "/v1/videos" || create.ContentType != "application/json" {
		t.Fatalf("create = %#v", create)
	}
	body := manifestTestBody(t, create)
	if body["model"] != "seedance-2.6-deal" || body["seconds"] != float64(10) || body["ratio"] != "16:9" || body["resolution"] != "720p" {
		t.Fatalf("body = %#v", body)
	}
	if !reflect.DeepEqual(body["image_urls"], []any{"https://cdn.example/img-1.png", "https://cdn.example/img-2.png"}) {
		t.Fatalf("image_urls = %#v", body["image_urls"])
	}
	if !reflect.DeepEqual(body["video_urls"], []any{"https://cdn.example/vid-1.mp4"}) {
		t.Fatalf("video_urls = %#v", body["video_urls"])
	}
	if !reflect.DeepEqual(body["audio_urls"], []any{"https://cdn.example/aud-1.mp3"}) {
		t.Fatalf("audio_urls = %#v", body["audio_urls"])
	}

	poll, err := adapter.BuildPoll(t.Context(), PollContext{TaskID: "vid_001"})
	if err != nil || poll.Method != http.MethodGet || poll.Path != "/v1/videos/vid_001" {
		t.Fatalf("poll = %#v, err=%v", poll, err)
	}
	resultAdapter, ok := adapter.(ResultAdapter)
	if !ok {
		t.Fatalf("expected %s adapter to implement ResultAdapter", miaowuVideoProvider)
	}
	resultReq, err := resultAdapter.BuildResult(t.Context(), PollContext{TaskID: "vid_001"})
	if err != nil || resultReq.Method != http.MethodGet || resultReq.Path != "/v1/videos/vid_001/content" || resultReq.Auth.Type != "bearer" {
		t.Fatalf("result = %#v, err=%v", resultReq, err)
	}

	created, err := adapter.ParseCreate(t.Context(), []byte(`{"id":"vid_001","object":"video","model":"seedance-2.6-deal","status":"queued"}`))
	if err != nil || created.TaskID != "vid_001" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err=%v", created, err)
	}
	completed, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: "vid_001"}, []byte(`{"id":"vid_001","status":"completed","url":"https://cdn.example/out.mp4"}`))
	if err != nil || completed.Status != StatusSucceeded || completed.Result == nil || len(completed.Result.Videos) != 1 || completed.Result.Videos[0].URL != "https://cdn.example/out.mp4" || !completed.Result.Videos[0].Ephemeral {
		t.Fatalf("completed = %#v, err=%v", completed, err)
	}
	failed, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: "vid_001"}, []byte(`{"id":"vid_001","status":"failed","error":{"code":"moderation_blocked","message":"prompt blocked"}}`))
	if err != nil || failed.Status != StatusFailed || failed.Message != "prompt blocked" {
		t.Fatalf("failed = %#v, err=%v", failed, err)
	}

	// Duration and reference count boundaries.
	for _, seconds := range []int{0, 2, 45} {
		if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "happywan-gz", Prompt: "pan", Duration: seconds}}); err != nil {
			t.Fatalf("duration %d should be accepted: %v", seconds, err)
		}
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "happywan-gz", Prompt: "pan", Duration: 1}}); err == nil || !strings.Contains(err.Error(), "不能少于 2 秒") {
		t.Fatalf("duration 1 error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{Model: "happywan-gz", Prompt: "pan", Duration: 46}}); err == nil || !strings.Contains(err.Error(), "不能超过 45 秒") {
		t.Fatalf("duration 46 error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "seedance-2.6-deal",
		Prompt: "pan",
		Images: []MediaReference{{URL: "https://cdn.example/mask.png", Role: "mask"}},
	}}); err == nil || !strings.Contains(err.Error(), "不支持蒙版") {
		t.Fatalf("mask error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "happywan-gz",
		Prompt: "pan",
		Images: make([]MediaReference, 51),
	}}); err == nil || !strings.Contains(err.Error(), "最多支持 50 张参考图") {
		t.Fatalf("51 images error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "happywan-gz",
		Prompt: "pan",
		Videos: make([]MediaReference, 11),
	}}); err == nil || !strings.Contains(err.Error(), "最多支持 10 段参考视频") {
		t.Fatalf("11 videos error = %v", err)
	}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "happywan-gz",
		Prompt: "pan",
		Audios: make([]MediaReference, 11),
	}}); err == nil || !strings.Contains(err.Error(), "最多支持 10 段参考音频") {
		t.Fatalf("11 audios error = %v", err)
	}
}

func TestMiaowuMockHTTPCreatePollAndContentFallback(t *testing.T) {
	pollCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-miaowu-key" {
			http.Error(w, `{"error":{"code":"invalid_api_key","message":"unauthorized"}}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode create body: %v", err)
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			if payload["model"] != "seedance-2.6-flash-deal" || payload["seconds"] != float64(5) {
				t.Errorf("unexpected payload = %#v", payload)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mw_vid_42","object":"video","model":"seedance-2.6-flash-deal","status":"queued","progress":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/mw_vid_42":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			if pollCalls == 1 {
				_, _ = w.Write([]byte(`{"id":"mw_vid_42","status":"processing","progress":50}`))
				return
			}
			// Simulate completed poll response without direct url to verify /content fallback request.
			_, _ = w.Write([]byte(`{"id":"mw_vid_42","status":"completed","progress":100}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/mw_vid_42/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("fake-mp4-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := officialPackageAdapter(t, miaowuPackage, miaowuVideoProvider)
	execReq := func(spec RequestSpec) ([]byte, error) {
		var bodyReader io.Reader
		if spec.Body != nil {
			encoded, err := json.Marshal(spec.Body)
			if err != nil {
				return nil, err
			}
			bodyReader = strings.NewReader(string(encoded))
		}
		req, err := http.NewRequestWithContext(context.Background(), spec.Method, server.URL+spec.Path, bodyReader)
		if err != nil {
			return nil, err
		}
		if spec.ContentType != "" {
			req.Header.Set("Content-Type", spec.ContentType)
		}
		req.Header.Set("Authorization", "Bearer test-miaowu-key")
		resp, err := server.Client().Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(resp.Body)
	}

	createSpec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.6-flash-deal",
		Prompt:      "a calm ocean wave",
		Duration:    5,
		AspectRatio: "16:9",
		Resolution:  "720p",
	}})
	if err != nil {
		t.Fatal(err)
	}
	createRaw, err := execReq(createSpec)
	if err != nil {
		t.Fatal(err)
	}
	created, err := adapter.ParseCreate(t.Context(), createRaw)
	if err != nil || created.TaskID != "mw_vid_42" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err=%v", created, err)
	}

	pollSpec, err := adapter.BuildPoll(t.Context(), PollContext{TaskID: created.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	poll1Raw, err := execReq(pollSpec)
	if err != nil {
		t.Fatal(err)
	}
	state1, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, poll1Raw)
	if err != nil || state1.Status != StatusProcessing {
		t.Fatalf("state1 = %#v, err=%v", state1, err)
	}

	poll2Raw, err := execReq(pollSpec)
	if err != nil {
		t.Fatal(err)
	}
	state2, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, poll2Raw)
	if err != nil || state2.Status != StatusSucceeded {
		t.Fatalf("state2 = %#v, err=%v", state2, err)
	}

	resultAdapter, ok := adapter.(ResultAdapter)
	if !ok {
		t.Fatalf("expected %s adapter to implement ResultAdapter", miaowuVideoProvider)
	}
	resultSpec, err := resultAdapter.BuildResult(t.Context(), PollContext{TaskID: created.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	contentBytes, err := execReq(resultSpec)
	if err != nil || string(contentBytes) != "fake-mp4-bytes" {
		t.Fatalf("content = %q, err=%v", string(contentBytes), err)
	}
}
