package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestDramaPromptRecoversOnlyInvalidOutput(t *testing.T) {
	for _, scenario := range []string{"empty then valid", "empty after cleaning", "short requires review", "edited while running", "upstream failed"} {
		t.Run(scenario, func(t *testing.T) {
			svc, fake := newDramaTestService(t)
			project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
			var target, segmentID string
			var calls int
			svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
				task, err := fake.submit(user, req, timeline)
				if err != nil || req.Type != "canvas_text" {
					return task, err
				}
				config := req.Input["config"].(map[string]any)
				if !strings.Contains(stringValue(config["systemPrompt"]), "整段视频提示词") {
					return task, nil
				}
				meta := req.Input["metadata"].(map[string]any)
				if target == "" {
					target, segmentID = stringValue(meta["dramaJobId"]), stringValue(meta["shotId"])
				}
				if stringValue(meta["dramaJobId"]) != target {
					return task, nil
				}
				calls++
				if scenario == "upstream failed" {
					task.Status, task.Error = model.TaskStatusFailed, "上游拒绝"
				} else if calls == 1 || scenario == "short requires review" {
					task.ResultJSON = `{"text":"纳兰嫣然抬手：“我今日来，是要退婚。”"}`
					switch scenario {
					case "empty then valid":
						task.ResultJSON = `{"text":""}`
					case "empty after cleaning":
						task.ResultJSON = `{"text":"第一行："}`
					}
				}
				return task, fake.db.Save(task).Error
			}
			for tick := 0; tick < 20 && calls == 0; tick++ {
				runDramaTicks(t, svc, project, 1)
			}
			if calls != 1 {
				t.Fatalf("first submission count = %d", calls)
			}
			segment, err := svc.repo.DramaSegment(project, segmentID)
			if err != nil {
				t.Fatal(err)
			}
			var original model.DramaJob
			if err := fake.db.First(&original, "id = ?", target).Error; err != nil {
				t.Fatal(err)
			}
			queued := original
			queued.Status = model.DramaJobQueued
			if err := svc.repo.ResolveInvalidDramaPrompt(&queued, "replaced-task", segment.Revision); !errors.Is(err, repository.ErrDramaJobChanged) {
				t.Fatalf("stale task was accepted: %v", err)
			}
			manual := "创作者核对后保存的手写分镜。"
			if scenario == "edited while running" {
				if err := svc.UpdateDramaSegment("usr-drama", project, segment.EpisodeID, segment.SegmentIndex, UpdateDramaSegmentRequest{VideoPromptOverride: &manual}); err != nil {
					t.Fatal(err)
				}
			}
			runDramaTicks(t, svc, project, 30)
			var job model.DramaJob
			if err := fake.db.First(&job, "id = ?", target).Error; err != nil {
				t.Fatal(err)
			}
			updated, err := svc.repo.DramaSegment(project, segmentID)
			if err != nil {
				t.Fatal(err)
			}
			summary, err := svc.DramaSummary("usr-drama", project)
			if err != nil {
				t.Fatal(err)
			}
			var history []DramaJobAttempt
			if err := json.Unmarshal([]byte(job.AttemptsJSON), &history); err != nil {
				t.Fatal(err)
			}
			var rewrites, originalTaskRecords int
			for _, item := range history {
				if item.Status == dramaAttemptAutoRewrite {
					rewrites++
				}
				if item.TaskID == original.TaskID {
					originalTaskRecords++
				}
			}
			if originalTaskRecords != 1 {
				t.Fatalf("original task history: %+v", history)
			}
			switch scenario {
			case "empty then valid", "empty after cleaning":
				if calls != 2 || rewrites != 1 || job.Status != model.DramaJobSucceeded || summary.Workflow.PrimaryAction.Action != DramaNextActionEditFinal {
					t.Fatalf("recovery: calls=%d history=%+v status=%s", calls, history, summary.Production.Status)
				}
			case "short requires review":
				if calls != 1 || rewrites != 0 || updated.PromptStatus != model.DramaPromptReview || !strings.Contains(updated.PromptError, "较短") || summary.Workflow.PrimaryAction.Action != DramaNextActionReview {
					t.Fatalf("short prompt should wait for review: calls=%d history=%+v status=%s error=%s", calls, history, updated.PromptStatus, updated.PromptError)
				}
				if _, err := svc.RetryFailedDrama("usr-drama", project, "all"); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, svc, project, 25)
				final, err := svc.DramaSummary("usr-drama", project)
				if err != nil || calls != 1 || final.Workflow.PrimaryAction.Action != DramaNextActionReview {
					t.Fatalf("warning prompt should not be retried as a failure: %s, %v", final.Production.Status, err)
				}
			case "edited while running":
				if calls != 1 || rewrites != 0 || updated.VideoPromptOverride != manual || !dramaPromptReady(*updated) {
					t.Fatalf("manual edit lost: calls=%d history=%+v status=%s", calls, history, updated.PromptStatus)
				}
			case "upstream failed":
				if calls != 1 || rewrites != 0 || updated.PromptError != "上游拒绝" {
					t.Fatalf("upstream rejection: calls=%d history=%+v error=%s", calls, history, updated.PromptError)
				}
			}
		})
	}
}
