package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestViralSegmentRecoveryUsesCurrentChainAndActualRefund(t *testing.T) {
	params, _ := json.Marshal(VideoReplicationParameters{ViralSource: "draft"})
	project := &model.VideoReplicationProject{ParametersJSON: string(params), Status: model.VideoReplicationStatusFailed}
	plan := &VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented, Continuity: viralContinuityTail}
	storyboard := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{
		{ID: "first"}, {ID: "second", Prompt: "原始提示词"}, {ID: "third"},
	}}
	runs := []model.VideoReplicationShotRun{
		{ID: "v1", ShotID: "first", Status: model.VideoReplicationRunSucceeded, OutputResourceID: "clip-one", Version: 2},
		{ID: "old", ShotID: "second", Status: model.VideoReplicationRunSucceeded, OutputResourceID: "old-clip", ParametersJSON: `{"tailRunId":"previous-first"}`, Version: 1},
		{ID: "v2", ShotID: "second", Status: model.VideoReplicationRunFailed, TaskID: "failed-task", Error: "声明式协议任务失败（任务 upstream-1）：输入内容未通过上游安全审核，请修改后重试", ParametersJSON: `{"tailRunId":"v1","retryPrompt":"修改后的提示词"}`, Version: 2},
	}
	recovery := viralSegmentRecovery(project, plan, storyboard, runs)
	if recovery == nil || recovery.Total != 3 || len(recovery.Completed) != 1 || recovery.Completed[0].ResourceID != "clip-one" {
		t.Fatalf("expected only the successfully connected first clip, got %+v", recovery)
	}
	failure := recovery.Failure
	if failure == nil || failure.Number != 2 || failure.AttemptID != "v2" || failure.Reason != "review" || failure.Prompt != "修改后的提示词" {
		t.Fatalf("expected a generic review failure for the current second segment, got %+v", failure)
	}
	failure.setBilling(model.BillingOrder{Status: model.BillingStatusRefunded, RefundedAmountMicrocredits: 6_500_000})
	if failure.BillingStatus != "refunded" || failure.RefundCredits != 6.5 {
		t.Fatalf("wrong refund details: %+v", failure)
	}
	step := viralChainNext(*storyboard, runs)
	if step.prev == nil || step.prev.ID != "v1" || step.index != 1 {
		t.Fatalf("retry must take the tail from the current first clip: %+v", step)
	}
}

func TestViralSegmentRetryOnlySubmitsCurrentBreak(t *testing.T) {
	svc, db, params, images := newViralBillingFixture(t, "fixed_request", []int{15})
	params.ViralSource, params.Auto = "draft", true
	rawParams, _ := json.Marshal(params)
	rawStoryboard, _ := json.Marshal(VideoReplicationStoryboard{Shots: []VideoReplicationShot{
		{ID: "first", DurationSec: 15, Prompt: "已生成"},
		{ID: "second", DurationSec: 15, Prompt: "需检查的描述"},
	}})
	now := time.Now()
	project := &model.VideoReplicationProject{ID: "resume-project", UserID: "user", Status: model.VideoReplicationStatusFailed, ParametersJSON: string(rawParams), StoryboardJSON: string(rawStoryboard), PlanConfirmedAt: &now}
	rawPlan, _ := json.Marshal(VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented, Continuity: viralContinuityTail, Digest: videoReplicationDigest(project), TargetSeconds: 30})
	project.PlanJSON = string(rawPlan)
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	images[0].ID, images[0].ProjectID, images[0].UserID = "product-asset", project.ID, project.UserID
	for _, row := range []any{
		&images[0],
		&model.Resource{ID: "tail-resource", UserID: "user", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady},
		&model.Task{ID: "previous-failed-task", UserID: "user", Type: "canvas_video", Status: model.TaskStatusFailed, Error: "输入内容未通过上游安全审核，请修改后重试"},
		&model.VideoReplicationShotRun{ID: "first-run", ProjectID: project.ID, UserID: "user", ShotID: "first", Version: 1, Status: model.VideoReplicationRunSucceeded, OutputResourceID: "first-clip", IdempotencyKey: "initial:first"},
		&model.VideoReplicationShotRun{ID: "failed-run", ProjectID: project.ID, UserID: "user", ShotID: "second", Version: 1, TaskID: "previous-failed-task", Status: model.VideoReplicationRunFailed, Error: "输入内容未通过上游安全审核，请修改后重试", ParametersJSON: `{"tailRunId":"first-run"}`, IdempotencyKey: "initial:second"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	extractions := 0
	svc.dramaTailFrameHook = func(userID, resourceID string, contentDurationMs int64) (string, error) {
		extractions++
		if userID != "user" || resourceID != "first-clip" {
			t.Fatalf("wrong segment supplied for tail extraction: %s %s", userID, resourceID)
		}
		return "tail-resource", nil
	}
	request := ViralSegmentRetry{ShotID: "second", AttemptID: "failed-run", Prompt: "需检查的描述"}
	if _, err := svc.retryViralSegment(project, request); err == nil || !strings.Contains(err.Error(), "先调整") {
		t.Fatalf("unchanged moderated request should not be resubmitted: %v", err)
	}
	request.Prompt = "调整后的第二段"
	for range 2 {
		if _, err := svc.retryViralSegment(project, request); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := svc.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil || len(runs) != 3 || extractions != 1 {
		t.Fatalf("retry replay should create one new run and reuse the first: %+v, extractions=%d, %v", runs, extractions, err)
	}
	run, _ := viralLatestRun(runs, "second")
	var recorded videoReplicationRunParameters
	_ = json.Unmarshal([]byte(run.ParametersJSON), &recorded)
	if run.TaskID == "" || recorded.TailRun != "first-run" || recorded.TailFrame != "tail-resource" || recorded.RetryPrompt != request.Prompt {
		t.Fatalf("wrong retry run: %+v, %+v", run, recorded)
	}
	if len(recorded.References) != 2 || recorded.References[1]["role"] != "first_frame" || !strings.Contains(run.Prompt, "指定首帧") {
		t.Fatalf("native first frame should be sent while keeping the product reference: %+v", recorded.References)
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Count(&orders).Error; err != nil || orders != 1 {
		t.Fatalf("retry replay must reserve exactly once: %d %v", orders, err)
	}
}
