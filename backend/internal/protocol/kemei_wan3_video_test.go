package protocol

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const kemeiWan3ID = "km-kemei-wan3-video"

func kemeiWan3Adapter(t *testing.T, provider string) Adapter {
	t.Helper()
	return officialPackageAdapter(t, kemeiWan3ID+".yingce-plugin", provider)
}

func kemeiWan3Request(options map[string]any) GenerationRequest {
	return GenerationRequest{Capability: CapabilityVideo, Model: "wan3.0-video", Prompt: "fixture prompt", ProviderOptions: map[string]map[string]any{kemeiWan3ID: options}}
}

func kemeiWan3NativeRequest(options map[string]any) GenerationRequest {
	req := kemeiWan3Request(nil)
	req.ProviderOptions = map[string]map[string]any{kemeiWan3ID + "-native": options}
	return req
}

func TestKemeiWan3ConfiguredModelValidation(t *testing.T) {
	for _, provider := range []string{kemeiWan3ID, kemeiWan3ID + "-native"} {
		t.Run(provider, func(t *testing.T) {
			a := kemeiWan3Adapter(t, provider)
			for _, model := range []string{"", " \t"} {
				req := kemeiWan3Request(nil)
				req.Model = model
				if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
					t.Fatalf("accepted blank model %q", model)
				}
			}
		})
	}
	adapter := kemeiWan3Adapter(t, kemeiWan3ID)
	req := kemeiWan3Request(map[string]any{"model": "other-model"})
	if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
		t.Fatal("advanced option overrode the configured model")
	}
}

func TestKemeiWan3FlatFullContract(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	options := map[string]any{"negative_prompt": "blur", "image_urls": []any{map[string]any{"url": "https://example.test/ref.png", "type": "reference_image"}}, "videos": []any{"https://example.test/ref.mp4"}, "audios": []any{"https://example.test/ref.mp3"}, "files": []any{"https://example.test/brief.pdf"}, "links": []any{"https://example.test/page"}, "size": "720p", "ratio": "16:9", "duration": 5, "generate_audio": false, "watermark": false, "web_search": false, "seed": 0}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: kemeiWan3Request(options)})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Method != "POST" || spec.Path != "/v1/video/generations" || !spec.OriginPath {
		t.Fatalf("create=%#v", spec)
	}
	body := manifestTestBody(t, spec)
	for key, want := range options {
		if key == "size" {
			want = "720P"
		}
		if key == "duration" || key == "seed" {
			want = float64(options[key].(int))
		}
		if !reflect.DeepEqual(body[key], want) {
			t.Errorf("%s=%#v want %#v", key, body[key], want)
		}
	}
	if body["model"] != "wan3.0-video" || body["prompt"] != "fixture prompt" {
		t.Fatalf("body=%#v", body)
	}
	if _, ok := body["images"]; ok {
		t.Fatal("image_urls alias emitted duplicate images")
	}
	cancel, err := a.BuildCancel(context.Background(), PollContext{TaskID: "task-1"})
	if err != nil || cancel.Method != "DELETE" || cancel.Path != "/v1/video/generations/task-1" || !cancel.OriginPath {
		t.Fatalf("cancel=%#v err=%v", cancel, err)
	}
}

func TestKemeiWan3CompatibleResolutionBody(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	for _, tier := range []string{"480P", "720P", "1080P"} {
		for _, value := range []string{strings.ToLower(tier), tier, " \t" + strings.ToLower(tier) + "\n"} {
			for _, source := range []string{"canonical", "output", "resolution", "size", "mirrored"} {
				t.Run(tier+"/"+source+"/"+fmt.Sprintf("%q", value), func(t *testing.T) {
					req := kemeiWan3Request(nil)
					wantResolution, wantSize := true, false
					switch source {
					case "canonical":
						req.Resolution = value
					case "output":
						req.Output.Resolution = value
					case "resolution":
						req = kemeiWan3Request(map[string]any{"resolution": value})
					case "size":
						req = kemeiWan3Request(map[string]any{"size": value})
						wantResolution, wantSize = false, true
					case "mirrored":
						req = kemeiWan3Request(map[string]any{"resolution": value, "size": " " + strings.ToLower(tier) + " "})
						req.Resolution = tier
						wantSize = true
					}
					spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
					if err != nil {
						t.Fatal(err)
					}
					if spec.Method != "POST" || spec.Path != "/v1/video/generations" {
						t.Fatalf("create=%#v", spec)
					}
					body := manifestTestBody(t, spec)
					for key, present := range map[string]bool{"resolution": wantResolution, "size": wantSize} {
						got, exists := body[key]
						if exists != present || (present && got != tier) {
							t.Fatalf("%s=%#v exists=%v want %s present=%v; body=%#v", key, got, exists, tier, present, body)
						}
					}
				})
			}
		}
	}
	for _, options := range []map[string]any{nil, {"resolution": "  ", "size": "\t"}} {
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: kemeiWan3Request(options)})
		if err != nil {
			t.Fatal(err)
		}
		body := manifestTestBody(t, spec)
		for _, key := range []string{"resolution", "size"} {
			if _, exists := body[key]; exists {
				t.Fatalf("omitted %s acquired a default: %#v", key, body)
			}
		}
	}
}

func TestKemeiWan3CompatibleResolutionAdmission(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	cases := map[string]GenerationRequest{
		"aliases_conflict":        kemeiWan3Request(map[string]any{"resolution": "720p", "size": " 480P "}),
		"raw_resolution_conflict": kemeiWan3Request(map[string]any{"resolution": "480p"}),
		"size_conflict":           kemeiWan3Request(map[string]any{"size": "1080p"}),
	}
	for _, name := range []string{"raw_resolution_conflict", "size_conflict"} {
		req := cases[name]
		req.Resolution = "720p"
		cases[name] = req
	}
	for _, value := range []string{"4K", "720", "720 p", "1080P-extra"} {
		for _, source := range []string{"canonical", "output", "resolution", "size"} {
			req := kemeiWan3Request(nil)
			switch source {
			case "canonical":
				req.Resolution = value
			case "output":
				req.Output.Resolution = value
			default:
				req = kemeiWan3Request(map[string]any{source: value})
			}
			cases[source+"/"+value] = req
		}
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
				t.Fatal("invalid/conflicting resolution accepted")
			}
		})
	}
}

func TestKemeiWan3MediaContracts(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	for _, role := range []string{"first_frame", "last_frame", "reference_image", "reference_video", "reference_audio", "file", "link"} {
		for _, format := range []string{"role", "type"} {
			t.Run(role+"_"+format, func(t *testing.T) {
				field := map[string]string{"first_frame": "images", "last_frame": "images", "reference_image": "images", "reference_video": "videos", "reference_audio": "audios", "file": "files", "link": "links"}[role]
				item := map[string]any{"url": "https://example.test/media", format: role}
				opts := map[string]any{field: []any{item}}
				if role == "reference_audio" {
					opts["images"] = []any{map[string]any{"url": "https://example.test/image.png", "role": "reference_image"}}
				}
				spec, err := a.BuildCreate(context.Background(), RequestContext{Request: kemeiWan3Request(opts)})
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(manifestTestBody(t, spec)[field], opts[field]) {
					t.Fatalf("role/type rewritten: %#v", manifestTestBody(t, spec))
				}
			})
		}
	}
	for _, n := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("unroled_%d", n), func(t *testing.T) {
			images := make([]any, n)
			for i := range images {
				images[i] = fmt.Sprintf("https://example.test/%d.png", i)
			}
			spec, err := a.BuildCreate(context.Background(), RequestContext{Request: kemeiWan3Request(map[string]any{"images": images})})
			if err != nil || !reflect.DeepEqual(manifestTestBody(t, spec)["images"], images) {
				t.Fatalf("gateway inference must retain strings: spec=%#v err=%v", spec, err)
			}
		})
	}
	for _, kind := range []string{"image", "video", "audio"} {
		t.Run("canonical_reference_"+kind, func(t *testing.T) {
			req := kemeiWan3Request(nil)
			m := MediaReference{URL: "https://example.test/media", Kind: kind, Role: "reference"}
			switch kind {
			case "image":
				req.Images = []MediaReference{m}
			case "video":
				req.Videos = []MediaReference{m}
			case "audio":
				req.Audios = []MediaReference{m}
				req.Images = []MediaReference{{URL: "https://example.test/ref.png", Role: "reference"}}
			}
			spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			items := manifestTestBody(t, spec)[kind+"s"].([]any)
			if items[0].(map[string]any)["role"] != "reference_"+kind {
				t.Fatalf("canonical reference role=%#v", items)
			}
		})
	}
}

func TestKemeiWan3CanonicalInputsDoNotDuplicate(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	inputs := []MediaReference{{URL: "https://example.test/image.png", Kind: "image", Role: "reference", Order: 1}, {URL: "https://example.test/video.mp4", Kind: "video", Role: "reference", Order: 2}, {URL: "https://example.test/audio.mp3", Kind: "audio", Role: "reference", Order: 3}}
	var baseline map[string]any
	for _, duplicate := range []bool{false, true} {
		req := kemeiWan3Request(nil)
		req.Inputs = inputs
		if duplicate {
			req.Images = inputs[:1]
			req.Videos = inputs[1:2]
			req.Audios = inputs[2:]
		}
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
		if err != nil {
			t.Fatal(err)
		}
		body := manifestTestBody(t, spec)
		for _, field := range []string{"images", "videos", "audios"} {
			items, ok := body[field].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("duplicate=%v %s=%#v", duplicate, field, body[field])
			}
		}
		if baseline != nil && !reflect.DeepEqual(baseline, body) {
			t.Fatalf("inputs mirrored into typed lists duplicated/reordered media: %#v versus %#v", baseline, body)
		}
		baseline = body
	}
}

func TestKemeiWan3AdmissionConflicts(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID)
	cases := map[string]GenerationRequest{
		"frames_and_reference": kemeiWan3Request(map[string]any{"images": []any{"https://example.test/first.png"}, "videos": []any{"https://example.test/ref.mp4"}}),
		"audio_only":           kemeiWan3Request(map[string]any{"audios": []any{"https://example.test/audio.mp3"}}),
		"role_type_disagree":   kemeiWan3Request(map[string]any{"images": []any{map[string]any{"url": "https://example.test/ref.png", "role": "first_frame", "type": "reference_image"}}}),
		"image_aliases":        kemeiWan3Request(map[string]any{"images": []any{"https://example.test/a.png"}, "image_urls": []any{"https://example.test/a.png"}}),
	}
	for _, key := range []string{"model", "prompt", "duration", "ratio", "resolution", "size", "generate_audio", "watermark"} {
		val := map[string]any{"model": "other", "prompt": "other", "duration": 6, "ratio": "9:16", "resolution": "480P", "size": "480P", "generate_audio": false, "watermark": false}[key]
		req := kemeiWan3Request(map[string]any{key: val})
		req.Duration = 5
		req.AspectRatio = "16:9"
		req.Resolution = "720P"
		req.GenerateAudio = true
		req.Watermark = true
		cases["scalar_"+key] = req
	}
	req := kemeiWan3Request(map[string]any{"images": []any{"https://example.test/raw.png"}})
	req.Images = []MediaReference{{URL: "https://example.test/canonical.png"}}
	cases["media_sources"] = req
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
				t.Fatal("conflicting/invalid request accepted")
			}
		})
	}
}

func TestKemeiWan3NativePassthrough(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID+"-native")
	input := map[string]any{"prompt": "fixture prompt", "media": []any{map[string]any{"type": "reference_audio", "url": "https://example.test/audio.mp3"}}}
	params := map[string]any{"resolution": "1080P", "ratio": "adaptive", "duration": -1, "audio": false, "seed": 0, "prompt_extend": false, "watermark": false}
	req := kemeiWan3NativeRequest(map[string]any{"input": input, "parameters": params})
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Path != "/api/v1/services/aigc/video-generation/video-synthesis" || !spec.OriginPath || spec.Headers["X-DashScope-Async"] != "enable" {
		t.Fatalf("spec=%#v", spec)
	}
	body := manifestTestBody(t, spec)
	if !reflect.DeepEqual(body["input"], input) {
		t.Errorf("input=%#v", body["input"])
	}
	want := map[string]any{"resolution": "1080P", "ratio": "adaptive", "duration": float64(-1), "audio": false, "seed": float64(0), "prompt_extend": false, "watermark": false}
	if !reflect.DeepEqual(body["parameters"], want) {
		t.Errorf("parameters=%#v", body["parameters"])
	}
	if _, err := a.BuildCancel(context.Background(), PollContext{TaskID: "task-1"}); err == nil {
		t.Fatal("native advertises undocumented cancellation")
	}
	for name, media := range map[string][]any{
		"file_link":       {map[string]any{"type": "file", "url": "https://example.test/a.pdf"}, map[string]any{"type": "link", "url": "https://example.test/page"}},
		"frame_reference": {map[string]any{"type": "first_frame", "url": "https://example.test/a.png"}, map[string]any{"type": "reference_audio", "url": "https://example.test/a.mp3"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := kemeiWan3NativeRequest(map[string]any{"input": map[string]any{"prompt": "fixture prompt", "media": media}})
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: r}); err == nil {
				t.Fatal("invalid native media combination accepted")
			}
		})
	}
}

func TestKemeiWan3NativeCanonicalConflicts(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID+"-native")
	for _, key := range []string{"duration", "ratio", "resolution", "audio", "watermark", "prompt"} {
		t.Run(key, func(t *testing.T) {
			params := map[string]any{"duration": 5, "ratio": "16:9", "resolution": "720P", "audio": false, "watermark": false}
			input := map[string]any{"prompt": "fixture prompt"}
			if key == "prompt" {
				input["prompt"] = "conflicting prompt"
			} else {
				params[key] = map[string]any{"duration": 6, "ratio": "9:16", "resolution": "480P", "audio": true, "watermark": true}[key]
			}
			req := kemeiWan3NativeRequest(map[string]any{"input": input, "parameters": params})
			req.Duration = 5
			req.AspectRatio = "16:9"
			req.Resolution = "720P"
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
				t.Fatal("native scalar conflict accepted")
			}
		})
	}
}

func TestKemeiWan3CanonicalOutputMapping(t *testing.T) {
	for _, native := range []bool{false, true} {
		provider := kemeiWan3ID
		if native {
			provider += "-native"
		}
		a := kemeiWan3Adapter(t, provider)
		req := kemeiWan3Request(nil)
		req.Output = OutputOptions{Duration: 7, AspectRatio: "9:16", Resolution: "720p", GenerateAudio: true, Watermark: true}
		spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
		if err != nil {
			t.Fatal(err)
		}
		body := manifestTestBody(t, spec)
		audio := "generate_audio"
		resolution := "720P"
		if native {
			body = body["parameters"].(map[string]any)
			audio = "audio"
			resolution = "720P"
		}
		for key, want := range map[string]any{"duration": float64(7), "ratio": "9:16", "resolution": resolution, audio: true, "watermark": true} {
			if body[key] != want {
				t.Errorf("%s %s=%#v want %#v", provider, key, body[key], want)
			}
		}
	}
}

func TestKemeiWan3NativeParameterAdmission(t *testing.T) {
	a := kemeiWan3Adapter(t, kemeiWan3ID+"-native")
	for name, opts := range map[string]map[string]any{
		"bad_resolution":       {"parameters": map[string]any{"resolution": "4K", "audio": false, "watermark": false}},
		"bad_ratio":            {"parameters": map[string]any{"ratio": "2:1", "audio": false, "watermark": false}},
		"bad_duration":         {"parameters": map[string]any{"duration": 31, "audio": false, "watermark": false}},
		"bad_seed":             {"parameters": map[string]any{"seed": 2147483648, "audio": false, "watermark": false}},
		"file_without_rewrite": {"input": map[string]any{"prompt": "fixture prompt", "media": []any{map[string]any{"type": "file", "url": "https://example.test/a.pdf"}}}, "parameters": map[string]any{"audio": false, "watermark": false, "prompt_extend": false}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: kemeiWan3NativeRequest(opts)}); err == nil {
				t.Fatal("invalid native parameters accepted")
			}
		})
	}
	for _, role := range []string{"first_frame", "last_frame", "reference_image", "reference_video", "reference_audio", "file", "link"} {
		t.Run("count_"+role, func(t *testing.T) {
			limit := map[string]int{"first_frame": 1, "last_frame": 1, "reference_image": 10, "reference_video": 5, "reference_audio": 5, "file": 1, "link": 1}[role]
			media := make([]any, limit+1)
			for i := range media {
				media[i] = map[string]any{"type": role, "url": "https://example.test/media"}
			}
			req := kemeiWan3NativeRequest(map[string]any{"input": map[string]any{"prompt": "fixture prompt", "media": media}})
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
				t.Fatal("native count limit ignored")
			}
		})
	}
}

func TestKemeiWan3ResponseLifecycle(t *testing.T) {
	for _, provider := range []string{kemeiWan3ID, kemeiWan3ID + "-native"} {
		t.Run(provider, func(t *testing.T) {
			a := kemeiWan3Adapter(t, provider)
			for _, payload := range []string{`{"id":"task-1","status":"pending"}`, `{"output":{"task_id":"task-1","task_status":"PENDING"}}`} {
				got, err := a.ParseCreate(context.Background(), []byte(payload))
				if err != nil || got.TaskID != "task-1" || got.Status != StatusPending {
					t.Fatalf("create=%#v err=%v", got, err)
				}
			}
			for _, tc := range []struct {
				payload string
				status  Status
				url     string
			}{
				{`{"status":"pending"}`, StatusPending, ""},
				{`{"status":"processing"}`, StatusProcessing, ""},
				{`{"status":"completed","data":[{"url":"https://example.test/video.mp4"}]}`, StatusSucceeded, "https://example.test/video.mp4"},
				{`{"output":{"task_status":"RUNNING"}}`, StatusProcessing, ""},
				{`{"output":{"task_status":"SUCCEEDED","video_url":"https://example.test/native.mp4"}}`, StatusSucceeded, "https://example.test/native.mp4"},
				{`{"output":{"task_status":"UNKNOWN"}}`, StatusFailed, ""},
				{`{"status":"failed","message":"business rejection","data":[{"url":"https://example.test/must-not-mask.mp4"}]}`, StatusFailed, ""},
				{`{"output":{"task_status":"FAILED","code":"InvalidParameter","message":"business rejection","video_url":"https://example.test/must-not-mask.mp4"}}`, StatusFailed, ""},
			} {
				got, err := a.ParsePoll(context.Background(), PollContext{TaskID: "task-1"}, []byte(tc.payload))
				if err != nil {
					t.Fatal(err)
				}
				if got.Status != tc.status {
					t.Errorf("%s: status=%s want %s", tc.payload, got.Status, tc.status)
				}
				if tc.url != "" && (len(got.Result.Videos) != 1 || got.Result.Videos[0].URL != tc.url || !got.Result.Videos[0].Ephemeral) {
					t.Errorf("ephemeral result=%#v", got)
				}
				if strings.Contains(tc.payload, "business rejection") && got.Status != StatusFailed {
					t.Fatal("result URL masks business failure")
				}
			}
			for _, payload := range []string{`{"code":"InvalidParameter","message":"bad input"}`, `{"output":{"code":"InvalidParameter","message":"bad input"}}`} {
				got, err := a.ParsePoll(context.Background(), PollContext{TaskID: "task-1"}, []byte(payload))
				if err == nil && got.Status != StatusFailed {
					t.Errorf("error code ignored: %#v", got)
				}
			}
		})
	}
}
