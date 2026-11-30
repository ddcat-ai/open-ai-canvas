package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

const rewriteTestOwner = "usr-drama"

type episodeRewriteFixture struct {
	service *Service
	backend *fakeDramaBackend
	project string
	episode DramaEpisodeDetail
	sibling DramaEpisodeDetail
	script  *DramaRewriteStep
	prompt  *DramaRewriteStep
}

func newEpisodeRewriteFixture(t *testing.T) episodeRewriteFixture {
	t.Helper()
	service, backend := newDramaTestService(t)
	service.dataDir = t.TempDir()
	projectID := createTestDrama(t, service, DramaReviewAuto).Project.ID
	runDramaTicks(t, service, projectID, 30)
	summary, err := service.DramaSummary(rewriteTestOwner, projectID)
	if err != nil || len(summary.Episodes) != 2 {
		t.Fatalf("prepare two episodes: %d, %v", len(summary.Episodes), err)
	}
	fixture := episodeRewriteFixture{service: service, backend: backend, project: projectID}
	fixture.episode = fixture.detail(t, summary.Episodes[0].ID)
	fixture.sibling = fixture.detail(t, summary.Episodes[1].ID)
	if len(fixture.episode.Segments) < 2 || len(fixture.episode.Shots) == 0 || fixture.episode.Episode.Stage != model.DramaEpisodeRender || fixture.sibling.Episode.Stage != model.DramaEpisodeRender {
		t.Fatalf("expected completed media on both episodes: %s / %s", fixture.episode.Episode.Stage, fixture.sibling.Episode.Stage)
	}
	skillAdministratorFixture(t, backend.db, rewriteTestOwner)
	channel := model.ModelChannel{ID: "rewrite-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "集级重写测试"}
	if err := backend.db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	makeStep := func(key, method string) *DramaRewriteStep {
		t.Helper()
		entry := model.ChannelModel{ID: key, ChannelID: channel.ID, ModelKey: key, ProviderModelKey: key, DisplayName: key, Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true}
		profile, err := json.Marshal(DefaultModelCapabilityConfigForModel(string(entry.Protocol), key))
		if err != nil {
			t.Fatal(err)
		}
		entry.CapabilityConfigJSON = string(profile)
		if err := backend.db.Create(&entry).Error; err != nil {
			t.Fatal(err)
		}
		tier := newSelectionPriceTier("tier-"+key, "{}", key, "fixed_request")
		tier.ChannelModelID = entry.ID
		if err := backend.db.Create(&tier).Error; err != nil {
			t.Fatal(err)
		}
		skill, err := service.CreateSkill(rewriteTestOwner, SkillMutationRequest{SkillName: key, Description: method, Instruction: "# " + key + "\n\n" + method, Tag: "drama", IsPrivate: true})
		if err != nil {
			t.Fatal(err)
		}
		return &DramaRewriteStep{Model: DramaModelChoice{ChannelID: channel.ID, ModelKey: key}, Skill: &DramaSkillRef{SkillID: skill.SkillID, Path: "SKILL.md"}}
	}
	fixture.script = makeStep("rewrite-script", "用水纹转场设计分镜")
	fixture.prompt = makeStep("rewrite-prompt", "用足音标记镜内节拍")
	return fixture
}

func (fixture episodeRewriteFixture) detail(t *testing.T, episodeID string) DramaEpisodeDetail {
	t.Helper()
	detail, err := fixture.service.DramaEpisodeDetail(rewriteTestOwner, fixture.project, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func TestDramaEpisodeRewriteUsesSelectedModelsAndSkills(t *testing.T) {
	for _, scope := range []string{"storyboard_and_prompts", "prompts"} {
		t.Run(scope, func(t *testing.T) {
			fixture := newEpisodeRewriteFixture(t)
			service, projectID := fixture.service, fixture.project
			episodeID := fixture.episode.Episode.ID
			manual := "手写版本保留这一句，并把镜头停在门边。"
			if scope == "prompts" {
				if err := service.UpdateDramaSegment(rewriteTestOwner, projectID, episodeID, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &manual}); err != nil {
					t.Fatal(err)
				}
			}
			before := fixture.detail(t, episodeID)
			productionBefore, err := service.repo.DramaProduction(projectID)
			if err != nil {
				t.Fatal(err)
			}
			req := RewriteDramaEpisodeRequest{Scope: scope, Revision: &before.Episode.Revision, Prompt: fixture.prompt}
			if scope == "storyboard_and_prompts" {
				req.Script = fixture.script
			}
			requestsAtStart := len(fixture.backend.requests)
			queued, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, req)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(queued.Shots, before.Shots) || queued.Segments[0].VideoResourceID != before.Segments[0].VideoResourceID || !queued.Episode.RewriteReviewRequired {
				t.Fatal("queuing replaced the current media or storyboard before a new result")
			}
			runDramaTicks(t, service, projectID, 12)
			after := fixture.detail(t, episodeID)
			scriptCalls, promptCalls := 0, 0
			for _, task := range fixture.backend.requests[requestsAtStart:] {
				config, ok := task.Input["config"].(map[string]any)
				if task.Type != "canvas_text" || !ok || config["channelId"] != "rewrite-channel" || task.ProjectID != projectID {
					t.Fatalf("unexpected task before review: type=%s model=%s project=%s", task.Type, task.Model, task.ProjectID)
				}
				switch task.Model {
				case fixture.script.Model.ModelKey:
					scriptCalls++
					if !strings.Contains(task.Prompt, "用水纹转场设计分镜") || strings.Contains(task.Prompt, "用足音标记镜内节拍") {
						t.Fatal("script task did not receive its selected skill")
					}
				case fixture.prompt.Model.ModelKey:
					promptCalls++
					if !strings.Contains(task.Prompt, "用足音标记镜内节拍") || strings.Contains(task.Prompt, "用水纹转场设计分镜") {
						t.Fatal("prompt task did not receive its selected skill")
					}
				default:
					t.Fatalf("wrong text model: %s", task.Model)
				}
			}
			if promptCalls != len(after.Segments) || promptCalls == 0 {
				t.Fatalf("prompt calls %d, segments %d", promptCalls, len(after.Segments))
			}
			if scope == "prompts" {
				if scriptCalls != 0 || !reflect.DeepEqual(after.Shots, before.Shots) || len(after.Segments) != len(before.Segments) {
					t.Fatal("prompt-only rewrite altered the storyboard")
				}
				for index, segment := range after.Segments {
					if segment.ID != before.Segments[index].ID || segment.VideoResourceID != before.Segments[index].VideoResourceID {
						t.Fatal("prompt-only rewrite removed a segment or its video")
					}
				}
				if current := after.Segments[0]; !current.Custom || current.VideoPrompt != manual || current.Generated == "" || current.PromptStatus != model.DramaPromptReview {
					t.Fatalf("AI candidate displaced a handwritten prompt: %+v", current)
				}
				if err := service.UpdateDramaSegment(rewriteTestOwner, projectID, episodeID, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &manual}); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, service, projectID, 5)
				after = fixture.detail(t, episodeID)
			} else if scriptCalls != 1 || len(after.Shots) == 0 || before.Shots[0].ID == after.Shots[0].ID {
				t.Fatal("successful storyboard rewrite did not replace the shots exactly once")
			}
			productionAfter, err := service.repo.DramaProduction(projectID)
			if err != nil || productionAfter.SettingsJSON != productionBefore.SettingsJSON {
				t.Fatalf("project settings changed: %v", err)
			}
			sibling := fixture.detail(t, fixture.sibling.Episode.ID)
			if !reflect.DeepEqual(sibling.Shots, fixture.sibling.Shots) || !reflect.DeepEqual(sibling.Segments, fixture.sibling.Segments) || sibling.Episode.Revision != fixture.sibling.Episode.Revision {
				t.Fatal("episode rewrite affected a sibling episode")
			}
			if after.Episode.Stage != model.DramaEpisodeReview || !after.Episode.RewriteReviewRequired || after.Episode.Approved {
				t.Fatalf("auto production did not stop at episode review: %+v", after.Episode)
			}
			videoCalls := fixture.backend.byKind["video"]
			if _, err := service.ApproveDramaEpisode(rewriteTestOwner, projectID, episodeID, ApproveDramaEpisodeRequest{}); err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, projectID, 10)
			if fixture.backend.byKind["video"] <= videoCalls {
				t.Fatal("explicit episode approval did not resume video generation")
			}
		})
	}
}

func TestDramaEpisodeRewriteRejectsInvalidScopesAndConcurrentChanges(t *testing.T) {
	fixture := newEpisodeRewriteFixture(t)
	service, projectID, episodeID := fixture.service, fixture.project, fixture.episode.Episode.ID
	revision := fixture.episode.Episode.Revision
	for _, req := range []RewriteDramaEpisodeRequest{
		{Scope: "unknown", Revision: &revision, Prompt: fixture.prompt},
		{Scope: "prompts", Prompt: fixture.prompt},
		{Scope: "prompts", Revision: &revision, Script: fixture.script, Prompt: fixture.prompt},
		{Scope: "storyboard_and_prompts", Revision: &revision, Prompt: fixture.prompt},
		{Scope: "prompts", Revision: &revision, Prompt: &DramaRewriteStep{Model: fakeDramaModels.Video}},
	} {
		_, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, req)
		assertSkillRuntimeStatus(t, err, 400)
	}
	req := RewriteDramaEpisodeRequest{Scope: "storyboard_and_prompts", Revision: &revision, Script: fixture.script, Prompt: fixture.prompt}
	if _, err := service.RewriteDramaEpisode("other-owner", projectID, episodeID, req); err == nil {
		t.Fatal("non-owner could rewrite the episode")
	}
	queued, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, req)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *AppError
	if _, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, req); !errors.As(err, &conflict) || conflict.Reason != "drama_episode_revision_conflict" {
		t.Fatalf("stale request: %v", err)
	}
	req.Revision = &queued.Episode.Revision
	if _, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, req); !errors.As(err, &conflict) || conflict.Reason != "drama_episode_busy" {
		t.Fatalf("busy request: %v", err)
	}
	start := len(fixture.backend.requests)
	runDramaTicks(t, service, projectID, 1)
	if len(fixture.backend.requests) != start+1 || fixture.backend.requests[start].Model != fixture.script.Model.ModelKey {
		t.Fatal("rewrite was not submitted before the competing edit")
	}
	action := "她把桌上的信折好。"
	if _, err := service.UpdateDramaShot(rewriteTestOwner, projectID, fixture.episode.Shots[0].ID, UpdateDramaShotRequest{Action: &action}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 8)
	after := fixture.detail(t, episodeID)
	if len(after.Shots) != len(fixture.episode.Shots) || after.Shots[0].ID != fixture.episode.Shots[0].ID || after.Shots[0].Action != action || len(fixture.backend.requests) != start+1 {
		t.Fatal("late storyboard result replaced the user edit or dispatched dependent work")
	}
}

func TestDramaEpisodeCanUseExistingPromptsAfterFailedRewrite(t *testing.T) {
	fixture := newEpisodeRewriteFixture(t)
	service, projectID, episode := fixture.service, fixture.project, fixture.episode.Episode
	row, err := service.repo.DramaProduction(projectID)
	if err != nil {
		t.Fatal(err)
	}
	settings := parseDramaSettings(row.SettingsJSON)
	settings.MediaMode, settings.ReviewMode = DramaMediaManual, DramaReviewEvery
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"settings_json": string(encoded)}); err != nil {
		t.Fatal(err)
	}
	queued, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episode.ID, RewriteDramaEpisodeRequest{
		Scope: "storyboard_and_prompts", Revision: &episode.Revision, Script: fixture.script, Prompt: fixture.prompt,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := ApproveDramaEpisodeRequest{UseExistingPrompts: true, Revision: &queued.Episode.Revision}
	_, err = service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
	assertSkillRuntimeStatus(t, err, 400)
	job, err := service.repo.LatestDramaJob(projectID, model.DramaJobScript, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	job.Status, job.Error = model.DramaJobFailed, "自动重写后仍未通过"
	if err := service.repo.SaveDramaJob(job); err != nil {
		t.Fatal(err)
	}
	if err := service.repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"error": "", "media_released": false}); err != nil {
		t.Fatal(err)
	}
	segments, err := service.repo.DramaSegments(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	pending := segments[1]
	if err := service.repo.UpdateDramaSegmentFields(pending.ID, map[string]any{"video_status": "", "video_resource_id": "", "tail_frame_resource_id": ""}); err != nil {
		t.Fatal(err)
	}
	_, err = service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
	assertSkillRuntimeStatus(t, err, 409)
	current := fixture.detail(t, episode.ID).Episode
	req.Revision = &current.Revision
	if _, err := service.ApproveDramaEpisode("other-owner", projectID, episode.ID, req); err == nil {
		t.Fatal("non-owner could confirm the existing prompts")
	}
	_, err = service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, ApproveDramaEpisodeRequest{})
	assertSkillRuntimeStatus(t, err, 400)
	promptJob := episodeRewriteJob(&current, model.DramaJobSegmentPrompt, pending.ID, pending.Revision, &dramaRewriteSteps{Prompt: fixture.prompt}, 0, "prompt in progress")
	if err := service.repo.CreateDramaJobs([]model.DramaJob{promptJob}); err != nil {
		t.Fatal(err)
	}
	_, err = service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
	assertSkillRuntimeStatus(t, err, 400)
	promptJob.Status = model.DramaJobCanceled
	if err := service.repo.SaveDramaJob(&promptJob); err != nil {
		t.Fatal(err)
	}
	if err := service.repo.UpdateDramaSegmentFields(pending.ID, map[string]any{"prompt_status": model.DramaPromptConflict}); err != nil {
		t.Fatal(err)
	}
	_, err = service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
	assertSkillRuntimeStatus(t, err, 400)
	if err := service.repo.UpdateDramaSegmentFields(pending.ID, map[string]any{"prompt_status": model.DramaMediaReady}); err != nil {
		t.Fatal(err)
	}
	before, err := service.repo.DramaSegments(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := service.ApproveDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if result := approved.Episode; result.Stage != model.DramaEpisodeReview || !result.Approved || result.RewriteReviewRequired || result.MediaReleased || result.Error != "" {
		t.Fatalf("expected recovered manual episode: %+v", result)
	}
	if !reflect.DeepEqual(approved.Shots, fixture.episode.Shots) || approved.ScriptJob == nil || approved.ScriptJob.Status != model.DramaJobFailed {
		t.Fatal("recovering the old prompts changed the storyboard or erased the failed job")
	}
	after, err := service.repo.DramaSegments(episode.ID)
	if err != nil || !reflect.DeepEqual(before, after) || after[0].VideoResourceID == "" {
		t.Fatalf("recovering the old prompts changed the existing segments: %v", err)
	}
	videoCalls := fixture.backend.byKind["video"]
	runDramaTicks(t, service, projectID, 3)
	if fixture.backend.byKind["video"] != videoCalls {
		t.Fatal("confirmation started video generation while manual media was held")
	}
	if _, err := service.GenerateDramaSegments(rewriteTestOwner, projectID, episode.ID, GenerateDramaSegmentsRequest{Segments: []int{pending.SegmentIndex}}); err != nil {
		t.Fatalf("manual video generation remained blocked after confirmation: %v", err)
	}
	runDramaTicks(t, service, projectID, 5)
	if fixture.backend.byKind["video"] != videoCalls+1 {
		t.Fatal("the explicit video request did not generate the remaining segment")
	}
}

func TestDramaEpisodeRewriteFailedScriptKeepsPreviousBoard(t *testing.T) {
	fixture := newEpisodeRewriteFixture(t)
	original := fixture.episode
	rejected := 0
	fixture.backend.fail = func(task CreateTaskRequest) bool {
		if task.Model != fixture.script.Model.ModelKey {
			return false
		}
		rejected++
		return true
	}
	beforeRequests := len(fixture.backend.requests)
	_, err := fixture.service.RewriteDramaEpisode(rewriteTestOwner, fixture.project, original.Episode.ID, RewriteDramaEpisodeRequest{
		Scope: "storyboard_and_prompts", Revision: &original.Episode.Revision, Script: fixture.script, Prompt: fixture.prompt,
	})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, fixture.service, fixture.project, 8)
	after := fixture.detail(t, original.Episode.ID)
	if rejected == 0 || after.ScriptJob == nil || after.ScriptJob.Status != model.DramaJobFailed || after.ScriptJob.Error == "" {
		t.Fatal("upstream rejection was not recorded on the script job")
	}
	if !reflect.DeepEqual(after.Shots, original.Shots) || !reflect.DeepEqual(after.Segments, original.Segments) || len(fixture.backend.requests) != beforeRequests {
		t.Fatal("failed script replaced the existing storyboard, media or submitted follow-up tasks")
	}
}

func TestDramaEpisodeRewriteCorrectsTimingBeforeReplacingBoard(t *testing.T) {
	fixture := newEpisodeRewriteFixture(t)
	service, projectID, episodeID := fixture.service, fixture.project, fixture.episode.Episode.ID
	row, err := service.repo.DramaProduction(projectID)
	if err != nil {
		t.Fatal(err)
	}
	settings := parseDramaSettings(row.SettingsJSON)
	settings.EpisodeSeconds = 120
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentMinSeconds, settings.Storyboard.SegmentMaxSeconds = production.SegmentRange, 27, 30
	video := dramaVideoFixture()
	video.Duration = VideoDurationConfig{Selection: "range", Min: 27, Max: 30, Step: 1, Default: 27}
	setDramaVideoCapability(t, service, fixture.backend, video)
	if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"settings_json": encodeDramaSettings(settings), "status": model.DramaStatusPaused}); err != nil {
		t.Fatal(err)
	}
	before := fixture.detail(t, episodeID)
	result := func(count int, dialogue string, seconds float64) string {
		shots := make([]production.ScriptShot, count)
		for index := range shots {
			shots[index] = production.ScriptShot{Scene: "后山", Action: "少年抬头", Dialogue: dialogue, DurationSeconds: seconds}
		}
		script, err := json.Marshal(map[string]any{"shots": shots})
		if err != nil {
			t.Fatal(err)
		}
		output, err := json.Marshal(map[string]string{"text": string(script)})
		if err != nil {
			t.Fatal(err)
		}
		return string(output)
	}
	modelResult := result(73, "快把守在桥头的人叫回来吧", 2.7)
	var scriptTasks []string
	promptCalls := 0
	service.dramaTaskHook = func(userID string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := fixture.backend.submit(userID, req, timeline)
		if err != nil {
			return nil, err
		}
		switch req.Model {
		case fixture.script.Model.ModelKey:
			scriptTasks = append(scriptTasks, task.ID)
			if len(scriptTasks) == 2 && (!strings.Contains(req.Prompt, "上一版分镜") || !strings.Contains(req.Prompt, "120")) {
				t.Fatal("automatic script correction did not receive the rejected timing and target")
			}
			task.ResultJSON = modelResult
			err = fixture.backend.db.Model(task).Update("result_json", modelResult).Error
		case fixture.prompt.Model.ModelKey:
			promptCalls++
		}
		return task, err
	}
	_, err = service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, RewriteDramaEpisodeRequest{Scope: "storyboard_and_prompts", Revision: &before.Episode.Revision, Script: fixture.script, Prompt: fixture.prompt})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 12)
	failed := fixture.detail(t, episodeID)
	if len(scriptTasks) != 2 || promptCalls != 0 || !strings.Contains(failed.Episode.Error, "120") || !reflect.DeepEqual(failed.Shots, before.Shots) || !reflect.DeepEqual(failed.Segments, before.Segments) {
		t.Fatalf("failed rewrite should retain the previous board after one correction: scripts=%d prompts=%d error=%q", len(scriptTasks), promptCalls, failed.Episode.Error)
	}
	job, err := service.repo.LatestDramaJob(projectID, model.DramaJobScript, episodeID)
	if err != nil || job.TaskID != "" || job.Status != model.DramaJobFailed || !dramaAttemptRecorded(job, scriptTasks[0]) || !dramaAttemptRecorded(job, scriptTasks[1]) {
		t.Fatalf("failed result should retain paid attempts and release its task binding: %+v %v", job, err)
	}
	modelResult = result(48, "", 2.4)
	if _, err := service.RetryFailedDrama(rewriteTestOwner, projectID, "all"); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 12)
	after := fixture.detail(t, episodeID)
	if len(scriptTasks) != 3 || len(after.Shots) != 48 || after.Episode.Stage != model.DramaEpisodeReview || len(after.Segments) != promptCalls || promptCalls != 4 {
		t.Fatalf("manual retry should accept a new timed board and write its prompts: scripts=%d shots=%d stage=%s prompts=%d segments=%d", len(scriptTasks), len(after.Shots), after.Episode.Stage, promptCalls, len(after.Segments))
	}
	var rawMs int64
	var requestSeconds int
	for _, segment := range after.Segments {
		rawMs += segment.DurationMs
		requestSeconds += segment.Request.Seconds
		if segment.Request.Seconds < 27 || segment.Request.Seconds > 30 {
			t.Fatalf("segment is outside the selected duration profile: %d", segment.Request.Seconds)
		}
	}
	if rawMs > 120000 || after.Episode.DurationMs != rawMs || requestSeconds > 120 {
		t.Fatalf("episode exceeded its budget: episode=%d raw=%d requests=%d", after.Episode.DurationMs, rawMs, requestSeconds)
	}
}

func TestDramaEpisodeRewriteDoesNotResubmitForSceneRounding(t *testing.T) {
	for _, test := range []struct {
		name       string
		sceneSizes []int
		request    int
	}{
		{"within allowance", []int{7, 9, 9, 9, 11}, 130},
		{"requires a shorter model slot", []int{7, 7, 7, 8, 8, 8}, 150},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newEpisodeRewriteFixture(t)
			service, projectID, episodeID := fixture.service, fixture.project, fixture.episode.Episode.ID
			row, err := service.repo.DramaProduction(projectID)
			if err != nil {
				t.Fatal(err)
			}
			settings := parseDramaSettings(row.SettingsJSON)
			settings.EpisodeSeconds = 120
			settings.Storyboard.Pacing = production.PacingRapid
			settings.Storyboard.SegmentMode = production.SegmentAuto
			video := dramaVideoFixture()
			video.Duration = VideoDurationConfig{Selection: "range", Min: 25, Max: 30, Step: 1, Default: 25}
			setDramaVideoCapability(t, service, fixture.backend, video)
			if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"settings_json": encodeDramaSettings(settings), "status": model.DramaStatusPaused}); err != nil {
				t.Fatal(err)
			}

			sceneNames := []string{"桥头", "城门", "南街", "客栈", "院中", "书房"}
			var shots []production.ScriptShot
			for index, size := range test.sceneSizes {
				seconds := 2.65
				if index == 0 {
					seconds = 2.6
				}
				for range size {
					shots = append(shots, production.ScriptShot{Scene: sceneNames[index], Action: "少年停下脚步", DurationSeconds: seconds})
				}
			}
			text, err := json.Marshal(map[string]any{"shots": shots})
			if err != nil {
				t.Fatal(err)
			}
			result, err := json.Marshal(map[string]string{"text": string(text)})
			if err != nil {
				t.Fatal(err)
			}
			var scriptTasks []string
			promptCalls := 0
			service.dramaTaskHook = func(userID string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
				task, err := fixture.backend.submit(userID, req, timeline)
				if err != nil {
					return nil, err
				}
				switch req.Model {
				case fixture.script.Model.ModelKey:
					scriptTasks = append(scriptTasks, task.ID)
					task.ResultJSON = string(result)
					err = fixture.backend.db.Model(task).Update("result_json", task.ResultJSON).Error
				case fixture.prompt.Model.ModelKey:
					promptCalls++
				}
				return task, err
			}
			before := fixture.detail(t, episodeID)
			if _, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episodeID, RewriteDramaEpisodeRequest{
				Scope: "storyboard_and_prompts", Revision: &before.Episode.Revision, Script: fixture.script, Prompt: fixture.prompt,
			}); err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, projectID, 16)
			after := fixture.detail(t, episodeID)
			if len(scriptTasks) != 1 {
				t.Fatalf("scene rounding should submit one storyboard request, got %d", len(scriptTasks))
			}
			if test.request > 135 {
				job, err := service.repo.LatestDramaJob(projectID, model.DramaJobScript, episodeID)
				if err != nil || job.TaskID != scriptTasks[0] || job.Status != model.DramaJobFailed || !dramaAttemptRecorded(job, scriptTasks[0]) {
					t.Fatalf("the failed plan should retain the paid result: %+v, %v", job, err)
				}
				if !strings.Contains(after.Episode.Error, "150.0 秒") || promptCalls != 0 || !reflect.DeepEqual(after.Shots, before.Shots) {
					t.Fatalf("the selected model needs 150 seconds: %q, %d prompt calls", after.Episode.Error, promptCalls)
				}
				return
			}
			if after.Episode.DurationMs != 118900 || len(after.Shots) != 45 || after.Episode.Stage != model.DramaEpisodeReview || promptCalls != len(test.sceneSizes) {
				t.Fatalf("the original draft should advance to review: %d ms, %d shots, %s, %d prompt calls", after.Episode.DurationMs, len(after.Shots), after.Episode.Stage, promptCalls)
			}
			var requestedSeconds int
			for _, segment := range after.Segments {
				requestedSeconds += segment.Request.Seconds
			}
			if requestedSeconds != test.request {
				t.Fatalf("model requests total %d seconds, want %d", requestedSeconds, test.request)
			}
		})
	}
}

func TestDramaEpisodeRewriteOnInactiveProductionOnlySchedulesRequestedText(t *testing.T) {
	for _, scenario := range []struct{ status, scope string }{
		{model.DramaStatusPaused, "storyboard_and_prompts"},
		{model.DramaStatusPaused, "prompts"},
		{model.DramaStatusCompleted, "prompts"},
	} {
		t.Run(scenario.status+"/"+scenario.scope, func(t *testing.T) {
			fixture := newEpisodeRewriteFixture(t)
			service, projectID := fixture.service, fixture.project
			original := fixture.episode.Episode
			first, waiting := fixture.episode.Segments[0], fixture.episode.Segments[1]
			ordinary := []model.DramaJob{
				{ID: newID(), ProjectID: projectID, EpisodeID: fixture.sibling.Episode.ID, ShotID: fixture.sibling.Segments[0].ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued},
				{ID: newID(), ProjectID: projectID, EpisodeID: fixture.sibling.Episode.ID, ShotID: fixture.sibling.Segments[1].ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued},
			}
			superseded := []model.DramaJob{
				{ID: newID(), ProjectID: projectID, EpisodeID: original.ID, ShotID: first.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued},
				{ID: newID(), ProjectID: projectID, EpisodeID: original.ID, ShotID: first.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued},
			}
			if err := service.repo.CreateDramaJobs(append(ordinary, superseded...)); err != nil {
				t.Fatal(err)
			}
			if err := service.repo.UpdateDramaSegmentFields(first.ID, map[string]any{"prompt_status": model.DramaMediaQueued, "video_status": model.DramaMediaQueued}); err != nil {
				t.Fatal(err)
			}
			if err := fixture.backend.db.Where("project_id = ? AND episode_id = ? AND shot_id = ?", projectID, original.ID, waiting.ID).Delete(&model.DramaJob{}).Error; err != nil {
				t.Fatal(err)
			}
			if err := service.repo.UpdateDramaSegmentFields(waiting.ID, map[string]any{"video_status": model.DramaMediaQueued, "video_resource_id": "", "video_seconds": 0, "tail_frame_resource_id": ""}); err != nil {
				t.Fatal(err)
			}
			if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"status": scenario.status}); err != nil {
				t.Fatal(err)
			}
			pending := fixture.detail(t, original.ID).Segments[1]
			if pending.VideoStatus != model.DramaMediaQueued || pending.VideoJob != nil || pending.VideoWait == "" {
				t.Fatalf("expected the queued card with a wait reason and no job: %+v", pending)
			}
			siblingBefore, err := service.repo.DramaSegments(fixture.sibling.Episode.ID)
			if err != nil {
				t.Fatal(err)
			}
			req := RewriteDramaEpisodeRequest{Scope: scenario.scope, Revision: &original.Revision, Prompt: fixture.prompt}
			if scenario.scope == "storyboard_and_prompts" {
				req.Script = fixture.script
				if err := fixture.backend.db.Model(&model.DramaCast{}).Where("project_id = ? AND name = ?", projectID, "后山").Update("name", "旧山道").Error; err != nil {
					t.Fatal(err)
				}
			}
			start := len(fixture.backend.requests)
			if _, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, original.ID, req); err != nil {
				t.Fatal(err)
			}
			for _, job := range superseded {
				stored, err := service.repo.DramaJob(projectID, job.ID)
				if err != nil || stored.Status != model.DramaJobCanceled || stored.TaskID != "" {
					t.Fatalf("old unsubmitted job was not retired: %+v, %v", stored, err)
				}
			}
			for round := 0; round < 15; round++ {
				candidates, err := service.repo.RunningDramaProductions(20)
				if err != nil {
					t.Fatal(err)
				}
				if len(candidates) == 0 {
					if round == 0 {
						t.Fatal("scheduler did not discover an explicit rewrite on the inactive production")
					}
					break
				}
				if len(candidates) != 1 || candidates[0].ProjectID != projectID || candidates[0].Status != scenario.status {
					t.Fatalf("rewrite changed the production status: %+v", candidates)
				}
				if err := service.tickDrama(&candidates[0]); err != nil {
					t.Fatal(err)
				}
			}
			after := fixture.detail(t, original.ID)
			if after.Episode.Stage != model.DramaEpisodeReview || !after.Episode.RewriteReviewRequired || len(after.Segments) < 2 {
				t.Fatalf("single-episode text rewrite did not reach review: %s, %d segments", after.Episode.Stage, len(after.Segments))
			}
			for _, segment := range after.Segments {
				if segment.VideoStatus == model.DramaMediaQueued || segment.VideoStatus == model.DramaMediaRunning || segment.PromptStatus != model.DramaMediaReady {
					t.Fatalf("rewrite did not supersede old video demand before review: %+v", segment)
				}
			}
			expected := map[string]int{fixture.prompt.Model.ModelKey: len(after.Segments)}
			if req.Script != nil {
				expected[fixture.script.Model.ModelKey] = 1
				assets, err := service.repo.LatestDramaJob(projectID, model.DramaJobCastExtract, original.ID)
				if err != nil || assets.Status != model.DramaJobSucceeded || !assets.RunWhilePaused {
					t.Fatalf("new location text must finish within this episode's rewrite: %+v, %v", assets, err)
				}
				expected[fakeDramaModels.textFor(DramaStepBible).ModelKey]++
			}
			actual := map[string]int{}
			for _, task := range fixture.backend.requests[start:] {
				if task.Type != "canvas_text" {
					t.Fatalf("unexpected media generation before review: %s", task.Type)
				}
				actual[task.Model]++
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("submitted %v, expected %v", actual, expected)
			}
			approved, err := service.ApproveDramaEpisode(rewriteTestOwner, projectID, original.ID, ApproveDramaEpisodeRequest{})
			if err != nil || !approved.Episode.Approved || approved.Episode.RewriteReviewRequired {
				t.Fatalf("could not approve the rewrite independently: %v", err)
			}
			row, err := service.repo.DramaProduction(projectID)
			if err != nil || row.Status != scenario.status {
				t.Fatalf("approving one episode resumed the entire production: %+v, %v", row, err)
			}
			siblingAfter, err := service.repo.DramaSegments(fixture.sibling.Episode.ID)
			if err != nil || !reflect.DeepEqual(siblingAfter, siblingBefore) {
				t.Fatalf("sibling segment state changed during rewrite: %v", err)
			}
			for _, job := range ordinary {
				stored, err := service.repo.DramaJob(projectID, job.ID)
				if err != nil || stored.Status != model.DramaJobQueued || stored.TaskID != "" {
					t.Fatalf("unrelated queued job was consumed: %+v, %v", stored, err)
				}
			}
		})
	}
	for _, jobStatus := range []string{model.DramaJobQueued, model.DramaJobRunning} {
		t.Run("dispatched_video/"+jobStatus, func(t *testing.T) {
			fixture := newEpisodeRewriteFixture(t)
			service, projectID, episode := fixture.service, fixture.project, fixture.episode.Episode
			if err := service.repo.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusPaused}); err != nil {
				t.Fatal(err)
			}
			task := model.Task{ID: newID(), UserID: rewriteTestOwner, ProjectID: projectID, Type: "canvas_video", Status: model.TaskStatusRunning}
			if err := fixture.backend.db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			jobs := []model.DramaJob{
				{ID: newID(), ProjectID: projectID, EpisodeID: episode.ID, ShotID: fixture.episode.Segments[0].ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued},
				{ID: newID(), ProjectID: projectID, EpisodeID: episode.ID, ShotID: fixture.episode.Segments[1].ID, Kind: model.DramaJobSegmentVideo, Status: jobStatus, TaskID: task.ID},
			}
			if err := service.repo.CreateDramaJobs(jobs); err != nil {
				t.Fatal(err)
			}
			req := RewriteDramaEpisodeRequest{Scope: "prompts", Revision: &episode.Revision, Prompt: fixture.prompt}
			_, err := service.RewriteDramaEpisode(rewriteTestOwner, projectID, episode.ID, req)
			var conflict *AppError
			if !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Reason != "drama_episode_busy" {
				t.Fatalf("rewriting during an already dispatched video: %v", err)
			}
			for _, job := range jobs {
				stored, err := service.repo.DramaJob(projectID, job.ID)
				if err != nil || stored.Status != job.Status || stored.TaskID != job.TaskID {
					t.Fatalf("rejected rewrite changed a queued or dispatched job: %+v, %v", stored, err)
				}
			}
		})
	}
}
