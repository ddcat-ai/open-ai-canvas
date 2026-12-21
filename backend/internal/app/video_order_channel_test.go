package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestVideoOrderChannelLifecycle(test *testing.T) {
	allowLoopbackProviderTest(test)
	const provider = "video-order-v1"
	adapter := loadOfficialProtocolAdapterForTest(test, provider+".yingce-plugin")
	for _, scenario := range []struct {
		name, model string
		failed      bool
	}{
		{name: "original channel", model: "Studio/Video.A"},
		{name: "renamed channel model", model: "换名版-B"},
		{name: "rejected video", model: "Channel/V3", failed: true},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			profile := DefaultModelCapabilityConfigForModel(provider, scenario.model)
			video := profile.Video
			if _, err := NormalizeModelCapabilityConfigForModel("video", provider, scenario.model, profile); err != nil {
				test.Fatal(err)
			}
			if video.Duration.Default != 5 || video.DefaultResolution != "480p" || !slices.Equal(video.Operations, []string{"text_to_video", "reference_to_video", "audio_to_video"}) {
				test.Fatalf("unexpected channel defaults: %+v", video)
			}
			const prompt = "纸船穿过石桥"
			const credential = "order-test"
			const taskPath = "/v1/videos/original-order"
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				calls = append(calls, request.Method+" "+request.URL.Path)
				if request.Header.Get("Authorization") != "Bearer "+credential {
					test.Error("request used different channel credentials")
				}
				writer.Header().Set("Content-Type", "application/json")
				switch request.URL.Path {
				case "/v1/videos":
					if request.Header.Get("Content-Type") != "application/json" || request.Header.Get("Idempotency-Key") == "" {
						test.Error("missing JSON content type or order key")
					}
					var body map[string]any
					if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
						test.Error(err)
					}
					want := map[string]any{"model": scenario.model, "prompt": prompt, "ratio": "16:9", "seconds": float64(5), "resolution": "480p"}
					if !reflect.DeepEqual(body, want) {
						test.Errorf("unexpected order payload: %#v", body)
					}
					_, _ = io.WriteString(writer, `{"id":"original-order","status":"queued"}`)
				case taskPath:
					if scenario.failed {
						_, _ = io.WriteString(writer, `{"id":"original-order","status":"failed","error":{"message":"reference unreadable"}}`)
					} else {
						_, _ = io.WriteString(writer, `{"id":"original-order","status":"completed"}`)
					}
				case taskPath + "/content":
					writer.Header().Set("Content-Type", "video/mp4")
					_, _ = io.WriteString(writer, "video")
				default:
					http.NotFound(writer, request)
				}
			}))
			defer server.Close()
			result, err := runProtocolAdapterTaskWithPolicy(test.Context(), canvasGenerationInput{
				Mode: "video", Prompt: prompt, VideoCapability: video,
				Config: providerConfig{BaseURL: server.URL, APIKey: credential, Model: scenario.model, InterfaceType: provider},
			}, adapter, fastVideoPollPolicy())
			wantCalls := []string{"POST /v1/videos", "GET " + taskPath}
			if scenario.failed {
				if err == nil || !strings.Contains(err.Error(), "reference unreadable") {
					test.Fatalf("terminal status lost the upstream error: %v", err)
				}
			} else {
				wantCalls = append(wantCalls, "GET "+taskPath+"/content")
				stored, _ := result["video"].(map[string]any)
				if err != nil || stored["dataUrl"] != "data:video/mp4;base64,dmlkZW8=" {
					test.Fatalf("expected downloaded video, got %v, %v", result, err)
				}
			}
			if !slices.Equal(calls, wantCalls) {
				test.Errorf("calls = %v, want %v", calls, wantCalls)
			}
		})
	}
}
