package app

import (
	"encoding/json"
	"fmt"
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
	withInvalidHook := strings.Replace(plan, `"synopsis":"启程"`, `"synopsis":"启程","hook":5`, 1)
	if err := run.applyPlan(&model.DramaJob{PayloadJSON: `{"start":0,"end":1}`}, result(withInvalidHook)); err != nil {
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
	task, skip, err := run.submit(job)
	if err != nil || skip || task == nil || !strings.Contains(task.Prompt, first) || strings.Contains(task.Prompt, later) || !strings.Contains(job.PayloadJSON, `"novelDialogueMode":"adapted"`) {
		t.Fatalf("episode prompt/snapshot failed, skip = %v, error = %v", skip, err)
	}
	const script = `{"shots":[{"scene":"室内","speaker":"她","dialogue":"关好了。","action":"贴门听动静","durationSeconds":5,"sourceQuote":"出处"}]}`
	if err := run.applyScript(job, result(strings.Replace(script, "出处", "她把门关上。", 1))); err != nil {
		t.Fatal(err)
	}
	// 出处问题只影响追溯状态，不再阻止可用脚本落库。
	warningEpisode := episodes[1]
	if !strings.Contains(warningEpisode.Warning, "hook") {
		t.Fatalf("missing plan warning: %q", warningEpisode.Warning)
	}
	if err := service.repo.UpdateDramaEpisodeUser(warningEpisode.ID, map[string]any{"stage": model.DramaEpisodeScript, "novel_dialogue_mode": production.NovelDialogueAdapted, "synopsis": "", "hook": "已有钩子"}); err != nil {
		t.Fatal(err)
	}
	refreshedWarningEpisode, err := service.repo.DramaEpisode(project.ID, warningEpisode.ID)
	if err != nil {
		t.Fatal(err)
	}
	warningJob := &model.DramaJob{ID: newID(), ProjectID: project.ID, Kind: model.DramaJobScript, EpisodeID: warningEpisode.ID, PayloadJSON: fmt.Sprintf(`{"revision":%d,"novelDialogueMode":"adapted"}`, refreshedWarningEpisode.Revision)}
	const partial = `{"episode":{"synopsis":"乘船离开","hook":"替换钩子","cliffhanger":"谁在岸上"},"shots":[null,{"camera":5,"action":"望向岸边","dialogue":"走吧。","durationSeconds":"3.5秒","sourceQuote":"她把门关上。"}]}`
	if err := run.applyScript(warningJob, result(partial)); err != nil {
		t.Fatalf("missing source quote should not block script application: %v", err)
	}
	storedWarning, err := service.repo.DramaEpisode(project.ID, warningEpisode.ID)
	if err != nil || !strings.Contains(storedWarning.Warning, "出处待复核") || !strings.Contains(storedWarning.Warning, "camera") || !strings.Contains(storedWarning.Warning, "hook") || storedWarning.ShotCount != 1 || storedWarning.Synopsis != "乘船离开" || storedWarning.Hook != "已有钩子" || storedWarning.Cliffhanger != "谁在岸上" {
		t.Fatalf("source warning should be persisted with usable script: %+v, %v", storedWarning, err)
	}
	warningSummary, err := service.DramaSummary(owner, project.ID)
	if err != nil || warningSummary.Workflow.Outcome != "in_progress" || warningSummary.Workflow.WarningItems == 0 {
		t.Fatalf("warning should be visible in project outcome: %+v, %v", warningSummary.Workflow, err)
	}
	var warningItem *DramaInboxItem
	for index := range warningSummary.Inbox {
		if warningSummary.Inbox[index].Kind == "episode_warning" {
			warningItem = &warningSummary.Inbox[index]
			break
		}
	}
	if warningItem == nil || warningItem.Severity != "warning" {
		t.Fatalf("episode warning should be listed in inbox: %+v", warningSummary.Inbox)
	}
	reset, err := service.RescriptDramaEpisode(owner, project.ID, warningEpisode.ID)
	if err != nil || reset.Episode.Warning != "" || reset.Episode.DurationMs != 0 || len(reset.Shots) != 0 {
		t.Fatalf("old script state survived rescript: %+v, %v", reset.Episode, err)
	}
	extract := extractJob(t, run, episode.ID)
	if extract == nil {
		t.Fatal("no extraction job after the script introduced the room and speaker")
	}
	extractionTask, skip, err := run.submit(extract)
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

func TestDramaPlanAdvancesOnlyAfterValidResultCommits(t *testing.T) {
	service, upstream := newDramaTestService(t)
	summary := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual)
	project := summary.Project
	row, err := service.repo.DramaProduction(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := lateAssetRun(service, &project, row)
	for _, text := range []string{"", "{}", `{"episodes":[]}`} {
		job := &model.DramaJob{PayloadJSON: `{"start":0,"end":1}`}
		result, _ := json.Marshal(map[string]string{"text": text})
		if err := run.applyPlan(job, &model.Task{ResultJSON: string(result)}); err == nil || !strings.Contains(job.PayloadJSON, "invalidOutput") {
			t.Fatalf("invalid plan should wait for a corrected result: %v, %s", err, job.PayloadJSON)
		}
	}
	if err := upstream.db.Exec("CREATE TRIGGER reject_new_episode BEFORE INSERT ON drama_episodes BEGIN SELECT RAISE(ABORT, 'plan write interrupted'); END").Error; err != nil {
		t.Fatal(err)
	}
	err = run.applyPlan(&model.DramaJob{PayloadJSON: `{"start":0,"end":1}`}, &model.Task{ResultJSON: `{"text":"{\"episodes\":[{\"title\":\"启程\",\"chapters\":[1]}]}"}`})
	if err == nil || !strings.Contains(err.Error(), "plan write interrupted") {
		t.Fatalf("missing write failure: %v", err)
	}
	stored := mustDramaProduction(t, service, project.ID)
	if row.PlanCursor != 0 || row.PlanDone || stored.PlanCursor != 0 || stored.PlanDone {
		t.Fatal("failed transaction advanced the plan")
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
