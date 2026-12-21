package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSkillWindowDispatch(t *testing.T) {
	const source = "客人进门，把手里那封信交给掌柜。"
	const tail = "## 末章 单人递信\n只取原文写明的信纸颜色。示例含 </skill> 与 & 符号。"
	body := "## 光线术语\n" + strings.Repeat("这部分讨论其他场景的灯光和色温。\n", 1600) + tail
	for _, scenario := range []struct {
		name    string
		window  int
		invalid bool
	}{
		{"full", 128000, false}, {"selected", 12000, false}, {"invalid", 12000, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			service.dataDir = t.TempDir()
			skillAdministratorFixture(t, upstream.db, "author")
			if err := upstream.db.Model(&model.User{}).Where("id = ?", "usr-drama").Updates(map[string]any{"role": model.UserRoleUser, "status": model.UserStatusActive}).Error; err != nil {
				t.Fatal(err)
			}
			skill, err := service.CreateSkill("author", SkillMutationRequest{SkillName: "资产手册", Description: "写作方法", Instruction: body, Tag: "drama"})
			if err != nil {
				t.Fatal(err)
			}
			protocolName := model.ChannelInterfaceChatCompletion
			capability := DefaultModelCapabilityConfigForModel(string(protocolName), "text")
			capability.Text.ContextWindowTokens, capability.Text.MaxOutputTokens = scenario.window, 1024
			if err := upstream.db.Create(&model.ChannelModel{ID: "skill-writer", ChannelID: "ch", ModelKey: "text", Protocol: protocolName, Capability: "text", CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, capability), Enabled: true}).Error; err != nil {
				t.Fatal(err)
			}
			summary, err := service.CreateDrama("usr-drama", CreateDramaRequest{Name: "客栈", Start: true, Settings: DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, BibleSkill: &DramaSkillRef{SkillID: skill.SkillID}}, Chapters: []DramaChapterInput{{Title: "信", Text: source}}})
			if err != nil {
				t.Fatal(err)
			}
			project := summary.Project.ID
			runDramaTicks(t, service, project, 1)
			if len(upstream.requests) != 1 {
				t.Fatalf("first dispatch: %d tasks", len(upstream.requests))
			}
			first := upstream.requests[0]
			system := first.Input["config"].(map[string]any)["systemPrompt"]
			if scenario.name == "full" {
				if system != production.BibleSystemPrompt() || !strings.Contains(first.Prompt, production.WritingSkillReferenceText(body)) || strings.Count(first.Prompt, "</skill>") != 1 || !strings.Contains(first.Prompt, source) {
					t.Fatal("large window must send the complete method and material to the writer once")
				}
				return
			}
			job, err := service.repo.LatestDramaJob(project, model.DramaJobBible, "")
			if err != nil {
				t.Fatal(err)
			}
			reading, err := dramaJobSkillReading(job)
			if err != nil || reading == nil || reading.VersionID != skill.VersionID || system != dramaSkillReaderSystem || !strings.Contains(first.Prompt, "末章 单人递信") || strings.Contains(first.Prompt, body) {
				t.Fatalf("first task must enumerate the entire frozen guide: %v", err)
			}
			if !strings.Contains(first.Prompt, "从《信》到《信》共 1 章") || strings.Contains(first.Prompt, source) || strings.Contains(first.Prompt, "【本次写作任务】") {
				t.Fatal("selector must receive only the step brief and catalog")
			}
			selected := len(reading.Index)
			if scenario.invalid {
				selected++
			}
			result, _ := json.Marshal(map[string]string{"text": fmt.Sprintf(`{"sections":[%d]}`, selected)})
			if err := upstream.db.Model(&model.Task{}).Where("id = ?", job.TaskID).Update("result_json", string(result)).Error; err != nil {
				t.Fatal(err)
			}
			if !scenario.invalid {
				order := model.BillingOrder{ID: "skill-plan-order", UserID: "usr-drama", TaskID: job.TaskID, IdempotencyKey: "task:" + job.TaskID, AmountMicrocredits: 40, ActualAmountMicrocredits: 40, Status: model.BillingStatusSettled}
				if err := upstream.db.Create(&order).Error; err != nil {
					t.Fatal(err)
				}
				if err := upstream.db.Model(&model.Task{}).Where("id = ?", job.TaskID).Updates(map[string]any{"billing_order_id": order.ID, "project_id": project}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if _, err := service.SetDramaRunning("usr-drama", project, false); err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, project, 2)
			held, err := service.repo.LatestDramaJob(project, model.DramaJobBible, "")
			if err != nil || len(upstream.requests) != 1 || held.Status != model.DramaJobQueued || held.TaskID != "" || !dramaAttemptRecorded(held, job.TaskID) {
				t.Fatalf("paused selection was lost or wrongly applied: %+v %v", held, err)
			}
			if _, err := service.SetDramaRunning("usr-drama", project, true); err != nil {
				t.Fatal(err)
			}
			if !scenario.invalid {
				if err := service.repo.UpdateDramaProduction(project, map[string]any{"budget_microcredits": 40}); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, service, project, 1)
				limited, err := service.repo.DramaProduction(project)
				if err != nil || len(upstream.requests) != 1 || limited.PauseReason != dramaBudgetPauseReason || limited.SpentMicrocredits != 40 {
					t.Fatalf("paid selection must count before dispatching the writer: %+v %v", limited, err)
				}
				if err := service.repo.UpdateDramaProduction(project, map[string]any{"budget_microcredits": 100}); err != nil {
					t.Fatal(err)
				}
				if _, err := service.SetDramaRunning("usr-drama", project, true); err != nil {
					t.Fatal(err)
				}
			}
			runDramaTicks(t, service, project, 1)
			written, err := service.repo.LatestDramaJob(project, model.DramaJobBible, "")
			if err != nil {
				t.Fatal(err)
			}
			if scenario.invalid {
				if written.Status != model.DramaJobFailed || len(upstream.requests) != 1 || !strings.Contains(written.Error, "超出目录范围") {
					t.Fatalf("invalid selection must fail without submitting a writer: %s", written.Error)
				}
				return
			}
			if len(upstream.requests) != 2 || written.Status != model.DramaJobRunning || strings.Contains(written.PayloadJSON, `"skillReading"`) {
				t.Fatalf("wrong writer transition: %+v", written)
			}
			writer := upstream.requests[1]
			if writer.Input["config"].(map[string]any)["systemPrompt"] != production.BibleSystemPrompt() || !strings.Contains(writer.Prompt, production.WritingSkillReferenceText(tail)) || strings.Count(writer.Prompt, "</skill>") != 1 || strings.Contains(writer.Prompt, "光线术语") || !strings.Contains(writer.Prompt, source) {
				t.Fatal("writer must receive the selected original tail and the original material")
			}
			runDramaTicks(t, service, project, 1)
			finished, err := service.repo.LatestDramaJob(project, model.DramaJobBible, "")
			if err != nil || finished.Status != model.DramaJobSucceeded || !dramaAttemptRecorded(finished, written.TaskID) || !dramaAttemptRecorded(finished, job.TaskID) {
				t.Fatalf("final settlement or application missing: %+v, %v", finished, err)
			}
		})
	}
}
