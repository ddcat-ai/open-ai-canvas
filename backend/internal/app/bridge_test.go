package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func newBridgeTestService(t *testing.T, enable bool) (*Service, string) {
	t.Helper()
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "bridge-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), tmp)
	admin := &model.User{ID: "admin-bridge", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "user-bridge", Username: "alice", Role: model.UserRoleUser, Status: model.UserStatusActive}
	_ = db.Create(admin).Error
	_ = db.Create(user).Error
	if enable {
		features := platform.DefaultFeatureAvailability()
		features.LocalBridgeEnabled = true
		if _, err := svc.UpdateFeatureAvailability(admin, features); err != nil {
			t.Fatal(err)
		}
	}
	return svc, user.ID
}

func TestBridgeDisabledByDefault(t *testing.T) {
	svc, userID := newBridgeTestService(t, false)
	if _, err := svc.ListBridgeDevices(userID); err == nil {
		t.Fatal("expected bridge feature disabled error")
	}
}

func TestBridgePairingTokenLifecycleAndReuseRevocation(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	authRes, err := svc.CreateBridgeDeviceAuth(BridgeDeviceAuthRequest{
		DeviceInstanceID: "inst-test-0001",
		DeviceName:       "Studio Mac",
		Platform:         "darwin",
		Arch:             "arm64",
		ClientVersion:    "2.0.0-alpha.1",
		PublicKey:        pubB64,
		ServerInstance:   "https://yingce.example",
	}, "127.0.0.1", "https://yingce.example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PreviewBridgePairing(userID, authRes.UserCode); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DecideBridgePairing(userID, authRes.UserCode, "approve", "我的主力机"); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Unix()
	sig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.PairingExchangeMessage(authRes.DeviceCode, "https://yingce.example", ts)))
	tok, err := svc.ExchangeBridgeDeviceToken(BridgeTokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  sig,
	})
	if err != nil || tok.Status != "approved" || tok.AccessToken == "" || tok.RefreshToken == "" {
		t.Fatalf("unexpected token exchange result: %#v %v", tok, err)
	}
	// Replay of consumed pairing code must fail.
	if _, err := svc.ExchangeBridgeDeviceToken(BridgeTokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  sig,
	}); err == nil {
		t.Fatal("consumed pairing code must not exchange twice")
	}
	oldRefresh := tok.RefreshToken
	refHash := bridge.HashToken(oldRefresh)
	refSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.TokenRefreshMessage(tok.DeviceID, refHash, ts)))
	refreshed, err := svc.RefreshBridgeDeviceToken(BridgeTokenRefreshRequest{
		DeviceID:     tok.DeviceID,
		RefreshToken: oldRefresh,
		Timestamp:    ts,
		Signature:    refSig,
	})
	if err != nil || refreshed.RefreshToken == oldRefresh {
		t.Fatalf("expected rotated refresh token: %#v %v", refreshed, err)
	}
	// Reusing old refresh token MUST revoke the device.
	if _, err := svc.RefreshBridgeDeviceToken(BridgeTokenRefreshRequest{
		DeviceID:     tok.DeviceID,
		RefreshToken: oldRefresh,
		Timestamp:    ts,
		Signature:    refSig,
	}); err == nil {
		t.Fatal("expected refresh token reuse error")
	}
	dev, err := svc.GetBridgeDevice(userID, tok.DeviceID)
	if err != nil || dev.Status != bridge.DeviceStatusRevoked {
		t.Fatalf("expected device revoked after refresh reuse, got %#v %v", dev, err)
	}
}

func TestBridgeJobElevationPermitReceiptAndReconcile(t *testing.T) {
	svc, userID := newBridgeTestService(t, true)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	authRes, err := svc.CreateBridgeDeviceAuth(BridgeDeviceAuthRequest{
		DeviceInstanceID: "inst-job-0001",
		DeviceName:       "Win Box",
		Platform:         "windows",
		Arch:             "amd64",
		ClientVersion:    "2.0.0-alpha.1",
		PublicKey:        pubB64,
		ServerInstance:   "https://yingce.example",
	}, "127.0.0.1", "https://yingce.example")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = svc.DecideBridgePairing(userID, authRes.UserCode, "approve", "Win Box")
	ts := time.Now().UTC().Unix()
	sig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridge.PairingExchangeMessage(authRes.DeviceCode, "https://yingce.example", ts)))
	tok, err := svc.ExchangeBridgeDeviceToken(BridgeTokenExchangeRequest{DeviceCode: authRes.DeviceCode, PublicKey: pubB64, Timestamp: ts, Signature: sig})
	if err != nil {
		t.Fatal(err)
	}
	dev, err := svc.AuthenticateBridgeDevice(tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := svc.OpenBridgeSession(dev)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CloseBridgeSession(sess)

	snap := bridge.CapabilitySnapshot{
		Protocol:      bridge.CapabilityProtocolVersion,
		GrantRevision: 2,
		Probe:         bridge.ProbeSummary{OS: "windows", Arch: "amd64", DetectedTools: map[string]string{"ffmpeg": "7.1"}},
		TrustProfile: bridge.TrustProfileSummary{
			GrantRevision:  2,
			WorkspaceRoots: []bridge.WorkspaceAlias{{Alias: "work", AllowRead: true, AllowShellCwd: true}},
			Shell:          bridge.ShellCapabilitySummary{Mode: bridge.ShellModeWorkspaceConfirm, MaxTimeoutSec: 120, MaxOutputBytes: 65536},
		},
	}
	snapRaw, _ := json.Marshal(snap)
	if err := svc.HandleBridgeMessage(sess, bridge.Envelope{Protocol: bridge.ControlProtocolVersion, MessageID: "m1", Type: bridge.MsgCapabilitiesSnapshot, Payload: snapRaw, IssuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	job, err := svc.CreateBridgeJob(userID, BridgeJobCreateRequest{
		DeviceID:   dev.ID,
		Command:    bridge.CmdShellExec,
		TimeoutSec: 60,
		Arguments:  json.RawMessage(`{"workspaceAlias":"work","command":"echo hi"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate out-of-envelope escalation first, then user approves locally -> prepared -> start permit.
	elevRaw, _ := json.Marshal(bridge.JobElevationRequiredPayload{JobID: job.ID, AttemptID: job.ActiveAttemptID, Reason: bridge.ReasonTimeoutExceeded, Detail: "exceeds limit", GrantRevision: 2, ExpiresInSec: 300})
	if err := svc.HandleBridgeMessage(sess, bridge.Envelope{Protocol: bridge.ControlProtocolVersion, MessageID: "m2", Type: bridge.MsgJobElevationRequired, Payload: elevRaw}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetBridgeJob(userID, job.ID)
	if got.ExecutionPhase != bridge.PhaseAwaitingLocalElevation {
		t.Fatalf("expected awaiting_local_elevation, got %s", got.ExecutionPhase)
	}
	prepRaw, _ := json.Marshal(bridge.JobPreparedPayload{JobID: job.ID, AttemptID: job.ActiveAttemptID, PreparedNonce: "nonce-1", GrantRevision: 3, BootID: "b1", DaemonID: "d1"})
	if err := svc.HandleBridgeMessage(sess, bridge.Envelope{Protocol: bridge.ControlProtocolVersion, MessageID: "m3", Type: bridge.MsgJobPrepared, Payload: prepRaw}); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetBridgeJob(userID, job.ID)
	if got.ExecutionPhase != bridge.PhaseStartAuthorized {
		t.Fatalf("expected start_authorized, got %s", got.ExecutionPhase)
	}
	// Missing attempt during reconcile must become outcome_unknown, never auto-retry.
	recRaw, _ := json.Marshal(bridge.ReconcileSnapshotPayload{BootID: "b2", DaemonID: "d2", Attempts: nil, RequestedAt: time.Now().UTC()})
	if err := svc.HandleBridgeMessage(sess, bridge.Envelope{Protocol: bridge.ControlProtocolVersion, MessageID: "m4", Type: bridge.MsgReconcileSnapshot, Payload: recRaw}); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetBridgeJob(userID, job.ID)
	if got.ReconcileState != bridge.ReconcileOutcomeUnknown {
		t.Fatalf("expected outcome_unknown, got %s", got.ReconcileState)
	}
	// Late immutable receipt restores observed succeeded outcome.
	exitZero := 0
	receipt := bridge.JobReceiptPayload{
		JobID:         job.ID,
		AttemptID:     job.ActiveAttemptID,
		CallHash:      job.CallHash,
		Outcome:       bridge.PhaseSucceeded,
		EffectState:   bridge.EffectConfirmed,
		ExitCode:      &exitZero,
		OutputTail:    "hi\n",
		UntrustedData: true,
		FinishedAt:    time.Now().UTC(),
	}
	receipt.ReceiptDigest = bridge.ComputeReceiptDigest(receipt)
	rcRaw, _ := json.Marshal(receipt)
	if err := svc.HandleBridgeMessage(sess, bridge.Envelope{Protocol: bridge.ControlProtocolVersion, MessageID: "m5", Type: bridge.MsgJobReceipt, Payload: rcRaw}); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetBridgeJob(userID, job.ID)
	if got.ExecutionPhase != bridge.PhaseSucceeded || got.ReconcileState != bridge.ReconcileObserved {
		t.Fatalf("unexpected final job state: %s / %s", got.ExecutionPhase, got.ReconcileState)
	}
	// Agent tool scoping check: hidden when BridgeEnabled=false, exposed + approval-required when true.
	if cloudAgentToolAllowed(CloudAgentRequest{PermissionMode: "auto"}, agenttool.BridgeSubmitJob) {
		t.Fatal("bridge_submit_job must stay hidden when BridgeEnabled is false")
	}
	if !cloudAgentToolAllowed(CloudAgentRequest{PermissionMode: "auto", BridgeEnabled: true}, agenttool.BridgeSubmitJob) {
		t.Fatal("bridge_submit_job must be exposed when BridgeEnabled is true")
	}
	if !agenttool.Of(agenttool.BridgeSubmitJob).ApprovalRequired("auto") {
		t.Fatal("bridge_submit_job must always require approval")
	}
}
