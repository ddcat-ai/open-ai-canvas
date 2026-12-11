package protocol

import (
	"encoding/json"
	"testing"
)

func TestComfyUIImageUpscalePackage(t *testing.T) {
	adapter := officialPackageAdapter(t, "comfyui-image-upscale.yingce-plugin", "comfyui-image-upscale")
	if adapter.Metadata().ImageOperation != ImageUpscaleOperation || !adapter.Metadata().Kind.IsProcessing() || !adapter.Metadata().DetachedPolling {
		t.Fatalf("unexpected provider metadata: %+v", adapter.Metadata())
	}
	for _, tc := range []struct {
		name    string
		weight  string
		seedVR2 bool
	}{
		{"SeedVR2 · 图片超分", "seedvr2_3b_int8_convrot.safetensors", true},
		{"Real-ESRGAN · 通用超分", "RealESRGAN_x4plus.pth", false},
		{"UltraSharp · 清晰增强", "4x-UltraSharp.pth", false},
		{"Real-ESRGAN · 动漫超分", "RealESRGAN_x4plus_anime_6B.pth", false},
		{"", "seedvr2_3b_int8_convrot.safetensors", true},
	} {
		name := tc.name
		if name == "" {
			name = "default model"
		}
		t.Run(name, func(t *testing.T) {
			for _, scale := range []int{2, 4} {
				parameters := map[string]any{ImageUpscaleScale: scale}
				if tc.name != "" {
					parameters[ImageUpscaleModelParameter] = tc.name
				}
				request := GenerationRequest{Capability: CapabilityImage, Model: "seedvr2", Operation: ImageUpscaleOperation,
					ImageParameters: parameters, Images: []MediaReference{{Kind: "image", Metadata: map[string]any{MediaUploadIDKey: "source.png", "width": 384, "height": 216}}}}
				spec, err := adapter.BuildCreate(t.Context(), RequestContext{Request: request})
				if err != nil {
					t.Fatal(err)
				}
				graph := spec.Body.(map[string]any)["prompt"].(map[string]any)
				inputs := func(node string) map[string]any { return graph[node].(map[string]any)["inputs"].(map[string]any) }
				if spec.Path != "/prompt" || !spec.OriginPath || inputs("1")["image"] != "source.png" || len(inputs("12")) == 0 {
					t.Fatalf("invalid workflow: %#v", graph)
				}
				if tc.seedVR2 {
					if inputs("5")["unet_name"] != tc.weight || manifestInt(inputs("3")["resize_type.multiplier"]) != scale {
						t.Fatalf("incorrect SeedVR2 mapping: %#v", graph)
					}
				} else if len(graph) != 5 || inputs("2")["model_name"] != tc.weight || manifestInt(inputs("4")["width"]) != 384*scale || manifestInt(inputs("4")["height"]) != 216*scale {
					t.Fatalf("incorrect resize mapping: %#v", graph)
				}
			}
		})
	}
	invalid := GenerationRequest{Capability: CapabilityImage, Model: "seedvr2", Operation: ImageUpscaleOperation,
		ImageParameters: map[string]any{ImageUpscaleScale: 2, ImageUpscaleModelParameter: "unknown"}, Images: []MediaReference{{Kind: "image", Metadata: map[string]any{MediaUploadIDKey: "source.png"}}}}
	if _, err := adapter.BuildCreate(t.Context(), RequestContext{Request: invalid}); err == nil {
		t.Fatal("accepted an undeclared upscale model")
	}
	create, err := adapter.ParseCreate(t.Context(), []byte(`{"prompt_id":"job.1"}`))
	if err != nil || create.TaskID != "job.1" || create.Status != StatusPending {
		t.Fatalf("create: %+v %v", create, err)
	}
	fixture := json.RawMessage(`{"job.1":{"status":{"status_str":"success"},"outputs":{"12":{"images":[{"filename":"output & 1.png","subfolder":"Yingce/Image Upscale"}]}}}}`)
	state, err := adapter.ParsePoll(t.Context(), PollContext{TaskID: "job.1"}, fixture)
	if err != nil || state.Status != StatusSucceeded || state.Result == nil || len(state.Result.Images) != 1 || state.Result.Images[0].URL != "/view?filename=output+%26+1.png&subfolder=Yingce%2FImage+Upscale&type=output" {
		t.Fatalf("poll: %+v %v", state, err)
	}
}
