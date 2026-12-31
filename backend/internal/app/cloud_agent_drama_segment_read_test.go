package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/model"
)

func TestCloudAgentDramaReadsSelectedSegmentAndReferenceDelivery(t *testing.T) {
	service, media := newDramaTestService(t)
	project := createTestDrama(t, service, DramaReviewSample).Project.ID
	runDramaTicks(t, service, project, 24)
	summary, err := service.DramaSummary("usr-drama", project)
	if err != nil {
		t.Fatal(err)
	}
	episode := summary.Episodes[0].ID
	rows, err := service.repo.DramaSegments(episode)
	if err != nil || len(rows) == 0 {
		t.Fatalf("missing drama segments: %v", err)
	}
	canvasDoc := map[string]any{"nodes": []map[string]any{
		{"id": "clip", "type": "video", "metadata": map[string]any{"dramaRef": map[string]any{"projectId": project, "kind": "segment", "id": rows[0].ID, "episodeId": episode, "segmentIndex": 0}}},
		{"id": "unrelated", "type": "video", "metadata": map[string]any{"dramaRef": map[string]any{"projectId": project, "kind": "segment", "id": "other-segment"}}},
	}, "connections": []any{}}
	canvasJSON, err := json.Marshal(canvasDoc)
	if err != nil {
		t.Fatal(err)
	}
	if err := media.db.Create(&model.CanvasProject{ID: "segment-canvas", UserID: "usr-drama", ProjectID: project, PayloadJSON: string(canvasJSON)}).Error; err != nil {
		t.Fatal(err)
	}
	video := dramaVideoFixture()
	video.References.MaxImages = 2
	setDramaVideoCapability(t, service, media, video)
	casts, err := service.DramaCasts("usr-drama", project)
	if err != nil || len(casts) < 2 {
		t.Fatalf("missing drama casts: %v", err)
	}
	chosen := []string{casts[0].ID, casts[1].ID}
	castImage := media.resource("usr-drama", "image", "image/png")
	if err := media.db.Model(&model.DramaCast{}).Where("id = ?", chosen[0]).Updates(map[string]any{"image_resource_id": castImage, "image_status": model.DramaMediaReady}).Error; err != nil {
		t.Fatal(err)
	}
	if err := media.db.Model(&model.DramaCast{}).Where("id = ?", chosen[1]).Updates(map[string]any{"image_resource_id": "", "image_status": model.DramaMediaFailed}).Error; err != nil {
		t.Fatal(err)
	}
	photos := []model.DramaReferenceImage{{ResourceID: media.resource("usr-drama", "image", "image/png"), Name: "夜景"}, {ResourceID: media.resource("usr-drama", "image", "image/png"), Name: "光线"}}
	prompt := strings.Repeat("夜雨落下。", 2000) + "必须保留的收尾动作。"
	if err := service.UpdateDramaSegment("usr-drama", project, episode, 0, UpdateDramaSegmentRequest{ReferenceCastIDs: &chosen, ReferenceImages: &photos, VideoPromptOverride: &prompt}); err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "segment-canvas"}}
	read := func(user string, args map[string]any) (map[string]any, error) {
		call := cloudAgentStoryboardCall(t, "drama_get_context", "segment-read", args)
		value, err := cloudAgentReadTool(service.repo, user, state, call, service)
		if err != nil {
			return nil, err
		}
		return value.(map[string]any), nil
	}
	directory, err := read("usr-drama", map[string]any{"episodeNumber": 1})
	if err != nil {
		t.Fatal(err)
	}
	row := directory["episode"].(map[string]any)["segments"].([]map[string]any)[0]
	if row["prompt"] != nil || row["promptTruncated"] != true || row["promptChars"] != utf8.RuneCountInString(prompt) || row["promptPreview"] != truncateRunes(prompt, 300) {
		t.Fatalf("episode did not mark its preview: %#v", row)
	}
	detailed, err := read("usr-drama", map[string]any{"episodeNumber": 1, "segmentIndex": 0})
	if err != nil {
		t.Fatal(err)
	}
	segment := detailed["segment"].(map[string]any)
	bound := detailed["boundNodes"].([]map[string]any)
	if segment["prompt"] != prompt || segment["customPrompt"] != true || segment["promptTruncated"] != false || segment["promptRedacted"] != false || segment["id"] != rows[0].ID || len(bound) != 1 || bound[0]["nodeId"] != "clip" || detailed["casts"] != nil || detailed["episode"].(map[string]any)["segments"] != nil {
		t.Fatal("targeted read lost its effective body, stable identity or canvas scope")
	}
	request := segment["request"].(map[string]any)
	refs := request["references"].([]map[string]any)
	if request["referencesComplete"] != false || request["referenceNodeIds"] != nil || !slices.Equal(request["unavailableProjectReferences"].([]string), []string{"参考图2", "参考图4"}) || !slices.Equal(request["missingCanvasReferences"].([]string), []string{"参考图1", "参考图3"}) {
		t.Fatalf("project readiness and canvas projection were conflated: %+v", request)
	}
	if len(refs) != 4 || request["referenceCapacity"] != 2 || request["modelMaxImages"] != 2 || !strings.Contains(stringValue(request["warning"]), "上限") {
		t.Fatalf("request limits differ from the video workflow: %+v", request)
	}
	for index, want := range []struct {
		label, source, castID string
		ready, sent           bool
	}{{"参考图1", "cast", chosen[0], true, true}, {"参考图2", "cast", chosen[1], false, false}, {"参考图3", "custom", "", true, true}, {"参考图4", "custom", "", true, false}} {
		ref := refs[index]
		if ref["label"] != want.label || ref["source"] != want.source || stringValue(ref["castId"]) != want.castID || ref["ready"] != want.ready || ref["sent"] != want.sent {
			t.Fatalf("wrong reference %d: %+v", index, ref)
		}
	}
	call := cloudAgentStoryboardCall(t, "drama_get_context", "model-delivery", map[string]any{"episodeId": episode, "segmentIndex": 0})
	cloudAgentToolResult("read-run", state, call, detailed, nil)
	modelResult := cloudAgentPiToolResult(call, stringValue(state.Canonical.Messages[len(state.Canonical.Messages)-1]["content"]))
	var received struct {
		Segment struct{ Prompt string }
	}
	if err := json.Unmarshal([]byte(stringValue(modelResult["content"])), &received); err != nil || received.Segment.Prompt != prompt {
		t.Fatalf("model-facing tool message omitted part of the selected prompt: %v", err)
	}
	for _, test := range []struct {
		args  map[string]any
		field string
	}{
		{map[string]any{"segmentIndex": 0}, "segmentIndex"}, {map[string]any{"episodeNumber": 1, "segmentIndex": -1}, "segmentIndex"},
		{map[string]any{"episodeId": episode, "segmentIndex": 1000}, "segmentIndex"}, {map[string]any{"episodeNumber": 0}, "episodeNumber"},
		{map[string]any{"episodeId": "other-episode", "segmentIndex": 0}, "episodeId"}, {map[string]any{"episodeNumber": 1, "episodeId": episode}, "episodeNumber"},
	} {
		_, err := read("usr-drama", test.args)
		var field *cloudAgentFieldArgumentError
		if !errors.As(err, &field) || field.Field != test.field {
			t.Fatalf("%+v should report %s, got %v", test.args, test.field, err)
		}
	}
	if _, err := read("other-user", map[string]any{"episodeId": episode, "segmentIndex": 0}); err == nil {
		t.Fatal("another account could read a segment")
	}
	if err := media.db.Model(&model.Resource{}).Where("id = ?", photos[0].ResourceID).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	private := "夜景 https://private.invalid/path?token=private-url token=private-key"
	if err := service.UpdateDramaSegment("usr-drama", project, episode, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &private}); err != nil {
		t.Fatal(err)
	}
	value, err := read("usr-drama", map[string]any{"episodeId": episode, "segmentIndex": 0})
	if err != nil {
		t.Fatal(err)
	}
	segment = value["segment"].(map[string]any)
	third := segment["request"].(map[string]any)["references"].([]map[string]any)[2]
	encoded, err := json.Marshal(value)
	if err != nil || third["ready"] != false || third["sent"] != false || segment["promptRedacted"] != true {
		t.Fatalf("sensitive content or unavailable reference reported as intact: %v %+v", err, third)
	}
	for _, hidden := range []string{"private.invalid", "private-url", "private-key", castImage, photos[0].ResourceID, photos[1].ResourceID, "storageKey", "publicUrl"} {
		if strings.Contains(string(encoded), hidden) {
			t.Fatalf("segment read exposed %s", hidden)
		}
	}
}

func TestCloudAgentDramaReadsCanvasReferenceOrderAndFirstFrame(t *testing.T) {
	service, media := newDramaTestService(t)
	project := createTestDrama(t, service, DramaReviewSample).Project.ID
	runDramaTicks(t, service, project, 24)
	summary, err := service.DramaSummary("usr-drama", project)
	if err != nil {
		t.Fatal(err)
	}
	episode := summary.Episodes[0].ID
	rows, err := service.repo.DramaSegments(episode)
	if err != nil || len(rows) < 2 {
		t.Fatalf("missing adjacent segments: %v", err)
	}
	firstPhoto, secondPhoto := media.resource("usr-drama", "image", "image/png"), media.resource("usr-drama", "image", "image/png")
	tail := media.resource("usr-drama", "image", "image/png")
	photos := []model.DramaReferenceImage{{ResourceID: firstPhoto, Name: "开场"}, {ResourceID: secondPhoto, Name: "道具"}}
	emptyCasts, emptyPhotos := []string{}, []model.DramaReferenceImage{}
	prompt := "保持现有画面。"
	for index, images := range [][]model.DramaReferenceImage{photos, emptyPhotos} {
		if err := service.UpdateDramaSegment("usr-drama", project, episode, index, UpdateDramaSegmentRequest{ReferenceCastIDs: &emptyCasts, ReferenceImages: &images, AudioCastIDs: &emptyCasts, VideoPromptOverride: &prompt}); err != nil {
			t.Fatal(err)
		}
	}
	nodes := []map[string]any{}
	imageNode := func(id, resource string) map[string]any {
		return map[string]any{"id": id, "type": "image", "metadata": map[string]any{"storageKey": "resource:" + resource}}
	}
	nodes = append(nodes, imageNode("z-first", firstPhoto), imageNode("tail", tail))
	encodeCanvas := func() string {
		raw, err := json.Marshal(map[string]any{"id": "input-canvas", "projectId": project, "title": "精修画布", "nodes": nodes, "connections": []any{}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	canvas := &model.CanvasProject{ID: "input-canvas", ProjectID: project, UserID: "usr-drama", PayloadJSON: encodeCanvas()}
	if err := media.db.Create(canvas).Error; err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: canvas.ID}}
	readRequest := func(index int) map[string]any {
		call := cloudAgentStoryboardCall(t, "drama_get_context", "detail", map[string]any{"episodeId": episode, "segmentIndex": index})
		value, err := cloudAgentReadTool(service.repo, "usr-drama", state, call, service)
		if err != nil {
			t.Fatal(err)
		}
		segment := value.(map[string]any)["segment"].(map[string]any)
		target := segment["videoTarget"].(map[string]any)
		if target["kind"] != "drama_segment" || target["episodeId"] != episode || target["segmentIndex"] != index {
			t.Fatalf("target does not identify this segment: %+v", target)
		}
		return segment["request"].(map[string]any)
	}
	partial := readRequest(0)
	if partial["referencesComplete"] != false || partial["referenceNodeIds"] != nil || !slices.Equal(partial["missingCanvasReferences"].([]string), []string{"参考图2"}) || partial["references"].([]map[string]any)[0]["canvasNodeId"] != "z-first" {
		t.Fatalf("partial delivery presented an incomplete model selection: %+v", partial)
	}
	before := canvas.PayloadJSON
	nodes = append(nodes, imageNode("a-second", secondPhoto))
	canvas.PayloadJSON = encodeCanvas()
	if err := saveCreationCanvasWithHistory(service.repo, canvas, before); err != nil {
		t.Fatal(err)
	}
	complete := readRequest(0)
	if complete["referencesComplete"] != true || !slices.Equal(complete["referenceNodeIds"].([]string), []string{"z-first", "a-second"}) || complete["firstFrame"].(map[string]any)["required"] != false {
		t.Fatalf("canvas reference IDs do not preserve the project's order: %+v", complete)
	}
	setPrevious := func(status, frame string) {
		if err := media.db.Model(&model.DramaSegment{}).Where("id = ?", rows[0].ID).Updates(map[string]any{"video_status": status, "tail_frame_resource_id": frame}).Error; err != nil {
			t.Fatal(err)
		}
	}
	setPrevious(model.DramaMediaQueued, "")
	pending := readRequest(1)
	if frame := pending["firstFrame"].(map[string]any); frame["required"] != true || frame["pending"] != true || frame["ready"] != false || pending["referencesComplete"] != false || pending["referenceNodeIds"] != nil {
		t.Fatalf("missing previous tail reported as usable: %+v", pending)
	}
	setPrevious(model.DramaMediaReady, tail)
	resolved := readRequest(1)
	if frame := resolved["firstFrame"].(map[string]any); frame["ready"] != true || frame["pending"] != false || frame["canvasNodeId"] != "tail" || resolved["referencesComplete"] != true || !slices.Equal(resolved["referenceNodeIds"].([]string), []string{"tail"}) {
		t.Fatalf("ready previous tail was not matched to its canvas node: %+v", resolved)
	}
}
