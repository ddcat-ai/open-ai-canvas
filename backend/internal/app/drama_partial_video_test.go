package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSegmentSelectionCoversFullEpisode(t *testing.T) {
	indexes := make([]int, production.MaxScriptShots)
	for index := range indexes {
		indexes[index] = index
	}
	selected, err := (GenerateDramaSegmentsRequest{Segments: indexes, OnlySelected: true}).segmentIndexes()
	if err != nil || len(selected) != len(indexes) {
		t.Fatalf("full episode selection = %d segments, %v", len(selected), err)
	}
}

func TestDramaReadySegmentsCanGenerateWhenAnotherPromptFails(t *testing.T) {
	const userID = "usr-drama"
	for _, testCase := range []struct{ review, media string }{{DramaReviewAuto, DramaMediaAuto}, {DramaReviewEvery, DramaMediaManual}} {
		t.Run(testCase.review, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			projectID := createTestDramaWithMedia(t, service, testCase.review, testCase.media).Project.ID
			promptCount := map[string]int{}
			service.dramaTaskHook = func(userID string, request CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
				task, err := upstream.submit(userID, request, timeline)
				config, ok := request.Input["config"].(map[string]any)
				if err != nil || request.Type != "canvas_text" || !ok || !strings.Contains(stringValue(config["systemPrompt"]), "整段视频提示词") {
					return task, err
				}
				episodeID := stringValue(request.Input["metadata"].(map[string]any)["episodeId"])
				promptCount[episodeID]++
				if promptCount[episodeID] == 2 {
					task.Status, task.Error = model.TaskStatusFailed, "上游撰写失败"
					return task, upstream.db.Save(task).Error
				}
				return task, nil
			}
			runDramaTicks(t, service, projectID, 24)
			summary, err := service.DramaSummary(userID, projectID)
			if err != nil || len(summary.Episodes) != 2 {
				t.Fatalf("load episode summaries: %+v, %v", summary.Episodes, err)
			}
			episode := summary.Episodes[0]
			if testCase.media == DramaMediaManual {
				if upstream.byKind["video"] != 0 || !episode.AwaitingMedia {
					t.Fatalf("manual mode should offer video for ready prompts after confirmation: %+v, %v", episode, upstream.byKind)
				}
				if _, err := service.ApproveDramaEpisode(userID, projectID, episode.ID, ApproveDramaEpisodeRequest{}); err == nil {
					t.Fatal("an episode with a failed prompt accepted whole-episode review")
				}
				if _, err := service.GenerateDramaSegments(userID, projectID, episode.ID, GenerateDramaSegmentsRequest{Segments: []int{0}, OnlySelected: true}); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, service, projectID, 12)
				updated, err := service.DramaSummary(userID, projectID)
				if err != nil || updated.Episodes[0].MediaReleased || updated.Episodes[0].Approved || updated.Episodes[0].AwaitingMedia || upstream.byKind["video"] != 1 {
					t.Fatalf("selected generation must leave other segments held: %+v, %v, %v", updated.Episodes, upstream.byKind, err)
				}
				if refs := dramaVideoRequests(upstream)[0].Input["referenceImages"].([]any); len(refs) == 0 {
					t.Fatal("selected segment did not generate its referenced images")
				}
			} else if upstream.byKind["video"] != 2 {
				t.Fatalf("auto mode must start the ready first segment in each episode: %v", upstream.byKind)
			}
			segments, err := service.repo.DramaSegments(episode.ID)
			if err != nil || len(segments) != 2 || !dramaSegmentVideoDone(segments[0]) || segments[1].PromptStatus != model.DramaMediaFailed || segments[1].VideoResourceID != "" {
				t.Fatalf("expected only first video and untouched prompt failure: %+v, %v", segments, err)
			}
		})
	}
}
