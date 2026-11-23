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

	"yingce/backend/internal/protocol"
)

func TestKemeiWan3InstalledHTTPVideoLifecycle(t *testing.T) {
	allowLoopbackProviderTest(t)
	const packageID = "km-kemei-wan3-video"
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", packageID+".yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(data)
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
	registry := center.registrySnapshot()
	adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, adapter := range adapters {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fail=%v", adapter.Metadata().ID, fail), func(t *testing.T) {
				native := strings.HasSuffix(adapter.Metadata().ID, "-native")
				upstreamModel := "wan3.0-video"
				if !fail {
					upstreamModel = "Wan3-Custom-SKU"
				}
				createPath, pollPath := "/v1/video/generations", "/v1/video/generations/task-1"
				if native {
					createPath = "/api/v1/services/aigc/video-generation/video-synthesis"
					pollPath = "/api/v1/tasks/task-1"
				}
				var createCalls, pollCalls, downloadCalls atomic.Int32
				var server *httptest.Server
				server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case createPath:
						createCalls.Add(1)
						if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer wan3-fixture-key" {
							t.Errorf("create method/auth = %s %q", r.Method, r.Header.Get("Authorization"))
						}
						if native && r.Header.Get("X-DashScope-Async") != "enable" {
							t.Error("missing native async header")
						}
						var body map[string]any
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Error(err)
						}
						if body["model"] != upstreamModel {
							t.Errorf("model body=%#v", body)
						}
						advanced := body
						if native {
							advanced, _ = body["parameters"].(map[string]any)
						}
						if advanced["seed"] != float64(0) || advanced["watermark"] != false {
							t.Errorf("caller options lost on wire: %#v", body)
						}
						if native && advanced["prompt_extend"] != false {
							t.Errorf("native provider namespace lost: %#v", body)
						}
						if native {
							fmt.Fprint(w, `{"output":{"task_id":"task-1","task_status":"PENDING"}}`)
						} else {
							fmt.Fprint(w, `{"id":"task-1","status":"pending"}`)
						}
					case pollPath:
						n := pollCalls.Add(1)
						if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer wan3-fixture-key" {
							t.Errorf("poll method/auth=%s %q", r.Method, r.Header.Get("Authorization"))
						}
						if fail {
							if native {
								fmt.Fprintf(w, `{"output":{"task_id":"task-1","task_status":"FAILED","code":"InvalidParameter","message":"fixture business failure","video_url":%q}}`, server.URL+"/media.mp4")
							} else {
								fmt.Fprintf(w, `{"id":"task-1","status":"failed","message":"fixture business failure","data":[{"url":%q}]}`, server.URL+"/media.mp4")
							}
						} else if n == 1 {
							if native {
								fmt.Fprint(w, `{"output":{"task_id":"task-1","task_status":"RUNNING"}}`)
							} else {
								fmt.Fprint(w, `{"id":"task-1","status":"processing"}`)
							}
						} else {
							if native {
								fmt.Fprintf(w, `{"output":{"task_id":"task-1","task_status":"SUCCEEDED","video_url":%q}}`, server.URL+"/media.mp4")
							} else {
								fmt.Fprintf(w, `{"id":"task-1","status":"completed","data":[{"url":%q}]}`, server.URL+"/media.mp4")
							}
						}
					case "/media.mp4":
						downloadCalls.Add(1)
						w.Header().Set("Content-Type", "video/mp4")
						fmt.Fprint(w, "fixture video")
					default:
						t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
						http.NotFound(w, r)
					}
				}))
				defer server.Close()
				config := providerConfig{BaseURL: server.URL + "/ignored/base/v1", APIKey: "wan3-fixture-key", Model: upstreamModel, InterfaceType: adapter.Metadata().ID}
				ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), registry), 20*time.Second)
				defer cancel()
				active, ok := declarativeProtocolAdapterForContext(ctx, config.InterfaceType)
				if !ok {
					t.Fatal("installed adapter unavailable")
				}
				options := map[string]any{"seed": 0, "watermark": false, "generate_audio": false}
				if native {
					options = map[string]any{"input": map[string]any{"prompt": "fixture prompt"}, "parameters": map[string]any{"resolution": "720P", "ratio": "adaptive", "duration": 5, "audio": false, "seed": 0, "prompt_extend": false, "watermark": false}}
				}
				result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "fixture prompt", Config: config, Metadata: map[string]any{"providerOptions": map[string]any{adapter.Metadata().ID: options}}}, active, fastVideoPollPolicy())
				if createCalls.Load() != 1 {
					t.Errorf("create calls=%d want 1", createCalls.Load())
				}
				if fail {
					if err == nil || result != nil || !strings.Contains(taskFailureMessage(err), "fixture business failure") {
						t.Errorf("failure result=%#v err=%v", result, err)
					}
					if pollCalls.Load() != 1 || downloadCalls.Load() != 0 {
						t.Errorf("terminal failure calls poll=%d download=%d", pollCalls.Load(), downloadCalls.Load())
					}
				} else {
					if err != nil || result["mode"] != "video" {
						t.Errorf("result=%#v err=%v", result, err)
					}
					if pollCalls.Load() != 2 || downloadCalls.Load() != 1 {
						t.Errorf("success calls poll=%d download=%d", pollCalls.Load(), downloadCalls.Load())
					}
				}
			})
		}
	}
}
