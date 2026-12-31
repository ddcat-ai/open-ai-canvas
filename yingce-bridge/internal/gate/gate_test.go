package gate

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/protocol"
)

func TestGateTrustEnvelopeAndElevationFlow(t *testing.T) {
	dir := t.TempDir()
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	var sent []struct {
		typ string
		val any
	}
	g := New(dir, l, "boot_1", "dmn_1", "test", func(msgType string, payload any) error {
		sent = append(sent, struct {
			typ string
			val any
		}{msgType, payload})
		return nil
	})

	// 1. Default shell mode is off -> offer MUST trigger local elevation, NOT prepared.
	argsRaw := json.RawMessage(`{"workspaceAlias":"work","command":"echo ok"}`)
	offer := protocol.JobOfferPayload{
		JobID:      "brj_1",
		AttemptID:  "bra_1",
		Command:    protocol.CmdShellExec,
		CallHash:   protocol.ComputeCallHash(protocol.CmdShellExec, 1, 1, argsRaw),
		TimeoutSec: 30,
		Arguments:  argsRaw,
	}
	offerJSON, _ := json.Marshal(offer)
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_1", Type: protocol.MsgJobOffer, Payload: offerJSON}); err != nil {
		t.Fatal(err)
	}
	if len(g.PendingElevations()) != 1 {
		t.Fatalf("expected 1 pending elevation, got %d", len(g.PendingElevations()))
	}
	if len(sent) == 0 || sent[0].typ != protocol.MsgJobElevationRequired {
		t.Fatalf("expected job.elevation_required, got %#v", sent)
	}

	// 2. Duplicate messageId must be ignored idempotently.
	if err := g.HandleOffer(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_1", Type: protocol.MsgJobOffer, Payload: offerJSON}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 {
		t.Fatalf("duplicate offer must not emit twice: %d", len(sent))
	}

	// 3. Configure workspace root & allow_and_trust -> increments grant_revision & emits prepared.
	grant, _ := l.LoadGrant()
	grant.WorkspaceRoots = []ledger.WorkspaceGrant{{Alias: "work", CanonicalPath: filepath.Clean(dir), AllowRead: true, AllowShellCwd: false}}
	_ = l.SaveGrant(grant)
	ok, err := g.ResolveElevation("bra_1", "allow_and_trust")
	if err != nil || !ok {
		t.Fatalf("resolve elevation failed: %v %v", ok, err)
	}
	rec, err := l.GetAttempt("bra_1")
	if err != nil || rec.ExecutionPhase != protocol.PhasePrepared {
		t.Fatalf("expected prepared attempt, got %#v %v", rec, err)
	}

	// 4. Start permit commits STARTING and executes real bounded shell command.
	permitRaw, _ := json.Marshal(protocol.JobStartPermitPayload{
		JobID:         "brj_1",
		AttemptID:     "bra_1",
		PermitID:      "brp_1",
		PreparedNonce: rec.PreparedNonce,
		CallHash:      rec.CallHash,
		GrantRevision: rec.GrantRevision,
		StartNotAfter: time.Now().UTC().Add(30 * time.Second),
		TimeoutSec:    15,
	})
	if err := g.HandleStartPermit(protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_2", Type: protocol.MsgJobStartPermit, Payload: permitRaw}); err != nil {
		t.Fatal(err)
	}
	// Wait briefly for local shell execution & receipt outbox commit.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pending, _ := l.PendingReceipts()
		if len(pending) > 0 {
			if pending[0].Outcome != protocol.PhaseSucceeded {
				t.Fatalf("expected succeeded receipt, got %#v", pending[0])
			}
			_ = context.Background()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for shell receipt in SQLite outbox")
}

func TestHandleOfferRedeliveryResendsPrepared(t *testing.T) {
	dir := t.TempDir()
	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	preparedCount := 0
	g := New(dir, l, "boot_1", "dmn_1", "test", func(msgType string, _ any) error {
		if msgType == protocol.MsgJobPrepared {
			preparedCount++
		}
		return nil
	})

	argsRaw := json.RawMessage(`{}`)
	offer := protocol.JobOfferPayload{
		JobID:      "brj_probe",
		AttemptID:  "bra_probe",
		Command:    protocol.CmdProbeSystem,
		CallHash:   protocol.ComputeCallHash(protocol.CmdProbeSystem, 1, 1, argsRaw),
		TimeoutSec: 30,
		Arguments:  argsRaw,
	}
	offerJSON, _ := json.Marshal(offer)
	env := protocol.Envelope{Protocol: protocol.ControlProtocolVersion, MessageID: "msg_same_outbox_id", Type: protocol.MsgJobOffer, Payload: offerJSON}

	if err := g.HandleOffer(env); err != nil {
		t.Fatal(err)
	}
	if preparedCount != 1 {
		t.Fatalf("expected 1 prepared emit, got %d", preparedCount)
	}
	// Simulate server outbox redelivering the exact same MessageID after a dropped prepared frame.
	if err := g.HandleOffer(env); err != nil {
		t.Fatal(err)
	}
	if preparedCount != 2 {
		t.Fatalf("expected redelivered offer to re-emit prepared (2), got %d", preparedCount)
	}
}
