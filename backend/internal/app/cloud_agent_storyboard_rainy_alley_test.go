package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCloudAgentRainyAlleyThirdShotReachesMediaApproval(t *testing.T) {
	service, db, _ := agentPixelImageFixture(t)
	const canvasID = "agent-canvas"
	character := seedCloudAgentCharacter(t, db, canvasID)
	rows := make([]map[string]any, 0, 6)
	for number := 1; number <= 6; number++ {
		rows = append(rows, map[string]any{"id": fmt.Sprintf("saved-shot-%d", number), "shotNumber": number, "durationSeconds": 4, "plotDescription": fmt.Sprintf("送信人经过第 %d 处街角", number)})
	}
	rows[2]["imageGenerationPrompt"] = "@图片1 手中握信，站在 @图片2 的门灯下。"
	nodes := []map[string]any{
		character,
		{"id": "rainy-alley", "type": "image", "title": "雨夜古巷", "metadata": map[string]any{"status": "error", "storageKey": "resource:ref-one"}},
		{"id": "private-image", "type": "image", "title": "不可用的另一张图", "metadata": map[string]any{"status": "error", "storageKey": "resource:private"}},
		{"id": "keyframe-draft", "type": "image", "title": "空白关键帧", "metadata": map[string]any{"status": "idle"}},
		{"id": "alley-storyboard", "type": "script", "title": "送信分镜", "metadata": map[string]any{"storyboard": map[string]any{"rows": rows}}},
	}
	for number := 1; number <= 7; number++ {
		nodes = append(nodes, map[string]any{"id": fmt.Sprintf("note-%d", number), "type": "text", "title": fmt.Sprintf("场记 %d", number)})
	}
	payload, err := json.Marshal(map[string]any{"nodes": nodes, "connections": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CanvasProject{}).Where("id = ?", canvasID).Update("payload_json", string(payload)).Error; err != nil {
		t.Fatal(err)
	}
	request := agentTestRequest()
	request.Prompt = "用选中的角色和雨夜古巷给已有分镜的第 3 镜生成关键帧，并挂到这一镜。"
	request.PermissionMode = "auto"
	request.FocusNodeIDs = []string{stringValue(character["id"])}
	request.Budget.MaxGenerationTasks = 1
	root, err := service.CreateCloudAgentRun("user", request, "")
	if err != nil {
		t.Fatal(err)
	}
	load := func() (*model.CloudAgentExecution, cloudAgentRuntime) {
		t.Helper()
		run, err := service.repo.CloudAgent("user", root.ID)
		if err != nil {
			t.Fatal(err)
		}
		state, err := cloudAgentDecode(run)
		if err != nil {
			t.Fatal(err)
		}
		return run, state
	}
	read := func(name string, args map[string]any) map[string]any {
		t.Helper()
		_, state := load()
		result, err := cloudAgentReadTool(service.repo, "user", &state, cloudAgentStoryboardCall(t, name, name, args), service)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return result.(map[string]any)
	}
	dispatch := func(name, callID string, args map[string]any) {
		t.Helper()
		run, state := load()
		state.ActiveTaskID = ""
		state.Calls = []cloudAgentCall{cloudAgentStoryboardCall(t, name, callID, args)}
		state.CallIndex = 0
		if err := service.advanceCloudAgentTool(run, &state); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if receipt, ok := cloudAgentToolMessage(&state, callID); ok && cloudAgentToolContentIsError(receipt) {
			t.Fatalf("%s: %s", name, receipt)
		}
	}
	_, initial := load()
	var catalogFocus struct {
		TotalNodes      int `json:"totalNodes"`
		StoryboardIndex []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			RowCount int    `json:"rowCount"`
		} `json:"storyboardIndex"`
		Selection struct {
			FocusNodeIDs      []string `json:"focusNodeIds"`
			IncludedNeighbors int      `json:"includedNeighbors"`
		} `json:"selection"`
	}
	for _, message := range initial.Canonical.Messages {
		if message[cloudAgentContextSourceKey] == "canvas_catalog" {
			_, data, _ := strings.Cut(stringValue(message["content"]), "\n")
			if err := json.Unmarshal([]byte(data), &catalogFocus); err != nil {
				t.Fatal(err)
			}
		}
	}
	if catalogFocus.TotalNodes != 12 || !slices.Equal(catalogFocus.Selection.FocusNodeIDs, request.FocusNodeIDs) || catalogFocus.Selection.IncludedNeighbors != 0 {
		t.Fatalf("初始目录未反映孤立选中的角色: %+v", catalogFocus)
	}
	if len(catalogFocus.StoryboardIndex) != 1 {
		t.Fatalf("开场目录应列出唯一的分镜: %#v", catalogFocus.StoryboardIndex)
	}
	script := catalogFocus.StoryboardIndex[0]
	if script.ID == "" || script.Title != "送信分镜" || script.RowCount != 6 {
		t.Fatalf("目录中的分镜身份或行数有误: %+v", script)
	}
	_, contextJSON, exists := strings.Cut(initial.Canonical.SystemPrompt, "本轮执行上下文：\n")
	var context struct {
		Candidates []cloudAgentReferenceAnchor `json:"referenceCandidates"`
	}
	if !exists || json.Unmarshal([]byte(contextJSON), &context) != nil {
		t.Fatal("缺少本轮执行上下文中的候选参考")
	}
	imageCandidate := func(title string) cloudAgentReferenceAnchor {
		t.Helper()
		for _, candidate := range context.Candidates {
			if candidate.Title == title && candidate.Type == "image" && candidate.NodeID != "" {
				return candidate
			}
		}
		t.Fatalf("在开场执行上下文中找不到图片 %q", title)
		return cloudAgentReferenceAnchor{}
	}
	scene := imageCandidate("雨夜古巷")
	draft := imageCandidate("空白关键帧")
	private := imageCandidate("不可用的另一张图")
	if !scene.ReferenceReady || private.ReferenceReady {
		t.Fatalf("开场资源就绪状态与实际所有权不符: %+v %+v", scene, private)
	}
	references := []string{catalogFocus.Selection.FocusNodeIDs[0], scene.NodeID}
	inspected := creationMaps(read("canvas_get_state", map[string]any{"nodeIds": []string{references[0], references[1], private.NodeID}})["nodes"])
	characterView := cloudAgentNodeByID(inspected, references[0])["character"].(map[string]any)
	if characterView["imageReference"].(map[string]any)["ready"] != true || cloudAgentNodeByID(inspected, references[1])["outputReference"].(map[string]any)["ready"] != true {
		t.Fatalf("应可使用角色形象与已有的场景资源: %#v", inspected)
	}
	if unavailable := cloudAgentNodeByID(inspected, private.NodeID)["outputReference"].(map[string]any); unavailable["ready"] != false || stringValue(unavailable["issue"]) == "" {
		t.Fatalf("他人的图片应报告不可用及原因: %#v", unavailable)
	}
	readThird := func() (map[string]any, string) {
		t.Helper()
		result := read("canvas_read_storyboard", map[string]any{"nodeId": script.ID, "offset": 2})
		page := creationMaps(result["storyboard"].(map[string]any)["rows"])
		if len(page) != 1 || page[0]["shotNumber"] != float64(3) || stringValue(page[0]["rowId"]) == "" {
			t.Fatalf("第 3 镜回读失败: %#v", result)
		}
		return page[0], stringValue(result["canvasSnapshotHash"])
	}
	for _, bind := range []struct {
		action string
		linked []string
	}{{"bind_assets", references}, {"bind_outputs", []string{draft.NodeID}}} {
		row, snapshot := readThird()
		dispatch("canvas_edit_storyboard", bind.action, map[string]any{"nodeId": script.ID, "rowId": row["rowId"], "snapshotHash": snapshot, "action": bind.action, "linkedNodeIds": bind.linked})
	}
	row, _ := readThird()
	if row["imageNodeId"] != draft.NodeID || len(creationMaps(row["assetBindings"])) != 2 {
		t.Fatalf("第 3 镜绑定缺失: %#v", row)
	}
	catalog := read("model_list", map[string]any{"mode": "image", "referenceNodeIds": references})
	var args map[string]any
	for _, entry := range creationMaps(catalog["models"]) {
		generation := entry["generationArguments"].(map[string]any)
		if generation["channelModelKey"] == "pixel-image" {
			args = generation
			break
		}
	}
	if args == nil {
		t.Fatalf("目录未返回可接收两个真实参考的模型: %#v", catalog)
	}
	args["nodeId"], args["prompt"], args["referenceNodeIds"] = row["imageNodeId"], row["imageGenerationPrompt"], references
	dispatch("generate_media", "request-keyframe", args)
	run, state := load()
	if run.Status != "waiting_approval" || state.Approval == nil || state.Approval.Prepared == nil || state.Approval.Prepared.Quote.AmountMicrocredits <= 0 {
		t.Fatalf("第 3 镜未进入媒体报价审批: %s %s", run.Status, run.FailureMessage)
	}
	input := state.Approval.Prepared.Input
	images := creationMaps(input["referenceImages"])
	if len(images) != 2 || images[0]["id"] != references[0] || images[0]["storageKey"] != "resource:character-image" || images[1]["id"] != references[1] || images[1]["storageKey"] != "resource:ref-one" || !strings.Contains(stringValue(input["prompt"]), stringValue(row["imageGenerationPrompt"])) {
		t.Fatalf("待审批输入丢失参考顺序或镜头提示词: %#v", input)
	}
	target := creationMaps(read("canvas_get_state", map[string]any{"nodeIds": []string{draft.NodeID}})["nodes"])[0]
	finalRow, _ := readThird()
	bound := creationMaps(finalRow["assetBindings"])
	if finalRow["imageNodeId"] != target["id"] || len(bound) != 2 || !slices.Equal([]string{stringValue(bound[0]["nodeId"]), stringValue(bound[1]["nodeId"])}, references) || target["generationDraft"].(map[string]any)["submitted"] != false {
		t.Fatalf("审批后的目标行或草稿状态异常: %#v %#v", finalRow, target)
	}
	all := creationMaps(read("canvas_get_state", map[string]any{})["nodes"])
	storyboard := cloudAgentNodeByID(all, script.ID)["storyboard"].(map[string]any)
	for _, other := range creationMaps(storyboard["rows"]) {
		if other["id"] != finalRow["rowId"] && (stringValue(other["imageNodeId"]) != "" || len(creationMaps(other["assetBindings"])) > 0) {
			t.Fatalf("额外修改了第 %v 镜: %#v", other["shotNumber"], other)
		}
	}
	var mediaTasks int64
	if err := db.Model(&model.Task{}).Where("user_id = ? AND type IN ?", "user", []string{"canvas_image", "canvas_video", "canvas_audio"}).Count(&mediaTasks).Error; err != nil || mediaTasks != 0 {
		t.Fatalf("审批前的媒体任务计数为 %d，错误 %v", mediaTasks, err)
	}
}

func TestCloudAgentRainyAlleyUnreadableReferenceStopsBeforeApproval(t *testing.T) {
	service, db, args := agentPixelImageFixture(t)
	canvas, err := service.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	node := cloudAgentNodeByID(creationMaps(doc["nodes"]), args.ReferenceNodeIDs[0])
	node["title"] = "雨夜古巷"
	node["metadata"] = map[string]any{"status": "error", "storageKey": "resource:private"}
	updated, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(canvas).Update("payload_json", string(updated)).Error; err != nil {
		t.Fatal(err)
	}
	args.SnapshotHash = cloudAgentCanvasHash(doc)
	run, state := agentMediaRun(t, service, args, "auto")
	if err := service.advanceCloudAgentTool(run, &state); err != nil {
		t.Fatal(err)
	}
	run, err = service.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err = cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	receipt, ok := cloudAgentToolMessage(&state, agentMediaCall(args).ID)
	var detail map[string]any
	if !ok || json.Unmarshal([]byte(receipt), &detail) != nil || !cloudAgentToolContentIsError(receipt) || detail["phase"] != "admission" || detail["taskSubmitted"] != false || state.Approval != nil || run.Status == "waiting_approval" {
		t.Fatalf("不可读取的场景图应在媒体准入时拒绝: status=%s receipt=%s", run.Status, receipt)
	}
	var mediaTasks int64
	if err := db.Model(&model.Task{}).Where("user_id = ? AND type = ?", "user", "canvas_image").Count(&mediaTasks).Error; err != nil || mediaTasks != 0 {
		t.Fatalf("拒绝引用后的图片任务计数为 %d，错误 %v", mediaTasks, err)
	}
}
