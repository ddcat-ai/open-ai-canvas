package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func createBatchStoryboard(t *testing.T, svc *Service, text, mode string) DramaSummary {
	t.Helper()
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{Name: "流水线", SourceFormat: "storyboard", Start: true, Settings: DramaSettings{Models: fakeDramaModels, MediaMode: mode, ReviewMode: DramaReviewAuto, VideoContinuity: DramaContinuityParallel, Passthrough: true, ReferenceLimit: 9}, Chapters: []DramaChapterInput{{Title: "第一集", Text: text}}})
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func TestDramaBatchPassthroughLongEpisode(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	var text strings.Builder
	text.WriteString("镜号,段号,时长,画面,说话人,旁白,对白\n03A,开场,4.5s,窗边,阿青,雨停了,\"回来, 好吗？\"\n03B,开场,1.25s,抬手,,,\n")
	for i := 2; i < 154; i++ {
		fmt.Fprintf(&text, "%03d,,2.375s,镜头 %d%s,,,\n", i+1, i+1, strings.Repeat("。", 90))
	}
	summary := createBatchStoryboard(t, svc, text.String(), DramaMediaManual)
	runDramaTicks(t, svc, summary.Project.ID, 5)
	detail, err := svc.DramaEpisodeDetail("usr-drama", summary.Project.ID, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Episode.Passthrough || len(detail.Shots) != 154 || len(detail.Segments) != 153 || upstream.byKind["script"]+upstream.byKind["segment_prompt"]+upstream.byKind["bible"] != 0 {
		t.Fatalf("episodes=%v shots=%d segments=%d tasks=%v", detail.Episode.Passthrough, len(detail.Shots), len(detail.Segments), upstream.byKind)
	}
	first := detail.Shots[0]
	if first.SourceNumber != "03A" || first.DurationMs != 4500 || first.Dialogue != "回来, 好吗？\n旁白：雨停了" || detail.Shots[153].DurationMs != 2375 || detail.Segments[0].DurationMs != 5750 || !strings.Contains(detail.Segments[0].VideoPrompt, first.Dialogue) {
		t.Fatalf("first=%+v segment=%+v", first, detail.Segments[0])
	}
}

func TestDramaBatchReferencesAndDeleteUndo(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	profile := dramaVideoFixture()
	profile.References.MaxImages = 12
	setDramaVideoCapability(t, svc, upstream, profile)
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4.5,开门\n02,3,关门", DramaMediaManual)
	projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
	runDramaTicks(t, svc, projectID, 3)
	detail := func() DramaEpisodeDetail {
		d, err := svc.DramaEpisodeDetail("usr-drama", projectID, episodeID)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	ids := make([]string, 24)
	for i := range ids {
		ids[i] = fmt.Sprintf("asset-%02d", i+1)
		cast := model.DramaCast{ID: ids[i], ProjectID: projectID, Name: fmt.Sprintf("道具%02d", i+1), Kind: "prop", ImageStatus: model.DramaMediaReady, ImageResourceID: upstream.resource("usr-drama", "image", "image/png")}
		if err := upstream.db.Create(&cast).Error; err != nil {
			t.Fatal(err)
		}
	}
	body := "参考图9 在门口"
	if err := svc.UpdateDramaSegment("usr-drama", projectID, episodeID, 0, UpdateDramaSegmentRequest{ReferenceCastIDs: &ids, VideoPromptOverride: &body}); err != nil {
		t.Fatal(err)
	}
	seg := detail().Segments[0]
	refs := seg.Request.References
	if len(refs) != 24 || seg.Request.ReferenceCapacity != 9 || !refs[8].Sent || refs[9].Sent {
		t.Fatalf("capacity %d, refs %+v", seg.Request.ReferenceCapacity, refs)
	}
	patch := UpdateDramaSegmentRequest{PrioritizeReference: "cast:" + ids[23], ExpectedRevision: &seg.Revision}
	if err := svc.UpdateDramaSegment("usr-drama", projectID, episodeID, 0, patch); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateDramaSegment("usr-drama", projectID, episodeID, 0, patch); err == nil {
		t.Fatal("stale revision accepted")
	}
	d := detail()
	seg = d.Segments[0]
	if seg.Request.References[0].CastID != ids[23] || seg.VideoPrompt != "道具09 在门口" {
		t.Fatalf("promoted ref=%+v body=%q", seg.Request.References[0], seg.VideoPrompt)
	}
	if err := svc.UpdateDramaSegment("usr-drama", projectID, episodeID, 0, UpdateDramaSegmentRequest{MentionReference: "cast:" + ids[23], ExpectedRevision: &seg.Revision}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(detail().Segments[0].VideoPrompt, "参考图1") {
		t.Fatal("library did not insert actual attachment token")
	}
	shot := d.Shots[0]
	other := d.Segments[1].ID
	if _, err := svc.ScheduleDramaShotDeletion("usr-drama", projectID, shot.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.UndoDramaShotDeletion("usr-drama", projectID, shot.ID); err != nil || detail().Shots[0].DeleteAfter != nil {
		t.Fatalf("undo %v", err)
	}
	if _, err := svc.ScheduleDramaShotDeletion("usr-drama", projectID, shot.ID); err != nil {
		t.Fatal(err)
	}
	if err := upstream.db.Model(&shot).Update("delete_after", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	svc.finishDramaShotDeletions(context.Background())
	d = detail()
	if len(d.Shots) != 1 || d.Shots[0].SourceNumber != "02" || d.Segments[0].ID != other || d.Segments[0].Index != 0 {
		t.Fatalf("unexpected remaining shots %+v", d.Shots)
	}
	added, err := svc.InsertDramaShot("usr-drama", projectID, d.Shots[0].ID, InsertDramaShotRequest{Position: "segment_after"})
	if err != nil || added.SegmentIndex != 1 || len(detail().Segments) != 2 {
		t.Fatalf("insert segment %+v %v", added, err)
	}
}

func TestDramaBatchMediaRetryPreservesUnconfirmedOriginalOrder(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	order := model.BillingOrder{ID: "prior-order", UserID: "usr-drama", TaskID: "original-task", Status: model.BillingStatusRefunded, ProviderRequestID: "accepted-video"}
	if err := upstream.db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	call := model.ApiCallLog{ID: "failed-poll", TaskID: order.TaskID, UserID: order.UserID, RequestKind: "poll", Status: model.ApiCallStatusFailed, StatusCode: 429}
	if err := upstream.db.Create(&call).Error; err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: order.TaskID, UserID: order.UserID, Type: "canvas_video", Status: model.TaskStatusFailed, BillingOrderID: order.ID}
	job := model.DramaJob{Kind: model.DramaJobSegmentVideo, RetryLimit: 3, PayloadJSON: "{}"}
	run := dramaRun{s: svc}
	if scheduled, err := run.scheduleMediaRetry(&job, &task); err != nil || scheduled {
		t.Fatalf("original request may still deliver a video: scheduled=%t err=%v", scheduled, err)
	}
}

func TestDramaBatchMediaRetriesThroughDispatcher(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	attempts := map[string]int{}
	svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(user, req, timeline)
		if err != nil || req.Type != "canvas_video" {
			return task, err
		}
		var key string
		status, code := 429, "rate_limit"
		switch {
		case strings.Contains(req.Prompt, "候雨"):
			key = "recover"
		case strings.Contains(req.Prompt, "等船"):
			key = "hold"
			status, code = 400, "content_policy"
		default:
			key = "other"
		}
		attempts[key]++
		if key == "other" || (key == "recover" && attempts[key] > 3) {
			return task, nil
		}
		task.Status, task.ResultJSON, task.Error = model.TaskStatusFailed, "", code
		if err := upstream.db.Save(task).Error; err != nil {
			t.Fatal(err)
		}
		log := model.ApiCallLog{ID: newID(), TaskID: task.ID, Status: model.ApiCallStatusFailed, RequestKind: "create", StatusCode: status, ErrorCode: code}
		return task, upstream.db.Create(&log).Error
	}
	summary := createBatchStoryboard(t, svc, "镜号,时长,动作\n01,4.5,候雨\n02,4,等船\n03,3,到站", DramaMediaAuto)
	projectID := summary.Project.ID
	for i, delay := range dramaMediaBackoff {
		runDramaTicks(t, svc, projectID, 5)
		var jobs []model.DramaJob
		if err := upstream.db.Where("project_id=? AND status=? AND next_retry_at IS NOT NULL", projectID, model.DramaJobQueued).Find(&jobs).Error; err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 2 || attempts["recover"] != i+1 || attempts["hold"] != i+1 || attempts["other"] != 1 {
			t.Fatalf("round=%d queued=%d attempts=%v", i, len(jobs), attempts)
		}
		for _, job := range jobs {
			if job.AutoRetry != i+1 || job.RetryLimit != 3 || time.Until(*job.NextRetryAt) > delay+time.Second || time.Until(*job.NextRetryAt) < delay-2*time.Second {
				t.Fatalf("round %d delay %+v", i, job)
			}
		}
		if err := upstream.db.Model(&model.DramaJob{}).Where("project_id=? AND status=?", projectID, model.DramaJobQueued).Update("next_retry_at", time.Now().Add(-time.Second)).Error; err != nil {
			t.Fatal(err)
		}
	}
	runDramaTicks(t, svc, projectID, 5)
	detail, err := svc.DramaEpisodeDetail("usr-drama", projectID, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.DramaProduction(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status == model.DramaStatusPaused || attempts["recover"] != 4 || attempts["hold"] != 4 || detail.Segments[0].VideoStatus != "ready" || detail.Segments[1].VideoStatus != "failed" || detail.Segments[2].VideoStatus != "ready" {
		t.Fatalf("status=%s attempts=%v segments=%+v", row.Status, attempts, detail.Segments)
	}
	segments, err := svc.repo.DramaSegments(detail.Episode.ID)
	if err != nil || segments[0].VideoContentDurationMs != 4500 || segments[0].VideoSeconds != 5 {
		t.Fatalf("4.5s edit in 5s generation: %+v %v", segments[0], err)
	}
}
