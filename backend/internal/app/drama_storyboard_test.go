package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaStoryboardDefaultsForStoredAndNewProjects(t *testing.T) {
	old := parseDramaSettings(`{"storyboard":{"segmentSeconds":30}}`).Storyboard
	if old.SegmentMode != production.SegmentFixed || old.SegmentSeconds != 30 || old.Pacing != production.PacingRapid || old.Dialogue != production.DialogueDense || old.CameraMotion != 3 || old.ShotTarget(30) != 15 {
		t.Fatalf("previously saved project with missing fields: %+v", old)
	}
	fresh := parseDramaSettings(encodeDramaSettings(DramaSettings{})).Storyboard
	if fresh.SegmentMode != production.SegmentRange || fresh.SegmentMinSeconds != 8 || fresh.SegmentMaxSeconds != 15 || fresh.ShotTarget(30) != 7 || fresh.Pacing != production.PacingRelaxed || fresh.Dialogue != production.DialogueStandard || fresh.CameraMotion != 5 {
		t.Fatalf("new project after storing and reading: %+v", fresh)
	}
	chosen := parseDramaSettings(`{"storyboard":{"pacing":"fast","dialogue":"sparse","cameraMotion":1}}`).Storyboard
	if chosen.Pacing != production.PacingFast || chosen.Dialogue != production.DialogueSparse || chosen.CameraMotion != 1 {
		t.Fatalf("explicit project choices: %+v", chosen)
	}
}

func TestDramaOversizedWriterDraftKeepsItsEnding(t *testing.T) {
	for _, modelLimit := range []int{0, 24000, 6000} {
		limit, err := segmentPromptBudget(dramaVideoProfile{PromptMaxChars: modelLimit}, DramaSegmentRequest{Header: "甲乙"})
		want := dramaMaxSegmentPromptRunes
		if modelLimit == 6000 {
			want = 5996
		}
		if err != nil || limit != want {
			t.Fatalf("model limit %d: budget %d, want %d, err %v", modelLimit, limit, want, err)
		}
	}
	svc, _ := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)
	episodes, err := svc.repo.DramaEpisodes(project)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("episodes: %v, %v", episodes, err)
	}
	rows, err := svc.repo.DramaSegments(episodes[0].ID)
	if err != nil || len(rows) == 0 {
		t.Fatalf("segments: %v, %v", rows, err)
	}
	segment := rows[0]
	if err := svc.repo.UpdateDramaSegmentFields(segment.ID, map[string]any{"prompt_status": model.DramaMediaRunning}); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("字", dramaMaxSegmentPromptRunes) + "最后一句"
	result, _ := json.Marshal(map[string]string{"text": text})
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision, Condensed: dramaPromptCondenseAttempts})
	run := &dramaRun{s: svc, project: &model.Project{ID: project}}
	err = run.applySegmentPrompt(&model.DramaJob{ShotID: segment.ID, PayloadJSON: string(payload)}, &model.Task{ResultJSON: string(result)})
	var issue *dramaTextOutputIssue
	if !errors.As(err, &issue) || !issue.condenseExhausted {
		t.Fatalf("oversized draft did not fail explicitly: %v", err)
	}
	stored, err := svc.repo.DramaSegment(project, segment.ID)
	if err != nil || stored.VideoPrompt != text || dramaPromptReady(*stored) {
		t.Fatalf("unusable draft must stay available in full: %v", err)
	}
}

func TestDramaRecognizedStoryboardErrorStopsTranscription(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "双声列", SourceFormat: "storyboard", Start: true, Settings: DramaSettings{Models: fakeDramaModels}, Chapters: []DramaChapterInput{{Title: "原表", Text: "动作\t对白\t旁白\n推门\t甲：我回来了\t那天下着雨"}}})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, summary.Project.ID, 12)
	detail, err := svc.DramaEpisodeDetail("usr-drama", summary.Project.ID, summary.Episodes[0].ID)
	if err != nil || len(detail.Shots) != 0 || !strings.Contains(detail.Episode.Error, "第 2 行") || fake.byKind["script"] != 0 {
		t.Fatalf("invalid board must stop at the source row: shots=%d error=%q tasks=%v err=%v", len(detail.Shots), detail.Episode.Error, fake.byKind, err)
	}
	corrected := "动作\t对白\t旁白\n推门\t甲：我回来了\t—\n窗外落雨\t—\t那天下着雨"
	if _, err := svc.UpdateDramaChapter("usr-drama", summary.Project.ID, detail.Chapters[0].ID, UpdateDramaChapterRequest{Text: &corrected}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RescriptDramaEpisode("usr-drama", summary.Project.ID, detail.Episode.ID); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, summary.Project.ID, 8)
	detail, err = svc.DramaEpisodeDetail("usr-drama", summary.Project.ID, detail.Episode.ID)
	if err != nil || len(detail.Shots) != 2 || detail.Shots[1].Speaker != "旁白" || detail.DialogueCheck == nil || detail.DialogueCheck.SourceLines != 2 || detail.DialogueCheck.MissingCount != 0 || fake.byKind["script"] != 0 {
		t.Fatalf("corrected source did not import both lines: %+v, %v", detail.DialogueCheck, err)
	}
}

func TestDramaNovelDialogueAuditsSelectedLinesAndTheirSpeakers(t *testing.T) {
	service, _ := newDramaTestService(t)
	episode := model.DramaEpisode{ID: "episode", SourceFormat: production.SourceNovel}
	chapters := []model.ProjectUnit{{SourceText: "甲说：“此句可略。”\n小乙：“开门，雨停了。”\n天边露出晨光。\n甲：守住桥头。"}}
	casts := []model.DramaCast{{ID: "a", Kind: "character", Name: "甲"}, {ID: "b", Kind: "character", Name: "乙", AliasesJSON: `["小乙"]`}}
	shots := []model.DramaShot{{Speaker: "旁白", Dialogue: "天边露出晨光。"}, {Speaker: "乙", Dialogue: "开门"}, {Speaker: "乙", Dialogue: "雨停了。"}, {Action: "门开"}, {Speaker: "甲", Dialogue: "守住桥头。"}}
	check, err := service.dramaDialogueCheck("project", &episode, chapters, shots, casts)
	if err != nil || check == nil || check.SourceLines != 4 || check.MissingCount != 0 {
		t.Fatalf("selected novel excerpts with authorized speakers should match: %+v, %v", check, err)
	}
	shots[4].Speaker = "乙"
	shots = append(shots, model.DramaShot{Speaker: "乙", Dialogue: "平白添出来的一句。"}, model.DramaShot{Speaker: "乙", Dialogue: "雨停了。"})
	check, err = service.dramaDialogueCheck("project", &episode, chapters, shots, casts)
	want := []string{"乙：守住桥头。", "乙：平白添出来的一句。", "乙：雨停了。"}
	if err != nil || check == nil || check.SourceLines != 6 || check.MissingCount != len(want) || !slices.Equal(check.Missing, want) {
		t.Fatalf("misattributed, invented and repeated excerpts must be reported: %+v, %v", check, err)
	}
}

func TestDramaSegmentEditInvalidatesDescendantsAndRejectsLateResult(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	runDramaTicks(t, svc, project, 24)
	summary, _ := svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	saveTestDramaFinal(t, svc, fake, project, summary.Episodes[0])
	detail, err := svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	segment := detail.Segments[0]
	rows, _ := svc.repo.DramaSegments(episode)
	old := rows[0]
	var takes int64
	fake.db.Model(&model.DramaTake{}).Where("owner_id = ? AND kind = ?", segment.ID, "video").Count(&takes)
	if takes != 1 {
		t.Fatalf("segment history: %d", takes)
	}
	custom := "用户精确修改的剧情段提示词"
	if err := svc.UpdateDramaSegment("usr-drama", project, episode, segment.Index, UpdateDramaSegmentRequest{VideoPromptOverride: &custom}); err != nil {
		t.Fatal(err)
	}
	rows, _ = svc.repo.DramaSegments(episode)
	if rows[0].Revision <= old.Revision || rows[0].VideoStatus != "stale" || rows[1].VideoStatus != "stale" {
		t.Fatalf("must invalidate own media and downstream tail consumers: %+v", rows)
	}
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: old.Revision, Seconds: 5})
	lateID := fake.resource("usr-drama", "video", "video/mp4")
	task := &model.Task{ID: "late-video", ResultJSON: `{"mode":"video","video":{"resourceId":"` + lateID + `"}}`, Prompt: "old prompt"}
	run := &dramaRun{s: svc, project: &summary.Project}
	if err := run.applySegmentVideo(&model.DramaJob{ShotID: old.ID, PayloadJSON: string(payload)}, task); err != nil {
		t.Fatal(err)
	}
	rows, _ = svc.repo.DramaSegments(episode)
	if rows[0].VideoResourceID != old.VideoResourceID {
		t.Fatal("late result overwrote new intent")
	}
	history, err := svc.repo.DramaTakes(project, old.ID, "video", 10)
	if err != nil || len(history) != 2 || history[0].ResourceID != lateID {
		t.Fatalf("late video missing from history: %+v, %v", history, err)
	}
	before := fake.byKind["video"]
	runDramaTicks(t, svc, project, 4)
	if fake.byKind["video"] != before {
		t.Fatal("editing must not silently regenerate paid media")
	}
	updated, err := svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Segments[0].Custom || updated.Segments[0].VideoPrompt != custom || !updated.Episode.FinalStale {
		t.Fatalf("override: %+v", updated)
	}
	if err := svc.UpdateDramaSegment("other", project, episode, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &custom}); err == nil {
		t.Fatal("ownership")
	}
	if _, err := svc.GenerateDramaSegments("usr-drama", project, episode, GenerateDramaSegmentsRequest{Segments: []int{999}}); err == nil {
		t.Fatal("unknown segment")
	}
}

func TestParallelVideoEditDoesNotCascadeStaleLaterSegments(t *testing.T) {
	svc, _ := newDramaTestService(t)
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaAuto, Concurrency: 16, Models: fakeDramaModels, VideoContinuity: DramaContinuityParallel}
	settings.EpisodeSeconds = 60
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "并行编辑", Start: true, Settings: settings, Chapters: []DramaChapterInput{
		{Title: "第一章", Text: "甲……"}, {Title: "第二章", Text: "乙……"}, {Title: "第三章", Text: "丙……"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	project := summary.Project.ID
	runDramaTicks(t, svc, project, 24)
	summary, _ = svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	rows, err := svc.repo.DramaSegments(episode)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || rows[0].VideoStatus != model.DramaMediaReady || rows[1].VideoStatus != model.DramaMediaReady {
		t.Fatalf("need two ready segments under parallel continuity: %+v", rows)
	}
	laterStatus, laterRevision := rows[1].VideoStatus, rows[1].Revision
	custom := "并行模式只改本段提示词"
	if err := svc.UpdateDramaSegment("usr-drama", project, episode, rows[0].SegmentIndex, UpdateDramaSegmentRequest{VideoPromptOverride: &custom}); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.repo.DramaSegments(episode)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].VideoStatus != model.DramaMediaStale {
		t.Fatalf("edited segment must go stale: %+v", rows[0])
	}
	if rows[1].VideoStatus != laterStatus || rows[1].Revision != laterRevision {
		t.Fatalf("parallel continuity must not cascade-stale later segments: got %+v want status=%s revision=%d", rows[1], laterStatus, laterRevision)
	}
}

func TestParallelVideoRegenerateDoesNotCascadeStaleLaterSegments(t *testing.T) {
	svc, _ := newDramaTestService(t)
	settings := DramaSettings{ReviewMode: DramaReviewAuto, MediaMode: DramaMediaAuto, Concurrency: 16, Models: fakeDramaModels, VideoContinuity: DramaContinuityParallel}
	settings.EpisodeSeconds = 60
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "并行重生成", Start: true, Settings: settings, Chapters: []DramaChapterInput{
		{Title: "第一章", Text: "甲……"}, {Title: "第二章", Text: "乙……"}, {Title: "第三章", Text: "丙……"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	project := summary.Project.ID
	runDramaTicks(t, svc, project, 24)
	summary, _ = svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	rows, err := svc.repo.DramaSegments(episode)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || rows[0].VideoStatus != model.DramaMediaReady || rows[1].VideoStatus != model.DramaMediaReady {
		t.Fatalf("need two ready segments under parallel continuity: %+v", rows)
	}
	laterStatus, laterRevision := rows[1].VideoStatus, rows[1].Revision
	if _, err := svc.GenerateDramaSegments("usr-drama", project, episode, GenerateDramaSegmentsRequest{Segments: []int{rows[0].SegmentIndex}}); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.repo.DramaSegments(episode)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].VideoStatus != model.DramaMediaQueued {
		t.Fatalf("regenerated segment must be queued: %+v", rows[0])
	}
	if rows[1].VideoStatus != laterStatus || rows[1].Revision != laterRevision {
		t.Fatalf("parallel regenerate must not cascade-stale later segments: got %+v want status=%s revision=%d", rows[1], laterStatus, laterRevision)
	}
}

func TestDramaShotScriptEditAndPromptRewrite(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewEvery, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)
	summary, _ := svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	detail, err := svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	if detail.ScriptJob == nil || detail.Segments[0].PromptJob == nil || detail.Segments[0].Request.Seconds == 0 {
		t.Fatalf("missing request preview/jobs: %+v", detail)
	}
	camera := "缓慢推近"
	duration := 4.0
	if _, err := svc.UpdateDramaShot("usr-drama", project, detail.Shots[0].ID, UpdateDramaShotRequest{Camera: &camera, DurationSeconds: &duration}); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Segments[0].PromptStatus != model.DramaPromptConflict || detail.Shots[0].Camera != camera {
		t.Fatalf("shot edit must invalidate prompt: %+v", detail)
	}
	if _, err := svc.ApproveDramaEpisode("usr-drama", project, episode, ApproveDramaEpisodeRequest{}); err == nil {
		t.Fatal("stale prompts cannot be approved")
	}
	if _, err := svc.RequestDramaSegmentPrompts("usr-drama", project, episode, GenerateDramaSegmentsRequest{Segments: []int{0}}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project, 4)
	detail, err = svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Segments[0].PromptStatus != "ready" || fake.byKind["video"] != 0 {
		t.Fatalf("prompt rewrite must remain text-only: %+v", detail.Segments)
	}
	tooLong := 100.0
	if _, err := svc.UpdateDramaShot("usr-drama", project, detail.Shots[0].ID, UpdateDramaShotRequest{DurationSeconds: &tooLong}); err == nil {
		t.Fatal("duration limit")
	}
}

func TestDramaRequestPreviewEqualsSubmission(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)
	summary, _ := svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	// Generate only reference images first, then inspect the same inputs that video submission will use.
	if _, err := svc.ReleaseDramaMedia("usr-drama", project, ReleaseDramaMediaRequest{Target: "assets"}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project, 5)
	detail, err := svc.DramaEpisodeDetail("usr-drama", project, episode)
	if err != nil {
		t.Fatal(err)
	}
	preview := detail.Segments[0]
	kinds := []string{}
	for _, ref := range preview.Request.References {
		kinds = append(kinds, ref.Kind+":"+ref.Name)
		if !ref.Sent || ref.ResourceID == "" {
			t.Fatalf("ready reference images must be sent: %+v", ref)
		}
	}
	if strings.Join(kinds, ",") != "character:萧炎,character:纳兰嫣然,prop:退婚书,scene:萧家大厅" {
		t.Fatalf("references must list characters, props, then scenes: %v", kinds)
	}
	if !strings.Contains(preview.Request.Header, "参考图3：退婚书") {
		t.Fatalf("prop reference must be named in the request header: %q", preview.Request.Header)
	}
	if _, err := svc.ReleaseDramaMedia("usr-drama", project, ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{episode}}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, project, 12)
	var actual *CreateTaskRequest
	for i := range fake.requests {
		if fake.requests[i].Type == "canvas_video" {
			actual = &fake.requests[i]
			break
		}
	}
	if actual == nil {
		t.Fatal("video not submitted")
	}
	if actual.Operation != preview.Request.Operation || actual.Prompt != preview.Request.Header+"\n\n"+preview.VideoPrompt || actual.Input["config"].(map[string]any)["videoSeconds"] != itoa(preview.Request.Seconds) {
		t.Fatalf("preview mismatch: %+v %+v", preview, actual)
	}
}

func TestDramaLatePromptDoesNotOverwriteEditedShot(t *testing.T) {
	svc, _ := newDramaTestService(t)
	project := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, svc, project, 20)
	summary, _ := svc.DramaSummary("usr-drama", project)
	episode := summary.Episodes[0].ID
	rows, _ := svc.repo.DramaSegments(episode)
	segment := rows[0]
	shots, _ := svc.repo.DramaShots(episode)
	dialogue := "新的台词"
	if _, err := svc.UpdateDramaShot("usr-drama", project, shots[0].ID, UpdateDramaShotRequest{Dialogue: &dialogue}); err != nil {
		t.Fatal(err)
	}
	text := "第1段视频提示词正文，旧的台词与场面信息。角色动作、机位、环境和声音都已经过时。继续写足长度以便通过基本内容检查。"
	result, _ := json.Marshal(map[string]any{"text": text})
	run := &dramaRun{s: svc, project: &summary.Project}
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision, Seconds: 5})
	if err := run.applySegmentPrompt(&model.DramaJob{ShotID: segment.ID, PayloadJSON: string(payload)}, &model.Task{ID: "late", ResultJSON: string(result), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	rows, _ = svc.repo.DramaSegments(episode)
	if rows[0].VideoPrompt == text || rows[0].PromptStatus != model.DramaMediaReady || !strings.Contains(rows[0].VideoPrompt, dialogue) {
		t.Fatalf("late prompt overwrote edited script: %+v", rows[0])
	}
}

func TestDramaSettingsRejectUnreadablePromptSkill(t *testing.T) {
	svc, _ := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewAuto)
	settings := summary.Production.Settings
	settings.PromptSkill = &DramaSkillRef{SkillID: "missing-skill", SkillName: "不存在的技能"}
	_, err := svc.UpdateDramaSettings("usr-drama", summary.Project.ID, UpdateDramaSettingsRequest{Settings: &settings})
	assertSkillRuntimeStatus(t, err, 403)
	settings.PromptSkill = &DramaSkillRef{}
	if _, err := svc.UpdateDramaSettings("usr-drama", summary.Project.ID, UpdateDramaSettingsRequest{Settings: &settings}); err != nil {
		t.Fatalf("an empty skill ref clears the selection: %v", err)
	}
}
