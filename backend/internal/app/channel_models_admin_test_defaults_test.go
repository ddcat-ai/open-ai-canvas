package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

func TestAdminChannelModelSendsDeclaredVideoDefaults(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	service, db := newMediaRecoveryTestService(t)
	var err error
	service.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests = append(requests, body)
		response.Header().Set("Content-Type", "application/json")
		_, _ = response.Write([]byte(`{"status":"succeeded","video_url":"data:video/mp4;base64,dmlkZW8="}`))
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "admin-test", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL, APIKey: "fixture"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	req := ChannelModelRequest{ModelKey: "doubao-seedance-2-0-mini-260615", Capability: "video", Protocol: "volcengine-ark-video"}
	if _, err := service.TestAdminChannelModel(t.Context(), admin, channel.ID, req); err == nil {
		t.Fatal("missing video profile accepted")
	}
	req.CapabilityConfig = DefaultModelCapabilityConfigForModel(req.Protocol, req.ModelKey)
	video := req.CapabilityConfig.Video
	video.DefaultRatio, video.DefaultResolution, video.Duration.Default = "9:16", "480p", 8
	if _, err := service.TestAdminChannelModel(t.Context(), admin, channel.ID, req); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0]["ratio"] != "9:16" || requests[0]["resolution"] != "480p" || requests[0]["duration"] != float64(8) {
		t.Fatalf("upstream requests: %v", requests)
	}
}

func TestAdminChannelModelAcceptsDetachedVideoSubmission(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	service, db := newMediaRecoveryTestService(t)
	var err error
	service.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	status := http.StatusOK
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests = append(requests, body)
		response.Header().Set("Content-Type", "application/json")
		response.WriteHeader(status)
		_, _ = response.Write([]byte(`{"id":"task-1","status":"queued"}`))
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "detached-test", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL, APIKey: "fixture"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	req := ChannelModelRequest{ModelKey: "kling-4.5-preview", Capability: "video", Protocol: "haryai-kling-preview"}
	req.CapabilityConfig = DefaultModelCapabilityConfigForModel(req.Protocol, req.ModelKey)
	req.CapabilityConfig.Video.References.PromptMaxChars = DefaultVideoPromptMaxChars
	if req.CapabilityConfig.Video.DefaultResolution != "1080p" {
		t.Fatalf("fixture no longer defaults above its lowest resolution: %v", req.CapabilityConfig.Video)
	}
	if _, err := service.TestAdminChannelModel(t.Context(), admin, channel.ID, req); err != nil {
		t.Fatalf("accepted submission reported as a failure: %v", err)
	}
	if len(requests) != 1 || requests[0]["resolution"] != "480p" {
		t.Fatalf("upstream requests: %v", requests)
	}
	// 上游拒绝时仍须报告失败。
	status = http.StatusUnauthorized
	if _, err := service.TestAdminChannelModel(t.Context(), admin, channel.ID, req); err == nil {
		t.Fatal("rejected submission reported as a pass")
	}
}

func TestVideoTestResolutionPicksLowestTier(t *testing.T) {
	for _, scenario := range []struct {
		resolutions    []string
		fallback, want string
	}{
		{[]string{"1080p", "480p", "720p"}, "1080p", "480p"},
		{[]string{"4k", "2K", "768P"}, "2K", "768P"},
		{[]string{"768p竖", "480p"}, "768p竖", "768p竖"},
		{nil, "", ""},
	} {
		if got := videoTestResolution(&VideoCapabilityConfig{Resolutions: scenario.resolutions, DefaultResolution: scenario.fallback}); got != scenario.want {
			t.Errorf("%v: got %q, want %q", scenario.resolutions, got, scenario.want)
		}
	}
}

func TestAdminManchuangUpgradeAndManualModelRequests(t *testing.T) {
	const provider = "manchuang-seedance"
	const previousDigest = "f80c5a9f27564048b4a1e2b57959e76316d69687dc57bfa5d5024d2216726ffd"
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	service, db := newMediaRecoveryTestService(t)
	var err error
	service.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan map[string]any, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/videos" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			http.NotFound(response, request)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests <- body
		response.Header().Set("Content-Type", "application/json")
		_, _ = response.Write([]byte(`{"status":"succeeded","metadata":{"url":"data:video/mp4;base64,dmlkZW8="}}`))
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "manchuang-test", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL, APIKey: "fixture"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", filepath.Join("testdata", "manchuang-1.0.0"))
	service.pluginRuntime, err = newPluginRuntime(service.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	oldModel := "seedance2.0-mini（极速特价）"
	req := ChannelModelRequest{
		ModelKey: oldModel, Protocol: provider, Capability: "video", CapabilityConfig: DefaultModelCapabilityConfigForModel(provider, oldModel),
		PriceTiers: []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true, Enabled: ptr(true)}},
	}
	previousModel, err := service.SaveAdminChannelModel(admin, channel.ID, "", req)
	if err != nil || previousModel.ProtocolRelease != previousDigest {
		t.Fatalf("could not save original release: %v, %v", previousModel, err)
	}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", filepath.Join("..", "..", "..", "plugin-packages"))
	service.pluginRuntime, err = newPluginRuntime(service.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	registry := service.protocolRegistry()
	current, err := selectModelRelease(registry, provider, "")
	if err != nil || current.Version != "1.1.0" || current.SHA256 == previousDigest {
		t.Fatalf("expected current 1.1.0: %v, %v", current, err)
	}
	previous, err := registry.BoundRelease(provider, previousDigest)
	if err != nil || previous.Version != "1.0.0" {
		t.Fatalf("original binding unavailable: %v, %v", previous, err)
	}
	archived, ok := previous.Registry.Resolve(provider)
	if !ok {
		t.Fatal("original provider unavailable")
	}
	if _, err := archived.BuildCreate(t.Context(), protocol.RequestContext{Request: protocol.GenerationRequest{Model: "seedance2.5-flash", Operation: "text_to_video", Prompt: "test"}}); err == nil {
		t.Fatal("old task digest no longer uses the original model contract")
	}
	for _, scenario := range []struct {
		model, ratio, resolution string
		duration                 int
	}{
		{oldModel, "4:5", "1440p", 8},
		{"seedance2.5-flash", "7:5", "2K", 23},
		{"partner/视频-vNext", "3:1", "1088p", 19},
		{"partner/defaults", "", "", 0},
	} {
		t.Run(scenario.model, func(t *testing.T) {
			request := req
			request.ModelKey = scenario.model
			request.CapabilityConfig = DefaultModelCapabilityConfigForModel(provider, scenario.model)
			video := request.CapabilityConfig.Video
			video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{scenario.duration}, Default: scenario.duration}
			video.Ratios, video.DefaultRatio = []string{scenario.ratio}, scenario.ratio
			video.Resolutions, video.DefaultResolution = []string{scenario.resolution}, scenario.resolution
			if scenario.duration == 0 {
				video.DurationSupported, video.Duration = ptr(false), VideoDurationConfig{}
				video.Ratios, video.Resolutions = nil, nil
			}
			video.References.MaxTotalVideoDuration, video.References.MaxTotalAudioDuration = nil, nil
			modelID := ""
			if scenario.model == oldModel {
				modelID, request.ProtocolRelease = previousModel.ID, current.SHA256
				request.ExpectedPriceVersion, request.ExpectedUpdatedAt = previousModel.PriceVersion, previousModel.UpdatedAt
			}
			saved, err := service.SaveAdminChannelModel(admin, channel.ID, modelID, request)
			if err != nil || saved.ProtocolRelease != current.SHA256 {
				t.Fatalf("save: %v, %v", saved, err)
			}
			persisted, err := service.SystemChannelModel(channel.ID, scenario.model)
			if err != nil {
				t.Fatal(err)
			}
			profile, err := normalizedChannelModelCapability(persisted, registry)
			if err != nil || profile.Video.References.MaxTotalVideoDuration != nil || profile.Video.References.MaxTotalAudioDuration != nil {
				t.Fatalf("manual reference limits changed: %v, %v", profile, err)
			}
			if scenario.duration == 0 {
				spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "video")
				if err != nil {
					t.Fatal(err)
				}
				if _, exists := spec.Options["videoSeconds"]; exists {
					t.Fatal("routing still advertises a disabled duration")
				}
				input := canvasGenerationInput{Mode: "video", Prompt: "海边", Config: providerConfig{CapabilityConfig: profile}}
				if err := validateResolvedVideoCapability(&input); err != nil {
					t.Fatal(err)
				}
				input.Config.VideoSeconds = "6"
				if generated := protocolRequestFromInput(input); generated.Output.Duration != 0 || generated.Extra["videoSeconds"] != "" {
					t.Fatal("worker forwarded a stale duration")
				}
			}
			request.CapabilityConfig, request.ProtocolRelease = profile, persisted.ProtocolRelease
			if _, err := service.TestAdminChannelModel(t.Context(), admin, channel.ID, request); err != nil {
				t.Fatal(err)
			}
			select {
			case body := <-requests:
				metadata, _ := body["metadata"].(map[string]any)
				if body["model"] != scenario.model || scenario.duration == 0 && len(metadata) != 0 || scenario.duration > 0 && (metadata["duration"] != float64(scenario.duration) || metadata["ratio"] != scenario.ratio || metadata["resolution"] != scenario.resolution) {
					t.Fatalf("wire body: %v", body)
				}
			default:
				t.Fatal("test did not issue the video request")
			}
		})
	}
}
