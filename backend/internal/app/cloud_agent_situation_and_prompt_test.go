package app

import (
	"encoding/json"
	"strings"
	"testing"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
)

func TestCloudAgentNormalizeReferenceMentionsLongestFirstAndCharacterSlots(t *testing.T) {
	refs := map[string]any{
		"referenceImages": []any{
			map[string]any{"storageKey": "k-1", "name": "李", "canvasReferenceKind": "character"},
			map[string]any{"storageKey": "k-2", "name": "李浩", "canvasReferenceKind": "character"},
			map[string]any{"storageKey": "k-3", "name": "油灯"},
		},
	}
	got, err := cloudAgentNormalizeReferenceMentions("请@李浩靠近@油灯，把账册交给@角色1（@李）。", refs)
	want := "请@图片2靠近@图片3，把账册交给@图片1（@图片1）。"
	if err != nil || got != want {
		t.Fatalf("normalized prompt = %q, want %q, err %v", got, want, err)
	}
}

func TestCloudAgentBoardRowPromptCompilesStructuredFieldsWithPrimary(t *testing.T) {
	rows := []map[string]any{
		{
			"id":            "row-1",
			"continuityOut": "人物站位在案后朝画右，手指压着纸边。",
		},
		{
			"id":                    "row-2",
			"continuityFromRowId":   "row-1",
			"videoMotionPrompt":     "近景慢推，手背一拨将草图推回案沿。",
			"shotSize":              "近景",
			"camera":                "慢推",
			"motion":                "草图顺桌面滑开",
			"lightingAndAtmosphere": "窗侧天光与油灯暖光对比",
			"performanceBlocking":   "眼神从纸面抬起停在对方指节上",
			"dialogue":              `李浩（冷压声音）："不批。"`,
			"audioEffects":          "纸张摩擦轻响与窗外风声",
		},
	}
	got := cloudAgentBoardRowPrompt(rows, 1, "videoMotionPrompt")
	for _, want := range []string{
		"近景慢推，手背一拨将草图推回案沿。",
		"草图顺桌面滑开",
		"窗侧天光与油灯暖光对比",
		"眼神从纸面抬起停在对方指节上",
		`李浩（冷压声音）："不批。"`,
		"纸张摩擦轻响与窗外风声",
		"承接上镜：人物站位在案后朝画右，手指压着纸边。",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("compiled board row prompt missing %q:\n%s", want, got)
		}
	}
	// Primary already starts with "近景" and contains "慢推"; neither should duplicate in extras.
	if strings.Count(got, "近景") != 1 || strings.Count(got, "慢推") != 1 {
		t.Fatalf("unexpected duplicate shotSize/camera in compiled prompt:\n%s", got)
	}
}

func TestCloudAgentCanvasCatalogIncludesHashSummaryCharactersAndDiagnostics(t *testing.T) {
	doc := map[string]any{
		"nodes": []map[string]any{
			{"id": "focus", "type": "text", "title": "当前场景"},
			{"id": "neighbor", "type": "image", "title": "破损参考图", "metadata": map[string]any{"taskStatus": "failed"}},
			{"id": "actor-remote", "type": "text", "title": "李浩", "metadata": map[string]any{"workflowKind": "character", "characterAssetId": "char-lihao"}},
			{"id": "story-incomplete", "type": "script", "title": "待补分镜", "metadata": map[string]any{"storyboard": map[string]any{"rows": []any{map[string]any{"id": "r1"}, map[string]any{"id": "r2", "videoPrompt": "已有运动"}}}}},
		},
		"connections": []map[string]any{{"fromNodeId": "focus", "toNodeId": "neighbor"}},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cloudAgentCanvasSummary(&model.CanvasProject{PayloadJSON: string(raw)}, "focus")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		CanvasSnapshotHash string           `json:"canvasSnapshotHash"`
		SummaryByType      map[string]int   `json:"summaryByType"`
		CharacterIndex     []map[string]any `json:"characterIndex"`
		Diagnostics        []map[string]any `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(summary), &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.CanvasSnapshotHash != cloudAgentCanvasHash(doc) {
		t.Fatalf("canvasSnapshotHash = %q, want %q", catalog.CanvasSnapshotHash, cloudAgentCanvasHash(doc))
	}
	if catalog.SummaryByType["character"] != 1 || catalog.SummaryByType["image"] != 1 || catalog.SummaryByType["script"] != 1 || catalog.SummaryByType["text"] != 1 {
		t.Fatalf("unexpected summaryByType: %+v", catalog.SummaryByType)
	}
	if len(catalog.CharacterIndex) != 1 || catalog.CharacterIndex[0]["id"] != "actor-remote" || catalog.CharacterIndex[0]["characterAssetId"] != "char-lihao" {
		t.Fatalf("unexpected characterIndex: %+v", catalog.CharacterIndex)
	}
	if len(catalog.Diagnostics) != 2 {
		t.Fatalf("diagnostics len = %d, want 2: %+v", len(catalog.Diagnostics), catalog.Diagnostics)
	}
}

func TestRefreshCloudAgentPiCanvasCatalogUpdatesOnCanvasRevision(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	canvas := model.CanvasProject{
		ID:          "agent-canvas",
		UserID:      "user",
		ProjectID:   "project-1",
		Title:       "态势同步画布",
		Revision:    1,
		PayloadJSON: `{"nodes":[{"id":"seed","type":"text","title":"旧节点"}],"connections":[]}`,
	}
	if err := db.Create(&model.Project{ID: canvas.ProjectID, UserID: canvas.UserID, Name: "测试项目"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}

	req := agentTestRequest()
	req.FocusNodeIDs = []string{"seed"}
	run, err := service.CreateCloudAgentRun(canvas.UserID, req, "")
	if err != nil {
		t.Fatal(err)
	}
	_, state := agentInterjectionState(t, service, run.ID)
	if state.CatalogRevision != 1 {
		t.Fatalf("initial CatalogRevision = %d, want 1", state.CatalogRevision)
	}

	// Same revision with Pi transcript missing canvas_catalog should restore stored catalog without hitting revision bump.
	step1Canonical := canonicalAgentRequest{Messages: []map[string]any{{"role": "user", "content": req.Prompt}}}
	service.refreshCloudAgentPiCanvasCatalog(canvas.UserID, &step1Canonical, &state)
	if got := cloudAgentContextSourceContent(step1Canonical.Messages, "canvas_catalog"); !strings.Contains(got, "旧节点") {
		t.Fatalf("expected stored catalog to be attached, got %q", got)
	}

	// Advance canvas revision and delete the old focus node so fallback-to-full-catalog is also exercised.
	if err := db.Model(&model.CanvasProject{}).Where("id = ?", canvas.ID).Updates(map[string]any{
		"revision":     2,
		"payload_json": `{"nodes":[{"id":"new-board","type":"script","title":"新分镜表"}],"connections":[]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	step2Canonical := canonicalAgentRequest{Messages: []map[string]any{
		{"role": "user", "content": req.Prompt},
		{"role": "assistant", "content": "working"},
		{"role": "user", "content": "continue"},
	}}
	service.refreshCloudAgentPiCanvasCatalog(canvas.UserID, &step2Canonical, &state)
	if state.CatalogRevision != 2 {
		t.Fatalf("updated CatalogRevision = %d, want 2", state.CatalogRevision)
	}
	refreshed := cloudAgentContextSourceContent(step2Canonical.Messages, "canvas_catalog")
	if !strings.Contains(refreshed, "新分镜表") || strings.Contains(refreshed, "旧节点") {
		t.Fatalf("expected refreshed live catalog in canonical messages, got %q", refreshed)
	}
}

func TestModelCapabilityMismatchErrorPropagatesAllowedValuesAndExamplesToToolResult(t *testing.T) {
	minSec, maxSec := 4.0, 15.0
	spec := CapabilitySpec{
		Capability: "video",
		Options: map[string]OptionConstraint{
			"size":         {Values: []any{"16:9", "9:16"}},
			"videoSeconds": {Min: &minSec, Max: &maxSec},
		},
	}
	match := MatchCapability(spec, ModelRequestIntent{
		Capability: "video",
		Options:    map[string]any{"size": "4:3"},
	})
	wrapped := cloudAgentWrapMediaAdmissionError(modelCapabilityMismatchError(match))
	state := &cloudAgentRuntime{
		Request: CloudAgentRequest{PermissionMode: "auto", ContextScope: []string{"canvas"}},
		Events:  []CloudAgentEvent{},
	}
	call := cloudAgentCall{ID: "call-media"}
	call.Function.Name = agenttool.GenerateMedia
	cloudAgentToolResult("run-1", state, call, nil, wrapped)

	last := state.Canonical.Messages[len(state.Canonical.Messages)-1]
	var detail map[string]any
	if err := json.Unmarshal([]byte(stringValue(last["content"])), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["field"] != "size" {
		t.Fatalf("field = %#v, want size", detail["field"])
	}
	allowed, _ := detail["allowedValues"].([]any)
	if len(allowed) != 2 || allowed[0] != "16:9" || allowed[1] != "9:16" {
		t.Fatalf("allowedValues = %#v, want [16:9 9:16]", detail["allowedValues"])
	}
	if _, ok := detail["exampleArguments"].(map[string]any); !ok {
		t.Fatalf("expected generate_media exampleArguments in tool error detail: %#v", detail)
	}

	for _, toolName := range []string{agenttool.CanvasCreateStoryboard, agenttool.CanvasEditStoryboard, agenttool.CanvasBuildBoard} {
		s := &cloudAgentRuntime{Request: CloudAgentRequest{PermissionMode: "auto", ContextScope: []string{"canvas"}}, Events: []CloudAgentEvent{}}
		c := cloudAgentCall{ID: "call-" + toolName}
		c.Function.Name = toolName
		cloudAgentToolResult("run-2", s, c, nil, cloudAgentFieldError("rows", "invalid_value", "字段格式错误"))
		var out map[string]any
		if err := json.Unmarshal([]byte(stringValue(s.Canonical.Messages[len(s.Canonical.Messages)-1]["content"])), &out); err != nil {
			t.Fatal(err)
		}
		if _, ok := out["exampleArguments"].(map[string]any); !ok {
			t.Fatalf("%s missing exampleArguments in %#v", toolName, out)
		}
	}
}

func TestDramaWritingSkillForStepMergesBundledSeedanceReferences(t *testing.T) {
	service, upstream := newDramaTestService(t)
	service.dataDir = t.TempDir()
	const memberID = "usr-skill-merge"
	if err := upstream.db.Create(&model.User{ID: memberID, Username: memberID, Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	for _, skillID := range []string{"yingce-short-drama-workflow", "zen-drama-video-prompts"} {
		if _, err := service.SetSkillAdded(memberID, skillID, true); err != nil {
			t.Fatal(err)
		}
	}

	studioPrompt, err := service.dramaWritingSkillForStep(memberID, &DramaSkillRef{SkillID: "yingce-short-drama-workflow", Path: "SKILL.md"}, DramaStepPrompt, "视频提示词", nil)
	if err != nil || studioPrompt == nil {
		t.Fatalf("yingce-short-drama-workflow prompt merge failed: %v", err)
	}
	studioGuide, err := service.SkillPackageFile(memberID, "yingce-short-drama-workflow", "references/studio-segment-prompt.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(studioPrompt.Content, strings.TrimSpace(studioGuide.Content)) {
		t.Fatalf("studio segment prompt reference was not merged into SKILL.md")
	}

	profile := &dramaVideoProfile{video: &VideoCapabilityConfig{providerID: "volcengine-ark-seedance", providerModel: "doubao-seedance-2.5"}}
	zenSeedance, err := service.dramaWritingSkillForStep(memberID, &DramaSkillRef{SkillID: "zen-drama-video-prompts", Path: "SKILL.md"}, DramaStepPrompt, "视频提示词", profile)
	if err != nil || zenSeedance == nil {
		t.Fatalf("zen-drama-video-prompts merge failed: %v", err)
	}
	for _, relPath := range []string{"references/seedance-2.5.md", "references/performance-action-timing.md", "references/camera-audio-continuity.md"} {
		file, fileErr := service.SkillPackageFile(memberID, "zen-drama-video-prompts", relPath)
		if fileErr != nil {
			t.Fatal(fileErr)
		}
		if !strings.Contains(zenSeedance.Content, strings.TrimSpace(file.Content)) {
			t.Errorf("zen-drama-video-prompts SKILL.md missing merged %s", relPath)
		}
	}
	// Verify non-Seedance video target omits seedance-2.5.md while keeping performance/camera guides.
	nonSeedance, err := service.dramaWritingSkillForStep(memberID, &DramaSkillRef{SkillID: "zen-drama-video-prompts", Path: "SKILL.md"}, DramaStepPrompt, "视频提示词", &dramaVideoProfile{video: &VideoCapabilityConfig{providerID: "other-video"}})
	if err != nil || nonSeedance == nil {
		t.Fatalf("non-seedance merge failed: %v", err)
	}
	seedanceDoc, _ := service.SkillPackageFile(memberID, "zen-drama-video-prompts", "references/seedance-2.5.md")
	perfDoc, _ := service.SkillPackageFile(memberID, "zen-drama-video-prompts", "references/performance-action-timing.md")
	if strings.Contains(nonSeedance.Content, strings.TrimSpace(seedanceDoc.Content)) || !strings.Contains(nonSeedance.Content, strings.TrimSpace(perfDoc.Content)) {
		t.Fatalf("unexpected Seedance conditional merge result for non-Seedance target")
	}
}
