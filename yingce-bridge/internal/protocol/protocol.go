package protocol

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	ControlProtocolVersion    = "yingce.bridge.control/v1"
	CapabilityProtocolVersion = "yingce.bridge.capability/v1"

	DefaultHeartbeatInterval = 15 * time.Second
	SuspectAfter             = 45 * time.Second
	OfflineAfter             = 90 * time.Second
	MaxStartPermitWindow     = 30 * time.Second
	ElevationWaitTimeout     = 5 * time.Minute
	PairingSessionTTL        = 10 * time.Minute
	AccessTokenTTL           = 24 * time.Hour
	RefreshTokenTTL          = 30 * 24 * time.Hour
	MaxControlFrameBytes     = 256 << 10
	MaxJobPayloadBytes       = 48 << 10
	MaxOutputTailBytes       = 8 << 10
	MaxCapabilityJSONBytes   = 128 << 10
	MaxArtifactBytes         = 256 << 20
	ArtifactTokenTTL         = 15 * time.Minute
	SessionGrantMaxTTL       = 24 * time.Hour
)

// Control message types over the device-initiated WSS connection.
const (
	MsgServerHello          = "server.hello"
	MsgDeviceHeartbeat      = "device.heartbeat"
	MsgCapabilitiesSnapshot = "capabilities.snapshot"
	MsgJobOffer             = "job.offer"
	MsgJobPrepared          = "job.prepared"
	MsgJobElevationRequired = "job.elevation_required"
	MsgJobRejected          = "job.rejected"
	MsgJobStartPermit       = "job.start_permit"
	MsgJobStarted           = "job.started"
	MsgJobProgress          = "job.progress"
	MsgJobCancel            = "job.cancel"
	MsgJobReceipt           = "job.receipt"
	MsgReceiptCommitted     = "receipt.committed"
	MsgReconcileSnapshot    = "reconcile.snapshot"
	MsgDeviceRevoke         = "device.revoke"
)

// Device lifecycle & connectivity states.
const (
	DeviceStatusActive  = "active"
	DeviceStatusRevoked = "revoked"

	ConnOnline  = "online"
	ConnSuspect = "suspect"
	ConnOffline = "offline"
)

// Four-dimensional job / attempt state constants.
const (
	PhaseQueued                 = "queued"
	PhaseOffered                = "offered"
	PhasePrepared               = "prepared"
	PhaseAwaitingLocalElevation = "awaiting_local_elevation"
	PhaseStartAuthorized        = "start_authorized"
	PhaseStarting               = "starting"
	PhaseSubmitted              = "submitted"
	PhaseRunning                = "running"
	PhaseSucceeded              = "succeeded"
	PhaseFailed                 = "failed"
	PhaseCancelled              = "cancelled"
	PhaseRejected               = "rejected"

	ReconcileObserved        = "observed"
	ReconcileStale           = "stale"
	ReconcileReconciling     = "reconciling"
	ReconcileOutcomeUnknown  = "outcome_unknown"
	ReconcileHumanReconciled = "human_reconciled"

	CancelNotRequested = "not_requested"
	CancelRequested    = "requested"
	CancelConfirmed    = "confirmed"
	CancelNotSupported = "not_supported"
	CancelTooLate      = "too_late"

	EffectNoneProven = "none_proven"
	EffectPossible   = "possible"
	EffectConfirmed  = "confirmed"
	EffectPartial    = "partial"
)

// Built-in runner command names exposed in M1 and M2 short-drama orchestration.
const (
	CmdProbeSystem         = "probe.system"
	CmdMCPListTools        = "mcp.list_tools"
	CmdMCPCallTool         = "mcp.call_tool"
	CmdShellExec           = "shell.exec"
	CmdShellPreset         = "shell.preset"
	CmdJianyingCreateDraft = "jianying.create_draft"
	CmdRAGSearch           = "rag.search"
	CmdRAGIngest           = "rag.ingest"
	CmdComfyUIRun          = "comfyui.run_workflow"
	CmdMediaInspect        = "media.inspect"
	RecoveryOpaque         = "opaque_side_effect"
	RecoveryReadOnly       = "isolated_recomputable"
	LocalityLocal          = "local_compute"
	LocalityUnknown        = "unknown"
)

// Device capability roles for cross-device short-drama routing.
const (
	RoleCompute = "compute"
	RoleRAG     = "rag"
	RoleEditor  = "editor"
	RoleGeneral = "general"
)

// Machine-readable escalation / rejection reasons.
const (
	ReasonShellDisabled          = "shell_disabled"
	ReasonWorkspaceNotAuthorized = "workspace_not_authorized"
	ReasonToolNotWhitelisted     = "tool_not_whitelisted"
	ReasonMCPRevisionChanged     = "mcp_revision_changed"
	ReasonTimeoutExceeded        = "timeout_exceeded"
	ReasonGrantExpired           = "grant_expired"
	ReasonGrantRevisionMismatch  = "grant_revision_mismatch"
	ReasonDeniedByLocalPolicy    = "denied_by_local_policy"
	ReasonElevationTimeout       = "elevation_timeout"
	ReasonShellNotAllowed        = "shell_not_allowed"
	ReasonPresetNotFound         = "preset_not_found"
	ReasonDeviceRevoked          = "device_revoked"
	ReasonDevicePaused           = "device_paused"
	ReasonDeviceOffline          = "device_offline"
	ReasonCapabilityMismatch     = "capability_mismatch"
	ReasonInvalidPayload         = "invalid_payload"
	ReasonAdapterDisabled        = "adapter_disabled"
	ReasonDeviceAtCapacity       = "device_at_capacity"
	ReasonArtifactError          = "artifact_error"
)

// Shell execution modes configured strictly on the user's machine.
const (
	ShellModeOff              = "off"
	ShellModeWorkspaceConfirm = "workspace_confirm"
	ShellModeTrustedPresets   = "trusted_presets"
)

type Envelope struct {
	Protocol        string          `json:"protocol"`
	ConnectionEpoch int64           `json:"connectionEpoch,omitempty"`
	Sequence        int64           `json:"sequence,omitempty"`
	MessageID       string          `json:"messageId"`
	Type            string          `json:"type"`
	Payload         json.RawMessage `json:"payload"`
	IssuedAt        time.Time       `json:"issuedAt"`
	ExpiresAt       *time.Time      `json:"expiresAt,omitempty"`
}

// WorkspaceAlias exposes only a human alias and permission booleans to the cloud.
// Local canonical filesystem paths MUST never leave the device.
type WorkspaceAlias struct {
	Alias         string `json:"alias"`
	AllowRead     bool   `json:"allowRead"`
	AllowWrite    bool   `json:"allowWrite"`
	AllowShellCwd bool   `json:"allowShellCwd"`
}

type ShellPresetSummary struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type ShellCapabilitySummary struct {
	Mode           string               `json:"mode"`
	AllowedShells  []string             `json:"allowedShells,omitempty"`
	MaxTimeoutSec  int                  `json:"maxTimeoutSec"`
	MaxOutputBytes int                  `json:"maxOutputBytes"`
	Presets        []ShellPresetSummary `json:"presets,omitempty"`
}

type MCPToolSummary struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"inputSchema,omitempty"`
	Whitelisted  bool           `json:"whitelisted"`
	ReadOnlyHint bool           `json:"readOnlyHint,omitempty"`
}

type MCPServerSnapshot struct {
	ServerID string           `json:"serverId"`
	Alias    string           `json:"alias"`
	Revision int64            `json:"revision"`
	Status   string           `json:"status"`
	Tools    []MCPToolSummary `json:"tools,omitempty"`
}

type ProbeSummary struct {
	OS                     string            `json:"os"`
	Arch                   string            `json:"arch"`
	NumCPU                 int               `json:"numCpu,omitempty"`
	MemoryMB               int64             `json:"memoryMb,omitempty"`
	FreeDiskBytes          int64             `json:"freeDiskBytes,omitempty"`
	FreeDiskMB             int64             `json:"freeDiskMb,omitempty"`
	GPUName                string            `json:"gpuName,omitempty"`
	GPUVRAMMB              int64             `json:"gpuVramMb,omitempty"`
	JianyingDraftsDetected bool              `json:"jianyingDraftsDetected,omitempty"`
	JianyingDraftsCount    int               `json:"jianyingDraftsCount,omitempty"`
	Adapters               []string          `json:"adapters,omitempty"`
	DetectedTools          map[string]string `json:"detectedTools,omitempty"`
	KeystoreStatus         string            `json:"keystoreStatus,omitempty"`
}

// ArtifactRef carries short-lived transfer descriptors across paired devices without leaking local paths.
type ArtifactRef struct {
	ArtifactID  string `json:"artifactId"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mimeType,omitempty"`
	SizeBytes   int64  `json:"sizeBytes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	UploadURL   string `json:"uploadUrl,omitempty"`
	ResourceID  string `json:"resourceId,omitempty"`
}

type TrustProfileSummary struct {
	GrantRevision  int64                  `json:"grantRevision"`
	ExpiresAt      *time.Time             `json:"expiresAt,omitempty"`
	WorkspaceRoots []WorkspaceAlias       `json:"workspaceRoots,omitempty"`
	Shell          ShellCapabilitySummary `json:"shell"`
}

// CapabilitySnapshot is the sanitized capability document reported by a Bridge device.
type CapabilitySnapshot struct {
	Protocol       string              `json:"protocol"`
	GrantRevision  int64               `json:"grantRevision"`
	ManifestDigest string              `json:"manifestDigest"`
	Probe          ProbeSummary        `json:"probe"`
	TrustProfile   TrustProfileSummary `json:"trustProfile"`
	MCPServers     []MCPServerSnapshot `json:"mcpServers,omitempty"`
	ObservedAt     time.Time           `json:"observedAt"`
}

// JobOfferPayload is sent from cloud to device without execution authorization.
type JobOfferPayload struct {
	JobID              string          `json:"jobId"`
	AttemptID          string          `json:"attemptId"`
	OperationID        string          `json:"operationId"`
	AttemptGeneration  int             `json:"attemptGeneration"`
	Command            string          `json:"command"`
	CapabilityRevision int64           `json:"capabilityRevision"`
	GrantRevision      int64           `json:"grantRevision"`
	CallHash           string          `json:"callHash"`
	TimeoutSec         int             `json:"timeoutSec"`
	RecoveryClass      string          `json:"recoveryClass"`
	Arguments          json.RawMessage `json:"arguments"`
	InputArtifacts     []ArtifactRef   `json:"inputArtifacts,omitempty"`
	UploadTargets      []ArtifactRef   `json:"uploadTargets,omitempty"`
}

type JobPreparedPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	PreparedNonce string `json:"preparedNonce"`
	GrantRevision int64  `json:"grantRevision"`
	BootID        string `json:"bootId"`
	DaemonID      string `json:"daemonId"`
}

type JobElevationRequiredPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	Reason        string `json:"reason"`
	Detail        string `json:"detail"`
	GrantRevision int64  `json:"grantRevision"`
	ExpiresInSec  int    `json:"expiresInSec"`
}

type JobRejectedPayload struct {
	JobID     string `json:"jobId"`
	AttemptID string `json:"attemptId"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail"`
}

type JobStartPermitPayload struct {
	JobID         string    `json:"jobId"`
	AttemptID     string    `json:"attemptId"`
	PermitID      string    `json:"permitId"`
	PreparedNonce string    `json:"preparedNonce"`
	CallHash      string    `json:"callHash"`
	GrantRevision int64     `json:"grantRevision"`
	StartNotAfter time.Time `json:"startNotAfter"`
	TimeoutSec    int       `json:"timeoutSec"`
}

type JobStartedPayload struct {
	JobID       string    `json:"jobId"`
	AttemptID   string    `json:"attemptId"`
	PermitID    string    `json:"permitId"`
	ExternalRef string    `json:"externalRef,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
}

type JobProgressPayload struct {
	JobID       string `json:"jobId"`
	AttemptID   string `json:"attemptId"`
	OutputTail  string `json:"outputTail,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	Stage       string `json:"stage,omitempty"`
	ProgressPct int    `json:"progressPct,omitempty"`
	Message     string `json:"message,omitempty"`
}

type JobCancelPayload struct {
	JobID     string `json:"jobId"`
	AttemptID string `json:"attemptId"`
	Reason    string `json:"reason,omitempty"`
}

type JobReceiptPayload struct {
	JobID         string          `json:"jobId"`
	AttemptID     string          `json:"attemptId"`
	CallHash      string          `json:"callHash"`
	Outcome       string          `json:"outcome"`
	EffectState   string          `json:"effectState"`
	CancelStatus  string          `json:"cancelStatus"`
	ExitCode      *int            `json:"exitCode,omitempty"`
	OutputTail    string          `json:"outputTail,omitempty"`
	Truncated     bool            `json:"truncated,omitempty"`
	ResultJSON    json.RawMessage `json:"resultJson,omitempty"`
	ErrorReason   string          `json:"errorReason,omitempty"`
	ErrorMessage  string          `json:"errorMessage,omitempty"`
	ExternalRef   string          `json:"externalRef,omitempty"`
	ReceiptDigest string          `json:"receiptDigest"`
	Artifacts     []ArtifactRef   `json:"artifacts,omitempty"`
	UntrustedData bool            `json:"untrustedData"`
	FinishedAt    time.Time       `json:"finishedAt"`
}

type ReceiptCommittedPayload struct {
	JobID         string `json:"jobId"`
	AttemptID     string `json:"attemptId"`
	ReceiptDigest string `json:"receiptDigest"`
}

type ReconcileAttemptSummary struct {
	JobID          string `json:"jobId"`
	AttemptID      string `json:"attemptId"`
	ExecutionPhase string `json:"executionPhase"`
	ReceiptDigest  string `json:"receiptDigest,omitempty"`
	ExternalRef    string `json:"externalRef,omitempty"`
}

type ReconcileSnapshotPayload struct {
	BootID      string                    `json:"bootId"`
	DaemonID    string                    `json:"daemonId"`
	LastCursor  int64                     `json:"lastCursor"`
	Attempts    []ReconcileAttemptSummary `json:"attempts"`
	RequestedAt time.Time                 `json:"requestedAt"`
}

// ComputeCallHash creates a deterministic SHA-256 hex digest over normalized execution parameters.
func ComputeCallHash(command string, capabilityRev, grantRev int64, arguments json.RawMessage) string {
	var normalized any
	if len(arguments) > 0 && json.Unmarshal(arguments, &normalized) == nil {
		if re, err := json.Marshal(normalized); err == nil {
			arguments = re
		}
	}
	payload := fmt.Sprintf("yingce-bridge-call/v1\x00%s\x00%d\x00%d\x00%s", command, capabilityRev, grantRev, string(arguments))
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func ComputeReceiptDigest(r JobReceiptPayload) string {
	r.ReceiptDigest = ""
	raw, _ := json.Marshal(r)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ComputeManifestDigest(s CapabilitySnapshot) string {
	s.ManifestDigest = ""
	s.ObservedAt = time.Time{}
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// DeriveConnectionState computes instantaneous device reachability from heartbeat timestamp.
func DeriveConnectionState(status string, lastSeenAt *time.Time, connected bool, now time.Time) string {
	if status != DeviceStatusActive {
		return ConnOffline
	}
	if lastSeenAt == nil {
		if connected {
			return ConnOnline
		}
		return ConnOffline
	}
	age := now.Sub(*lastSeenAt)
	if !connected && age > SuspectAfter {
		return ConnOffline
	}
	if age <= SuspectAfter && connected {
		return ConnOnline
	}
	if age <= OfflineAfter {
		return ConnSuspect
	}
	return ConnOffline
}

func IsTerminalPhase(phase string) bool {
	switch phase {
	case PhaseSucceeded, PhaseFailed, PhaseCancelled, PhaseRejected:
		return true
	default:
		return false
	}
}

func IsAllowedCommand(cmd string) bool {
	switch cmd {
	case CmdProbeSystem, CmdMCPListTools, CmdMCPCallTool, CmdShellExec, CmdShellPreset,
		CmdJianyingCreateDraft, CmdRAGSearch, CmdRAGIngest, CmdComfyUIRun, CmdMediaInspect:
		return true
	default:
		return false
	}
}

func CommandRecoveryClass(cmd string) string {
	switch cmd {
	case CmdProbeSystem, CmdMCPListTools, CmdRAGSearch, CmdMediaInspect:
		return RecoveryReadOnly
	default:
		return RecoveryOpaque
	}
}

func IsAllowedRole(role string) bool {
	switch role {
	case RoleCompute, RoleRAG, RoleEditor, RoleGeneral:
		return true
	default:
		return false
	}
}

func NormalizeDeviceRoles(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		norm := strings.ToLower(strings.TrimSpace(r))
		if !IsAllowedRole(norm) {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func NormalizeDeviceTags(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		norm := strings.TrimSpace(t)
		if norm == "" || len([]rune(norm)) > 32 {
			continue
		}
		key := strings.ToLower(norm)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, norm)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func CanTransitionPhase(from, to string) bool {
	if from == to {
		return true
	}
	if IsTerminalPhase(from) {
		return false
	}
	switch from {
	case PhaseQueued:
		return slices.Contains([]string{PhaseOffered, PhaseCancelled, PhaseRejected, PhaseFailed}, to)
	case PhaseOffered:
		return slices.Contains([]string{PhasePrepared, PhaseAwaitingLocalElevation, PhaseRejected, PhaseCancelled, PhaseFailed}, to)
	case PhaseAwaitingLocalElevation:
		return slices.Contains([]string{PhasePrepared, PhaseRejected, PhaseCancelled, PhaseFailed}, to)
	case PhasePrepared:
		return slices.Contains([]string{PhaseStartAuthorized, PhaseRejected, PhaseCancelled, PhaseFailed}, to)
	case PhaseStartAuthorized:
		return slices.Contains([]string{PhaseStarting, PhaseRunning, PhaseSucceeded, PhaseFailed, PhaseCancelled, PhaseRejected}, to)
	case PhaseStarting, PhaseSubmitted, PhaseRunning:
		return slices.Contains([]string{PhaseSubmitted, PhaseRunning, PhaseSucceeded, PhaseFailed, PhaseCancelled}, to)
	default:
		return false
	}
}

// ValidateSnapshot ensures no obvious secret keys or raw local filesystem paths leak into cloud snapshots.
var (
	userCodeRegex = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}$`)
	aliasRegex    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	secretKeyHint = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token|credential|private[_-]?key)`)
)

func ValidateCapabilitySnapshot(s *CapabilitySnapshot) error {
	if s == nil {
		return errors.New("capability snapshot is required")
	}
	if s.Protocol != CapabilityProtocolVersion {
		return fmt.Errorf("unsupported capability protocol: %s", s.Protocol)
	}
	if s.GrantRevision < 0 {
		return errors.New("grantRevision must be non-negative")
	}
	mode := s.TrustProfile.Shell.Mode
	if mode != ShellModeOff && mode != ShellModeWorkspaceConfirm && mode != ShellModeTrustedPresets {
		return fmt.Errorf("invalid shell mode: %s", mode)
	}
	for _, root := range s.TrustProfile.WorkspaceRoots {
		if !aliasRegex.MatchString(root.Alias) {
			return fmt.Errorf("invalid workspace alias: %s", root.Alias)
		}
		if strings.ContainsAny(root.Alias, `/\:`) {
			return errors.New("workspace alias must not contain path separators")
		}
	}
	for _, tool := range s.Probe.DetectedTools {
		if strings.Contains(tool, "/Users/") || strings.Contains(tool, `C:\Users\`) {
			return errors.New("detected tool summary must not expose user home paths")
		}
	}
	for _, srv := range s.MCPServers {
		if !aliasRegex.MatchString(srv.Alias) {
			return fmt.Errorf("invalid MCP server alias: %s", srv.Alias)
		}
		if srv.Revision < 1 {
			return fmt.Errorf("invalid MCP server revision for %s", srv.Alias)
		}
		for _, tool := range srv.Tools {
			if len(tool.Description) > 240 {
				return fmt.Errorf("MCP tool description too long: %s", tool.Name)
			}
			if containsSecretLikeDefault(tool.InputSchema) {
				return fmt.Errorf("MCP tool schema contains unsafe default secret value: %s", tool.Name)
			}
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(raw) > MaxCapabilityJSONBytes {
		return fmt.Errorf("capability snapshot exceeds %d bytes", MaxCapabilityJSONBytes)
	}
	if s.ManifestDigest == "" {
		s.ManifestDigest = ComputeManifestDigest(*s)
	}
	return nil
}

func containsSecretLikeDefault(schema map[string]any) bool {
	if schema == nil {
		return false
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return false
	}
	for k, v := range props {
		if !secretKeyHint.MatchString(k) {
			continue
		}
		if prop, ok := v.(map[string]any); ok {
			if def, exists := prop["default"]; exists && def != nil && def != "" {
				return true
			}
		}
	}
	return false
}

// Pairing code helpers (alphabet avoids ambiguous 0/O/1/I).
const userCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func GenerateUserCode() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var out strings.Builder
	for i := 0; i < 8; i++ {
		if i == 4 {
			out.WriteByte('-')
		}
		out.WriteByte(userCodeAlphabet[int(buf[i])%len(userCodeAlphabet)])
	}
	return out.String(), nil
}

func NormalizeUserCode(raw string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	clean = strings.ReplaceAll(clean, " ", "")
	if len(clean) == 8 {
		return clean[:4] + "-" + clean[4:]
	}
	return strings.ToUpper(strings.TrimSpace(raw))
}

func IsValidUserCode(raw string) bool {
	return userCodeRegex.MatchString(NormalizeUserCode(raw))
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func GenerateOpaqueToken(prefix string, byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// KeyThumbprint returns a human-comparable SHA-256 fingerprint for an Ed25519 public key.
func KeyThumbprint(pubKeyB64 string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
		if err != nil {
			return "", errors.New("invalid ed25519 public key encoding")
		}
	}
	if len(raw) != ed25519.PublicKeySize {
		return "", errors.New("invalid ed25519 public key length")
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:16]), nil
}

func DecodePublicKey(pubKeyB64 string) (ed25519.PublicKey, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
		if err != nil {
			return nil, errors.New("invalid ed25519 public key encoding")
		}
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key length")
	}
	return ed25519.PublicKey(raw), nil
}

func PairingExchangeMessage(deviceCode, serverInstance string, timestamp int64) []byte {
	return []byte(fmt.Sprintf("yingce-bridge-pair/v1\x00%s\x00%s\x00%d", deviceCode, serverInstance, timestamp))
}

func TokenRefreshMessage(deviceID, refreshTokenHash string, timestamp int64) []byte {
	return []byte(fmt.Sprintf("yingce-bridge-refresh/v1\x00%s\x00%s\x00%d", deviceID, refreshTokenHash, timestamp))
}

func ConnectProofMessage(deviceID, accessTokenHash string, timestamp int64) []byte {
	return []byte(fmt.Sprintf("yingce-bridge-connect/v1\x00%s\x00%s\x00%d", deviceID, accessTokenHash, timestamp))
}

func VerifySignature(pubKeyB64 string, message []byte, sigB64 string) error {
	pub, err := DecodePublicKey(pubKeyB64)
	if err != nil {
		return err
	}
	sig, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil {
		sig, err = base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
		if err != nil {
			return errors.New("invalid signature encoding")
		}
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, message, sig) {
		return errors.New("invalid ed25519 signature")
	}
	return nil
}

// TruncateUTF8Tail trims text from the start to stay within maxBytes while keeping valid UTF-8 boundaries.
func TruncateUTF8Tail(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xC0) == 0x80 {
		start++
	}
	return s[start:], true
}
