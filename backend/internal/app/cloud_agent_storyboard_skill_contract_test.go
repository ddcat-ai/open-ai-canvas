package app

import (
	"encoding/json"
	"reflect"
	"regexp"
	"testing"

	"yingce/backend/builtin"
)

func TestCloudAgentStoryboardSkillRowRoundTrip(t *testing.T) {
	guide, err := builtin.FS.ReadFile("影策短剧制作工作流/references/artifact-schemas.md")
	if err != nil {
		t.Fatal(err)
	}
	readExample := func(heading string) map[string]any {
		t.Helper()
		example := regexp.MustCompile("(?s)\n## " + regexp.QuoteMeta(heading) + "\r?\n.*?```json\r?\n(.*?)\r?\n```").FindSubmatch(guide)
		if len(example) != 2 {
			t.Fatalf("内置技能缺少%s的 JSON 示例", heading)
		}
		var fields map[string]any
		if err := json.Unmarshal(example[1], &fields); err != nil {
			t.Fatal(err)
		}
		return fields
	}
	row := readExample("分镜行")
	service, canvas := cloudAgentStoryboardFixture(t)
	state := &cloudAgentRuntime{Request: agentTestRequest()}
	stateCall := cloudAgentStoryboardCall(t, "canvas_get_state", "read-canvas", map[string]any{})
	current, err := cloudAgentReadTool(service.repo, canvas.UserID, state, stateCall)
	if err != nil {
		t.Fatal(err)
	}
	create := cloudAgentStoryboardCall(t, "canvas_create_storyboard", "create-from-skill", map[string]any{
		"snapshotHash": current.(map[string]any)["snapshotHash"], "nodeId": "skill-storyboard",
		"title": "技能示例分镜", "rows": []map[string]any{row, {"durationSeconds": 3, "plotDescription": "送信人抬手敲门。"}},
	})
	policy, err := service.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyCloudAgentStoryboardMutation(service.repo, canvas.UserID, canvas.ID, create, policy); err != nil {
		t.Fatalf("创建技能示例分镜失败: %v", err)
	}
	readRow := func(offset int) (map[string]any, string) {
		t.Helper()
		read := cloudAgentStoryboardCall(t, "canvas_read_storyboard", "read-skill-row", map[string]any{"nodeId": "skill-storyboard", "offset": offset})
		result, err := cloudAgentReadTool(service.repo, canvas.UserID, state, read)
		if err != nil {
			t.Fatal(err)
		}
		view := result.(map[string]any)
		storyboard := view["storyboard"].(map[string]any)
		rows := creationMaps(storyboard["rows"])
		if len(rows) != 1 || stringValue(rows[0]["rowId"]) == "" || rows[0]["shotNumber"] != float64(offset+1) {
			t.Fatalf("技能示例回读时缺少镜头及其编号: %#v", rows)
		}
		return rows[0], stringValue(view["nodeSnapshotHash"])
	}
	first, _ := readRow(0)
	properties := cloudAgentStoryboardRowSchema()["properties"].(map[string]any)
	for field, expected := range row {
		if _, declared := properties[field]; !declared {
			t.Errorf("分镜工具没有声明示例字段 %s", field)
		}
		if actual := first[field]; !reflect.DeepEqual(actual, expected) {
			t.Errorf("分镜字段 %s 回读值为 %#v，期望 %#v", field, actual, expected)
		}
	}
	second, snapshot := readRow(1)
	if stringValue(second["continuityFromRowId"]) != "" {
		t.Fatalf("新建的第二镜接戏来源应为空: %#v", second)
	}
	update := cloudAgentStoryboardCall(t, "canvas_edit_storyboard", "edit-from-skill", map[string]any{
		"action": "update", "nodeId": "skill-storyboard", "snapshotHash": snapshot,
		"rowId": second["rowId"], "patch": readExample("接戏更新"),
	})
	if _, err := applyCloudAgentStoryboardMutation(service.repo, canvas.UserID, canvas.ID, update, policy); err != nil {
		t.Fatalf("执行技能示例接戏更新失败: %v", err)
	}
	updated, _ := readRow(1)
	if updated["continuityFromRowId"] != first["rowId"] || updated["rowId"] != second["rowId"] {
		t.Fatalf("第二镜应保留身份并承接直接前镜: %#v", updated)
	}
}
