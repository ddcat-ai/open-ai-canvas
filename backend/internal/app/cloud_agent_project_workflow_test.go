package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCloudAgentReadsInstalledWorkflowForLinkedDrama(t *testing.T) {
	service, fixture := newDramaTestService(t)
	service.dataDir = t.TempDir()
	const user = "usr-drama"
	if err := fixture.db.Model(&model.User{}).Where("id = ?", user).Updates(map[string]any{"status": model.UserStatusActive, "role": model.UserRoleUser}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	project := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual)
	canvas := &model.CanvasProject{ID: "project-workflow-canvas", UserID: user, ProjectID: project.Project.ID, Title: "已有短剧", PayloadJSON: `{"nodes":[],"connections":[]}`}
	if err := fixture.db.Create(canvas).Error; err != nil {
		t.Fatal(err)
	}
	if linked, err := dramaLinkedCanvas(service.repo, canvas); err != nil || !linked {
		t.Fatalf("测试画布未关联短剧项目: %v", err)
	}
	if _, err := service.SetSkillAdded(user, cloudAgentProjectWorkflowID, true); err != nil {
		t.Fatal(err)
	}
	pool, err := service.cloudAgentBuildSkillPool(user, "保持原样，直接出第 1 段试跑看效果", nil)
	if err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: canvas.ID, DramaLinked: true}, SkillVersions: pool.Versions}
	read := func(tool, arguments string) map[string]any {
		t.Helper()
		call := cloudAgentCall{ID: tool}
		call.Function.Name, call.Function.Arguments = tool, arguments
		result, err := cloudAgentReadToolCached(service.repo, user, state, call, service)
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return result.(map[string]any)
	}
	file, err := service.SkillPackageFile(user, cloudAgentProjectWorkflowID, cloudAgentProjectWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	assertCard := func(result map[string]any) {
		t.Helper()
		card, _ := result["projectWorkflow"].(map[string]any)
		if card["source"] != "installed_project_skill" || card["status"] != "read" || card["skillId"] != cloudAgentProjectWorkflowID || card["version"] != pool.Versions[cloudAgentProjectWorkflowID] || card["path"] != cloudAgentProjectWorkflowPath || card["content"] != file.Content || card["truncated"] != false || !strings.Contains(file.Content, "参考图顺序") {
			t.Fatalf("模型没有拿到已安装版本的制作说明：%#v", card)
		}
	}
	dramaContext := read("drama_get_context", `{}`)
	assertCard(dramaContext)
	receiptCall := cloudAgentCall{ID: "receipt"}
	receiptCall.Function.Name, receiptCall.Function.Arguments = "drama_get_context", `{}`
	cloudAgentToolResult("run", state, receiptCall, dramaContext, nil)
	if !strings.Contains(stringValue(state.Canonical.Messages[len(state.Canonical.Messages)-1]["content"]), "参考图顺序") {
		t.Fatal("模型工具结果缺少技能正文")
	}
	recorded := state.Events[len(state.Events)-1].Payload["result"].(map[string]any)["projectWorkflow"].(map[string]any)
	if recorded["status"] != "read" || recorded["path"] != cloudAgentProjectWorkflowPath || recorded["content"] != nil {
		t.Fatalf("诊断回执未保留技能读取凭据或重复保存了正文: %#v", recorded)
	}
	usage := cloudAgentSkillUsageFromEvents(state.Events)
	if len(usage.Skills) != 1 || usage.Skills[0].SkillID != cloudAgentProjectWorkflowID || usage.Skills[0].RunsEnabled != 1 || usage.Skills[0].CardReads != 1 {
		t.Fatalf("技能使用统计未登记本轮自动读取: %+v", usage)
	}
	assertCard(read("model_list", `{"mode":"video"}`))
	assertCard(read("model_list", `{"mode":"image"}`))
	assertMissing := func(result map[string]any) {
		t.Helper()
		if _, ok := result["projectWorkflow"]; ok {
			t.Fatal("不适用的技能正文进入上下文")
		}
	}
	assertMissing(read("model_list", `{}`))
	state.Request.DramaLinked = false
	assertMissing(read("model_list", `{"mode":"video"}`))
	state.Request.DramaLinked = true
	state.Skills = []cloudAgentSkill{{ID: "user-selected-specialist"}}
	assertMissing(read("drama_get_context", `{}`))
	state.Skills = nil
	if _, err := service.SetSkillAgentMode(user, cloudAgentProjectWorkflowID, "manual"); err != nil {
		t.Fatal(err)
	}
	assertMissing(read("model_list", `{"mode":"video"}`))
	assertMissing(read("drama_get_context", `{}`))
	pinned, err := service.cloudAgentBuildSkillPool(user, "", []string{cloudAgentProjectWorkflowID})
	if err != nil {
		t.Fatal(err)
	}
	state.Skills = pinned.Pinned
	assertCard(read("drama_get_context", `{}`))
	if _, err := service.SetSkillAdded(user, cloudAgentProjectWorkflowID, false); err != nil {
		t.Fatal(err)
	}
	assertMissing(read("model_list", `{"mode":"image"}`))
	assertMissing(read("drama_get_context", `{}`))
}
