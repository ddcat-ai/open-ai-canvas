package protocol

import (
	"context"
	"testing"
)

func TestYirMedia(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"image", "video"} {
		t.Run(kind, func(t *testing.T) {
			id := "yir-" + kind
			a := officialPackageAdapter(t, id+".yingce-plugin", id)
			req := GenerationRequest{Prompt: "a blue cup", Model: "alibaba/z-image-turbo", Extra: map[string]any{"idempotencyKey": "order-1"}}
			if kind == "video" {
				req.Model = "google/veo-3.1-lite-generate-001"
				req.Duration = 4
			}
			create, err := a.BuildCreate(ctx, RequestContext{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			if create.Path != "/v1/"+kind+"s/generations" || create.Method != "POST" || create.Headers["Idempotency-Key"] != "order-1" || create.Headers["User-Agent"] != "open-ai-canvas/2.0.0" || create.Auth.Type != "bearer" {
				t.Fatal(create)
			}
			body := manifestTestBody(t, create)
			input := body["input"].(map[string]any)
			if len(body) != 3 || body["model"] != req.Model || input["type"] != "text" || input["prompt"] != req.Prompt {
				t.Fatal(body)
			}
			params := body["parameters"].(map[string]any)
			if kind == "video" && params["duration"] != float64(4) {
				t.Fatal(params)
			}
			if kind == "image" && len(params) != 0 {
				t.Fatal(params)
			}
			req.Duration = 0
			req.ImageCount = 2
			spec, err := a.BuildCreate(ctx, RequestContext{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			overrides := manifestTestBody(t, spec)["parameters"].(map[string]any)
			if kind == "video" && len(overrides) != 0 || kind == "image" && overrides["n"] != float64(2) {
				t.Fatal(overrides)
			}
			req.Images = []MediaReference{{URL: "https://cdn.example/input.jpg"}}
			if _, err := a.BuildCreate(ctx, RequestContext{Request: req}); err == nil {
				t.Fatal("ignored a reference")
			}
			req.Images = nil
			req.Extra = nil
			if _, err := a.BuildCreate(ctx, RequestContext{Request: req}); err == nil {
				t.Fatal("missing submission key")
			}
			job, err := a.ParseCreate(ctx, []byte(`{"id":"job-1","status":"queued","error":null}`))
			if err != nil || job.TaskID != "job-1" || job.Status != StatusPending {
				t.Fatal(job, err)
			}
			pc := PollContext{TaskID: job.TaskID}
			poll, err := a.BuildPoll(ctx, pc)
			if err != nil || poll.Path != "/v1/jobs/job-1" || poll.Method != "GET" {
				t.Fatal(poll, err)
			}
			for _, status := range []string{"running", "delivering"} {
				state, err := a.ParsePoll(ctx, pc, []byte(`{"id":"job-1","status":"`+status+`","error":null}`))
				if err != nil || (state.Status != StatusPending && state.Status != StatusProcessing) {
					t.Fatal(state, err)
				}
			}
			state, err := a.ParsePoll(ctx, pc, []byte(`{"id":"job-1","status":"failed","error":{"message":"failed job"}}`))
			if err != nil || state.Status != StatusFailed || state.Message != "failed job" {
				t.Fatal(state, err)
			}
			mime := "image/png"
			if kind == "video" {
				mime = "video/mp4"
			}
			state, err = a.ParsePoll(ctx, pc, []byte(`{"id":"job-1","status":"succeeded","error":null,"result":{"availability":"available","files":[{"url":"https://cdn.example/cup.jpg","media_type":"`+mime+`"}]}}`))
			if err != nil || state.Status != StatusSucceeded || state.Result == nil {
				t.Fatal(state, err)
			}
			files := state.Result.Images
			if kind == "video" {
				files = state.Result.Videos
			}
			if len(files) != 1 || !files[0].Ephemeral || files[0].URL != "https://cdn.example/cup.jpg" {
				t.Fatal(files)
			}
		})
	}
}
