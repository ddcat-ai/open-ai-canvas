package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestDramaSegmentManualRecoveryAfterExhaustion(t *testing.T) {
	const owner = "usr-drama"
	for _, stage := range []string{"syncing", "confirming"} {
		t.Run(stage, func(t *testing.T) {
			s, upstream := newDramaTestService(t)
			s.dataDir = t.TempDir()
			s.activeCancels = make(map[string]context.CancelFunc)
			project := createTestDrama(t, s, DramaReviewAuto).Project
			runDramaTicks(t, s, project.ID, 20)
			summary, err := s.SetDramaRunning(owner, project.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			episode := summary.Episodes[0]
			detail, err := s.DramaEpisodeDetail(owner, project.ID, episode.ID)
			if err != nil {
				t.Fatal(err)
			}
			segment := detail.Segments[0]
			job := segment.VideoJob
			if job == nil || segment.VideoResourceID == "" {
				t.Fatal("expected a completed segment video")
			}
			update := func(row any, id string, fields map[string]any) {
				t.Helper()
				if err := upstream.db.Model(row).Where("id = ?", id).Updates(fields).Error; err != nil {
					t.Fatal(err)
				}
			}
			taskFields := map[string]any{"status": model.TaskStatusFailed, "provider_request_id": "original-provider-id", "poll_stage": fmt.Sprintf("drama_lookup_%d_4_0", time.Now().Unix()), "result_json": "", "billing_order_id": "original-order", "input_json": `{"mode":"video","config":{"baseUrl":"https://provider.example.com","interfaceType":"seedance-videos-compatible","model":"video"}}`}
			if stage == "syncing" {
				update(&model.Resource{}, segment.VideoResourceID, map[string]any{"upload_key": mediaUploadKey(job.TaskID, 0)})
				checkpoint := mediaCheckpoint{Mode: "video", Attempts: len(mediaRecoveryDelays), StartedAt: time.Now().Add(-time.Hour), Items: []mediaCheckpointItem{{ResourceID: segment.VideoResourceID}}}
				raw, err := json.Marshal(checkpoint)
				if err != nil {
					t.Fatal(err)
				}
				encrypted, err := s.encryptSettingSecret(string(raw))
				if err != nil {
					t.Fatal(err)
				}
				taskFields["media_recovery_json"], taskFields["media_stage"] = encrypted, "register"
			}
			order := model.BillingOrder{ID: "original-order", TaskID: job.TaskID, UserID: owner, Status: model.BillingStatusSettled, ActualAmountMicrocredits: 730}
			if err := upstream.db.Create(&order).Error; err != nil {
				t.Fatal(err)
			}
			update(&model.Task{}, job.TaskID, taskFields)
			update(&model.DramaJob{}, job.ID, map[string]any{"status": model.DramaJobFailed})
			update(&model.DramaSegment{}, segment.ID, map[string]any{"video_status": model.DramaMediaFailed, "video_resource_id": "", "tail_frame_resource_id": ""})
			checkView := func(visible bool, expectedStage string) {
				t.Helper()
				detail, err := s.DramaEpisodeDetail(owner, project.ID, episode.ID)
				if err != nil {
					t.Fatal(err)
				}
				v := detail.Segments[0]
				if v.VideoReprocessable != visible || v.VideoJob == nil || v.VideoJob.VideoRecoveryStage != expectedStage {
					t.Fatalf("visibility=%t, job=%+v", v.VideoReprocessable, v.VideoJob)
				}
			}
			retry := func(user string) error {
				_, err := s.ReprocessDramaSegmentVideo(user, project.ID, episode.ID, segment.Index)
				return err
			}
			checkView(true, stage)
			if retry("another-user") == nil {
				t.Fatal("different project owner could retry")
			}
			for field, value := range map[string]string{"user_id": owner, "project_id": project.ID} {
				update(&model.Task{}, job.TaskID, map[string]any{field: "different"})
				checkView(false, "")
				if retry(owner) == nil {
					t.Fatalf("accepted different task %s", field)
				}
				update(&model.Task{}, job.TaskID, map[string]any{field: value})
			}
			priorSegment, err := s.repo.DramaSegment(project.ID, segment.ID)
			if err != nil {
				t.Fatal(err)
			}
			priorJob, err := s.repo.DramaJob(project.ID, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			update(&model.DramaSegment{}, segment.ID, map[string]any{"revision": segment.Revision + 1})
			// Race the revision change against an action that already read the old slot.
			err = s.repo.Transaction(func(tx *repository.Repository) error {
				_, _, err := s.retryDramaVideoJob(tx, owner, priorSegment, priorJob)
				return err
			})
			if !errors.Is(err, repository.ErrDramaJobChanged) {
				t.Fatalf("stale transaction returned %v", err)
			}
			rolledBack, err := s.repo.Task(job.TaskID)
			if err != nil || rolledBack.Status != model.TaskStatusFailed || rolledBack.PollStage != taskFields["poll_stage"] {
				t.Fatalf("partial task recovery persisted: %+v %v", rolledBack, err)
			}
			checkView(false, "")
			if retry(owner) == nil {
				t.Fatal("accepted a stale segment revision")
			}
			update(&model.DramaSegment{}, segment.ID, map[string]any{"revision": segment.Revision})
			update(&model.BillingOrder{}, order.ID, map[string]any{"status": model.BillingStatusRefunded})
			checkView(false, "")
			if retry(owner) == nil {
				t.Fatal("refunded order was requeued")
			}
			update(&model.BillingOrder{}, order.ID, map[string]any{"status": order.Status})
			// Another generation supersedes the old job even when both target the same segment revision.
			newer := model.DramaJob{ID: newID(), ProjectID: project.ID, EpisodeID: episode.ID, ShotID: segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, CreatedAt: time.Now().Add(time.Hour)}
			if err := upstream.db.Create(&newer).Error; err != nil {
				t.Fatal(err)
			}
			checkView(false, "")
			if retry(owner) == nil {
				t.Fatal("superseded result was requeued")
			}
			if err := upstream.db.Delete(&newer).Error; err != nil {
				t.Fatal(err)
			}
			before := upstream.byKind["video"]
			if stage == "confirming" {
				update(&model.Task{}, job.TaskID, map[string]any{"poll_stage": fmt.Sprintf("drama_lookup_%d_4_1", time.Now().Unix())})
				result, err := s.RetryFailedDrama(owner, project.ID, "videos")
				if err != nil || result["segments"] != 0 {
					t.Fatalf("cooldown bulk retry %v %v", result, err)
				}
				update(&model.Task{}, job.TaskID, map[string]any{"poll_stage": taskFields["poll_stage"]})
				result, err = s.RetryFailedDrama(owner, project.ID, "videos")
				if err != nil || result["segments"] != 1 {
					t.Fatalf("bulk recovery %v %v", result, err)
				}
			} else if err := retry(owner); err != nil {
				t.Fatal(err)
			}
			checkView(false, stage)
			if retry(owner) == nil {
				t.Fatal("duplicated a running recovery")
			}
			task, err := s.repo.Task(job.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			if task.Status != model.TaskStatusQueued || task.BillingOrderID != order.ID || task.ProviderRequestID != "original-provider-id" {
				t.Fatalf("requeued a different request: %+v", task)
			}
			if stage == "syncing" {
				claimed, err := s.repo.ClaimNextTask("recover", time.Minute)
				if err != nil || claimed == nil || claimed.ID != task.ID {
					t.Fatalf("claim %v, %v", claimed, err)
				}
				if err := s.taskWorker().processClaimedTask(claimed, nil); err != nil {
					t.Fatal(err)
				}
				runDramaTicks(t, s, project.ID, 3)
				recovered, err := s.repo.DramaSegment(project.ID, segment.ID)
				if err != nil || !dramaSegmentVideoDone(*recovered) || recovered.VideoResourceID != segment.VideoResourceID {
					t.Fatalf("result=%+v, err=%v", recovered, err)
				}
			}
			persisted, err := s.repo.BillingOrder(order.ID)
			if err != nil || persisted.Status != order.Status || persisted.ActualAmountMicrocredits != order.ActualAmountMicrocredits {
				t.Fatalf("order changed: %+v, %v", persisted, err)
			}
			var orders, entries int64
			if err := upstream.db.Model(&model.BillingOrder{}).Where("task_id = ?", task.ID).Count(&orders).Error; err != nil {
				t.Fatal(err)
			}
			if err := upstream.db.Model(&model.CreditLedgerEntry{}).Where("user_id = ?", owner).Count(&entries).Error; err != nil {
				t.Fatal(err)
			}
			if orders != 1 || entries != 0 || upstream.byKind["video"] != before {
				t.Fatalf("orders=%d, new ledger entries=%d, video submissions=%d", orders, entries, upstream.byKind["video"]-before)
			}
		})
	}
}
