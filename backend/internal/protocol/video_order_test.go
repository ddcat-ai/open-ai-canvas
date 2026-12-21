package protocol

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestVideoOrderPackageBuildsChannelModelRequests(test *testing.T) {
	adapter := officialPackageAdapter(test, "video-order-v1.yingce-plugin", "video-order-v1")
	metadata := adapter.Metadata()
	if !metadata.RequiresPublicMediaURLs || !metadata.IdempotentCreate {
		test.Fatal("missing public media or idempotent order support")
	}
	orderKey := "3975d7d6-bcc3-411e-bfe7-6e758a3397e9"
	request := GenerationRequest{Model: "Studio/Cut-V3", Prompt: "一只纸船", Extra: map[string]any{"idempotencyKey": orderKey}}
	want := map[string]any{"model": request.Model, "prompt": request.Prompt, "seconds": float64(5), "ratio": "16:9", "resolution": "480p"}
	check := func() {
		test.Helper()
		spec, err := adapter.BuildCreate(test.Context(), RequestContext{Request: request})
		if err != nil {
			test.Fatal(err)
		}
		if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.ContentType != "application/json" || spec.Auth.Type != "bearer" || spec.Headers["Idempotency-Key"] != orderKey || len(spec.Files) != 0 {
			test.Fatalf("create spec: %+v", spec)
		}
		if got := manifestTestBody(test, spec); !reflect.DeepEqual(got, want) {
			test.Fatalf("request body = %#v, want %#v", got, want)
		}
	}
	check()
	first := MediaReference{Kind: "image", Role: "reference_image", Order: 1, URL: "https://media.example.org/boat.png?sig=one%2Ftwo"}
	second := MediaReference{Kind: "image", Role: "reference_image", Order: 2, URL: "http://media.example.org/river.jpg"}
	clip := MediaReference{Kind: "video", Role: "reference_video", URL: "https://media.example.org/river.mp4"}
	voice := MediaReference{Kind: "audio", Role: "reference_audio", URL: "https://media.example.org/water.wav"}
	request.Model = "新档位-Beta"
	request.Output = OutputOptions{Duration: 15, AspectRatio: "3:4", Resolution: "720p"}
	request.Operation = "reference_to_video"
	request.Images, request.Videos, request.Audios = []MediaReference{second, first}, []MediaReference{clip}, []MediaReference{voice}
	want["model"], want["seconds"], want["ratio"], want["resolution"] = request.Model, float64(15), "3:4", "720p"
	want["images"], want["videos"], want["audios"] = []any{first.URL, second.URL}, []any{clip.URL}, []any{voice.URL}
	check()
	request.Operation, request.Images, request.Videos = "audio_to_video", nil, nil
	delete(want, "images")
	delete(want, "videos")
	check()
}

func TestVideoOrderPackageValidatesLimits(test *testing.T) {
	adapter := officialPackageAdapter(test, "video-order-v1.yingce-plugin", "video-order-v1")
	media := func(kind string, count int) []MediaReference {
		items := make([]MediaReference, count)
		for index := range items {
			items[index] = MediaReference{Kind: kind, Role: "reference_" + kind, URL: fmt.Sprintf("https://media.example.org/%s/%d", kind, index)}
		}
		return items
	}
	valid := GenerationRequest{Model: "Any-MixedCase-Model", Prompt: strings.Repeat("舟", 10000), Output: OutputOptions{Duration: 4},
		Images: media("image", 9), Videos: media("video", 3), Audios: media("audio", 3), Extra: map[string]any{"idempotencyKey": "order-1"}}
	if _, err := adapter.BuildCreate(test.Context(), RequestContext{Request: valid}); err != nil {
		test.Fatal(err)
	}
	for name, change := range map[string]func(*GenerationRequest){
		"empty model":     func(req *GenerationRequest) { req.Model = " " },
		"long prompt":     func(req *GenerationRequest) { req.Prompt += "舟" },
		"missing key":     func(req *GenerationRequest) { req.Extra = nil },
		"short duration":  func(req *GenerationRequest) { req.Output.Duration = 3 },
		"long duration":   func(req *GenerationRequest) { req.Output.Duration = 16 },
		"unknown ratio":   func(req *GenerationRequest) { req.Output.AspectRatio = "21:9" },
		"unknown quality": func(req *GenerationRequest) { req.Output.Resolution = "1080p" },
		"too many images": func(req *GenerationRequest) { req.Images = media("image", 10) },
		"too many videos": func(req *GenerationRequest) { req.Videos = media("video", 4) },
		"too many audios": func(req *GenerationRequest) { req.Audios = media("audio", 4) },
		"duplicate input": func(req *GenerationRequest) { req.Images = []MediaReference{req.Images[0], req.Images[0]} },
		"first frame": func(req *GenerationRequest) {
			req.Images = []MediaReference{{Role: "first_frame", URL: req.Images[0].URL}}
		},
		"last frame": func(req *GenerationRequest) {
			req.Images = []MediaReference{{Role: "last_frame", URL: req.Images[0].URL}}
		},
		"only local bytes": func(req *GenerationRequest) { req.Images = []MediaReference{{DataURL: "data:image/png;base64,YQ=="}} },
		"private host":     func(req *GenerationRequest) { req.Images = []MediaReference{{URL: "http://127.0.0.1/source.png"}} },
	} {
		test.Run(name, func(test *testing.T) {
			request := valid
			change(&request)
			if _, err := adapter.BuildCreate(test.Context(), RequestContext{Request: request}); err == nil {
				test.Fatal("accepted an unsupported request")
			}
		})
	}
}
