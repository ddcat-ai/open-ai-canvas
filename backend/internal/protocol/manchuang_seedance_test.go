package protocol

import (
	"reflect"
	"testing"
)

const (
	manchuangFastModel = "seedance2.0-fast（db渠道）"
	manchuangMiniModel = "seedance2.0-mini（极速特价）"
)

func TestManchuangSeedanceTextRequests(t *testing.T) {
	adapter := officialPackageAdapter(t, "manchuang-seedance.yingce-plugin", "manchuang-seedance")
	if !adapter.Metadata().RequiresPublicMediaURLs {
		t.Fatal("expected public media URL transport")
	}
	for _, scenario := range []struct {
		request  GenerationRequest
		metadata map[string]any
	}{
		{GenerationRequest{Model: "seedance2.5-flash", Output: OutputOptions{Duration: 23, AspectRatio: "7:5", Resolution: "1440p"}}, map[string]any{"duration": float64(23), "ratio": "7:5", "resolution": "1440p"}},
		{GenerationRequest{Model: "partner/视频-vNext"}, map[string]any{}},
		{GenerationRequest{Model: manchuangFastModel, Duration: 9, AspectRatio: "2:1", Resolution: "480p"}, map[string]any{"duration": float64(9), "ratio": "2:1", "resolution": "480p"}},
	} {
		request := scenario.request
		request.Operation, request.Prompt = "text_to_video", "海边的旅人"
		spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
		if err != nil {
			t.Fatalf("%s: %v", request.Model, err)
		}
		if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" || spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" {
			t.Fatalf("unexpected create operation: %+v", spec)
		}
		want := map[string]any{"model": request.Model, "prompt": request.Prompt, "metadata": scenario.metadata}
		if got := manifestTestBody(t, spec); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: body = %#v, want %#v", request.Model, got, want)
		}
	}
}

func TestManchuangSeedanceReferenceRequests(t *testing.T) {
	adapter := officialPackageAdapter(t, "manchuang-seedance.yingce-plugin", "manchuang-seedance")
	actor := MediaReference{ID: "actor", Kind: "image", Role: "reference_image", MIMEType: "image/jpeg", URL: "https://cdn.example.org/actor.jpg", Order: 1}
	scene := MediaReference{ID: "scene", Kind: "image", Role: "reference_image", MIMEType: "image/png", URL: "https://cdn.example.org/scene.png", Order: 2}
	clip := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example.org/clip.mp4", Metadata: map[string]any{"durationMs": 15000}}
	voice := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://cdn.example.org/voice.mp3"}
	for _, model := range []string{manchuangFastModel, manchuangMiniModel, "seedance2.5-flash"} {
		request := GenerationRequest{
			Model: model, Operation: "reference_to_video", Prompt: "13秒｜9:16｜旅人走出树林", Images: []MediaReference{scene, actor},
			Output: OutputOptions{Duration: 15, AspectRatio: "9:16", Resolution: "720p"},
		}
		metadata := map[string]any{"duration": float64(15), "ratio": "9:16", "resolution": "720p", "referenceImages": []any{actor.URL, scene.URL}}
		request.Videos, request.Audios = []MediaReference{clip}, []MediaReference{voice}
		metadata["referenceVideos"], metadata["referenceAudios"] = []any{clip.URL}, []any{voice.URL}
		spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		want := map[string]any{"model": model, "prompt": request.Prompt, "metadata": metadata}
		if got := manifestTestBody(t, spec); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s body = %#v, want %#v", model, got, want)
		}
		rule := adapter.Metadata().VideoReferences
		if rule == nil {
			t.Fatal("missing drama video reference contract")
		}
		bound, err := rule.Bind(request, &spec)
		if err != nil || !reflect.DeepEqual(bound.Tokens, map[string]string{"actor": "参考图1", "scene": "参考图2"}) {
			t.Fatalf("%s bound tokens = %v, err = %v", model, bound.Tokens, err)
		}
		bound.Set("参考图1的旅人走出参考图2的树林")
		if got := manifestTestBody(t, spec)["prompt"]; got != "参考图1的旅人走出参考图2的树林" {
			t.Fatalf("%s bound prompt = %v", model, got)
		}
	}
}

func TestManchuangSeedanceRejectsInvalidRequests(t *testing.T) {
	adapter := officialPackageAdapter(t, "manchuang-seedance.yingce-plugin", "manchuang-seedance")
	image := MediaReference{URL: "https://cdn.example.org/image.png", Kind: "image", Role: "reference_image", MIMEType: "image/png"}
	for _, scenario := range []struct {
		name    string
		request GenerationRequest
	}{
		{"empty model", GenerationRequest{Model: " "}},
		{"first frame", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: image.URL, Kind: "image", Role: "first_frame"}}}},
		{"last frame", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: image.URL, Kind: "image", Role: "last_frame"}}}},
		{"insecure image", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: "http://cdn.example.org/image.png", Kind: "image", Role: "reference_image"}}}},
		{"local image", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Images: []MediaReference{{URL: "https://127.0.0.1/image.png", Kind: "image", Role: "reference_image"}}}},
		{"inline image", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Images: []MediaReference{{DataURL: "data:image/png;base64,aW1n", Kind: "image", Role: "reference_image"}}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request := scenario.request
			request.Prompt = "旅人走出树林"
			if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request}); err == nil {
				t.Fatal("accepted invalid request")
			}
		})
	}
}

func TestManchuangSeedanceAsyncLifecycle(t *testing.T) {
	adapter := officialPackageAdapter(t, "manchuang-seedance.yingce-plugin", "manchuang-seedance")
	if interval := adapter.Metadata().PollIntervalSeconds; interval != 5 {
		t.Fatalf("poll interval = %d seconds, want 5", interval)
	}
	for _, receipt := range []string{`{"id":"clip-1"}`, `{"task_id":"clip-1","status":"queued"}`} {
		created, err := adapter.ParseCreate(t.Context(), []byte(receipt))
		if err != nil || created.TaskID != "clip-1" || created.Status != StatusPending {
			t.Fatalf("receipt %s: state = %+v, err = %v", receipt, created, err)
		}
	}
	poll := PollContext{TaskID: "clip-1"}
	spec, err := adapter.BuildPoll(t.Context(), poll)
	if err != nil || spec.Method != "GET" || spec.Path != "/v1/videos/clip-1" || spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" {
		t.Fatalf("poll = %+v, err = %v", spec, err)
	}
	state, err := adapter.ParsePoll(t.Context(), poll, []byte(`{"status":"completed","metadata":{"url":"https://cdn.example.org/result.mp4"}}`))
	if err != nil || state.TaskID != poll.TaskID || state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Videos) != 1 {
		t.Fatalf("completed poll = %+v, err = %v", state, err)
	}
	if video := state.Result.Videos[0]; video.URL != "https://cdn.example.org/result.mp4" || !video.Ephemeral {
		t.Fatalf("result video = %+v", video)
	}
	state, err = adapter.ParsePoll(t.Context(), poll, []byte(`{"status":"failed","error":{"message":"素材不可用"}}`))
	if err != nil || state.TaskID != poll.TaskID || state.Status != StatusFailed || state.Message != "素材不可用" {
		t.Fatalf("failed poll = %+v, err = %v", state, err)
	}
}
