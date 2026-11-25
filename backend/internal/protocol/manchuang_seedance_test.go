package protocol

import (
	"reflect"
	"slices"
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
	for _, model := range []string{manchuangFastModel, manchuangMiniModel} {
		for _, ratio := range []string{"", "9:16", "16:9", "1:1", "4:3", "3:4", "21:9"} {
			request := GenerationRequest{Model: model, Operation: "text_to_video", Prompt: "13秒｜海边的旅人", AspectRatio: ratio}
			spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
			if err != nil {
				t.Fatalf("%s ratio %q: %v", model, ratio, err)
			}
			if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" || spec.Auth.Type != "bearer" || spec.Auth.Field != "apiKey" {
				t.Fatalf("unexpected create operation: %+v", spec)
			}
			wantRatio := ratio
			if wantRatio == "" {
				wantRatio = "16:9"
			}
			want := map[string]any{"model": model, "prompt": request.Prompt, "metadata": map[string]any{"ratio": wantRatio, "duration": float64(15), "resolution": "720p"}}
			if got := manifestTestBody(t, spec); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s ratio %q: body = %#v, want %#v", model, ratio, got, want)
			}
		}
	}
}

func TestManchuangSeedanceReferenceRequests(t *testing.T) {
	adapter := officialPackageAdapter(t, "manchuang-seedance.yingce-plugin", "manchuang-seedance")
	actor := MediaReference{ID: "actor", Kind: "image", Role: "reference_image", MIMEType: "image/jpeg", URL: "https://cdn.example.org/actor.jpg", Order: 1}
	scene := MediaReference{ID: "scene", Kind: "image", Role: "reference_image", MIMEType: "image/png", URL: "https://cdn.example.org/scene.png", Order: 2}
	clip := MediaReference{Kind: "video", Role: "reference_video", URL: "https://cdn.example.org/clip.mp4", Metadata: map[string]any{"durationMs": 15000}}
	voice := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://cdn.example.org/voice.mp3"}
	for _, model := range []string{manchuangFastModel, manchuangMiniModel} {
		request := GenerationRequest{
			Model: model, Operation: "reference_to_video", Prompt: "13秒｜9:16｜旅人走出树林", Images: []MediaReference{scene, actor},
			Output: OutputOptions{Duration: 15, AspectRatio: "9:16", Resolution: "720p"},
		}
		metadata := map[string]any{"duration": float64(15), "ratio": "9:16", "resolution": "720p", "referenceImages": []any{actor.URL, scene.URL}}
		if model == manchuangMiniModel {
			request.Videos, request.Audios = []MediaReference{clip}, []MediaReference{voice}
			metadata["referenceVideos"], metadata["referenceAudios"] = []any{clip.URL}, []any{voice.URL}
		}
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
	video := MediaReference{URL: "https://cdn.example.org/reference.mp4", Kind: "video", Role: "reference_video", Metadata: map[string]any{"durationMs": 8000}}
	shortVideo := MediaReference{URL: "https://cdn.example.org/short.mp4", Kind: "video", Role: "reference_video", Metadata: map[string]any{"durationMs": 1000}}
	unmeasuredVideo := MediaReference{URL: "https://cdn.example.org/extra.mp4", Kind: "video", Role: "reference_video", Metadata: map[string]any{"durationMs": -1000}}
	audio := MediaReference{URL: "https://cdn.example.org/reference.mp3", Kind: "audio", Role: "reference_audio"}
	for _, scenario := range []struct {
		name    string
		request GenerationRequest
	}{
		{"wrong model variant", GenerationRequest{Model: "seedance2.0-fast（限时特价）", Operation: "text_to_video"}},
		{"keyframe mode", GenerationRequest{Model: manchuangFastModel, Operation: "image_to_video", Images: []MediaReference{image}}},
		{"reference mode without media", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video"}},
		{"audio-only mode", GenerationRequest{Model: manchuangMiniModel, Operation: "audio_to_video", Images: []MediaReference{image}, Audios: []MediaReference{audio}}},
		{"unsupported ratio", GenerationRequest{Model: manchuangFastModel, Operation: "text_to_video", AspectRatio: "adaptive"}},
		{"structured duration", GenerationRequest{Model: manchuangFastModel, Operation: "text_to_video", Output: OutputOptions{Duration: 13}}},
		{"legacy resolution", GenerationRequest{Model: manchuangMiniModel, Operation: "text_to_video", Resolution: "480p"}},
		{"fast with video", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{image}, Videos: []MediaReference{video}}},
		{"fast with audio", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{image}, Audios: []MediaReference{audio}}},
		{"first frame", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: image.URL, Kind: "image", Role: "first_frame"}}}},
		{"last frame", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: image.URL, Kind: "image", Role: "last_frame"}}}},
		{"ten images", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: slices.Repeat([]MediaReference{image}, 10)}},
		{"insecure image", GenerationRequest{Model: manchuangFastModel, Operation: "reference_to_video", Images: []MediaReference{{URL: "http://cdn.example.org/image.png", Kind: "image", Role: "reference_image"}}}},
		{"local image", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Images: []MediaReference{{URL: "https://127.0.0.1/image.png", Kind: "image", Role: "reference_image"}}}},
		{"inline image", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Images: []MediaReference{{DataURL: "data:image/png;base64,aW1n", Kind: "image", Role: "reference_image"}}}},
		{"audio without visual reference", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Audios: []MediaReference{audio}}},
		{"four audios", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Images: []MediaReference{image}, Audios: slices.Repeat([]MediaReference{audio}, 4)}},
		{"four short videos", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Videos: slices.Repeat([]MediaReference{shortVideo}, 4)}},
		{"long reference videos", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Videos: []MediaReference{video, video}}},
		{"unknown duration cannot offset known durations", GenerationRequest{Model: manchuangMiniModel, Operation: "reference_to_video", Videos: []MediaReference{video, video, unmeasuredVideo}}},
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
