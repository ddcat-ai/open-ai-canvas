package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	modelHubPackage       = "modelhub.yingce-plugin"
	modelHubVideoProvider = "modelhub-video"
	modelHubImageProvider = "modelhub-image"
)

func TestModelHubPackageIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", modelHubPackage))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Metadata.ID != "modelhub" || len(pkg.Manifest.Contributes.Providers) != 2 {
		t.Fatalf("manifest = %#v, providers = %d", pkg.Manifest.Metadata, len(pkg.Manifest.Contributes.Providers))
	}
	expectedProviders := []struct {
		id         string
		capability Capability
	}{
		{modelHubVideoProvider, CapabilityVideo},
		{modelHubImageProvider, CapabilityImage},
	}
	for i, want := range expectedProviders {
		provider := pkg.Manifest.Contributes.Providers[i]
		if provider.ID != want.id || provider.BaseURL != "https://modelhub.cc" || provider.Auth.Type != "bearer" || provider.Auth.Field != "apiKey" {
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
		"https://modelhub.cc/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin",
		"https://modelhub.cc/en/quick-start?utm_source=open_ai_canvas&utm_medium=oss_plugin",
		"GET https://modelhub.cc/v1/models",
		"GET https://modelhub.cc/api/pricing",
	} {
		if !strings.Contains(docs, needle) {
			t.Fatalf("documentation missing expected reference %q", needle)
		}
	}
}

func TestModelHubVideoTextToVideoAndSeedanceModels(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)
	for _, model := range []string{
		"seedance-2.6",
		"seedance-2.6-flash",
		"seedance-2.5",
		"seedance-2.5-flash",
		"seedance-2.0",
		"seedance-2.0-fast",
		"seedance-2.0-mini",
		"happywan",
		"happywan-prime",
	} {
		create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
			Model:         model,
			Prompt:        "清晨阳光穿过薄雾森林，镜头缓慢推进",
			AspectRatio:   "16:9",
			Resolution:    "720P",
			Duration:      5,
			GenerateAudio: true,
		}})
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		if create.Method != http.MethodPost || create.Path != "/v1/videos/generations" || create.ContentType != "application/json" {
			t.Fatalf("%s create = %#v", model, create)
		}
		body := manifestTestBody(t, create)
		if body["model"] != model || body["functionMode"] != "omni_reference" || body["ratio"] != "16:9" || body["resolution"] != "720p" || body["duration"] != float64(5) || body["generate_audio"] != true {
			t.Fatalf("%s body = %#v", model, body)
		}
		if _, leaked := body["image_file_1"]; leaked {
			t.Fatalf("%s unexpectedly leaked image_file_1: %#v", model, body)
		}
	}

	// adaptive ratio must be omitted because ModelHub only accepts explicit ratios.
	create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.6",
		Prompt:      "海边灯塔延时摄影",
		AspectRatio: "adaptive",
		Resolution:  "1080p",
		Duration:    8,
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if _, present := body["ratio"]; present {
		t.Fatalf("adaptive ratio should be omitted: %#v", body)
	}
}

func TestModelHubVideoFirstLastFramesAndKling(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)

	// Out-of-order first_frame/last_frame must always map first_frame -> image_file_1, last_frame -> image_file_2.
	create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.6",
		Prompt:      "角色从窗边转身走向客厅",
		AspectRatio: "16:9",
		Resolution:  "1080p",
		Duration:    6,
		Images: []MediaReference{
			{URL: "https://cdn.example.com/last.png", Role: "last_frame", Order: 1},
			{URL: "https://cdn.example.com/first.png", Role: "first_frame", Order: 2},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if body["functionMode"] != "first_last_frames" {
		t.Fatalf("functionMode = %v, want first_last_frames", body["functionMode"])
	}
	if body["image_file_1"] != "https://cdn.example.com/first.png" || body["image_file_2"] != "https://cdn.example.com/last.png" {
		t.Fatalf("frames = %v, %v", body["image_file_1"], body["image_file_2"])
	}
	if _, leaked := body["image_file_3"]; leaked {
		t.Fatalf("unexpected image_file_3: %#v", body)
	}

	// kling-4.5-preview defaults to first_last_frames even for text-to-video or untagged images.
	klingCreate, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "kling-4.5-preview",
		Prompt:      "纸船顺着溪流漂远",
		AspectRatio: "16:9",
		Resolution:  "1080p",
		Duration:    5,
		Images: []MediaReference{
			{URL: "https://cdn.example.com/a.png", Order: 1},
			{URL: "https://cdn.example.com/b.png", Order: 2},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	klingBody := manifestTestBody(t, klingCreate)
	if klingBody["functionMode"] != "first_last_frames" || klingBody["image_file_1"] != "https://cdn.example.com/a.png" || klingBody["image_file_2"] != "https://cdn.example.com/b.png" {
		t.Fatalf("kling body = %#v", klingBody)
	}
}

func TestModelHubVideoOmniReferenceMultiModal(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)
	create, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.5",
		Prompt:      "保持 @image_file_1 角色外观，复刻 @video_file_1 运镜，配合 @audio_file_1 节奏",
		AspectRatio: "9:16",
		Resolution:  "720p",
		Duration:    8,
		Images: []MediaReference{
			{URL: "https://cdn.example.com/img2.png", Role: "reference_image", Order: 2},
			{URL: "https://cdn.example.com/img1.png", Role: "reference_image", Order: 1},
		},
		Videos: []MediaReference{
			{URL: "https://cdn.example.com/motion.mp4", Role: "reference_video", Order: 1},
		},
		Audios: []MediaReference{
			{URL: "https://cdn.example.com/bgm.mp3", Role: "reference_audio", Order: 1},
		},
		GenerateAudio: true,
		ProviderOptions: map[string]map[string]any{
			modelHubVideoProvider: {
				"body": map[string]any{"seed": 42},
			},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if body["functionMode"] != "omni_reference" {
		t.Fatalf("functionMode = %v, want omni_reference", body["functionMode"])
	}
	if body["image_file_1"] != "https://cdn.example.com/img1.png" || body["image_file_2"] != "https://cdn.example.com/img2.png" {
		t.Fatalf("images = %v, %v", body["image_file_1"], body["image_file_2"])
	}
	if body["video_file_1"] != "https://cdn.example.com/motion.mp4" || body["audio_file_1"] != "https://cdn.example.com/bgm.mp3" {
		t.Fatalf("video/audio = %v, %v", body["video_file_1"], body["audio_file_1"])
	}
	if body["seed"] != float64(42) {
		t.Fatalf("providerOptions body merge failed: %#v", body)
	}
	if _, leaked := body["image_file_3"]; leaked {
		t.Fatalf("unexpected image_file_3: %#v", body)
	}
	if _, leaked := body["video_file_2"]; leaked {
		t.Fatalf("unexpected video_file_2: %#v", body)
	}
}

func TestModelHubVideoValidations(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)
	tooManyImages := make([]MediaReference, 31)
	for i := range tooManyImages {
		tooManyImages[i] = MediaReference{URL: "https://cdn.example.com/i.png", Role: "reference_image", Order: i + 1}
	}
	tooManyVideos := make([]MediaReference, 11)
	for i := range tooManyVideos {
		tooManyVideos[i] = MediaReference{URL: "https://cdn.example.com/v.mp4", Role: "reference_video", Order: i + 1}
	}
	tooManyAudios := make([]MediaReference, 11)
	for i := range tooManyAudios {
		tooManyAudios[i] = MediaReference{URL: "https://cdn.example.com/a.mp3", Role: "reference_audio", Order: i + 1}
	}

	cases := []struct {
		name    string
		request GenerationRequest
		want    string
	}{
		{
			name:    "empty model",
			request: GenerationRequest{Prompt: "hello"},
			want:    "模型 ID",
		},
		{
			name:    "empty prompt",
			request: GenerationRequest{Model: "seedance-2.6"},
			want:    "提示词",
		},
		{
			name: "mask image rejected",
			request: GenerationRequest{
				Model:  "seedance-2.6",
				Prompt: "hello",
				Images: []MediaReference{{URL: "https://cdn.example.com/m.png", Role: "mask"}},
			},
			want: "蒙版",
		},
		{
			name: "invalid functionMode",
			request: GenerationRequest{
				Model:           "seedance-2.6",
				Prompt:          "hello",
				ProviderOptions: map[string]map[string]any{modelHubVideoProvider: {"functionMode": "unknown_mode"}},
			},
			want: "functionMode",
		},
		{
			name: "kling rejects omni_reference",
			request: GenerationRequest{
				Model:           "kling-4.5-preview",
				Prompt:          "hello",
				ProviderOptions: map[string]map[string]any{modelHubVideoProvider: {"functionMode": "omni_reference"}},
			},
			want: "kling-4.5-preview",
		},
		{
			name: "last_frame without first_frame",
			request: GenerationRequest{
				Model:  "seedance-2.6",
				Prompt: "hello",
				Images: []MediaReference{{URL: "https://cdn.example.com/last.png", Role: "last_frame"}},
			},
			want: "必须同时提供首帧",
		},
		{
			name: "first_last_frames rejects more than 2 images",
			request: GenerationRequest{
				Model:  "kling-4.5-preview",
				Prompt: "hello",
				Images: []MediaReference{
					{URL: "https://cdn.example.com/1.png", Order: 1},
					{URL: "https://cdn.example.com/2.png", Order: 2},
					{URL: "https://cdn.example.com/3.png", Order: 3},
				},
			},
			want: "最多支持 2 张图片",
		},
		{
			name: "first_last_frames rejects reference video",
			request: GenerationRequest{
				Model:           "seedance-2.6",
				Prompt:          "hello",
				Videos:          []MediaReference{{URL: "https://cdn.example.com/v.mp4", Role: "reference_video"}},
				ProviderOptions: map[string]map[string]any{modelHubVideoProvider: {"functionMode": "first_last_frames"}},
			},
			want: "不支持参考视频或参考音频",
		},
		{
			name:    "too many images",
			request: GenerationRequest{Model: "seedance-2.6", Prompt: "hello", Images: tooManyImages},
			want:    "30 张",
		},
		{
			name:    "too many videos",
			request: GenerationRequest{Model: "seedance-2.6", Prompt: "hello", Videos: tooManyVideos},
			want:    "10 段参考视频",
		},
		{
			name:    "too many audios",
			request: GenerationRequest{Model: "seedance-2.6", Prompt: "hello", Audios: tooManyAudios},
			want:    "10 段参考音频",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: tc.request}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestModelHubVideoLifecycleAndStatuses(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)

	created, err := adapter.ParseCreate(t.Context(), []byte(`{"task_id":"vid_task_8f9a2b3c","status":"submitted"}`))
	if err != nil || created.TaskID != "vid_task_8f9a2b3c" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err = %v", created, err)
	}

	pollReq, err := adapter.BuildPoll(t.Context(), PollContext{TaskID: created.TaskID})
	if err != nil || pollReq.Method != http.MethodGet || pollReq.Path != "/v1/videos/tasks/vid_task_8f9a2b3c" {
		t.Fatalf("pollReq = %#v, err = %v", pollReq, err)
	}

	statusCases := []struct {
		raw  string
		want Status
	}{
		{"not_start", StatusPending},
		{"submitted", StatusPending},
		{"queued", StatusPending},
		{"in_queue", StatusPending},
		{"pending", StatusPending},
		{"processing", StatusProcessing},
		{"running", StatusProcessing},
		{"in_progress", StatusProcessing},
		{"cancelled", StatusCancelled},
		{"failed", StatusFailed},
		{"blocked", StatusFailed},
	}
	for _, tc := range statusCases {
		payload := `{"task_id":"vid_task_8f9a2b3c","status":"` + tc.raw + `","result":{"url":"https://cdn.example.com/premature.mp4"}}`
		state, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, []byte(payload))
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if state.Status != tc.want {
			t.Fatalf("%s status = %q, want %q", tc.raw, state.Status, tc.want)
		}
		if state.Result != nil && len(state.Result.Videos) > 0 {
			t.Fatalf("%s should not expose video url before completion: %#v", tc.raw, state.Result)
		}
	}

	for _, doneStatus := range []string{"completed", "success"} {
		videoURL := "https://storage.googleapis.com/modelhub-output/clip.mp4"
		state, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, []byte(`{"task_id":"vid_task_8f9a2b3c","status":"`+doneStatus+`","result":{"url":"`+videoURL+`"}}`))
		if err != nil {
			t.Fatalf("%s: %v", doneStatus, err)
		}
		if state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 || state.Result.Videos[0].URL != videoURL || !state.Result.Videos[0].Ephemeral {
			t.Fatalf("%s state = %#v", doneStatus, state)
		}
	}

	blocked, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: created.TaskID}, []byte(`{"task_id":"vid_task_8f9a2b3c","status":"blocked","error":{"code":"content_policy","message":"内容审核未通过，积分已自动退还"}}`))
	if err != nil || blocked.Status != StatusFailed || !strings.Contains(blocked.Message, "内容审核未通过") {
		t.Fatalf("blocked = %#v, err = %v", blocked, err)
	}
}

func TestModelHubVideoMockHTTPFlow(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubVideoProvider)
	const testKey = "pk_test_mock_key_not_real"
	const expectedVideo = "https://cdn.example.com/generated/seedance-2.6.mp4"
	pollCount := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"seedance-2.6","media_type":"video"},{"id":"seedance-2.6-flash","media_type":"video"},{"id":"seedance-2.5","media_type":"video"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos/generations":
			if r.Header.Get("Authorization") != "Bearer "+testKey {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"-2010","message":"unauthorized"}}`))
				return
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode create body: %v", err)
			}
			if payload["model"] != "seedance-2.6-flash" || payload["image_file_1"] != "https://cdn.example.com/ref.jpg" {
				t.Errorf("unexpected create payload: %#v", payload)
			}
			_, _ = w.Write([]byte(`{"task_id":"vid_mock_123","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/tasks/vid_mock_123":
			if r.Header.Get("Authorization") != "Bearer "+testKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			pollCount++
			if pollCount == 1 {
				_, _ = w.Write([]byte(`{"task_id":"vid_mock_123","status":"processing","progress":45}`))
				return
			}
			_, _ = w.Write([]byte(`{"task_id":"vid_mock_123","status":"completed","result":{"url":"` + expectedVideo + `"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	// 1. Public unauthenticated /v1/models discovery.
	modelsResp, err := http.Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer modelsResp.Body.Close()
	if modelsResp.StatusCode != http.StatusOK {
		t.Fatalf("/v1/models status = %d", modelsResp.StatusCode)
	}

	// 2. Build & send create request.
	createSpec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Model:       "seedance-2.6-flash",
		Prompt:      "角色 @image_file_1 在雨夜街头撑伞前行",
		AspectRatio: "16:9",
		Resolution:  "720p",
		Duration:    4,
		Images:      []MediaReference{{URL: "https://cdn.example.com/ref.jpg", Role: "reference_image", Order: 1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	rawBody, err := json.Marshal(createSpec.Body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(createSpec.Method, server.URL+createSpec.Path, bytes.NewReader(rawBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testKey)
	req.Header.Set("Content-Type", createSpec.ContentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	createRespBody, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("create http = %d, err = %v", resp.StatusCode, err)
	}
	created, err := adapter.ParseCreate(context.Background(), createRespBody)
	if err != nil || created.TaskID != "vid_mock_123" || created.Status != StatusPending {
		t.Fatalf("created = %#v, err = %v", created, err)
	}

	// 3. Poll processing -> completed.
	pollSpec, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	var finalState PollResult
	for attempt := 0; attempt < 2; attempt++ {
		pReq, err := http.NewRequest(pollSpec.Method, server.URL+pollSpec.Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		pReq.Header.Set("Authorization", "Bearer "+testKey)
		pResp, err := http.DefaultClient.Do(pReq)
		if err != nil {
			t.Fatal(err)
		}
		pBody, err := io.ReadAll(pResp.Body)
		pResp.Body.Close()
		if err != nil || pResp.StatusCode != http.StatusOK {
			t.Fatalf("poll[%d] http = %d, err = %v", attempt, pResp.StatusCode, err)
		}
		finalState, err = adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, pBody)
		if err != nil {
			t.Fatal(err)
		}
		if attempt == 0 && finalState.Status != StatusProcessing {
			t.Fatalf("poll[0] status = %q, want processing", finalState.Status)
		}
	}
	if finalState.Status != StatusSucceeded || finalState.Result == nil || len(finalState.Result.Videos) != 1 || finalState.Result.Videos[0].URL != expectedVideo {
		t.Fatalf("finalState = %#v", finalState)
	}
}

func TestModelHubImageGenerationsAndCompositions(t *testing.T) {
	adapter := officialPackageAdapter(t, modelHubPackage, modelHubImageProvider)

	// Text-to-image on gpt-image-2.6-flare keeps quality and routes to /v1/images/generations.
	genSpec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "gpt-image-2.6-flare",
		Prompt:      "极简陶瓷花瓶置于木质桌面",
		AspectRatio: "1:1",
		Resolution:  "2K",
		Quality:     "HIGH",
		ImageCount:  2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if genSpec.Method != http.MethodPost || genSpec.Path != "/v1/images/generations" {
		t.Fatalf("genSpec = %#v", genSpec)
	}
	genBody := manifestTestBody(t, genSpec)
	if genBody["model"] != "gpt-image-2.6-flare" || genBody["ratio"] != "1:1" || genBody["resolution"] != "2k" || genBody["quality"] != "high" || genBody["image_count"] != float64(2) {
		t.Fatalf("genBody = %#v", genBody)
	}
	if _, hasImages := genBody["images"]; hasImages {
		t.Fatalf("text-to-image should not include images: %#v", genBody)
	}

	// seedream-5.5 and nano-banana-3 omit quality even if passed.
	for _, model := range []string{"seedream-5.5", "nano-banana-2", "nano-banana-3"} {
		spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
			Model:       model,
			Prompt:      "商业棚拍护肤瓶",
			AspectRatio: "3:4",
			Resolution:  "2K",
			Quality:     "high",
		}})
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		body := manifestTestBody(t, spec)
		if _, present := body["quality"]; present {
			t.Fatalf("%s should omit quality: %#v", model, body)
		}
	}

	// Reference images route to /v1/images/compositions with sorted images array.
	compSpec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:       "seedream-5.5",
		Prompt:      "将两张素材合成为海报",
		AspectRatio: "16:9",
		Resolution:  "2k",
		Images: []MediaReference{
			{URL: "https://cdn.example.com/b.png", Role: "reference_image", Order: 2},
			{URL: "https://cdn.example.com/a.png", Role: "reference_image", Order: 1},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if compSpec.Path != "/v1/images/compositions" {
		t.Fatalf("compSpec.Path = %q, want /v1/images/compositions", compSpec.Path)
	}
	compBody := manifestTestBody(t, compSpec)
	images, ok := compBody["images"].([]any)
	if !ok || len(images) != 2 || images[0] != "https://cdn.example.com/a.png" || images[1] != "https://cdn.example.com/b.png" {
		t.Fatalf("compBody.images = %#v", compBody["images"])
	}

	// Mask role must be rejected.
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: GenerationRequest{
		Model:  "gpt-image-2",
		Prompt: "edit",
		Images: []MediaReference{{URL: "https://cdn.example.com/mask.png", Role: "mask"}},
	}}); err == nil || !strings.Contains(err.Error(), "蒙版") {
		t.Fatalf("mask error = %v", err)
	}

	// Parse synchronous URL & error responses.
	parsed, err := adapter.ParseCreate(t.Context(), []byte(`{"data":[{"url":"https://cdn.example.com/out1.png"},{"url":"https://cdn.example.com/out2.png"}]}`))
	if err != nil || parsed.Status != StatusSucceeded || parsed.Result == nil || len(parsed.Result.Images) != 2 || !parsed.Result.Images[0].Ephemeral {
		t.Fatalf("parsed = %#v, err = %v", parsed, err)
	}
	failed, err := adapter.ParseCreate(t.Context(), []byte(`{"error":{"code":"invalid_request","message":"resolution not supported"}}`))
	if err != nil || failed.Status != StatusFailed || !strings.Contains(failed.Message, "resolution not supported") {
		t.Fatalf("failed = %#v, err = %v", failed, err)
	}
}
