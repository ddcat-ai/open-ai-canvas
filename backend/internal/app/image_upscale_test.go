package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

func TestNormalizeImageUpscaleCapabilityUsesPluginParameters(t *testing.T) {
	enabled, disabled := true, false
	definitions := []protocol.ImageParameter{
		{Name: protocol.ImageUpscaleScale, Label: "Scale", Type: "integer", Values: []any{2, 4}, Enabled: &enabled},
		{Name: protocol.ImageUpscaleResolution, Label: "Resolution", Type: "string", Values: []any{"2K"}, Enabled: &disabled},
	}
	image := *DefaultModelCapabilityConfigForModel("fixture-upscale", "hd").Image
	image.Parameters = []protocol.ImageParameter{
		{Name: protocol.ImageUpscaleScale, Values: []any{4}, Default: 4, Enabled: &disabled},
		{Name: protocol.ImageUpscaleResolution, Enabled: &enabled},
	}
	profile, err := normalizeImageUpscaleCapability(image, definitions, "hd", nil)
	if err != nil {
		t.Fatal(err)
	}
	parameters := profile.Image.Parameters
	if len(parameters) != 1 || parameters[0].Name != protocol.ImageUpscaleScale || parameters[0].Enabled != nil || parameters[0].Default != 4 {
		t.Fatalf("unexpected saved parameters: %#v", parameters)
	}
	if values, err := resolveImageUpscaleValues(parameters, map[string]any{"scale": 4}); err != nil || values["scale"] != 4 {
		t.Fatalf("expected the configured scale to be accepted, got %v: %v", values, err)
	}
}

func TestImageUpscaleFallbackChoicesWithoutPluginEnum(t *testing.T) {
	definitions := []protocol.ImageParameter{
		{Name: protocol.ImageUpscaleScale, Label: "Scale", Type: "integer", Binding: "providerOptions.fixture-upscale.scale"},
		{Name: protocol.ImageUpscaleResolution, Label: "Resolution", Type: "string", Binding: "providerOptions.fixture-upscale.resolution"},
	}
	image := *DefaultModelCapabilityConfigForModel("fixture-upscale", "hd").Image
	profile, err := normalizeImageUpscaleCapability(image, definitions, "hd", nil)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "image")
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range []struct {
		name, binding string
		value         any
	}{
		{protocol.ImageUpscaleResolution, "resolution", "1080p"},
		{protocol.ImageUpscaleScale, "scale", 2},
		{protocol.ImageUpscaleScale, "scale", 4},
	} {
		values, err := resolveImageUpscaleValues(profile.Image.Parameters, map[string]any{choice.name: choice.value})
		if err != nil {
			t.Fatal(err)
		}
		intent := ModelRequestIntent{Capability: "image", Operation: protocol.ImageUpscaleOperation, Inputs: map[string]int{"image": 1}, Options: values}
		if match := MatchCapability(spec, intent); !match.Matched {
			t.Fatalf("%s fallback %v did not match: %v", choice.name, choice.value, match.Reasons)
		}
		request, err := protocol.ApplyImageParameters(protocol.GenerationRequest{Capability: protocol.CapabilityImage, ImageParameters: values}, definitions)
		if err != nil || request.ProviderOptions["fixture-upscale"][choice.binding] != choice.value {
			t.Fatalf("%s fallback %v was not mapped: %v, %v", choice.name, choice.value, request.ProviderOptions, err)
		}
	}
}

func TestImageUpscalePluginTask(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", t.TempDir())
	svc, db := newMediaRecoveryTestService(t)
	var err error
	svc.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime, err = newPluginRuntime(svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{
	  "apiVersion":"yingce.plugin/v2", "id":"fixture-upscale", "version":"1.0.0",
	  "name":"Fixture Upscale", "author":"Test", "documentation":"# Fixture",
	  "contributes":{"providers":[{
	    "id":"fixture-upscale", "label":"Fixture Upscale", "kind":"processing", "imageOperation":"upscale",
	    "capabilities":["image"], "scopes":["admin.system-channel","canvas"],
	    "auth":{"type":"none"},
	    "imageParameters":[
	      {"name":"scale","label":"Scale","type":"integer","values":[2,4],"default":2,"binding":"providerOptions.fixture-upscale.scale"},
	      {"name":"targetResolution","label":"Resolution","type":"string","values":["2K","4K"],"default":"2K","binding":"providerOptions.fixture-upscale.resolution"},
	      {"name":"upscaleModel","label":"Upscaler","type":"string","values":["Detail","Anime"],"required":true,"binding":"providerOptions.fixture-upscale.model"}
	    ],
	    "create":{"method":"POST","path":"/v1/upscale","body":{
	      "operation":{"$ref":"request.operation"},
	      "images":{"$map":{"from":{"$ref":"request.images"},"as":"image","in":{"$ref":"image.value"}}},
	      "width":{"$ref":"request.images.0.metadata.width"},
	      "height":{"$ref":"request.images.0.metadata.height"},
	      "scale":{"$omitEmpty":{"$ref":"request.providerOptions.fixture-upscale.scale"}},
	      "resolution":{"$omitEmpty":{"$ref":"request.providerOptions.fixture-upscale.resolution"}},
	      "model":{"$ref":"request.providerOptions.fixture-upscale.model"}
	    }},
	    "response":{"binaryPayload":true,"resultKind":"image"}
	  },{
	    "id":"fixture-cutout", "label":"Fixture Cutout", "kind":"processing",
	    "capabilities":["image"], "scopes":["admin.system-channel","canvas"],
	    "imageParameters":[{"name":"strength","label":"Strength","type":"integer","binding":"providerOptions.fixture-cutout.strength"}],
	    "create":{"method":"POST","path":"/v1/cutout"},
	    "response":{"binaryPayload":true,"resultKind":"image"}
	  }]}
	}`)
	if _, err := svc.InstallPlugin(testPluginPackage(t, manifest), "fixture.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	cutout := DefaultModelCapabilityConfigForModel("fixture-cutout", "cutout")
	cutout.Image.Processing = protocol.ImageUpscaleOperation
	cutout, err = NormalizeModelCapabilityConfigForModel("image", "fixture-cutout", "cutout", cutout, svc.protocolRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if cutout.Image.Processing != "" || !slices.ContainsFunc(cutout.Image.Parameters, func(field protocol.ImageParameter) bool { return field.Name == "strength" }) {
		t.Fatalf("generic processing acquired an upscale profile: %+v", cutout.Image)
	}
	catalog := svc.PluginProviderCatalog("admin.system-channel", "image", false)
	upscaleIndex := slices.IndexFunc(catalog, func(item PluginProviderCatalogItem) bool { return item.ID == "fixture-upscale" })
	if upscaleIndex < 0 {
		t.Fatal("upscale provider missing from registry catalog")
	}
	item := catalog[upscaleIndex]
	if item.ImageOperation != protocol.ImageUpscaleOperation || len(item.Releases) != 1 || item.Releases[0].ImageOperation != protocol.ImageUpscaleOperation {
		t.Fatalf("upscale operation missing from registry catalog: %+v", item)
	}
	requests := make(chan map[string]any, 2)
	picture := mediaTestPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if req.Method != http.MethodPost || req.URL.Path != "/v1/upscale" {
			t.Errorf("unexpected upstream request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Errorf("decode upstream request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- body
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer server.Close()
	channel := model.ModelChannel{ID: "upscale-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: server.URL}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	modelReq := ChannelModelRequest{ModelKey: "hd", Protocol: "fixture-upscale", Capability: "image", CapabilityConfig: DefaultModelCapabilityConfigForModel("fixture-upscale", "hd"), PriceTiers: []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true}}}
	channelModel, err := svc.SaveAdminChannelModel(admin, channel.ID, "", modelReq)
	if err != nil {
		t.Fatal(err)
	}
	userID := testGroupUserID(svc)
	image := model.Resource{ID: "source", UserID: userID, Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "source.png", MimeType: "image/png", Size: int64(len(picture))}
	if err := svc.repo.SaveResource(&image); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(svc.dataDir, "resources")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, image.ObjectKey), picture, 0600); err != nil {
		t.Fatal(err)
	}
	request := func(source string, values map[string]any) CreateTaskRequest {
		return CreateTaskRequest{Type: "canvas_image", Operation: "upscale", Input: map[string]any{
			"mode": "image", "config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey, "imageParameters": values},
			"referenceImages": []any{map[string]any{"storageKey": source}},
		}}
	}
	for _, bad := range []CreateTaskRequest{
		request("resource:source", map[string]any{"scale": 2, "targetResolution": "2K", "upscaleModel": "Detail"}),
		request("resource:source", map[string]any{"scale": 3, "upscaleModel": "Detail"}),
		request("resource:source", map[string]any{"scale": 2, "upscaleModel": "unknown"}),
		request("resource:source", map[string]any{"scale": 2}),
		request("resource:missing", map[string]any{"scale": 2, "upscaleModel": "Detail"}),
	} {
		if _, err := svc.CreateTask(userID, bad); err == nil {
			t.Fatal("accepted an invalid upscale task")
		}
	}
	for _, tc := range []struct {
		options map[string]any
		field   string
		value   any
		omitted string
		model   string
	}{
		{map[string]any{"scale": 4, "upscaleModel": "detail"}, "scale", float64(4), "resolution", "Detail"},
		{map[string]any{"targetResolution": "4k", "upscaleModel": "Anime"}, "resolution", "4K", "scale", "Anime"},
	} {
		if _, err := svc.QuoteChannelModel(userID, ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: ModelRequestIntent{Capability: "image", Operation: "upscale", Inputs: map[string]int{"image": 1, "video": 1, "audio": 1}, Options: tc.options}}); err != nil {
			t.Fatal(err)
		}
		req := request("resource:source", tc.options)
		req.Input["referenceVideos"] = []any{map[string]any{"storageKey": "resource:unused-video"}}
		req.Input["referenceAudios"] = []any{map[string]any{"storageKey": "resource:unused-audio"}}
		task, err := svc.CreateTask(userID, req)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := svc.repo.Task(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored.InputJSON, "resource:unused-") {
			t.Fatal("upscale task persisted unused media references")
		}
		result, _, err := svc.processTask(t.Context(), *stored)
		if err != nil {
			t.Fatal(err)
		}
		if images, _ := result["images"].([]any); len(images) != 1 {
			t.Fatalf("unexpected image result: %#v", result)
		}
		select {
		case body := <-requests:
			images, _ := body["images"].([]any)
			if body["operation"] != "upscale" || body["model"] != tc.model || body[tc.field] != tc.value || body[tc.omitted] != nil || len(images) != 1 {
				t.Fatalf("unexpected upstream request: %#v", body)
			}
			if body["width"] != float64(2) || body["height"] != float64(3) {
				t.Fatalf("upstream did not receive the dimensions of the legacy source image: %#v", body)
			}
			if value, ok := images[0].(string); !ok || !strings.HasPrefix(value, "data:image/png;base64,") {
				t.Fatalf("upstream did not receive the source image: %#v", images)
			}
		default:
			t.Fatal("upstream did not receive an upscale request")
		}
	}

	modelReq.ExpectedUpdatedAt, modelReq.ExpectedPriceVersion = channelModel.UpdatedAt, channelModel.PriceVersion
	modelReq.Protocol = "fixture-cutout"
	modelReq.CapabilityConfig = DefaultModelCapabilityConfigForModel(modelReq.Protocol, "hd")
	modelReq.ImageUpscaleDraft = &ImageUpscaleDraft{
		MaxImageBytes: 8 << 20,
		Parameters:    []protocol.ImageParameter{{Name: "scale", Label: "Scale", Type: "integer", Values: []any{4}, Default: 4}},
	}
	ordinary, err := svc.SaveAdminChannelModel(admin, channel.ID, channelModel.ID, modelReq)
	if err != nil {
		t.Fatal(err)
	}
	active, err := DecodeModelCapabilityConfig(ordinary.CapabilityConfigJSON)
	if err != nil || active == nil || active.Image == nil || active.Image.Processing != "" || slices.ContainsFunc(active.Image.Parameters, func(field protocol.ImageParameter) bool { return field.Name == "scale" }) {
		t.Fatalf("ordinary protocol received inactive parameters: %+v, %v", active, err)
	}
	modelReq.ExpectedUpdatedAt, modelReq.ExpectedPriceVersion = ordinary.UpdatedAt, ordinary.PriceVersion
	modelReq.ImageUpscaleDraft = nil
	if _, err := svc.SaveAdminChannelModel(admin, channel.ID, channelModel.ID, modelReq); err != nil {
		t.Fatal(err)
	}
	items, err := svc.AdminChannelModels(admin, channel.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("reload models: %+v, %v", items, err)
	}
	var draft ImageUpscaleDraft
	if err := json.Unmarshal(items[0].ImageUpscaleDraft, &draft); err != nil {
		t.Fatal(err)
	}
	if draft.MaxImageBytes != 8<<20 || len(draft.Parameters) != 1 || draft.Parameters[0].Default != float64(4) {
		t.Fatalf("unexpected saved draft: %+v", draft)
	}
	modelReq.ExpectedUpdatedAt, modelReq.ExpectedPriceVersion = items[0].UpdatedAt, items[0].PriceVersion
	modelReq.Protocol = "fixture-upscale"
	modelReq.CapabilityConfig = DefaultModelCapabilityConfigForModel(modelReq.Protocol, "hd")
	modelReq.CapabilityConfig.Image.Parameters = draft.Parameters
	modelReq.CapabilityConfig.Image.References.MaxImageBytes = draft.MaxImageBytes
	restored, err := svc.SaveAdminChannelModel(admin, channel.ID, channelModel.ID, modelReq)
	if err != nil {
		t.Fatal(err)
	}
	active, err = DecodeModelCapabilityConfig(restored.CapabilityConfigJSON)
	if err != nil || active == nil || active.Image == nil || active.Image.Processing != protocol.ImageUpscaleOperation || active.Image.References.MaxImageBytes != 8<<20 || !slices.ContainsFunc(active.Image.Parameters, func(field protocol.ImageParameter) bool {
		return field.Name == "scale" && len(field.Values) == 1 && field.Default == float64(4)
	}) {
		t.Fatalf("upscale settings were not restored: %+v, %v", active, err)
	}
}
