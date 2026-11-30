package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/model"
)

func TestCloudAgentMixedCanvasReadsUnsupportedNodesWithoutGrantingCapabilities(t *testing.T) {
	nodes := []map[string]any{{"id": "text", "type": "text", "metadata": map[string]any{"content": "readable"}}}
	for _, kind := range []string{"ai-art-critique", "config", "drawing", "future-plugin"} {
		nodes = append(nodes, map[string]any{"id": kind, "type": kind, "title": "插件节点", "position": map[string]any{"x": 10.0, "y": 20.0}, "metadata": map[string]any{"content": "PRIVATE_SENTINEL", "apiKey": "PRIVATE_SENTINEL"}})
		if _, supported := cloudAgentNodeCapabilityForType(kind); supported {
			t.Fatalf("unsupported type gained write capability: %s", kind)
		}
		if err := validateCreationOps([]CreationCanvasOp{{Type: "add_node", ID: "new", NodeType: kind}}); err == nil {
			t.Fatalf("unsupported creation accepted: %s", kind)
		}
		if _, _, err := cloudAgentReferenceDescriptor(nodes[len(nodes)-1]); err == nil {
			t.Fatalf("unsupported media reference accepted: %s", kind)
		}
		if err := validateCloudAgentConnection(nodes, kind, "text"); err == nil {
			t.Fatalf("unsupported connection accepted: %s", kind)
		}
	}
	doc := map[string]any{"nodes": nodes, "connections": []map[string]any{{"id": "edge", "fromNodeId": "drawing", "toNodeId": "text"}}}
	raw, _ := json.Marshal(doc)
	summary, err := cloudAgentCanvasSummary(&model.CanvasProject{PayloadJSON: string(raw)})
	if err != nil || strings.Contains(summary, "PRIVATE_SENTINEL") || !strings.Contains(summary, `"agentSupported":false`) {
		t.Fatalf("mixed summary failed or leaked metadata: %v", err)
	}
	for _, ids := range [][]string{nil, {"drawing", "config"}} {
		view, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 0, ids, 0)
		if err != nil {
			t.Fatal(err)
		}
		result := view.(map[string]any)
		encoded, _ := json.Marshal(result)
		if strings.Contains(string(encoded), "PRIVATE_SENTINEL") || result["snapshotHash"] != cloudAgentCanvasHash(doc) || len(result["connections"].([]any)) != 1 {
			t.Fatal("unsafe projection or lost snapshot/connection")
		}
		want := len(nodes)
		if ids != nil {
			want = len(ids)
		}
		if len(result["nodes"].([]any)) != want {
			t.Fatal("nodes silently omitted")
		}
	}
}

func TestCloudAgentCanvasSummaryIsACatalogNotNodeBodies(t *testing.T) {
	body := strings.Repeat("镜", 4000)
	nodes := make([]map[string]any, 0, 200)
	for index := 0; index < 200; index++ {
		nodes = append(nodes, map[string]any{
			"id":    fmt.Sprintf("node-%d", index),
			"type":  "text",
			"title": fmt.Sprintf("镜头 %d %s", index, strings.Repeat("标题", 40)),
			"metadata": map[string]any{
				"content": body, "prompt": "PRIVATE_PROMPT", "apiKey": "PRIVATE_SENTINEL",
			},
		})
	}
	raw, err := json.Marshal(map[string]any{"nodes": nodes})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cloudAgentCanvasSummary(&model.CanvasProject{Title: "大画布", PayloadJSON: string(raw)})
	if err != nil {
		t.Fatalf("large canvas catalog rejected: %v", err)
	}
	if strings.Contains(summary, body[:40]) || strings.Contains(summary, "PRIVATE_PROMPT") || strings.Contains(summary, "PRIVATE_SENTINEL") || strings.Contains(summary, `"content"`) {
		t.Fatal("catalog leaked node bodies or metadata")
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(summary), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["kind"] != "node_catalog" || parsed["totalNodes"] != float64(200) {
		t.Fatalf("catalog identity = %+v", parsed)
	}
	included, _ := parsed["includedNodes"].(float64)
	omitted, _ := parsed["omittedNodes"].(float64)
	if included <= 0 || omitted <= 0 || int(included+omitted) != 200 || included > float64(cloudAgentCanvasSummaryMaxNodes) {
		t.Fatalf("expected a bounded catalog, included=%v omitted=%v", included, omitted)
	}
	if len(summary) > cloudAgentCanvasSummaryBudgetBytes+4096 {
		t.Fatalf("catalog still carries canvas-sized payload: %d", len(summary))
	}
}

func TestCloudAgentCanvasSummaryUsesSelectedNodeNeighborhood(t *testing.T) {
	doc := map[string]any{
		"nodes": []map[string]any{
			{"id": "focus", "type": "text", "title": "主体", "metadata": map[string]any{"content": strings.Repeat("主体设定", 200), "status": "success", "taskStatus": "succeeded"}},
			{"id": "neighbor", "type": "image", "title": "关联素材", "metadata": map[string]any{"status": "loading"}},
			{"id": "unrelated", "type": "text", "title": "无关内容", "metadata": map[string]any{"content": "不应被摘要"}},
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
	var result map[string]any
	if err := json.Unmarshal([]byte(summary), &result); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result["nodes"])
	if strings.Contains(string(encoded), "unrelated") || !strings.Contains(string(encoded), "focus") || !strings.Contains(string(encoded), "neighbor") {
		t.Fatalf("focused catalog did not include exactly the local graph neighborhood: %s", encoded)
	}
	foundFocus := false
	for _, rawNode := range result["nodes"].([]any) {
		node := rawNode.(map[string]any)
		if node["id"] != "focus" {
			continue
		}
		foundFocus = true
		preview, _ := node["preview"].(string)
		if utf8.RuneCountInString(preview) > 243 || !strings.Contains(preview, "主体设定") || node["status"] != "success" || node["taskStatus"] != "succeeded" {
			t.Fatalf("focus facts should be bounded and accurate: %+v", node)
		}
	}
	if !foundFocus {
		t.Fatalf("focus node missing from selection catalog: %s", encoded)
	}
	selection := result["selection"].(map[string]any)
	if selection["includedNeighbors"] != float64(1) || selection["nextReadDepth"] != float64(1) {
		t.Fatalf("focused catalog metadata is incorrect: %+v", selection)
	}
	if _, err := cloudAgentCanvasSummary(&model.CanvasProject{PayloadJSON: string(raw)}, "deleted"); err == nil {
		t.Fatal("stale selected node was accepted")
	}
}

func TestCloudAgentCanvasSummaryReportsOmittedFocusedNodes(t *testing.T) {
	doc := map[string]any{"nodes": []map[string]any{{"id": "focus", "type": "text", "title": "主体"}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cloudAgentCanvasCatalog(&model.CanvasProject{PayloadJSON: string(raw)}, CloudAgentRequest{FocusNodeOmittedCount: 4, FocusNodeIDs: []string{"focus"}})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(summary), &result); err != nil {
		t.Fatal(err)
	}
	selection := result["selection"].(map[string]any)
	if selection["omittedFocusCount"] != float64(4) || !strings.Contains(stringValue(selection["note"]), "4 个节点未附带") {
		t.Fatalf("selection overflow count was not disclosed: %+v", selection)
	}
}

func TestCloudAgentEmptyDramaCanvasStartsWithProjectIdentity(t *testing.T) {
	for _, linked := range []bool{true, false} {
		t.Run(fmt.Sprint(linked), func(t *testing.T) {
			service, db, _, _ := creationTestService(t)
			canvas := model.CanvasProject{ID: "agent-canvas", UserID: "user", ProjectID: "production", Title: "精修画布", PayloadJSON: `{"nodes":[],"connections":[]}`}
			if err := db.Create(&model.Project{ID: canvas.ProjectID, UserID: canvas.UserID, Name: "序章"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&canvas).Error; err != nil {
				t.Fatal(err)
			}
			if linked {
				if err := db.Create(&model.DramaProduction{ProjectID: canvas.ProjectID, UserID: canvas.UserID, Status: model.DramaStatusPaused}).Error; err != nil {
					t.Fatal(err)
				}
			}
			request := agentTestRequest()
			request.DramaLinked = !linked
			run, err := service.CreateCloudAgentRun(canvas.UserID, request, "")
			if err != nil {
				t.Fatal(err)
			}
			_, state := agentInterjectionState(t, service, run.ID)
			for _, message := range state.Canonical.Messages {
				if message[cloudAgentContextSourceKey] != "canvas_catalog" {
					continue
				}
				var catalog struct {
					TotalNodes int               `json:"totalNodes"`
					Workspace  map[string]string `json:"workspace"`
				}
				_, data, found := strings.Cut(stringValue(message["content"]), "\n")
				if !found || json.Unmarshal([]byte(data), &catalog) != nil || catalog.TotalNodes != 0 || state.Request.DramaLinked != linked {
					t.Fatalf("invalid empty canvas catalog: %s", data)
				}
				if linked && (catalog.Workspace["kind"] != "drama_refinement_canvas" || catalog.Workspace["projectId"] != canvas.ProjectID || catalog.Workspace["projectReadTool"] != "drama_get_context") || !linked && catalog.Workspace != nil {
					t.Fatalf("wrong project identity: %v (linked %t)", catalog.Workspace, linked)
				}
				return
			}
			t.Fatal("missing opening canvas catalog")
		})
	}
}

func TestCloudAgentCanvasSummaryIndexesStoryboardsOutsideFocusedCatalog(t *testing.T) {
	nodes := []map[string]any{
		{"id": "actor", "type": "text", "metadata": map[string]any{"workflowKind": "character"}},
		{"id": "linked", "type": "script", "title": "已连接的分镜"},
		{"id": "selected", "type": "script", "title": "另一个焦点"},
		{"id": "table", "type": "batch-table", "title": "私人批量表"},
	}
	for index := 0; index < 10; index++ {
		rows := make([]map[string]any, index)
		for row := range rows {
			rows[row] = map[string]any{"id": fmt.Sprintf("row-%d", row), "imageGenerationPrompt": "镜头正文不可进入索引"}
		}
		nodes = append(nodes, map[string]any{
			"id": fmt.Sprintf("remote-%d", index), "type": "script", "title": strings.Repeat("镜", 100),
			"metadata": map[string]any{"storyboard": map[string]any{"rows": rows}},
		})
	}
	raw, err := json.Marshal(map[string]any{"nodes": nodes, "connections": []map[string]any{{"fromNodeId": "actor", "toNodeId": "linked"}}})
	if err != nil {
		t.Fatal(err)
	}
	canvas := &model.CanvasProject{PayloadJSON: string(raw)}
	summary, err := cloudAgentCanvasSummary(canvas, "actor", "selected")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		TotalNodes         int              `json:"totalNodes"`
		Nodes              []map[string]any `json:"nodes"`
		IncludedNodes      int              `json:"includedNodes"`
		StoryboardIndex    []map[string]any `json:"storyboardIndex"`
		OmittedStoryboards int              `json:"omittedStoryboards"`
	}
	if err := json.Unmarshal([]byte(summary), &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.TotalNodes != len(nodes) || catalog.IncludedNodes != 3 || len(catalog.Nodes) != 3 || catalog.Nodes[0]["id"] != "actor" || catalog.Nodes[1]["id"] != "selected" || catalog.Nodes[2]["id"] != "linked" {
		t.Fatalf("局部节点或计数错误: %s", summary)
	}
	if len(catalog.StoryboardIndex) != 8 || catalog.OmittedStoryboards != 2 || strings.Contains(summary, "镜头正文不可进入索引") || strings.Contains(summary, "私人批量表") {
		t.Fatalf("分镜索引范围或正文投影错误: %s", summary)
	}
	for index, item := range catalog.StoryboardIndex {
		if len(item) != 3 || item["id"] != fmt.Sprintf("remote-%d", index) || item["rowCount"] != float64(index) || item["title"] != strings.Repeat("镜", 80)+"..." {
			t.Fatalf("分镜索引条目 %d 错误: %#v", index, item)
		}
	}
	global, err := cloudAgentCanvasSummary(canvas)
	if err != nil || strings.Contains(global, `"storyboardIndex"`) || strings.Contains(global, `"omittedStoryboards"`) {
		t.Fatalf("全局目录意外携带焦点索引: %s, %v", global, err)
	}
}

func TestCloudAgentCanvasSummaryIndexesStoryboardOmittedByNeighborhoodLimit(t *testing.T) {
	nodes := []map[string]any{{"id": "focus", "type": "text"}}
	var edges []map[string]any
	for index := 1; index < cloudAgentCanvasSummaryMaxNodes; index++ {
		id := fmt.Sprintf("neighbor-%d", index)
		nodes = append(nodes, map[string]any{"id": id, "type": "text"})
		edges = append(edges, map[string]any{"fromNodeId": "focus", "toNodeId": id})
	}
	nodes = append(nodes, map[string]any{"id": "story", "type": "script", "metadata": map[string]any{"storyboard": map[string]any{"rows": []any{map[string]any{"id": "row-1"}, "非结构化记录", nil}}}})
	edges = append(edges, map[string]any{"fromNodeId": "focus", "toNodeId": "story"})
	raw, err := json.Marshal(map[string]any{"nodes": nodes, "connections": edges})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := cloudAgentCanvasSummary(&model.CanvasProject{PayloadJSON: string(raw)}, "focus")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		IncludedNodes   int              `json:"includedNodes"`
		StoryboardIndex []map[string]any `json:"storyboardIndex"`
	}
	if err := json.Unmarshal([]byte(summary), &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.IncludedNodes != cloudAgentCanvasSummaryMaxNodes || len(catalog.StoryboardIndex) != 1 || catalog.StoryboardIndex[0]["id"] != "story" || catalog.StoryboardIndex[0]["rowCount"] != float64(1) {
		t.Fatalf("超出节点上限的邻接分镜应保留可读取行数: %s", summary)
	}
}

func TestCloudAgentToolsFollowCanvasCapabilityRegistry(t *testing.T) {
	req := agentTestRequest()
	req.PermissionMode = "auto"
	req.ContextScope = []string{"canvas"}
	req.Budget.MaxGenerationTasks = 1
	functions := map[string]map[string]any{}
	for _, tool := range cloudAgentTools(req) {
		function := tool["function"].(map[string]any)
		functions[function["name"].(string)] = function["parameters"].(map[string]any)
	}
	apply := functions["canvas_apply_ops"]
	if apply == nil {
		t.Fatal("canvas write tool is missing")
	}
	ops := apply["properties"].(map[string]any)["ops"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	gotNodeTypes, _ := json.Marshal(ops["nodeType"].(map[string]any)["enum"])
	wantNodeTypes, _ := json.Marshal(canvasCapabilityRegistry.Types())
	if string(gotNodeTypes) != string(wantNodeTypes) {
		t.Fatalf("node types differ from registry: %s", gotNodeTypes)
	}
	patch := ops["patch"].(map[string]any)["properties"].(map[string]any)
	nodeTypes := cloudAgentNodeTypes()["nodes"].([]map[string]any)
	nodeTypeDefinitions := map[string]map[string]any{}
	for _, item := range nodeTypes {
		nodeTypeDefinitions[item["type"].(string)] = item
	}
	for _, descriptor := range canvasCapabilityRegistry.List() {
		if !descriptor.CanUpdate && len(descriptor.PatchFields) != 0 {
			t.Fatalf("non-updateable capability %s declares dead patch fields", descriptor.Type)
		}
		for key, field := range descriptor.PatchFields {
			property, ok := patch[key].(map[string]any)
			if !ok || property["type"] != field.Kind {
				t.Fatalf("patch field %s (%s) missing from tool schema", key, descriptor.Type)
			}
			definitions, _ := nodeTypeDefinitions[descriptor.Type]["updateFields"].(map[string]any)
			definition, _ := definitions[key].(map[string]any)
			if field.Label == "" || definition["label"] != field.Label {
				t.Fatalf("patch field %s (%s) has no stable user-facing label", key, descriptor.Type)
			}
		}
	}
	script := nodeTypeDefinitions["script"]
	if script == nil || script["canSource"] != true || script["canTarget"] != true || script["canReference"] != false || script["inputKind"] != "text" {
		t.Fatalf("script capability is incomplete: %#v", script)
	}
	updateFields, _ := script["updateFields"].(map[string]any)
	for _, field := range []string{"title", "x", "y"} {
		if _, ok := updateFields[field]; !ok {
			t.Fatalf("script update field %s is missing: %#v", field, script)
		}
	}
	if accepted, _ := script["acceptedInputKinds"].([]string); !reflect.DeepEqual(accepted, []string{"audio", "character", "image", "text", "video"}) {
		t.Fatalf("script accepted input kinds are incomplete: %#v", script["acceptedInputKinds"])
	}
	gotModes, _ := json.Marshal(functions["generate_media"]["properties"].(map[string]any)["mode"].(map[string]any)["enum"])
	wantModes, _ := json.Marshal(cloudAgentGenerationModeNames())
	if string(gotModes) != string(wantModes) {
		t.Fatalf("generation modes differ from implemented adapters: %s", gotModes)
	}
	sizeDescription, _ := functions["generate_media"]["properties"].(map[string]any)["size"].(map[string]any)["description"].(string)
	if !strings.Contains(sizeDescription, "imageSize/image.size.parameter") || !strings.Contains(sizeDescription, "allowCustom=true") {
		t.Fatalf("generation size schema does not explain model-specific parameters: %q", sizeDescription)
	}
	splitProperties := functions["image_layer_split"]["properties"].(map[string]any)
	if _, ok := splitProperties["size"]; !ok {
		t.Fatal("image_layer_split is missing the shared image size field")
	}
	if got := CloudAgentCapabilitySetInfo(); got.Hash != canvasCapabilityRegistry.Hash() || got.Version != capability.SetVersion || !reflect.DeepEqual(got.Nodes, canvasCapabilityRegistry.Types()) {
		t.Fatalf("capability endpoint info differs from registry: %+v", got)
	}
}

func TestCloudAgentImageEditingToolsRespectPermissionBoundaries(t *testing.T) {
	readOnly := agentTestRequest()
	readOnly.PermissionMode = "read_only"
	readOnly.ContextScope = []string{"canvas"}
	readNames := map[string]bool{}
	for _, tool := range cloudAgentTools(readOnly) {
		readNames[tool["function"].(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"image_text_detect", "image_annotation_render"} {
		if !readNames[name] {
			t.Fatalf("read-only tool %s missing", name)
		}
	}
	if readNames["image_layer_split"] {
		t.Fatal("image_layer_split must not be exposed in read-only mode")
	}

	write := readOnly
	write.PermissionMode = "auto"
	write.Budget.MaxGenerationTasks = 1
	writeNames := map[string]bool{}
	for _, tool := range cloudAgentTools(write) {
		writeNames[tool["function"].(map[string]any)["name"].(string)] = true
	}
	if !writeNames["image_layer_split"] || !cloudAgentWrite("image_layer_split") {
		t.Fatal("image_layer_split must be an approved write tool")
	}
	if got := cloudAgentMediaCall(cloudAgentCall{Function: struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}{Name: "image_layer_split", Arguments: `{"prompt":"split"}`}}); got.Function.Name != "image_layer_split" || !strings.Contains(got.Function.Arguments, `"mode":"image"`) {
		t.Fatalf("image layer split was not normalized to image media: %+v", got.Function)
	}
}

func TestCloudAgentAnnotationRenderFeedsControlledTransientReference(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	canvas := &model.CanvasProject{ID: "annotation-canvas", UserID: "user", PayloadJSON: `{"nodes":[{"id":"image-1","type":"image","title":"原图","width":640,"height":480,"metadata":{"content":"saved"}}],"connections":[]}`}
	if err := db.Create(canvas).Error; err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{RuntimeRunID: "annotation-run", Request: CloudAgentRequest{CanvasID: canvas.ID}, TransientReferences: map[string]cloudAgentTransientReference{}}
	call := cloudAgentCall{ID: "call-annotation"}
	call.Function.Name = "image_annotation_render"
	call.Function.Arguments = `{"nodeId":"image-1","annotations":[{"label":"主体","x":0.5,"y":0.5}]}`
	result, err := cloudAgentReadTool(s.repo, "user", state, call, s)
	if err != nil {
		t.Fatal(err)
	}
	view := result.(map[string]any)
	refID := stringValue(view["referenceTransientId"])
	ref, ok := state.TransientReferences[refID]
	if !ok || ref.ResourceID == "" || ref.ExpiresAt.IsZero() {
		t.Fatalf("annotation transient reference missing or unsafe: %#v", state.TransientReferences)
	}
	resultJSON, _ := json.Marshal(result)
	if !strings.Contains(string(resultJSON), "image/png") {
		t.Fatalf("annotation result must advertise PNG reference: %s", resultJSON)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	args := cloudAgentMediaArgs{Mode: "image", Prompt: "按标注编辑", SnapshotHash: cloudAgentMediaContentHash(doc), NodeID: "result-image", Title: "编辑结果", Size: "1:1", ReferenceTransientIDs: []string{refID}}
	_, _, refs, err := cloudAgentMediaDocument(s.repo, "user", canvas.ID, &args, state.TransientReferences)
	if err != nil {
		t.Fatal(err)
	}
	images, ok := refs["referenceImages"].([]any)
	if !ok || len(images) != 1 || stringValue(images[0].(map[string]any)["id"]) != refID {
		t.Fatalf("controlled transient reference was not forwarded: %#v", refs)
	}
}

func TestCloudAgentPolicyDoesNotInlineSkillCatalog(t *testing.T) {
	text, _, err := compileCloudAgentPolicies(agentTestRequest(), defaultCanvasAppearance().AgentName, "", cloudAgentProfileSnapshot{Revision: agentProfileRevision(nil), Hash: agentProfileHash("")})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "## 已安装技能目录") || strings.Contains(text, "任务技能 [skill-1]") {
		t.Fatalf("compiled policy must not publish the full skill catalog: %s", text)
	}
	if !strings.Contains(text, "skill_search") || !strings.Contains(text, "skill_read_file") {
		t.Fatalf("compiled policy must explain on-demand skill discovery: %s", text)
	}
}

func TestCloudAgentPolicyPublishesCapabilityRoutingGuide(t *testing.T) {
	text, _, err := compileCloudAgentPolicies(agentTestRequest(), defaultCanvasAppearance().AgentName, "", cloudAgentProfileSnapshot{Revision: agentProfileRevision(nil), Hash: agentProfileHash("")})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"节点能力速查",
		"由服务端能力注册表生成",
		"分镜脚本（script）",
		"多镜头",
		"逐镜审查",
		"后续维护",
		"单画面、一次性说明或快速试验优先轻量节点",
		"普通文本或 Markdown 不能伪装成结构化分镜",
		"不为形式强制使用任何节点",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("compiled policy omitted capability routing guidance %q: %s", expected, text)
		}
	}
}

func TestCloudAgentGenerationAdapterRejectsUnimplementedMode(t *testing.T) {
	original := canvasCapabilityRegistry
	defer func() { canvasCapabilityRegistry = original }()
	descriptors := original.List()
	descriptors = append(descriptors, capability.Descriptor{
		Type: "table", Version: "1", Label: "多维表格", DefaultWidth: 640, DefaultHeight: 400,
		InputKind: "table_data", GenerationMode: "table-render",
	})
	registry, err := capability.NewRegistry(descriptors)
	if err != nil {
		t.Fatal(err)
	}
	canvasCapabilityRegistry = registry
	if descriptor, ok := cloudAgentNodeCapabilityForGenerationMode("table-render"); !ok || descriptor.Type != "table" {
		t.Fatal("hypothetical new mode did not resolve its canvas descriptor")
	}
	if cloudAgentGenerationModeSupported("table-render") || cloudAgentMediaOperation("table-render", nil) != "" {
		t.Fatal("unimplemented mode may create a billable task")
	}
	for _, mode := range cloudAgentGenerationModeNames() {
		if mode == "table-render" {
			t.Fatal("unimplemented billing mode appeared in the tool schema")
		}
	}
	if err := validateCloudAgentMediaReferences("table-render", nil, "", nil); err == nil {
		t.Fatal("unimplemented mode accepted media references")
	}
	for _, mode := range cloudAgentGenerationModeNames() {
		if _, ok := cloudAgentNodeCapabilityForGenerationMode(mode); !ok || cloudAgentMediaOperation(mode, nil) == "" {
			t.Fatalf("exposed mode %s lacks a node or task adapter", mode)
		}
	}
}

func TestCloudAgentProfileProjectScopeDoesNotSilentlyDiscardCanvas(t *testing.T) {
	if err := validateAgentProfileScope(AgentProfileRequest{Scope: "project", ProjectID: "p1", CanvasID: "c1"}); err == nil {
		t.Fatal("project profile accepted a canvas ID that would be silently discarded")
	}
}

func TestCloudAgentProjectionRejectsMissingAdapterAndOpaqueMetadata(t *testing.T) {
	node := map[string]any{"id": "n1", "type": "text", "title": "镜头"}
	meta := map[string]any{"content": "公开正文", "storageKey": "resource:private", "url": "https://private.example/test", "status": "idle"}
	descriptor, _ := cloudAgentNodeCapabilityForType("text")
	projected, err := cloudAgentProjectNodeFields(node, meta, descriptor, descriptor.DetailFields, 16000, true, 0)
	if err != nil || projected["content"] != "公开正文" || projected["storageKey"] != nil || projected["url"] != nil {
		t.Fatalf("unsafe or incomplete projection: %v, %v", projected, err)
	}
	descriptor.ProjectionField = "storyboard"
	descriptor.ProjectionKind = "unregistered-projector"
	descriptor.DetailFields = []string{"storyboard"}
	meta["storyboard"] = map[string]any{"rows": []any{}}
	if _, err := cloudAgentProjectNodeFields(node, meta, descriptor, descriptor.DetailFields, 16000, true, 0); err == nil {
		t.Fatal("unregistered structured projector must fail closed")
	}
}

func TestCloudAgentTextResourceProjectionHidesLocator(t *testing.T) {
	node := map[string]any{"id": "novel", "type": "text", "title": "小说原文"}
	meta := map[string]any{"content": "/api/resources/novel-res/file", "storageKey": "resource:novel-res", "mimeType": "text/plain"}
	descriptor, _ := cloudAgentNodeCapabilityForType("text")
	projected, err := cloudAgentProjectNodeFields(node, meta, descriptor, descriptor.DetailFields, 16000, true, 0)
	if err != nil || projected["content"] != nil || projected["contentAvailable"] != true || projected["contentSource"] != "resource" {
		t.Fatalf("resource locator leaked or content availability missing: %v, %v", projected, err)
	}
}

func TestCloudAgentReadTextLoadsOwnedResource(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	content := "第一章\n林逸在石殿中醒来。"
	objectKey := "users/user-1/file/novel.txt"
	resource := model.Resource{ID: "novel-res", UserID: "user", Kind: "file", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: objectKey, MimeType: "text/plain", Size: int64(len(content))}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.dataDir, "resources", filepath.Dir(objectKey)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dataDir, "resources", objectKey), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"nodes": []map[string]any{{"id": "novel", "type": "text", "title": "小说原文", "metadata": map[string]any{"storageKey": "resource:novel-res", "content": "/api/resources/novel-res/file", "mimeType": "text/plain"}}}, "connections": []any{}}
	raw, _ := json.Marshal(doc)
	if err := db.Create(&model.CanvasProject{ID: "agent-canvas", UserID: "user", PayloadJSON: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	call := cloudAgentCall{ID: "read-text"}
	call.Function.Name = "canvas_read_text"
	call.Function.Arguments = `{"nodeId":"novel"}`
	result, err := cloudAgentReadTool(s.repo, "user", state, call, s)
	if err != nil {
		t.Fatal(err)
	}
	view, ok := result.(map[string]any)
	if !ok || view["content"] != content || view["hasMore"] != false {
		t.Fatalf("unexpected text resource result: %#v", result)
	}
}

func TestCloudAgentCanvasStateBoundsDefaultBodyProjection(t *testing.T) {
	body := strings.Repeat("长正文 ", 999) + "长正文"
	doc := map[string]any{"nodes": []map[string]any{{"id": "markdown", "type": "text", "title": "长文档", "metadata": map[string]any{"content": body, "textFormat": "markdown"}}}, "connections": []map[string]any{}}
	view, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 0, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	item := view.(map[string]any)["nodes"].([]any)[0].(map[string]any)
	content := stringValue(item["content"])
	if len([]rune(content)) > 323 || item["contentTruncated"] != true || item["textFormat"] != "markdown" {
		t.Fatalf("default canvas read was not bounded: len=%d item=%v", len([]rune(content)), item)
	}
	precise, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 0, []string{"markdown"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	preciseItem := precise.(map[string]any)["nodes"].([]any)[0].(map[string]any)
	if stringValue(preciseItem["content"]) != body || preciseItem["contentTruncated"] != nil || preciseItem["textFormat"] != "markdown" {
		t.Fatalf("precise canvas read lost full content: got=%d want=%d item=%v", len([]rune(stringValue(preciseItem["content"]))), len([]rune(body)), preciseItem)
	}
}

func TestCloudAgentCanvasStatePagesCanvasBeyondThreeHundredNodes(t *testing.T) {
	nodes := make([]map[string]any, 335)
	for index := range nodes {
		nodes[index] = map[string]any{"id": fmt.Sprintf("node-%d", index), "type": "text", "title": fmt.Sprintf("镜头 %d", index)}
	}
	doc := map[string]any{"nodes": nodes, "connections": []any{}}
	firstView, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 0, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	first := firstView.(map[string]any)
	firstNodes := first["nodes"].([]any)
	if first["totalNodes"] != len(nodes) || len(firstNodes) != 40 || first["hasMore"] != true || first["nextOffset"] != 40 || first["nodeLimit"] != nil {
		t.Fatalf("canvas page was mistaken for a total node limit: %#v", first)
	}
	lastView, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 320, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := lastView.(map[string]any)
	lastNodes := last["nodes"].([]any)
	if last["totalNodes"] != len(nodes) || len(lastNodes) != 15 || last["hasMore"] != false || lastNodes[0].(map[string]any)["id"] != "node-320" {
		t.Fatalf("canvas did not page through the final nodes: %#v", last)
	}
}

func TestSaveCloudAgentDocumentAllowsCanvasLargerThanEightMiB(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	body := strings.Repeat("x", 9<<10)
	nodes := make([]map[string]any, 1000)
	for index := range nodes {
		nodes[index] = map[string]any{
			"id": fmt.Sprintf("node-%d", index), "type": "text", "title": fmt.Sprintf("镜头 %d", index),
			"metadata": map[string]any{"content": body},
		}
	}
	doc := map[string]any{"id": "large-agent-canvas", "title": "大画布", "nodes": nodes, "connections": []any{}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 8<<20 {
		t.Fatalf("test canvas must exceed the removed limit: %d bytes", len(raw))
	}
	project := model.CanvasProject{ID: "large-agent-canvas", UserID: "user", Title: "大画布", PayloadJSON: string(raw)}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	parsed, err := creationDocument(project.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	creationMaps(parsed["nodes"])[0]["title"] = "已更新"
	if err := saveCloudAgentDocument(s.repo, &project, parsed, defaultRuntimePolicy()); err != nil {
		t.Fatalf("saving a canvas larger than 8 MiB failed: %v", err)
	}
	stored, err := s.repo.CanvasProjectForUser("user", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := creationDocument(stored.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	persistedNodes := creationMaps(persisted["nodes"])
	if len(persistedNodes) != len(nodes) {
		t.Fatalf("large canvas mutation lost nodes: got=%d want=%d", len(persistedNodes), len(nodes))
	}
	if persistedNodes[0]["title"] != "已更新" {
		t.Fatalf("large canvas mutation was not persisted: first=%#v", persistedNodes[0])
	}
}

func TestCloudAgentCanvasStateDoesNotForwardUnknownObjectFields(t *testing.T) {
	doc := map[string]any{"nodes": []map[string]any{{
		"id": "safe", "type": "text", "title": "镜头",
		"position": map[string]any{"x": 10.0, "y": 20.0, "storageKey": "resource:secret"},
		"width":    200.0, "metadata": map[string]any{"status": map[string]any{"url": "https://secret.invalid"}, "content": "画面内容"},
	}}}
	view, err := cloudAgentCanvasState(nil, "user", "agent-canvas", doc, 0, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	item := view.(map[string]any)["nodes"].([]any)[0].(map[string]any)
	if item["status"] != nil || item["position"].(map[string]any)["storageKey"] != nil || item["content"] != "画面内容" {
		t.Fatalf("unsafe object fields leaked into model context: %v", item)
	}
}

func TestCloudAgentDurablePolicySnapshotRejectsMissingOrUnsupportedContracts(t *testing.T) {
	_, snapshot, err := compileCloudAgentPolicies(agentTestRequest(), defaultCanvasAppearance().AgentName, "", cloudAgentProfileSnapshot{Revision: agentProfileRevision(nil), Hash: agentProfileHash("")})
	if err != nil || validateCloudAgentPolicySnapshot(snapshot) != nil {
		t.Fatalf("valid policy snapshot rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*cloudAgentPolicySnapshot)
	}{
		{"missing compiler", func(p *cloudAgentPolicySnapshot) { p.CompilerVersion = "" }},
		{"unsupported compiler", func(p *cloudAgentPolicySnapshot) { p.CompilerVersion = "future" }},
		{"missing system id", func(p *cloudAgentPolicySnapshot) { p.SystemPolicyID = "" }},
		{"missing system hash", func(p *cloudAgentPolicySnapshot) { p.SystemPolicyHash = "" }},
		{"missing media id", func(p *cloudAgentPolicySnapshot) { p.MediaPolicyID = "" }},
		{"missing media hash", func(p *cloudAgentPolicySnapshot) { p.MediaPolicyHash = "" }},
		{"missing capability version", func(p *cloudAgentPolicySnapshot) { p.CapabilitySetVersion = "" }},
		{"missing capability hash", func(p *cloudAgentPolicySnapshot) { p.CapabilitySetHash = "" }},
		{"invalid reasoning", func(p *cloudAgentPolicySnapshot) { p.ReasoningMode = "enabled" }},
		{"missing profile revision", func(p *cloudAgentPolicySnapshot) { p.ProfileRevision = "" }},
		{"invalid profile hash", func(p *cloudAgentPolicySnapshot) { p.ProfileHash = "not-sha256" }},
		{"changed system contents", func(p *cloudAgentPolicySnapshot) { p.SystemPolicyHash = agentProfileHash("different system") }},
		{"changed media contents", func(p *cloudAgentPolicySnapshot) { p.MediaPolicyHash = agentProfileHash("different media") }},
		{"changed canvas contract", func(p *cloudAgentPolicySnapshot) { p.CapabilitySetHash = agentProfileHash("different capabilities") }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			corrupt := snapshot
			test.mutate(&corrupt)
			if err := validateCloudAgentPolicySnapshot(corrupt); err == nil {
				t.Fatal("corrupted durable policy snapshot was accepted")
			}
		})
	}
}

func TestCloudAgentCanvasStateIncludesBoundedRelatedComponent(t *testing.T) {
	doc := map[string]any{
		"nodes": []map[string]any{
			{"id": "upstream", "type": "text", "title": "上游"},
			{"id": "focus", "type": "text", "title": "焦点"},
			{"id": "downstream", "type": "text", "title": "下游"},
			{"id": "unrelated", "type": "text", "title": "无关"},
		},
		"connections": []map[string]any{
			{"id": "e1", "fromNodeId": "upstream", "toNodeId": "focus"},
			{"id": "e2", "fromNodeId": "focus", "toNodeId": "downstream"},
		},
	}
	view, err := cloudAgentCanvasStateWithRelated(nil, "user", "canvas", doc, 0, []string{"focus"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	result := view.(map[string]any)
	selection := result["selection"].(map[string]any)
	if selection["relationMode"] != "all" || selection["truncated"] != false || selection["selectedNodes"] != 3.0 && selection["selectedNodes"] != 3 {
		t.Fatalf("unexpected related selection: %#v", selection)
	}
	ids := map[string]bool{}
	for _, raw := range result["nodes"].([]any) {
		ids[raw.(map[string]any)["id"].(string)] = true
	}
	if ids["focus"] == false || ids["upstream"] == false || ids["downstream"] == false || ids["unrelated"] {
		t.Fatalf("related component selected wrong nodes: %#v", ids)
	}
	if len(result["connections"].([]any)) != 2 {
		t.Fatalf("related component lost edges: %#v", result["connections"])
	}
}

func TestCloudAgentCanvasStateRelatedComponentIsBounded(t *testing.T) {
	nodes := make([]map[string]any, 0, cloudAgentRelatedNodeLimit+32)
	edges := make([]map[string]any, 0, cloudAgentRelatedNodeLimit+32)
	nodes = append(nodes, map[string]any{"id": "focus", "type": "text", "title": "焦点"})
	for index := 0; index < cloudAgentRelatedNodeLimit+32; index++ {
		id := fmt.Sprintf("child-%d", index)
		nodes = append(nodes, map[string]any{"id": id, "type": "text", "title": id})
		edges = append(edges, map[string]any{"id": fmt.Sprintf("edge-%d", index), "fromNodeId": "focus", "toNodeId": id})
	}
	view, err := cloudAgentCanvasStateWithRelated(nil, "user", "canvas", map[string]any{"nodes": nodes, "connections": edges}, 0, []string{"focus"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	result := view.(map[string]any)
	selection := result["selection"].(map[string]any)
	if selection["truncated"] != true || selection["selectedNodes"] != float64(cloudAgentRelatedNodeLimit) && selection["selectedNodes"] != cloudAgentRelatedNodeLimit {
		t.Fatalf("related component should be truncated at %d: %#v", cloudAgentRelatedNodeLimit, selection)
	}
	if len(result["nodes"].([]any)) != cloudAgentRelatedNodeLimit {
		t.Fatalf("related component returned too many nodes: %d", len(result["nodes"].([]any)))
	}
}
