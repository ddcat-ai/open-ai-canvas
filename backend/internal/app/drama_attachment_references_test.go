package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestDramaReferenceAttachmentsFromPreviewToProvider(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, fake := newDramaTestService(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v2","id":"plain-attachments","name":"Attachments","version":"1.0.0",
		"contributes":{"providers":[{"id":"plain-attachments","label":"Attachments","capabilities":["video"],"scopes":["canvas"],
		"create":{"method":"POST","path":"/jobs","contentType":"application/json","body":{"model":{"$ref":"request.model"},"prompt":{"$ref":"request.prompt"},"attachments":{"$map":{"from":{"$ref":"request.images"},"as":"image","in":{"$ref":"image.url"}}}}},
		"response":{"status":{"$ref":"response.status"},"videos":{"$ref":"response.url"}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime = &pluginRuntime{registry: registry}
	if err := fake.db.Model(&model.ChannelModel{}).Where("id = ?", "drama-video").Updates(map[string]any{"protocol": adapter.Metadata().ID, "provider_model_key": "manual-upstream-model"}).Error; err != nil {
		t.Fatal(err)
	}
	settings := DramaSettings{Models: fakeDramaModels}
	settings.AspectRatio = "9:16"
	references := []DramaSegmentReference{
		{CastID: "hero-evening", Label: "参考图1", Name: "沈宁·夜行装", Kind: "character"},
		{CastID: "hero-day", Label: "参考图2", Name: "沈宁·便装", Kind: "character"},
		{ResourceID: fake.resource("usr-drama", "image", "image/png"), Label: "参考图3", Name: "路口参考图 12.png", Kind: "image"},
	}
	casts := map[string]model.DramaCast{}
	for _, reference := range references[:2] {
		casts[reference.CastID] = model.DramaCast{ID: reference.CastID, Kind: reference.Kind, Name: reference.Name, Locked: true, ImageStatus: model.DramaMediaReady, ImageResourceID: fake.resource("usr-drama", "image", "image/png")}
	}
	draft := dramaSegmentDraft{view: DramaSegmentView{DurationMs: 5000, Request: DramaSegmentRequest{References: references}}}
	body := "沈宁穿夜行装从街角离开。"
	segment := model.DramaSegment{VideoPrompt: "参考图1走出路口。", VideoPromptOverride: body}
	preview, media, _, err := svc.prepareDramaSegment(settings, draft, segment, nil, casts)
	if err != nil || !preview.ReferenceAttachmentsOnly || len(media) != len(references) || len(preview.References) != len(references) {
		t.Fatalf("prepare attachments: %+v, %d media, %v", preview, len(media), err)
	}
	if !strings.Contains(preview.Header, "沈宁·夜行装（已锁定形象") || !strings.Contains(preview.Header, "沈宁·便装") || !strings.Contains(preview.Header, "路口参考图 12.png") || strings.Contains(preview.Header, "参考图1：") {
		t.Fatalf("attachment header: %s", preview.Header)
	}
	var images []providerMedia
	var urls []string
	for index, reference := range references {
		item := media[index].(map[string]any)
		if !preview.References[index].Sent || preview.References[index].Label != reference.Label || item["id"] != dramaReferenceMediaID(reference) || item["name"] != reference.Name {
			t.Fatalf("attachment %d lost its identity: %+v %+v", index, preview.References[index], item)
		}
		storageKey := stringValue(item["storageKey"])
		resourceID := reference.ResourceID
		if reference.CastID != "" {
			resourceID = casts[reference.CastID].ImageResourceID
		}
		if storageKey != "resource:"+resourceID {
			t.Fatalf("attachment %d points at %q instead of %q", index, storageKey, resourceID)
		}
		url := "https://assets.example/" + resourceID + ".png"
		urls = append(urls, url)
		images = append(images, providerMedia{ID: stringValue(item["id"]), Name: stringValue(item["name"]), URL: url})
	}
	var payload struct {
		Model       string   `json:"model"`
		Prompt      string   `json:"prompt"`
		Attachments []string `json:"attachments"`
	}
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method + " " + request.URL.Path {
		case "POST /v1/jobs":
			posts++
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			writer.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(writer, `{"status":"succeeded","url":"http://%s/video.mp4"}`, request.Host)
		case "GET /video.mp4":
			writer.Header().Set("Content-Type", "video/mp4")
			fmt.Fprint(writer, "video")
		default:
			t.Errorf("unexpected upstream request %s %s", request.Method, request.URL.Path)
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	input := canvasGenerationInput{Mode: "video", Config: providerConfig{InterfaceType: adapter.Metadata().ID, Model: "manual-upstream-model", BaseURL: server.URL}, ReferenceImages: images, Metadata: map[string]any{"videoEditOperation": preview.Operation}}
	header := preview.bindVideoReferences(input.Metadata)
	input.Prompt = header + "\n\n" + body
	if _, err := runProtocolAdapterTaskWithPolicy(t.Context(), input, adapter, fastVideoPollPolicy()); err != nil {
		t.Fatal(err)
	}
	if posts != 1 || payload.Model != input.Config.Model || payload.Prompt != input.Prompt || !reflect.DeepEqual(payload.Attachments, urls) {
		t.Fatalf("unexpected upstream payload (%d posts): %+v", posts, payload)
	}
	segment.VideoPromptOverride = "@图片 2 转身。"
	preview, _, _, err = svc.prepareDramaSegment(settings, draft, segment, nil, casts)
	if err == nil || !strings.Contains(preview.Warning, "参考图2（沈宁·便装）") || !strings.Contains(preview.Warning, "未声明参考图编号规则") {
		t.Fatalf("numbered override must identify the attachment: %q, %v", preview.Warning, err)
	}
	input.Prompt = header + "\n\n" + segment.VideoPromptOverride
	if _, err := runProtocolAdapterTaskWithPolicy(t.Context(), input, adapter, fastVideoPollPolicy()); err == nil || !strings.Contains(err.Error(), "参考图2") || strings.Contains(err.Error(), "参考图12") || posts != 1 {
		t.Fatalf("numbered task bypassed the worker guard or included a filename: %d posts, %v", posts, err)
	}
	segment.VideoPromptOverride = "参考图7入场。"
	preview, _, _, err = svc.prepareDramaSegment(settings, draft, segment, nil, casts)
	if err == nil || !reflect.DeepEqual(preview.UnknownReferences, []string{"参考图7"}) || !strings.Contains(preview.Warning, "改为角色、造型或场景名称") {
		t.Fatalf("out-of-range attachment reference: %q, %v", preview.Warning, err)
	}
	if err := fake.db.Model(&model.ChannelModel{}).Where("id = ?", "drama-video").Update("protocol", "unresolved-plugin").Error; err != nil {
		t.Fatal(err)
	}
	preview, _, _, err = svc.prepareDramaSegment(settings, draft, model.DramaSegment{VideoPrompt: body}, nil, casts)
	if err == nil || preview.ReferenceAttachmentsOnly {
		t.Fatalf("unresolved protocol accepted as an attachment provider: %+v, %v", preview, err)
	}
}
