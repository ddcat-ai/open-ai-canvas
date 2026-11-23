package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

func TestKemeiWan3ResourceHydrationThroughVideoHTTP(t *testing.T) {
	allowLoopbackProviderTest(t)
	const packageID = "km-kemei-wan3-video"
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", packageID+".yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(data, packageID+".yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	for _, providerID := range []string{packageID, packageID + "-native"} {
		for _, mode := range []string{"protocol-default", "video-audio-url", "all-url"} {
			t.Run(providerID+"/"+mode, func(t *testing.T) {
				var creates, downloads atomic.Int32
				native := strings.HasSuffix(providerID, "-native")
				var upstream *httptest.Server
				upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(r.URL.Path, "/users/") {
						fmt.Fprint(w, "object storage fixture bytes")
						return
					}
					if r.URL.Path == "/result.mp4" {
						downloads.Add(1)
						w.Header().Set("Content-Type", "video/mp4")
						fmt.Fprint(w, "fixture output video")
						return
					}
					wantPath := "/v1/video/generations"
					if native {
						wantPath = "/api/v1/services/aigc/video-generation/video-synthesis"
					}
					if r.Method != "POST" || r.URL.Path != wantPath {
						t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
						http.NotFound(w, r)
						return
					}
					creates.Add(1)
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					media := map[string]string{}
					if native {
						input := body["input"].(map[string]any)
						for _, raw := range input["media"].([]any) {
							item := raw.(map[string]any)
							media[item["type"].(string)] = item["url"].(string)
						}
					} else {
						for field, role := range map[string]string{"images": "reference_image", "videos": "reference_video", "audios": "reference_audio"} {
							item := body[field].([]any)[0].(map[string]any)
							media[role] = item["url"].(string)
						}
						if body["resolution"] != "720P" {
							t.Errorf("compatible wire resolution=%#v", body["resolution"])
						}
					}
					for kind, extension := range map[string]string{"video": "mp4", "audio": "mp3"} {
						want := upstream.URL + "/users/user-1/" + kind + "/reference." + extension
						if media["reference_"+kind] != want {
							t.Errorf("%s URL=%q want %q", kind, media["reference_"+kind], want)
						}
					}
					wantImage := testReferenceImageDataURL
					if mode == "all-url" {
						wantImage = upstream.URL + "/users/user-1/image/reference.png"
					}
					if media["reference_image"] != wantImage {
						t.Errorf("image transport=%q want %q", media["reference_image"], wantImage)
					}
					w.Header().Set("Content-Type", "application/json")
					if native {
						fmt.Fprintf(w, `{"output":{"task_id":"task-1","task_status":"SUCCEEDED","video_url":%q}}`, upstream.URL+"/result.mp4")
					} else {
						fmt.Fprintf(w, `{"id":"task-1","status":"completed","data":[{"url":%q}]}`, upstream.URL+"/result.mp4")
					}
				}))
				defer upstream.Close()
				svc, db := newChannelModelTestService(t)
				svc.pluginRuntime = center
				if err := db.AutoMigrate(&model.Resource{}, &model.UserOSSSetting{}, &model.StorageLocation{}); err != nil {
					t.Fatal(err)
				}
				setting, _ := json.Marshal(ossSettingValue{Enabled: true, Provider: "aliyun", Endpoint: upstream.URL, CDNBaseURL: upstream.URL, Bucket: "fixture", AccessKeyID: "fixture-id", AccessKeySecret: "fixture-secret", Delivery: storage.DeliverySettings{CDNAuthMode: "public"}})
				if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: string(setting)}); err != nil {
					t.Fatal(err)
				}
				channel := model.ModelChannel{ID: "fixture-channel", Scope: model.ChannelScopeSystem, Name: "Fixture", BaseURL: upstream.URL, Enabled: true}
				if err := db.Create(&channel).Error; err != nil {
					t.Fatal(err)
				}
				transport := ReferenceMediaTransport{}
				if mode != "protocol-default" {
					transport.Video, transport.Audio = "url", "url"
				}
				if mode == "all-url" {
					transport.Image = "url"
				}
				profile := DefaultModelCapabilityConfigForModel(providerID, "wan3.0-video")
				profile.MediaTransport = &transport
				capabilityJSON, _ := json.Marshal(profile)
				channelModel := model.ChannelModel{ID: "fixture-model", ChannelID: channel.ID, ModelKey: "wan3.0-video", ProviderModelKey: "Wan3-Custom-SKU", Capability: "video", Protocol: model.ChannelInterfaceType(providerID), Enabled: true, CapabilityConfigJSON: string(capabilityJSON)}
				if err := db.Create(&channelModel).Error; err != nil {
					t.Fatal(err)
				}
				config, err := svc.resolveProviderConfig(providerConfig{ChannelID: channel.ID, Model: "wan3.0-video"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if config.Model != channelModel.ProviderModelKey {
					t.Fatalf("wire model=%q want channel upstream model %q", config.Model, channelModel.ProviderModelKey)
				}
				if config.mediaTransport != transport {
					t.Fatalf("persisted model transport not resolved: %#v want %#v", config.mediaTransport, transport)
				}
				input := canvasGenerationInput{Mode: "video", Prompt: "fixture prompt", Config: config, Metadata: map[string]any{"videoEditOperation": "reference_to_video"}}
				input.Config.VQuality = "720p"
				for kind, extension := range map[string]string{"image": "png", "video": "mp4", "audio": "mp3"} {
					mimeType := map[string]string{"image": "image/png", "video": "video/mp4", "audio": "audio/mpeg"}[kind]
					resource := model.Resource{ID: "resource-" + kind, UserID: "user-1", Kind: kind, Status: model.ResourceStatusReady, Provider: "aliyun", Endpoint: upstream.URL, Bucket: "fixture", ObjectKey: "users/user-1/" + kind + "/reference." + extension, MimeType: mimeType}
					if err := svc.repo.CreateResource(&resource); err != nil {
						t.Fatal(err)
					}
					inline := "data:" + mimeType + ";base64,YQ=="
					if kind == "image" {
						inline = testReferenceImageDataURL
					}
					media := providerMedia{StorageKey: "resource:" + resource.ID, Role: "reference", MimeType: mimeType, DataURL: inline}
					switch kind {
					case "image":
						input.ReferenceImages = []providerMedia{media}
					case "video":
						input.ReferenceVideos = []providerMedia{media}
					case "audio":
						input.ReferenceAudios = []providerMedia{media}
					}
				}
				ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), center.registrySnapshot()), 10*time.Second)
				defer cancel()
				policy := providerMediaHydrationPolicyFor(ctx, input)
				if policy.requireURL || policy.preferURL {
					t.Fatalf("plugin global URL policy changed: %#v", policy)
				}
				if err := svc.hydrateGenerationMedia("user-1", &input, policy); err != nil {
					t.Fatal(err)
				}
				result, err := runVideoTask(ctx, input)
				if mode == "protocol-default" {
					if err == nil || result != nil || creates.Load() != 0 {
						t.Fatalf("URL-only video/audio must reject default inline resources before HTTP: result=%#v err=%v creates=%d", result, err, creates.Load())
					}
					return
				}
				if err != nil || result["mode"] != "video" || creates.Load() != 1 || downloads.Load() != 1 {
					t.Fatalf("configured resource pipeline result=%#v err=%v creates=%d downloads=%d", result, err, creates.Load(), downloads.Load())
				}
			})
		}
	}
}
