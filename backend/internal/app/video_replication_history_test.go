package app

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationHistoryPreservesNewAnalysis(t *testing.T) {
	for _, previous := range []string{"quality_failed", "succeeded"} {
		for _, state := range []string{model.VideoReplicationStatusFailed, model.VideoReplicationStatusAnalyzed} {
			t.Run(previous+"/"+state, func(t *testing.T) {
				svc, project, db := videoReplicationAcceptanceProject(t, VideoReplicationParameters{Auto: true, ReplaceMode: "product"}, 1)
				stage, reason := "正在提交生成任务", ""
				if state == model.VideoReplicationStatusFailed {
					stage, reason = "分析失败", "第 1 段演示记录缺失"
				}
				if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"status": state, "stage": stage, "error": reason, "plan_json": "", "plan_confirmed_at": nil}); err != nil {
					t.Fatal(err)
				}
				// On analysis failure the saved storyboard can still refer to the previous attempt.
				old := model.VideoReplicationShotRun{ID: "previous", ProjectID: project.ID, UserID: project.UserID, ShotID: "shot_0", Version: 1, Kind: "video", Status: model.VideoReplicationRunSucceeded, Selected: true, OutputResourceID: "old-source"}
				if err := db.Create(&old).Error; err != nil {
					t.Fatal(err)
				}
				output := model.VideoReplicationOutput{ID: "old", ProjectID: project.ID, UserID: project.UserID, Status: previous, Error: "旧成片", ResourceID: "old-render", RunIDsJSON: `["previous"]`}
				if err := db.Create(&output).Error; err != nil {
					t.Fatal(err)
				}
				view, err := svc.VideoReplicationProject(project.UserID, project.ID)
				if err != nil {
					t.Fatal(err)
				}
				if view.Status != state || view.Stage != stage || view.Error != reason || len(view.Outputs) != 0 {
					t.Fatalf("old output displaced new analysis: %s %q %q %+v", view.Status, view.Stage, view.Error, view.Outputs)
				}
				gallery, err := svc.VideoReplicationGallery(project.UserID, 24)
				if err != nil || len(gallery) != 1 || gallery[0].Status != state || gallery[0].Stage != stage || len(gallery[0].Outputs) != 0 {
					t.Fatalf("gallery: %+v %v", gallery, err)
				}
				stored, err := svc.repo.VideoReplicationOutputs(project.UserID, project.ID)
				if err != nil || len(stored) != 1 || stored[0].Status != previous {
					t.Fatal("history mutated", err)
				}
			})
		}
	}
}

func TestSyncVideoReplicationHistoryMatchesNewShots(t *testing.T) {
	svc, db := newVideoReplicationTestService(t)
	project := &model.VideoReplicationProject{ID: "history", UserID: "owner", VideoType: "product", Status: model.VideoReplicationStatusAnalyzed, Stage: "正在提交生成任务", ParametersJSON: `{"auto":true,"replaceMode":"product"}`, StoryboardJSON: `{"shots":[{"id":"new-shot"}]}`, PlanJSON: `{"strategy":"segmented"}`}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	run := model.VideoReplicationShotRun{ID: "old-run", UserID: project.UserID, ProjectID: project.ID, ShotID: "old-shot", Version: 1, Kind: "video", Status: model.VideoReplicationRunSucceeded, Selected: true}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	old := model.VideoReplicationOutput{ID: "old", UserID: project.UserID, ProjectID: project.ID, Status: "succeeded", RunIDsJSON: `["old-run"]`}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.syncVideoReplication(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	if project.Status != model.VideoReplicationStatusAnalyzed {
		t.Fatalf("old success changed status: %+v", project)
	}
	// A recovered task still advances through its own status transitions.
	task := &model.Task{ID: "task", UserID: project.UserID, Type: "canvas_video", Status: model.TaskStatusRunning}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	current := model.VideoReplicationShotRun{ID: "new-run", UserID: project.UserID, ProjectID: project.ID, ShotID: "new-shot", Version: 1, Kind: "video", Status: model.VideoReplicationRunFailed, TaskID: task.ID, IdempotencyKey: "new"}
	if err := db.Create(&current).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.syncVideoReplication(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	if project.Status != model.VideoReplicationStatusGenerating || project.Progress != 0 || project.Stage != "视频生成中：已完成 0/1 段" {
		t.Fatalf("active run ignored: %+v", project)
	}
}

func TestVideoReplicationHistoryOnlyFiltersPreviousReplacement(t *testing.T) {
	p := &model.VideoReplicationProject{VideoType: "product", ParametersJSON: `{"auto":true,"replaceMode":"product"}`, Status: model.VideoReplicationStatusGenerating, AnalysisJSON: `{"analyzedAt":"2026-12-16T01:00:00Z"}`, StoryboardJSON: `{"shots":[{"id":"new"}]}`}
	now := time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC)
	runs := []model.VideoReplicationShotRun{{ID: "before", ShotID: "old"}, {ID: "after", ShotID: "new"}, {ID: "native", ShotID: videoReplicationNativeShotID, CreatedAt: now.Add(-time.Minute)}}
	outputs := []model.VideoReplicationOutput{
		{ID: "late", RunIDsJSON: `["before"]`, CreatedAt: now.Add(time.Minute)},
		{ID: "late-native", RunIDsJSON: `["native"]`, CreatedAt: now.Add(time.Minute)},
		{ID: "current", RunIDsJSON: `["after"]`, CreatedAt: now},
		{ID: "legacy", CreatedAt: now.Add(-time.Second)},
	}
	if got := currentReplicationOutputs(p, runs, outputs); len(got) != 1 || got[0].ID != "current" {
		t.Fatalf("unexpected history: %+v", got)
	}
	for _, raw := range []string{`{"auto":true,"viralSource":"script"}`, `{"auto":false,"replaceMode":"product"}`, `{"auto":true,"workspace":"script"}`} {
		p.ParametersJSON = raw
		if got := currentReplicationOutputs(p, runs, outputs); len(got) != len(outputs) {
			t.Fatal("filtered non-replication history", raw)
		}
	}
}
