package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

const (
	legacyShortSceneError   = "自动重写后仍未通过：目标 120 秒，45 镜原稿 118.9 秒，模型单段至少 25.0 秒。换场分别生成后，场内镜头不足以支撑所选时长档位，请调整场内节拍、分段范围或模型"
	legacyRequestTotalError = "自动重写后仍未通过：目标 120 秒，45 镜按场景分段并计入模型档位后至少需 125.0 秒。请调整场次、分段档位或本集时长"
	boundScriptTimingError  = "当前分段档位需补齐过多时长"
)

func seedFailedDramaScriptTiming(t *testing.T, reason string, bound bool) (*Service, *fakeDramaBackend, model.DramaEpisode, model.DramaJob, string) {
	t.Helper()
	service, backend := newDramaTestService(t)
	video := dramaVideoFixture()
	video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{25, 30}, Default: 25}
	setDramaVideoCapability(t, service, backend, video)
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaManual, Models: fakeDramaModels, ChaptersPerEpisode: 1}
	settings.EpisodeSeconds = 120
	settings.Storyboard.Pacing, settings.Storyboard.SegmentMode = production.PacingFast, production.SegmentAuto
	summary, err := service.CreateDrama(rewriteTestOwner, CreateDramaRequest{
		Name: "分镜恢复", Settings: settings, Start: true, EpisodeMode: DramaEpisodeModeChapter,
		Chapters: []DramaChapterInput{{Title: "第一章", Text: "少年走出客栈，沿着石桥来到城门。"}},
	})
	if err != nil || len(summary.Episodes) != 1 {
		t.Fatalf("create one episode: %v", err)
	}
	projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
	if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"stage": model.DramaStageProduce}); err != nil {
		t.Fatal(err)
	}
	if err := service.repo.UpdateDramaEpisodeUser(episodeID, map[string]any{"stage": model.DramaEpisodeScript, "error": reason}); err != nil {
		t.Fatal(err)
	}
	episode, err := service.repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, Kind: model.DramaJobScript, Status: model.DramaJobFailed, Error: reason}
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: episode.Revision, TimingFailed: reason == boundScriptTimingError})
	job.PayloadJSON = string(payload)
	if !bound {
		job.Attempt = dramaPromptAutoRewriteLimit
	}
	var shots []production.ScriptShot
	for index, scene := range []string{"老屋", "集市", "南街", "客栈", "城门"} {
		count, seconds := 10, 2.5
		if index == 0 {
			count, seconds = 5, 3.78
		}
		for range count {
			shots = append(shots, production.ScriptShot{Scene: scene, Action: "少年停下脚步", DurationSeconds: seconds})
		}
	}
	script, _ := json.Marshal(map[string]any{"shots": shots})
	result, _ := json.Marshal(map[string]string{"mode": "text", "text": string(script)})
	input, _ := json.Marshal(map[string]any{"metadata": map[string]string{
		"source": "drama_production", "domainProjectId": projectID, "episodeId": episodeID, "dramaJobId": job.ID,
	}})
	var latestTaskID string
	for index := range job.Attempt + 1 {
		if index > 0 {
			recordDramaAttempt(&job, "", dramaAttemptAutoRewrite, reason, 0)
		}
		task := seedDramaBillingOrder(t, backend.db, projectID, newID(), model.BillingOrder{
			AmountMicrocredits: 100, ActualAmountMicrocredits: 100, Status: model.BillingStatusSettled,
		})
		if err := backend.db.Model(task).Updates(map[string]any{"type": "canvas_text", "operation": "text", "input_json": string(input), "result_json": string(result)}).Error; err != nil {
			t.Fatal(err)
		}
		recordDramaAttempt(&job, task.ID, string(task.Status), "", 100)
		latestTaskID = task.ID
	}
	job.CostMicrocredits = 100
	if bound {
		job.TaskID = latestTaskID
	}
	if err := service.repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
		t.Fatal(err)
	}
	return service, backend, *episode, job, latestTaskID
}

func TestDramaScriptTimingReplayUsesPaidStoryboard(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		reason string
		bound  bool
	}{
		{"legacy short scene", legacyShortSceneError, false},
		{"legacy request total", legacyRequestTotalError, false},
		{"retained binding", boundScriptTimingError, true},
		{"result write failed", "结果处理失败，写入中断", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service, backend, original, failed, taskID := seedFailedDramaScriptTiming(t, scenario.reason, scenario.bound)
			before, err := service.DramaSummary(rewriteTestOwner, original.ProjectID)
			if err != nil || before.Production.SpentMicrocredits != int64(failed.Attempt+1)*100 {
				t.Fatalf("unexpected spend before replay: %d, %v", before.Production.SpentMicrocredits, err)
			}
			for range 2 {
				if _, err := service.RetryFailedDrama(rewriteTestOwner, original.ProjectID, "all"); err != nil {
					t.Fatal(err)
				}
			}
			replayed, err := service.repo.DramaJob(original.ProjectID, failed.ID)
			if err != nil || replayed.Status != model.DramaJobRunning || replayed.TaskID != taskID {
				t.Fatalf("latest paid task was not rebound: %+v, %v", replayed, err)
			}
			waiting, err := service.repo.DramaEpisode(original.ProjectID, original.ID)
			if err != nil || waiting.Revision != original.Revision || waiting.Error != original.Error {
				t.Fatalf("replay must protect the original revision until apply: %+v, %v", waiting, err)
			}
			runDramaTicks(t, service, original.ProjectID, 12)
			detail, err := service.DramaEpisodeDetail(rewriteTestOwner, original.ProjectID, original.ID)
			if err != nil || detail.Episode.Error != "" || detail.Episode.DurationMs != 118900 || len(detail.Shots) != 45 || len(detail.Segments) != 5 {
				t.Fatalf("stored storyboard did not advance: %v, %q, %d ms, %d shots, %d segments", err, detail.Episode.Error, detail.Episode.DurationMs, len(detail.Shots), len(detail.Segments))
			}
			replayed, err = service.repo.DramaJob(original.ProjectID, failed.ID)
			if err != nil || replayed.Status != model.DramaJobSucceeded || replayed.AttemptsJSON != failed.AttemptsJSON || backend.byKind["script"] != 0 {
				t.Fatalf("script replay made new attempts: %v, calls %d", err, backend.byKind["script"])
			}
			after, err := service.DramaSummary(rewriteTestOwner, original.ProjectID)
			if err != nil || after.Production.SpentMicrocredits != before.Production.SpentMicrocredits {
				t.Fatalf("unexpected spend after replay: %d, %v", after.Production.SpentMicrocredits, err)
			}
		})
	}
}

func TestDramaScriptTimingReplayGuardsCurrentDraft(t *testing.T) {
	for _, change := range []string{"source changed", "source changed after retry", "revision changed", "metadata mismatch", "still exceeds target", "write failure then changed source", "write failure then wrong task"} {
		t.Run(change, func(t *testing.T) {
			reason := boundScriptTimingError
			if change == "write failure then changed source" || change == "write failure then wrong task" {
				reason = "结果处理失败，写入中断"
			}
			service, backend, episode, failed, taskID := seedFailedDramaScriptTiming(t, reason, true)
			text := "修改后的原文。"
			chapterID := decodeStringList(episode.ChapterIDsJSON)[0]
			var err error
			switch change {
			case "source changed":
				_, err = service.UpdateDramaChapter(rewriteTestOwner, episode.ProjectID, chapterID, UpdateDramaChapterRequest{Text: &text})
			case "revision changed":
				err = service.repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"title": "新版本"})
			case "metadata mismatch", "write failure then wrong task":
				err = backend.db.Model(&model.Task{}).Where("id = ?", taskID).Update("input_json", `{"metadata":{"source":"drama_production","episodeId":"other"}}`).Error
			case "still exceeds target":
				settings := parseDramaSettings(mustDramaProduction(t, service, episode.ProjectID).SettingsJSON)
				settings.EpisodeSeconds = 30
				err = service.repo.UpdateDramaProduction(episode.ProjectID, map[string]any{"settings_json": encodeDramaSettings(settings)})
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.RetryFailedDrama(rewriteTestOwner, episode.ProjectID, "all"); err != nil {
				t.Fatal(err)
			}
			retried, err := service.repo.DramaJob(episode.ProjectID, failed.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := model.DramaJobFailed
			if change == "source changed" || change == "source changed after retry" || change == "still exceeds target" || change == "write failure then changed source" {
				wantStatus = model.DramaJobRunning
			}
			if retried.Status != wantStatus {
				t.Fatalf("retry status = %s, want %s", retried.Status, wantStatus)
			}
			if change == "source changed after retry" || change == "write failure then changed source" {
				if _, err := service.UpdateDramaChapter(rewriteTestOwner, episode.ProjectID, chapterID, UpdateDramaChapterRequest{Text: &text}); err != nil {
					t.Fatal(err)
				}
			}
			runDramaTicks(t, service, episode.ProjectID, 6)
			current, err := service.repo.DramaEpisode(episode.ProjectID, episode.ID)
			if change == "still exceeds target" {
				if err != nil || current.Error != "" || current.ShotCount != 45 || backend.byKind["script"] != 0 {
					t.Fatalf("over-budget paid result should be applied without a new text task: %+v, %v, calls %d", current, err, backend.byKind["script"])
				}
			} else if err != nil || current.Error == "" || current.ShotCount != 0 || backend.byKind["script"] != 0 {
				t.Fatalf("ineligible result changed the storyboard or dispatched text: %+v, %v, calls %d", current, err, backend.byKind["script"])
			}
			if (change == "source changed" || change == "source changed after retry" || change == "write failure then changed source") && current.Error != "原文已修改，无法沿用已有分镜，请确认后重新改编本集" {
				t.Fatalf("source changes must explain why the paid draft cannot be used: %q", current.Error)
			}
			retried, err = service.repo.DramaJob(episode.ProjectID, failed.ID)
			wantJobStatus := model.DramaJobFailed
			if change == "still exceeds target" {
				wantJobStatus = model.DramaJobSucceeded
			}
			if err != nil || retried.Status != wantJobStatus || retried.TaskID != taskID || retried.AttemptsJSON != failed.AttemptsJSON {
				t.Fatalf("failed replay must keep the settled task: %+v, %v", retried, err)
			}
		})
	}
}

func TestDramaScriptTimingReplayIgnoresPastStages(t *testing.T) {
	service, _, episode, failed, taskID := seedFailedDramaScriptTiming(t, boundScriptTimingError, true)
	if err := service.repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"stage": model.DramaEpisodeRender, "error": "合成失败"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RetryFailedDrama(rewriteTestOwner, episode.ProjectID, "all"); err != nil {
		t.Fatal(err)
	}
	existing, err := service.repo.DramaJob(episode.ProjectID, failed.ID)
	if err != nil || existing.Status != model.DramaJobFailed || existing.TaskID != taskID {
		t.Fatalf("retry revived an obsolete storyboard job: %+v, %v", existing, err)
	}
	current, err := service.repo.DramaEpisode(episode.ProjectID, episode.ID)
	if err != nil || current.Error != "" || current.Stage != model.DramaEpisodeRender {
		t.Fatalf("obsolete script result blocked render retry: %+v, %v", current, err)
	}
}
