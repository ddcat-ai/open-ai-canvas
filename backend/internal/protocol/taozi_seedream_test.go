package protocol

import (
	"context"
	"reflect"
	"testing"
)

func taoziSeedreamAdapter(t *testing.T) Adapter {
	t.Helper()
	return officialPackageAdapter(t, "taozi-seedream.yingce-plugin", "taozi-seedream")
}

func TestTaoziSeedreamPackageIdentity(t *testing.T) {
	metadata := taoziSeedreamAdapter(t).Metadata()
	if metadata.ID != "taozi-seedream" || metadata.Name != "桃子 Seedream 5.5" || metadata.Vendor != "桃子 / 影策" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if len(metadata.Categories) != 1 || metadata.Categories[0] != CapabilityImage {
		t.Fatalf("categories = %#v, want image", metadata.Categories)
	}
	if !metadata.RequiresPublicMediaURLs {
		t.Fatal("reference images must be resolved to public URLs before create")
	}
}

func TestTaoziSeedreamCreateSwitchesModeByImages(t *testing.T) {
	adapter := taoziSeedreamAdapter(t)
	request := GenerationRequest{
		Capability: CapabilityImage, Model: "doubao-seedream-5-5", Prompt: "a shiba inu wearing a hat",
		AspectRatio: "16:9", ImageCount: 2,
	}
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/api/v1/model-runtime/invoke" || create.ContentType != "application/json" {
		t.Fatalf("create = %#v", create)
	}
	want := map[string]any{
		"model_id": "doubao-seedream-5-5",
		"modality": "image",
		"params": map[string]any{
			"prompt": "a shiba inu wearing a hat",
			"size":   "16:9",
			"count":  float64(2),
			"mode":   "text-to-image",
		},
	}
	if got := manifestTestBody(t, create); !reflect.DeepEqual(got, want) {
		t.Fatalf("text create body = %#v, want %#v", got, want)
	}

	request.Images = []MediaReference{
		{Kind: "image", URL: "https://example.com/second.png", Order: 2},
		{Kind: "image", URL: "https://example.com/first.png", Order: 1},
	}
	create, err = adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, create)
	if got := body["attachments"]; !reflect.DeepEqual(got, []any{"https://example.com/first.png", "https://example.com/second.png"}) {
		t.Fatalf("attachments = %#v", got)
	}
	if mode := body["params"].(map[string]any)["mode"]; mode != "multi-reference" {
		t.Fatalf("multi-reference mode = %#v", mode)
	}

	request.Images = request.Images[:1]
	request.ProviderOptions = map[string]map[string]any{"taozi-seedream": {"mode": "image-edit"}}
	create, err = adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if mode := manifestTestBody(t, create)["params"].(map[string]any)["mode"]; mode != "image-edit" {
		t.Fatalf("single image mode = %#v", mode)
	}

	request.ProviderOptions = map[string]map[string]any{"taozi-seedream": {"mode": "layer-decompose"}}
	create, err = adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if mode := manifestTestBody(t, create)["params"].(map[string]any)["mode"]; mode != "layer-decompose" {
		t.Fatalf("provider option mode = %#v", mode)
	}
}

func TestTaoziSeedreamRejectsInvalidRequests(t *testing.T) {
	adapter := taoziSeedreamAdapter(t)
	base := func() GenerationRequest {
		return GenerationRequest{Capability: CapabilityImage, Model: "doubao-seedream-5-5", Prompt: "edit it"}
	}
	reference := []MediaReference{{Kind: "image", URL: "https://example.com/ref.png"}}
	tests := []struct {
		name   string
		change func(*GenerationRequest)
	}{
		{"text-to-image with reference", func(r *GenerationRequest) {
			r.Images = reference
			r.ProviderOptions = map[string]map[string]any{"taozi-seedream": {"mode": "text-to-image"}}
		}},
		{"layer-decompose without reference", func(r *GenerationRequest) {
			r.ProviderOptions = map[string]map[string]any{"taozi-seedream": {"mode": "layer-decompose"}}
		}},
		{"pixel size is not an aspect ratio", func(r *GenerationRequest) { r.AspectRatio = "1024x1024" }},
		{"too many references", func(r *GenerationRequest) {
			r.Images = make([]MediaReference, 11)
		}},
		{"count above limit", func(r *GenerationRequest) { r.ImageCount = 51 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := base()
			test.change(&request)
			if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request}); err == nil {
				t.Fatal("BuildCreate() accepted an invalid request")
			}
		})
	}
}

func TestTaoziSeedreamLifecycle(t *testing.T) {
	adapter := taoziSeedreamAdapter(t)
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"object":"model_runtime.invoke","mode":"async","status":"pending","task_id":"task-123","result":{"status":"pending","task_id":"task-123"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "task-123" || created.Status != StatusPending {
		t.Fatalf("created = %#v", created)
	}
	poll, err := adapter.BuildPoll(context.Background(), PollContext{TaskID: created.TaskID})
	if err != nil || poll.Method != "GET" || poll.Path != "/v1/tasks/task-123" {
		t.Fatalf("poll = %#v, err=%v", poll, err)
	}

	for _, test := range []struct {
		name, payload string
		status        Status
		message       string
	}{
		{"processing", `{"task_id":"task-123","status":"processing","is_final":false,"progress":42}`, StatusProcessing, ""},
		{"completed", `{"task_id":"task-123","status":"completed","is_final":true,"progress":100,"output_url":"https://cdn.example.com/a.png","data":[{"url":"https://cdn.example.com/a.png","type":"image"}]}`, StatusSucceeded, ""},
		{"failed", `{"task_id":"task-123","status":"failed","is_final":true,"error":{"code":"content_blocked","message":"审核未通过"},"error_class":"content_blocked"}`, StatusFailed, "审核未通过"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, err := adapter.ParsePoll(context.Background(), PollContext{TaskID: created.TaskID}, []byte(test.payload))
			if err != nil {
				t.Fatal(err)
			}
			if state.Status != test.status {
				t.Fatalf("status = %q, want %q (%#v)", state.Status, test.status, state)
			}
			if test.message != "" && state.Message != test.message {
				t.Fatalf("message = %q, want %q", state.Message, test.message)
			}
			if test.status != StatusSucceeded {
				return
			}
			if state.Result == nil || len(state.Result.Images) != 1 {
				t.Fatalf("result = %#v", state.Result)
			}
			image := state.Result.Images[0]
			if image.URL != "https://cdn.example.com/a.png" || !image.Ephemeral {
				t.Fatalf("image = %#v", image)
			}
		})
	}
}
