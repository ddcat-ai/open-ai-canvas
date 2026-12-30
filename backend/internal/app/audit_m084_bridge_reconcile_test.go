package app

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/database"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func newAuditM084Service(t *testing.T) (*Service, *gorm.DB, string) {
	t.Helper()
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "bridge-audit.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), tmp)
	admin := &model.User{ID: "admin-m084", Username: "admin-m084", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "user-m084", Username: "user-m084", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	features := platform.DefaultFeatureAvailability()
	features.LocalBridgeEnabled = true
	if _, err := svc.UpdateFeatureAvailability(admin, features); err != nil {
		t.Fatal(err)
	}
	return svc, db, user.ID
}

func seedAuditM084Job(t *testing.T, db *gorm.DB, jobID, userID, deviceID, phase, reconcile string) *model.BridgeJob {
	t.Helper()
	job := &model.BridgeJob{
		ID: jobID, UserID: userID, OperationID: "op-" + jobID, DeviceID: deviceID,
		Command: bridge.CmdShellExec, RecoveryClass: bridge.RecoveryReadOnly, PayloadJSON: `{}`,
		Summary: "audit", CallHash: "hash-" + jobID, TimeoutSec: 60,
		ExecutionPhase: phase, ReconcileState: reconcile, CancelIntent: bridge.CancelNotRequested,
		EffectState: bridge.EffectPossible, ActiveAttemptID: "att-" + jobID,
	}
	if err := db.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	attempt := &model.BridgeJobAttempt{
		ID: "att-" + jobID, JobID: jobID, UserID: userID, DeviceID: deviceID,
		AttemptGeneration: 1, CallHash: "hash-" + jobID,
		ExecutionPhase: phase, ReconcileState: reconcile, CancelIntent: bridge.CancelNotRequested,
		EffectState: bridge.EffectPossible,
	}
	if err := db.Create(attempt).Error; err != nil {
		t.Fatal(err)
	}
	return job
}

func blockAuditM084JobUpdates(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Exec(`CREATE TRIGGER audit_m084_block_job_update BEFORE UPDATE ON bridge_jobs BEGIN SELECT RAISE(ABORT, 'audit_m084_blocked'); END`).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAuditM084ReconcileSnapshotPropagatesTxError(t *testing.T) {
	svc, db, userID := newAuditM084Service(t)
	seedAuditM084Job(t, db, "job-reconcile-err", userID, "dev-m084", bridge.PhaseStartAuthorized, bridge.ReconcileObserved)
	blockAuditM084JobUpdates(t, db)

	err := svc.handleBridgeReconcileSnapshot(&BridgeSession{DeviceID: "dev-m084"}, bridge.ReconcileSnapshotPayload{}, time.Now().UTC())
	if err == nil {
		t.Fatal("reconcile snapshot must return ledger persistence errors")
	}
	var stored model.BridgeJob
	if err := db.First(&stored, "id = ?", "job-reconcile-err").Error; err != nil {
		t.Fatal(err)
	}
	if stored.ReconcileState != bridge.ReconcileObserved {
		t.Fatalf("failed transaction changed reconcile state: %s", stored.ReconcileState)
	}
	var events int64
	if err := db.Model(&model.BridgeJobEvent{}).Where("job_id = ?", "job-reconcile-err").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("failed transaction appended %d events", events)
	}
}

func TestAuditM084JobStartedReturnsUpdateError(t *testing.T) {
	svc, db, userID := newAuditM084Service(t)
	seedAuditM084Job(t, db, "job-started-err", userID, "dev-m084", bridge.PhaseStartAuthorized, bridge.ReconcileObserved)
	blockAuditM084JobUpdates(t, db)

	sess := &BridgeSession{DeviceID: "dev-m084", UserID: userID}
	err := svc.handleBridgeJobStarted(sess, bridge.JobStartedPayload{JobID: "job-started-err", AttemptID: "att-job-started-err", PermitID: "permit-1"}, time.Now().UTC())
	if err == nil {
		t.Fatal("job started must return state update errors")
	}
	var stored model.BridgeJob
	if err := db.First(&stored, "id = ?", "job-started-err").Error; err != nil {
		t.Fatal(err)
	}
	if stored.ExecutionPhase != bridge.PhaseStartAuthorized {
		t.Fatalf("failed update changed job phase: %s", stored.ExecutionPhase)
	}
	var events int64
	if err := db.Model(&model.BridgeJobEvent{}).Where("job_id = ?", "job-started-err").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("failed transaction appended %d events", events)
	}
}

func TestAuditM084ReconcileBridgeJobRequiresOutcomeUnknown(t *testing.T) {
	svc, db, userID := newAuditM084Service(t)
	running := seedAuditM084Job(t, db, "job-running", userID, "dev-m084", bridge.PhaseRunning, bridge.ReconcileObserved)
	succeeded := seedAuditM084Job(t, db, "job-succeeded", userID, "dev-m084", bridge.PhaseSucceeded, bridge.ReconcileOutcomeUnknown)
	for _, job := range []*model.BridgeJob{running, succeeded} {
		_, err := svc.ReconcileBridgeJob(userID, job.ID, BridgeReconcileRequest{Outcome: bridge.PhaseSucceeded, Note: "人工核对"})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusConflict {
			t.Fatalf("ReconcileBridgeJob(%s) = %v, want 409", job.ID, err)
		}
		var stored model.BridgeJob
		if err := db.First(&stored, "id = ?", job.ID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.ExecutionPhase != job.ExecutionPhase || stored.ReconcileState != job.ReconcileState {
			t.Fatalf("rejected reconcile changed job %s: %s / %s", job.ID, stored.ExecutionPhase, stored.ReconcileState)
		}
	}

	unknown := seedAuditM084Job(t, db, "job-unknown", userID, "dev-m084", bridge.PhaseStartAuthorized, bridge.ReconcileOutcomeUnknown)
	view, err := svc.ReconcileBridgeJob(userID, unknown.ID, BridgeReconcileRequest{Outcome: bridge.PhaseFailed, Note: "设备账本缺失"})
	if err != nil {
		t.Fatalf("outcome_unknown reconcile failed: %v", err)
	}
	if view.ExecutionPhase != bridge.PhaseFailed || view.ReconcileState != bridge.ReconcileHumanReconciled {
		t.Fatalf("unexpected reconciled state: %#v", view)
	}
}
