package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSourceExcerptAcrossPlanningWritingAndReview(t *testing.T) {
	const owner, first, later = "usr-drama", "她把门关上。窗边安静了。", "汽笛响了。渡船离岸。"
	service, _ := newDramaTestService(t)
	settings := DramaSettings{EpisodeMode: DramaEpisodeModeAuto, Models: fakeDramaModels, MediaMode: DramaMediaManual}
	settings.EpisodeSeconds, settings.NovelDialogueMode = 60, production.NovelDialogueAdapted
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	summary, err := service.CreateDrama(owner, CreateDramaRequest{Name: "渡口", Settings: settings, Chapters: []DramaChapterInput{{Title: "第一章", Text: first + later}}})
	if err != nil {
		t.Fatal(err)
	}
	project := &summary.Project
	row, err := service.repo.DramaProduction(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := lateAssetRun(service, project, row)
	result := func(text string) *model.Task {
		t.Helper()
		encoded, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			t.Fatal(err)
		}
		return &model.Task{ResultJSON: string(encoded)}
	}
	const plan = `{"episodes":[{"chapters":[1],"synopsis":"等候","sourceWindows":{"1":{"startQuote":"她把门关上。","endQuote":"窗边安静了。"}}},{"chapters":[1],"synopsis":"启程","sourceWindows":{"1":{"startQuote":"汽笛响了。","endQuote":"渡船离岸。"}}},{"chapters":[1],"synopsis":"回望","sourceWindows":{"1":{"startQuote":"她把门关上。","endQuote":"窗边安静了。","revisitReason":"从等船者视角回看关门。"}}}]}`
	if err := run.applyPlan(&model.DramaJob{PayloadJSON: `{"start":0,"end":1}`}, result(plan)); err != nil {
		t.Fatal(err)
	}
	episodes, err := service.repo.DramaEpisodes(project.ID)
	if err != nil || len(episodes) != 3 {
		t.Fatalf("saved episodes = %d, %v", len(episodes), err)
	}
	chapterID := decodeStringList(episodes[0].ChapterIDsJSON)[0]
	for index, excerpt := range []string{first, later, first} {
		var stored map[string]production.SourceWindow
		if err := json.Unmarshal([]byte(episodes[index].SourceWindowsJSON), &stored); err != nil || stored[chapterID].StartQuote == "" {
			t.Fatalf("episode %d has no stable chapter reference: %v, %v", index+1, stored, err)
		}
		sources, err := run.loadEpisodeSources(&episodes[index])
		if err != nil || len(sources) != 1 || sources[0].Text != excerpt {
			t.Fatalf("episode %d sources = %+v, %v", index+1, sources, err)
		}
		if index == 2 {
			const reason = "从等船者视角回看关门。"
			detail, err := service.DramaEpisodeDetail(owner, project.ID, episodes[index].ID)
			if err != nil || len(detail.Chapters) != 1 || detail.Chapters[0].RevisitReason != reason || !strings.Contains(production.ScriptPrompt(production.ScriptContext{SourceChapters: sources}), reason) {
				t.Fatalf("missing approved flashback intent: %+v, %v", detail.Chapters, err)
			}
		}
	}
	legacy := episodes[0]
	legacy.SourceWindowsJSON = ""
	if sources, err := run.loadEpisodeSources(&legacy); err != nil || len(sources) != 1 || sources[0].Text != first+later {
		t.Fatalf("legacy episode sources = %+v, %v", sources, err)
	}
	episode := &episodes[0]
	if err := service.repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"stage": model.DramaEpisodeScript}); err != nil {
		t.Fatal(err)
	}
	job := &model.DramaJob{ID: newID(), ProjectID: project.ID, Kind: model.DramaJobScript, EpisodeID: episode.ID}
	task, skip, err := run.submitScript(job)
	if err != nil || skip || task == nil || !strings.Contains(task.Prompt, first) || strings.Contains(task.Prompt, later) || !strings.Contains(job.PayloadJSON, `"novelDialogueMode":"adapted"`) {
		t.Fatalf("episode prompt/snapshot failed, skip = %v, error = %v", skip, err)
	}
	const script = `{"shots":[{"scene":"室内","speaker":"她","dialogue":"关好了。","action":"贴门听动静","durationSeconds":5,"sourceQuote":"出处"}]}`
	var issue *dramaTextOutputIssue
	if err := run.applyScript(job, result(strings.Replace(script, "出处", "渡船离岸。", 1))); !errors.As(err, &issue) || !strings.Contains(issue.Error(), "sourceQuote") {
		t.Fatalf("another episode's quote was not rejected: %v", err)
	}
	if err := run.applyScript(job, result(strings.Replace(script, "出处", "她把门关上。", 1))); err != nil {
		t.Fatal(err)
	}
	extract := extractJob(run.newJobs)
	if extract == nil {
		t.Fatal("no extraction job after the script introduced the room and speaker")
	}
	extractionTask, skip, err := run.submitCastExtract(extract)
	if err != nil || skip || extractionTask == nil || !strings.Contains(extractionTask.Prompt, first) || strings.Contains(extractionTask.Prompt, later) {
		t.Fatalf("late extraction received the wrong excerpt, skip = %v, error = %v", skip, err)
	}
	detail, err := service.DramaEpisodeDetail(owner, project.ID, episode.ID)
	if err != nil || len(detail.Chapters) != 1 || detail.Chapters[0].SourceExcerpt == nil || *detail.Chapters[0].SourceExcerpt != first || detail.Episode.NovelDialogueMode != production.NovelDialogueAdapted || detail.DialogueCheck == nil || detail.DialogueCheck.Mode != production.NovelDialogueAdapted || detail.DialogueCheck.SourceLines != 1 || detail.DialogueCheck.MissingCount != 0 {
		t.Fatalf("episode source review = %+v, chapter refs = %+v, %v", detail.DialogueCheck, detail.Chapters, err)
	}
	changed := "原文替换。" + later
	if _, err := service.UpdateDramaChapter(owner, project.ID, chapterID, UpdateDramaChapterRequest{Text: &changed}); err != nil {
		t.Fatal(err)
	}
	if _, err := run.loadEpisodeSources(episode); err == nil {
		t.Fatal("generation accepted an excerpt whose anchors disappeared")
	}
	detail, err = service.DramaEpisodeDetail(owner, project.ID, episode.ID)
	if err != nil || detail.SourceIssue == "" || detail.DialogueCheck == nil || detail.DialogueCheck.Issue != detail.SourceIssue || len(detail.Shots) != 1 {
		t.Fatalf("edited chapter should expose stale source while preserving the board: %q, %v", detail.SourceIssue, err)
	}
}

func TestDramaInvalidSourcePlanWaitsForExplicitRetry(t *testing.T) {
	service, upstream := newDramaTestService(t)
	summary := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual)
	projectID := summary.Project.ID
	for ticks := 0; upstream.byKind["plan"] == 0 && ticks < 5; ticks++ {
		runDramaTicks(t, service, projectID, 1)
	}
	plan, err := service.repo.LatestDramaJob(projectID, model.DramaJobPlan, "")
	if err != nil || plan.Status != model.DramaJobRunning || plan.TaskID == "" {
		t.Fatalf("first plan = %+v, %v", plan, err)
	}
	const malformed = `{"text":"{\"episodes\":[{\"chapters\":[1],\"synopsis\":\"上集\"},{\"chapters\":[1],\"synopsis\":\"下集\"}]}"}`
	if err := upstream.db.Model(&model.Task{}).Where("id = ?", plan.TaskID).Update("result_json", malformed).Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 3)
	row, err := service.repo.DramaProduction(projectID)
	if err != nil || row.Status != model.DramaStatusPaused || row.PlanCursor != 0 || upstream.byKind["plan"] != 1 || !strings.Contains(row.PauseReason, "sourceWindows") {
		t.Fatalf("invalid split should pause for review, calls = %d, row = %+v, %v", upstream.byKind["plan"], row, err)
	}
	if _, err := service.RetryFailedDrama("usr-drama", projectID, "all"); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 2)
	resolved, err := service.repo.DramaJob(projectID, plan.ID)
	if err != nil || resolved.Status != model.DramaJobSucceeded || resolved.TaskID == plan.TaskID || resolved.Attempt != 1 || upstream.byKind["plan"] != 2 {
		t.Fatalf("explicit retry should generate once on the same job, calls = %d, job = %+v, %v", upstream.byKind["plan"], resolved, err)
	}
	corrected, err := service.repo.TaskForUser("usr-drama", resolved.TaskID)
	if err != nil || !strings.Contains(corrected.Prompt, "上一版分集需要纠正") || !strings.Contains(corrected.Prompt, "缺少 sourceWindows") || !dramaAttemptRecorded(resolved, plan.TaskID) {
		t.Fatalf("corrected request or original billing record missing, %v", err)
	}
}
