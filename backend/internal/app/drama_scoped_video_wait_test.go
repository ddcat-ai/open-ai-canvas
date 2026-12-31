package app

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaPausedSegmentWaitsForRequestedPreviousTail(t *testing.T) {
	service, upstream := newDramaTestService(t)
	const owner = "usr-drama"
	projectID := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, service, projectID, 20)
	summary, err := service.SetDramaRunning(owner, projectID, false)
	if err != nil {
		t.Fatal(err)
	}
	episodeID := summary.Episodes[0].ID
	requestStart := len(upstream.requests)
	if _, err := service.GenerateDramaSegments(owner, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{1}}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 3)
	detail, err := service.DramaEpisodeDetail(owner, projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	waiting := detail.Segments[1]
	if waiting.VideoJob == nil || waiting.VideoJob.Status != model.DramaJobQueued || waiting.VideoJob.TaskID != "" || !strings.Contains(waiting.VideoWait, "上一段") || waiting.VideoJob.Wait != waiting.VideoWait {
		t.Fatalf("expected the selected segment to keep waiting for its previous tail: %+v", waiting)
	}
	if len(upstream.requests) != requestStart {
		t.Fatalf("selecting the second segment submitted %d requests before its predecessor was ready", len(upstream.requests)-requestStart)
	}
	if _, err := service.GenerateDramaSegments(owner, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 8)
	detail, err = service.DramaEpisodeDetail(owner, projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	first, second := detail.Segments[0], detail.Segments[1]
	if len(upstream.requests) != requestStart+2 || upstream.byKind["video"] != 2 || first.VideoStatus != model.DramaMediaReady || second.VideoStatus != model.DramaMediaReady {
		t.Fatalf("expected exactly one video for each explicitly requested segment: %v; video states %s, %s", upstream.byKind, first.VideoStatus, second.VideoStatus)
	}
	references := upstream.requests[requestStart+1].Input["referenceImages"].([]any)
	if len(references) == 0 || first.TailFrameResourceID == "" || references[0].(map[string]any)["storageKey"] != "resource:"+first.TailFrameResourceID {
		t.Fatalf("second segment did not receive the first segment's tail %q: %+v", first.TailFrameResourceID, references)
	}
	production, err := service.repo.DramaProduction(projectID)
	if err != nil || production.Status != model.DramaStatusPaused || detail.Episode.MediaReleased || detail.Episode.Stage != summary.Episodes[0].Stage {
		t.Fatalf("single-segment requests released the production or episode: %+v, %+v, %v", production, detail.Episode, err)
	}
}

func TestDramaPausedSegmentRequiresExplicitPromptRewriteWhenOverLimit(t *testing.T) {
	service, upstream := newDramaTestService(t)
	const owner = "usr-drama"
	projectID := createTestDramaWithMedia(t, service, DramaReviewAuto, DramaMediaManual).Project.ID
	runDramaTicks(t, service, projectID, 20)
	summary, err := service.SetDramaRunning(owner, projectID, false)
	if err != nil {
		t.Fatal(err)
	}
	episodeID := summary.Episodes[0].ID
	segments, err := service.repo.DramaSegments(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.repo.UpdateDramaSegmentFields(segments[0].ID, map[string]any{"video_prompt": strings.Repeat("镜", DefaultVideoPromptMaxChars+1)}); err != nil {
		t.Fatal(err)
	}
	before := len(upstream.requests)
	if _, err := service.GenerateDramaSegments(owner, projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}}); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 3)
	segment, err := service.repo.DramaSegment(projectID, segments[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if segment.VideoStatus != model.DramaMediaFailed || !strings.Contains(segment.VideoError, "重新撰写本段提示词") || segment.PromptStatus != model.DramaMediaReady || len(upstream.requests) != before {
		t.Fatalf("over-limit video %s (%s), prompt %s, upstream submissions %d", segment.VideoStatus, segment.VideoError, segment.PromptStatus, len(upstream.requests)-before)
	}
}

func TestDramaPausedSegmentReprocessOnlyRecoversPaidResult(t *testing.T) {
	service, upstream := newDramaTestService(t)
	service.dramaTailFrameHook = func(string, string, int64) (string, error) { return "", errors.New("尾帧读取失败") }
	const owner = "usr-drama"
	projectID := createTestDrama(t, service, DramaReviewAuto).Project.ID
	runDramaTicks(t, service, projectID, 20)
	summary, err := service.SetDramaRunning(owner, projectID, false)
	if err != nil {
		t.Fatal(err)
	}
	before := len(upstream.requests)
	episodeID := summary.Episodes[0].ID
	service.dramaTailFrameHook = func(userID, resourceID string, _ int64) (string, error) {
		return upstream.resource(userID, "image", "image/png"), nil
	}
	if _, err := service.ReprocessDramaSegmentVideo(owner, projectID, episodeID, 0); err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, projectID, 5)
	segments, err := service.repo.DramaSegments(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	production, err := service.repo.DramaProduction(projectID)
	if err != nil || production.Status != model.DramaStatusPaused || !dramaSegmentVideoDone(segments[0]) || len(upstream.requests) != before {
		t.Fatalf("paid result recovery should finish only the selected segment: %+v, %+v, upstream submissions %d, %v", production, segments[0], len(upstream.requests)-before, err)
	}
}
