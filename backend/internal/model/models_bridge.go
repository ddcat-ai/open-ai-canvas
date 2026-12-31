package model

import "time"

// BridgeDevice represents one user-installed yingce-bridge client bound via Ed25519 key.
// Device tokens are stored strictly as SHA-256 hashes; refresh token reuse revokes the device.
type BridgeDevice struct {
	ID                    string     `gorm:"primaryKey;size:80" json:"id"`
	UserID                string     `gorm:"size:36;not null;uniqueIndex:idx_bridge_device_user_inst" json:"userId"`
	DeviceInstanceID      string     `gorm:"size:80;not null;uniqueIndex:idx_bridge_device_user_inst" json:"deviceInstanceId"`
	KeyThumbprint         string     `gorm:"size:96;not null;index" json:"keyThumbprint"`
	PublicKey             string     `gorm:"size:128;not null" json:"-"`
	Name                  string     `gorm:"size:120;not null" json:"name"`
	Platform              string     `gorm:"size:32;not null" json:"platform"`
	Arch                  string     `gorm:"size:32;not null" json:"arch"`
	ClientVersion         string     `gorm:"size:32;not null" json:"clientVersion"`
	ProtocolVersion       string     `gorm:"size:48;not null" json:"protocolVersion"`
	Status                string     `gorm:"size:24;not null;index" json:"status"`
	Paused                bool       `gorm:"not null;default:false" json:"paused"`
	RolesJSON             string     `gorm:"type:text" json:"-"`
	TagsJSON              string     `gorm:"type:text" json:"-"`
	Description           string     `gorm:"size:240" json:"description,omitempty"`
	MaxConcurrency        int        `gorm:"not null;default:2" json:"maxConcurrency"`
	ConnectionEpoch       int64      `gorm:"not null;default:0" json:"connectionEpoch"`
	CapabilityRevision    int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision         int64      `gorm:"not null;default:0" json:"grantRevision"`
	AccessTokenHash       string     `gorm:"size:64;index" json:"-"`
	AccessTokenExpiresAt  *time.Time `json:"-"`
	RefreshTokenHash      string     `gorm:"size:64;index" json:"-"`
	RefreshTokenExpiresAt *time.Time `json:"-"`
	RefreshRotatedAt      *time.Time `json:"-"`
	LastSeenAt            *time.Time `json:"lastSeenAt,omitempty"`
	RevokedAt             *time.Time `json:"revokedAt,omitempty"`
	RevokeReason          string     `gorm:"size:120" json:"revokeReason,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

// BridgePairingSession stores short-lived RFC 8628-style pairing authorizations.
// Only SHA-256 hashes of device/user codes are persisted.
type BridgePairingSession struct {
	ID               string     `gorm:"primaryKey;size:80"`
	UserID           string     `gorm:"size:36;index"`
	DeviceCodeHash   string     `gorm:"size:64;not null;uniqueIndex"`
	UserCodeHash     string     `gorm:"size:64;not null;uniqueIndex"`
	DeviceInstanceID string     `gorm:"size:80;not null"`
	DeviceName       string     `gorm:"size:120;not null"`
	Platform         string     `gorm:"size:32;not null"`
	Arch             string     `gorm:"size:32;not null"`
	ClientVersion    string     `gorm:"size:32;not null"`
	PublicKey        string     `gorm:"size:128;not null"`
	KeyThumbprint    string     `gorm:"size:96;not null;index"`
	ServerInstance   string     `gorm:"size:160;not null"`
	RemoteIPHash     string     `gorm:"size:64;index"`
	ApprovedDeviceID string     `gorm:"size:80"`
	ExpiresAt        time.Time  `gorm:"not null;index"`
	ApprovedAt       *time.Time `json:"approvedAt,omitempty"`
	DeniedAt         *time.Time `json:"deniedAt,omitempty"`
	ConsumedAt       *time.Time `json:"consumedAt,omitempty"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// BridgeCapabilitySnapshot keeps sanitized capability & local MCP catalog revisions.
// Absolute filesystem paths, credentials, and environment values are never stored.
type BridgeCapabilitySnapshot struct {
	ID             string    `gorm:"primaryKey;size:80" json:"id"`
	DeviceID       string    `gorm:"size:80;not null;uniqueIndex:idx_bridge_cap_dev_rev" json:"deviceId"`
	UserID         string    `gorm:"size:36;not null;index" json:"userId"`
	Revision       int64     `gorm:"not null;uniqueIndex:idx_bridge_cap_dev_rev" json:"revision"`
	GrantRevision  int64     `gorm:"not null;default:0" json:"grantRevision"`
	ManifestDigest string    `gorm:"size:96;not null" json:"manifestDigest"`
	SnapshotJSON   string    `gorm:"type:text;not null" json:"-"`
	ObservedAt     time.Time `gorm:"not null" json:"observedAt"`
	CreatedAt      time.Time `json:"createdAt"`
}

// BridgeJob is intentionally isolated from billable Task so cloud workers can never claim local jobs.
type BridgeJob struct {
	ID                  string     `gorm:"primaryKey;size:80" json:"id"`
	UserID              string     `gorm:"size:36;not null;uniqueIndex:idx_bridge_job_user_op" json:"userId"`
	OperationID         string     `gorm:"size:120;not null;uniqueIndex:idx_bridge_job_user_op" json:"operationId"`
	DeviceID            string     `gorm:"size:80;not null;index" json:"deviceId"`
	ProjectID           string     `gorm:"size:80;index" json:"projectId,omitempty"`
	CanvasID            string     `gorm:"size:80;index" json:"canvasId,omitempty"`
	AgentRunID          string     `gorm:"size:80;index" json:"agentRunId,omitempty"`
	Command             string     `gorm:"size:64;not null" json:"command"`
	CapabilityRevision  int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision       int64      `gorm:"not null;default:0" json:"grantRevision"`
	RecoveryClass       string     `gorm:"size:32;not null" json:"recoveryClass"`
	PayloadJSON         string     `gorm:"type:text;not null" json:"-"`
	Summary             string     `gorm:"size:240;not null" json:"summary"`
	CallHash            string     `gorm:"size:64;not null" json:"callHash"`
	TimeoutSec          int        `gorm:"not null;default:60" json:"timeoutSec"`
	ExecutionPhase      string     `gorm:"size:32;not null;index" json:"executionPhase"`
	ReconcileState      string     `gorm:"size:32;not null;index" json:"reconcileState"`
	CancelIntent        string     `gorm:"size:24;not null" json:"cancelIntent"`
	EffectState         string     `gorm:"size:24;not null" json:"effectState"`
	ElevationReason     string     `gorm:"size:64" json:"elevationReason,omitempty"`
	ElevationDetail     string     `gorm:"size:500" json:"elevationDetail,omitempty"`
	ElevationExpiresAt  *time.Time `json:"elevationExpiresAt,omitempty"`
	ActiveAttemptID     string     `gorm:"size:80" json:"activeAttemptId,omitempty"`
	OutputTail          string     `gorm:"type:text" json:"outputTail,omitempty"`
	OutputTruncated     bool       `gorm:"not null;default:false" json:"outputTruncated"`
	ProgressPct         int        `gorm:"not null;default:0" json:"progressPct"`
	ProgressMessage     string     `gorm:"size:240" json:"progressMessage,omitempty"`
	InputArtifactsJSON  string     `gorm:"type:text" json:"-"`
	OutputArtifactsJSON string     `gorm:"type:text" json:"-"`
	ResultJSON          string     `gorm:"type:text" json:"-"`
	ExitCode            *int       `json:"exitCode,omitempty"`
	ErrorReason         string     `gorm:"size:64" json:"errorReason,omitempty"`
	ErrorMessage        string     `gorm:"size:500" json:"errorMessage,omitempty"`
	EventSeq            int64      `gorm:"not null;default:0" json:"eventSeq"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
}

// BridgeJobAttempt tracks one concrete execution attempt, start permit, and immutable receipt digest.
type BridgeJobAttempt struct {
	ID                 string     `gorm:"primaryKey;size:80" json:"id"`
	JobID              string     `gorm:"size:80;not null;index" json:"jobId"`
	UserID             string     `gorm:"size:36;not null;index" json:"userId"`
	DeviceID           string     `gorm:"size:80;not null;index" json:"deviceId"`
	AttemptGeneration  int        `gorm:"not null" json:"attemptGeneration"`
	ConnectionEpoch    int64      `gorm:"not null;default:0" json:"connectionEpoch"`
	CapabilityRevision int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision      int64      `gorm:"not null;default:0" json:"grantRevision"`
	CallHash           string     `gorm:"size:64;not null" json:"callHash"`
	PreparedNonce      string     `gorm:"size:80" json:"-"`
	BootID             string     `gorm:"size:80" json:"-"`
	DaemonID           string     `gorm:"size:80" json:"-"`
	StartPermitID      string     `gorm:"size:80;index" json:"-"`
	StartAuthorizedAt  *time.Time `json:"startAuthorizedAt,omitempty"`
	StartNotAfter      *time.Time `json:"startNotAfter,omitempty"`
	ExecutionPhase     string     `gorm:"size:32;not null;index" json:"executionPhase"`
	ReconcileState     string     `gorm:"size:32;not null;index" json:"reconcileState"`
	CancelIntent       string     `gorm:"size:24;not null" json:"cancelIntent"`
	EffectState        string     `gorm:"size:24;not null" json:"effectState"`
	ExternalRef        string     `gorm:"size:160" json:"externalRef,omitempty"`
	ReceiptDigest      string     `gorm:"size:64" json:"receiptDigest,omitempty"`
	ReconciledBy       string     `gorm:"size:36" json:"reconciledBy,omitempty"`
	ReconcileNote      string     `gorm:"size:500" json:"reconcileNote,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	FinishedAt         *time.Time `json:"finishedAt,omitempty"`
}

// BridgeControlOutbox persists outbound WSS control messages in the same DB transaction as state changes.
type BridgeControlOutbox struct {
	ID             string     `gorm:"primaryKey;size:80"`
	DeviceID       string     `gorm:"size:80;not null;index"`
	JobID          string     `gorm:"size:80;index"`
	AttemptID      string     `gorm:"size:80;index"`
	MessageType    string     `gorm:"size:48;not null"`
	PayloadJSON    string     `gorm:"type:text;not null"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	Attempts       int        `gorm:"not null;default:0"`
	CreatedAt      time.Time  `gorm:"index"`
}

// BridgeJobEvent is an append-only cursor-paginated audit and progress stream per BridgeJob.
type BridgeJobEvent struct {
	JobID     string    `gorm:"primaryKey;size:80" json:"jobId"`
	Sequence  int64     `gorm:"primaryKey;autoIncrement:false" json:"sequence"`
	UserID    string    `gorm:"size:36;not null;index" json:"-"`
	AttemptID string    `gorm:"size:80" json:"attemptId,omitempty"`
	EventType string    `gorm:"size:48;not null" json:"eventType"`
	EventJSON string    `gorm:"type:text;not null" json:"eventJson"`
	CreatedAt time.Time `json:"createdAt"`
}

// BridgeArtifact stores staged media/file transfer metadata between paired devices (A -> cloud -> B).
// Binary bytes live strictly outside the DB under <dataDir>/bridge-artifacts/<userId>/<id>.
type BridgeArtifact struct {
	ID             string     `gorm:"primaryKey;size:80" json:"id"`
	UserID         string     `gorm:"size:36;not null;index" json:"userId"`
	SourceDeviceID string     `gorm:"size:80;index" json:"sourceDeviceId,omitempty"`
	JobID          string     `gorm:"size:80;index" json:"jobId,omitempty"`
	Filename       string     `gorm:"size:200;not null" json:"filename"`
	MimeType       string     `gorm:"size:120" json:"mimeType,omitempty"`
	SizeBytes      int64      `gorm:"not null;default:0" json:"sizeBytes"`
	SHA256         string     `gorm:"size:64;index" json:"sha256,omitempty"`
	StorageKey     string     `gorm:"size:240;not null" json:"-"`
	ResourceID     string     `gorm:"size:80;index" json:"resourceId,omitempty"`
	Status         string     `gorm:"size:24;not null;index" json:"status"` // pending_upload | ready | deleted
	UploadHash     string     `gorm:"size:64;index" json:"-"`
	UploadExpires  *time.Time `json:"-"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// BridgeSessionGrant allows time-bounded batch scheduling across trusted devices/commands
// for a short-drama project or episode so XiaoYing doesn't ask approval for every single step.
type BridgeSessionGrant struct {
	ID                   string     `gorm:"primaryKey;size:80" json:"id"`
	UserID               string     `gorm:"size:36;not null;index" json:"userId"`
	Label                string     `gorm:"size:120;not null" json:"label"`
	ProjectID            string     `gorm:"size:80;index" json:"projectId,omitempty"`
	CanvasID             string     `gorm:"size:80;index" json:"canvasId,omitempty"`
	AllowedDeviceIDsJSON string     `gorm:"type:text" json:"-"`
	AllowedRolesJSON     string     `gorm:"type:text" json:"-"`
	AllowedCommandsJSON  string     `gorm:"type:text" json:"-"`
	MaxJobs              int        `gorm:"not null;default:20" json:"maxJobs"`
	UsedJobs             int        `gorm:"not null;default:0" json:"usedJobs"`
	ExpiresAt            time.Time  `gorm:"not null;index" json:"expiresAt"`
	RevokedAt            *time.Time `json:"revokedAt,omitempty"`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}
