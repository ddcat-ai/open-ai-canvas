package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDramaPausedOriginalSegmentLookup(t *testing.T) {
	svc, fake := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project
	runDramaTicks(t, svc, project.ID, 20)
	summary, err := svc.SetDramaRunning(project.UserID, project.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := svc.DramaEpisodeDetail(project.UserID, project.ID, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	segment := detail.Segments[0]
	job := segment.VideoJob
	if job == nil {
		t.Fatal("expected segment video job")
	}
	update := func(row any, id string, values map[string]any) {
		t.Helper()
		if err := fake.db.Model(row).Where("id = ?", id).Updates(values).Error; err != nil {
			t.Fatal(err)
		}
	}
	update(&model.Task{}, job.TaskID, map[string]any{"status": model.TaskStatusFailed, "result_json": "", "input_json": `{"mode":"video","config":{"baseUrl":"https://provider.example.com","interfaceType":"seedance-videos-compatible","model":"video"}}`, "provider_request_id": "existing-video", "completed_at": time.Now()})
	update(&model.DramaJob{}, job.ID, map[string]any{"status": model.DramaJobFailed})
	update(&model.DramaSegment{}, segment.ID, map[string]any{"video_status": model.DramaMediaFailed, "video_resource_id": "", "tail_frame_resource_id": ""})
	productions, err := svc.repo.RunningDramaProductions(20)
	if err != nil || len(productions) != 1 || productions[0].ProjectID != project.ID {
		t.Fatalf("paused lookup candidate: %+v, %v", productions, err)
	}
	reads := len(fake.requests)
	tick := func() {
		t.Helper()
		if err := svc.tickDrama(&productions[0]); err != nil {
			t.Fatal(err)
		}
	}
	update(&model.DramaSegment{}, segment.ID, map[string]any{"revision": segment.Revision + 1})
	tick()
	task, err := svc.repo.Task(job.TaskID)
	if err != nil || task.Status != model.TaskStatusFailed {
		t.Fatalf("obsolete segment requeued %+v (%v)", task, err)
	}
	update(&model.DramaSegment{}, segment.ID, map[string]any{"revision": segment.Revision})
	tick()
	tick()
	task, err = svc.repo.Task(job.TaskID)
	if err != nil || task.Status != model.TaskStatusQueued || !strings.HasPrefix(task.PollStage, dramaLookupPrefix) || len(fake.requests) != reads {
		t.Fatalf("original lookup: task %+v, %d new requests, err %v", task, len(fake.requests)-reads, err)
	}
	// Simulate the lease expiring after the fourth read was charged. No network access is needed to finish it.
	b, _ := lookupBudget(task)
	b.reads = len(mediaRecoveryDelays)
	update(&model.Task{}, job.TaskID, map[string]any{"poll_stage": b.stage()})
	task, err = svc.repo.ClaimNextTask("lookup-test", time.Minute)
	if err != nil || task == nil {
		t.Fatalf("claim: %+v, %v", task, err)
	}
	if err := svc.runDramaTaskLookup(context.Background(), task); err == nil {
		t.Fatal("expected exhausted original lookup")
	}
	tick()
	tick()
	task, err = svc.repo.Task(job.TaskID)
	if err != nil || task.Status != model.TaskStatusFailed || svc.canRecoverDramaSegmentTask(task, false) || len(fake.requests) != reads {
		t.Fatalf("exhausted budget reset: %+v (%v)", task, err)
	}
	for _, tc := range []struct{ stage, id string }{{"failed", "existing-video"}, {"cancelled", "existing-video"}, {"", ""}} {
		task.PollStage, task.ProviderRequestID = tc.stage, tc.id
		task.ExecutionDiagnosticJSON = ""
		task.Diagnostic = nil
		if svc.canRecoverDramaSegmentTask(task, true) {
			t.Fatalf("permitted lookup for %+v", tc)
		}
	}
}
