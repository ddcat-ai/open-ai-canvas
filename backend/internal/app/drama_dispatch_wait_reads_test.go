package app

import (
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestDramaQueueWaitReadsStayBatched(t *testing.T) {
	const episodeCount = 12
	const userID = "usr-drama"
	service, fixture := newDramaTestService(t)
	projectID := createTestDrama(t, service, DramaReviewAuto).Project.ID
	cast := model.DramaCast{ID: "waiting-cast", ProjectID: projectID, Kind: "character", Name: "阿青", Appearance: "灰色外套", ImageStatus: model.DramaMediaQueued}
	episodes := make([]model.DramaEpisode, episodeCount)
	shots := make([]model.DramaShot, 0, 2*episodeCount)
	segments := make([]model.DramaSegment, 0, 2*episodeCount)
	jobs := make([]model.DramaJob, 0, 2*episodeCount)
	shotPrompt := strings.Repeat("从昏暗转亮，主角沿街快步离开。", 40)
	for index := range episodes {
		episodeID := fmt.Sprintf("wait-episode-%d", index)
		episodes[index] = model.DramaEpisode{ID: episodeID, ProjectID: projectID, Number: index + 1, Stage: model.DramaEpisodeVideo}
		for segmentIndex := range 2 {
			segmentID := fmt.Sprintf("%s-segment-%d", episodeID, segmentIndex)
			shots = append(shots, model.DramaShot{ID: segmentID + "-shot", ProjectID: projectID, EpisodeID: episodeID, Position: segmentIndex, SegmentIndex: segmentIndex, DurationMs: 5000, CastIDsJSON: `["waiting-cast"]`, VideoPrompt: shotPrompt})
			segments = append(segments, model.DramaSegment{ID: segmentID, ProjectID: projectID, EpisodeID: episodeID, SegmentIndex: segmentIndex, PromptStatus: model.DramaMediaReady, VideoPrompt: shotPrompt, VideoStatus: model.DramaMediaQueued})
			jobs = append(jobs, model.DramaJob{ID: segmentID + "-job", ProjectID: projectID, EpisodeID: episodeID, ShotID: segmentID, Priority: segmentPriority(dramaRankVideo, index+1, segmentIndex), Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, PayloadJSON: encodeDramaRevision(1)})
		}
	}
	for _, rows := range []any{&cast, &episodes, &shots, &segments, &jobs} {
		if err := fixture.db.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	reads := map[string]int{}
	fullShotReads := 0
	if err := fixture.db.Callback().Query().After("gorm:query").Register("test:drama_queue_wait_reads", func(query *gorm.DB) {
		reads[query.Statement.Table]++
		if query.Statement.Table == "drama_shots" && len(query.Statement.Selects) == 0 {
			fullShotReads += int(query.RowsAffected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.db.Callback().Query().Remove("test:drama_queue_wait_reads") })

	detail, err := service.DramaEpisodeDetail(userID, projectID, episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Segments) != 2 || detail.Segments[0].VideoWait != "等待参考图生成：阿青" || !strings.Contains(detail.Segments[1].VideoWait, "等待上一段视频") {
		t.Fatalf("episode detail should include both blocking reasons: %+v", detail.Segments)
	}
	t.Logf("episode detail reads: %v; full shot rows: %d", reads, fullShotReads)
	if reads["drama_episodes"] != 2 || reads["drama_segments"] != 2 || reads["drama_shots"] != 2 || reads["drama_casts"] != 1 || fullShotReads != 2 {
		t.Errorf("episode detail should reuse its rows and batch the other %d episodes", episodeCount-1)
	}

	clear(reads)
	fullShotReads = 0
	queue, err := service.DramaJobs(userID, projectID, 120)
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != len(jobs) {
		t.Fatalf("queue length = %d, want %d", len(queue), len(jobs))
	}
	for _, job := range queue {
		if !(strings.HasSuffix(job.ShotID, "-0") && job.Wait == "等待参考图生成：阿青" || strings.HasSuffix(job.ShotID, "-1") && strings.Contains(job.Wait, "等待上一段视频")) {
			t.Errorf("unexpected queue wait for %s: %q", job.ID, job.Wait)
		}
	}
	t.Logf("project queue reads: %v; full shot rows: %d", reads, fullShotReads)
	if reads["drama_episodes"] != 1 || reads["drama_segments"] != 1 || reads["drama_shots"] != 1 || reads["drama_casts"] != 1 || fullShotReads != 0 {
		t.Errorf("queue should batch video requirements without loading full scripts")
	}
}
