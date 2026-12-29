package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaPausedSegmentGenerationIsScoped(t *testing.T) {
	const concurrency = 12
	for _, action := range []struct {
		taskType string
		request  func(*Service, string, string, string, GenerateDramaSegmentsRequest) (map[string]any, error)
	}{
		{"canvas_video", (*Service).GenerateDramaSegments},
		{"canvas_text", (*Service).RequestDramaSegmentPrompts},
	} {
		t.Run(action.taskType, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			settings := DramaSettings{Models: fakeDramaModels, Concurrency: concurrency, ReviewMode: DramaReviewAuto, MediaMode: DramaMediaAuto, VideoContinuity: DramaContinuityParallel}
			settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
			storyboard := "场景\t动作\t时长" + strings.Repeat("\n萧家大厅\t抬手\t5", concurrency)
			summary, err := service.CreateDrama("usr-drama", CreateDramaRequest{Name: "暂停后逐段生成", SourceFormat: "storyboard", Start: true, Settings: settings, Chapters: []DramaChapterInput{{Title: "第一集", Text: storyboard}}})
			if err != nil || len(summary.Episodes) != 1 {
				t.Fatalf("create storyboard: %d episodes, %v", len(summary.Episodes), err)
			}
			projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
			for range 20 {
				runDramaTicks(t, service, projectID, 1)
				episode, err := service.repo.DramaEpisode(projectID, episodeID)
				if err != nil {
					t.Fatal(err)
				}
				if episode.Stage == model.DramaEpisodeVideo {
					break
				}
			}
			segments, err := service.repo.DramaSegments(episodeID)
			if err != nil || len(segments) != concurrency || upstream.byKind["segment_prompt"] != concurrency || upstream.byKind["video"] != 0 {
				t.Fatalf("prepare %d ready video prompts: segments=%d, calls=%v, err=%v", concurrency, len(segments), upstream.byKind, err)
			}
			if _, err := service.SetDramaRunning("usr-drama", projectID, false); err != nil {
				t.Fatal(err)
			}
			ordinary := model.DramaJob{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, ShotID: segments[0].ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued}
			if err := service.repo.CreateDramaJobs([]model.DramaJob{ordinary}); err != nil {
				t.Fatal(err)
			}
			for _, selected := range [][]model.DramaSegment{{segments[6]}, {segments[9], segments[2], segments[9]}} {
				var indexes []int
				expected := map[string]bool{}
				for _, segment := range selected {
					indexes = append(indexes, segment.SegmentIndex)
					expected[segment.ID] = true
				}
				before := len(upstream.requests)
				queued, err := action.request(service, "usr-drama", projectID, episodeID, GenerateDramaSegmentsRequest{Segments: indexes})
				if err != nil || queued["queued"] != len(expected) {
					t.Fatalf("request segments %v: %v, %v", indexes, queued, err)
				}
				detail, err := service.DramaEpisodeDetail("usr-drama", projectID, episodeID)
				if err != nil || len(detail.Jobs) != len(expected)+1 {
					t.Fatalf("read paused episode jobs: %+v, %v", detail.Jobs, err)
				}
				for _, job := range detail.Jobs {
					if job.RunWhilePaused != expected[job.ShotID] {
						t.Fatalf("wrong pause scope for queued job: %+v", job)
					}
				}
				for range 8 {
					projects, err := service.repo.RunningDramaProductions(20)
					if err != nil {
						t.Fatal(err)
					}
					for index := range projects {
						if err := service.tickDrama(&projects[index]); err != nil {
							t.Fatal(err)
						}
					}
				}
				calls := upstream.requests[before:]
				if len(calls) != len(expected) {
					t.Fatalf("requested segments %v while paused, got %d new tasks", indexes, len(calls))
				}
				for _, call := range calls {
					metadata := call.Input["metadata"].(map[string]any)
					segmentID := stringValue(metadata["shotId"])
					if call.Type != action.taskType || !expected[segmentID] {
						t.Fatalf("unexpected %s task for %s after requesting %v", call.Type, segmentID, indexes)
					}
					delete(expected, segmentID)
					job, err := service.repo.DramaJob(projectID, stringValue(metadata["dramaJobId"]))
					if err != nil || job.Status != model.DramaJobSucceeded {
						t.Fatalf("selected job did not finish: %+v, %v", job, err)
					}
				}
				backlog, err := service.repo.DramaJobsByStatus(projectID, model.DramaJobQueued)
				if err != nil || len(backlog) != 1 || backlog[0].ID != ordinary.ID || backlog[0].TaskID != "" {
					t.Fatalf("expected only the original pending job: %+v, %v", backlog, err)
				}
				project, err := service.repo.DramaProduction(projectID)
				if err != nil || project.Status != model.DramaStatusPaused {
					t.Fatalf("project did not stay paused: %+v, %v", project, err)
				}
			}
			if _, err := service.SetDramaRunning("usr-drama", projectID, true); err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, projectID, 8)
			if upstream.byKind["video"] != concurrency {
				t.Fatalf("expected each of the %d segments to have one video after resuming, calls=%v", concurrency, upstream.byKind)
			}
		})
	}
}
