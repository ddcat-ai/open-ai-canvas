package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaEpisodeRewriteRetriesFailedSkillSelection(t *testing.T) {
	fixture := newEpisodeRewriteFixture(t)
	service, upstream, episode := fixture.service, fixture.backend, fixture.episode.Episode
	const direction = "受话人保持在同侧过肩位置。"
	body := "## 开场\n" + direction + "\n## 附录\n" + strings.Repeat("在长篇样例里解释主光的方向与阴影。\n", 1800)
	skill, err := service.CreateSkill(rewriteTestOwner, SkillMutationRequest{SkillName: "长篇分镜方法", Description: "指定开场规则", Instruction: body, Tag: "drama"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.script.Skill = &DramaSkillRef{SkillID: skill.SkillID, Path: "SKILL.md"}
	capability := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), fixture.script.Model.ModelKey)
	capability.Text.ContextWindowTokens, capability.Text.MaxOutputTokens = 32000, 1024
	if err := upstream.db.Model(&model.ChannelModel{}).Where("id = ?", fixture.script.Model.ModelKey).Update("capability_config_json", mustEncodeModelCapabilityConfig(t, capability)).Error; err != nil {
		t.Fatal(err)
	}
	if err := upstream.db.Model(&model.User{}).Where("id = ?", rewriteTestOwner).Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	var plannerTasks, writerTasks []string
	service.dramaTaskHook = func(userID string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(userID, req, timeline)
		if err != nil || req.Model != fixture.script.Model.ModelKey {
			return task, err
		}
		if req.Input["config"].(map[string]any)["systemPrompt"] != dramaSkillReaderSystem {
			writerTasks = append(writerTasks, task.ID)
			if !strings.Contains(req.Prompt, direction) || strings.Contains(req.Prompt, body) {
				t.Fatal("writer did not receive the chosen original chapter")
			}
			return task, nil
		}
		plannerTasks = append(plannerTasks, task.ID)
		if len(plannerTasks) == 1 {
			return task, upstream.db.Model(task).Updates(map[string]any{"status": model.TaskStatusFailed, "error": "选章上游失败"}).Error
		}
		return task, upstream.db.Model(task).Update("result_json", `{"text":"{\"sections\":[1]}"}`).Error
	}
	_, err = service.RewriteDramaEpisode(rewriteTestOwner, fixture.project, episode.ID, RewriteDramaEpisodeRequest{Scope: "storyboard_and_prompts", Revision: &episode.Revision, Script: fixture.script, Prompt: fixture.prompt})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, fixture.project, 3)
	failed, err := service.repo.LatestDramaJob(fixture.project, model.DramaJobScript, episode.ID)
	if err != nil || failed.Status != model.DramaJobFailed || len(plannerTasks) != 1 || len(writerTasks) != 0 || !dramaAttemptRecorded(failed, plannerTasks[0]) {
		t.Fatalf("expected one recorded planner failure, got %+v, %v", failed, err)
	}
	if _, err := service.RetryFailedDrama(rewriteTestOwner, fixture.project, "all"); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, fixture.project, 10)
	finished, err := service.repo.LatestDramaJob(fixture.project, model.DramaJobScript, episode.ID)
	if err != nil || finished.ID != failed.ID || finished.Status != model.DramaJobSucceeded || len(plannerTasks) != 2 || len(writerTasks) != 1 || !dramaAttemptRecorded(finished, plannerTasks[1]) || !dramaAttemptRecorded(finished, writerTasks[0]) {
		t.Fatalf("retry: %d planner tasks, %d writer tasks, job %+v, %v", len(plannerTasks), len(writerTasks), finished, err)
	}
}
