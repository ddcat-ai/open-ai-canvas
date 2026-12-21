package bridge

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestUserCodeFormatAndNormalize(t *testing.T) {
	code, err := GenerateUserCode()
	if err != nil {
		t.Fatal(err)
	}
	if !IsValidUserCode(code) {
		t.Fatalf("generated invalid user code: %s", code)
	}
	stripped := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	if NormalizeUserCode(stripped) != code {
		t.Fatalf("normalize mismatch: got %s want %s", NormalizeUserCode(stripped), code)
	}
}

func TestPairingSignatureVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	msg := PairingExchangeMessage("dc_123", "https://example.com", 1700000000)
	sig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	if err := VerifySignature(pubB64, msg, sig); err != nil {
		t.Fatalf("expected valid signature, got %v", err)
	}
	if err := VerifySignature(pubB64, append(msg, '!'), sig); err == nil {
		t.Fatal("expected tampered message to fail")
	}
	thumb, err := KeyThumbprint(pubB64)
	if err != nil || !strings.HasPrefix(thumb, "sha256:") {
		t.Fatalf("unexpected thumbprint: %q %v", thumb, err)
	}
}

func TestValidateCapabilitySnapshotRejectsPathAndSecrets(t *testing.T) {
	valid := &CapabilitySnapshot{
		Protocol:      CapabilityProtocolVersion,
		GrantRevision: 1,
		Probe:         ProbeSummary{OS: "darwin", Arch: "arm64", DetectedTools: map[string]string{"ffmpeg": "7.1"}},
		TrustProfile: TrustProfileSummary{
			GrantRevision:  1,
			WorkspaceRoots: []WorkspaceAlias{{Alias: "drama-work", AllowRead: true, AllowShellCwd: true}},
			Shell:          ShellCapabilitySummary{Mode: ShellModeWorkspaceConfirm, MaxTimeoutSec: 120, MaxOutputBytes: 65536},
		},
		MCPServers: []MCPServerSnapshot{{
			ServerID: "srv_1",
			Alias:    "blender-local",
			Revision: 1,
			Status:   "ready",
			Tools:    []MCPToolSummary{{Name: "info", Description: "scene info", Whitelisted: true}},
		}},
		ObservedAt: time.Now().UTC(),
	}
	if err := ValidateCapabilitySnapshot(valid); err != nil {
		t.Fatalf("expected valid snapshot, got %v", err)
	}
	if valid.ManifestDigest == "" {
		t.Fatal("expected manifest digest to be computed")
	}

	badPath := *valid
	badPath.TrustProfile.WorkspaceRoots = []WorkspaceAlias{{Alias: "/Users/alice/work"}}
	if err := ValidateCapabilitySnapshot(&badPath); err == nil {
		t.Fatal("expected path alias to be rejected")
	}

	badSecret := *valid
	badSecret.MCPServers = []MCPServerSnapshot{{
		ServerID: "srv_1",
		Alias:    "bad",
		Revision: 1,
		Tools: []MCPToolSummary{{
			Name:        "login",
			InputSchema: map[string]any{"properties": map[string]any{"api_key": map[string]any{"default": "sk-secret"}}},
		}},
	}}
	if err := ValidateCapabilitySnapshot(&badSecret); err == nil {
		t.Fatal("expected secret default in schema to be rejected")
	}
}

func TestStateTransitionsAndCallHash(t *testing.T) {
	if !CanTransitionPhase(PhaseOffered, PhaseAwaitingLocalElevation) {
		t.Fatal("offered -> awaiting_local_elevation should be allowed")
	}
	if !CanTransitionPhase(PhaseAwaitingLocalElevation, PhasePrepared) {
		t.Fatal("awaiting_local_elevation -> prepared should be allowed")
	}
	if CanTransitionPhase(PhaseSucceeded, PhaseRunning) {
		t.Fatal("terminal phase must not regress")
	}
	h1 := ComputeCallHash(CmdShellExec, 1, 2, json.RawMessage(`{"b":2,"a":1}`))
	h2 := ComputeCallHash(CmdShellExec, 1, 2, json.RawMessage(`{"a":1,"b":2}`))
	if h1 != h2 {
		t.Fatalf("expected canonical call hash match: %s vs %s", h1, h2)
	}
	tail, truncated := TruncateUTF8Tail("你好世界12345", 8)
	if !truncated || len(tail) > 8 {
		t.Fatalf("unexpected truncate result: %q %v", tail, truncated)
	}
}
