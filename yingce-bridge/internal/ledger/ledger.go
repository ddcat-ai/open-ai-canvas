package ledger

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
	"yingce/bridge/internal/protocol"
)

type WorkspaceGrant struct {
	Alias         string `json:"alias"`
	CanonicalPath string `json:"canonicalPath"`
	AllowRead     bool   `json:"allowRead"`
	AllowWrite    bool   `json:"allowWrite"`
	AllowShellCwd bool   `json:"allowShellCwd"`
}

type ShellPreset struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Executable  string         `json:"executable"`
	Args        []string       `json:"args,omitempty"`
	CwdAlias    string         `json:"cwdAlias,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type ShellGrant struct {
	Mode              string        `json:"mode"`
	AllowedShells     []string      `json:"allowedShells,omitempty"`
	MaxTimeoutSec     int           `json:"maxTimeoutSec"`
	MaxOutputBytes    int           `json:"maxOutputBytes"`
	AllowedEnvKeys    []string      `json:"allowedEnvKeys,omitempty"`
	DeniedEnvPatterns []string      `json:"deniedEnvPatterns,omitempty"`
	Presets           []ShellPreset `json:"presets,omitempty"`
}

type MCPServerGrant struct {
	ServerID     string   `json:"serverId"`
	Alias        string   `json:"alias"`
	Revision     int64    `json:"revision"`
	AllowedTools []string `json:"allowedTools,omitempty"`
}

type LocalTrustProfile struct {
	GrantRevision  int64            `json:"grantRevision"`
	ExpiresAt      *time.Time       `json:"expiresAt,omitempty"`
	WorkspaceRoots []WorkspaceGrant `json:"workspaceRoots,omitempty"`
	Shell          ShellGrant       `json:"shell"`
	MCPServers     []MCPServerGrant `json:"mcpServers,omitempty"`
}

type AttemptRecord struct {
	AttemptID          string
	JobID              string
	Command            string
	CallHash           string
	GrantRevision      int64
	PreparedNonce      string
	PermitID           string
	ExecutionPhase     string
	ExternalRef        string
	ReceiptJSON        string
	ReceiptDigest      string
	Acked              bool
	TimeoutSec         int
	ArgumentsJSON      string
	CancelRequested    bool
	ElevationReason    string
	ElevationDetail    string
	ElevationExpiresAt *time.Time
	UpdatedAt          time.Time
}

type ElevationItem struct {
	AttemptID     string    `json:"attemptId"`
	JobID         string    `json:"jobId"`
	Command       string    `json:"command"`
	Reason        string    `json:"reason"`
	Detail        string    `json:"detail"`
	Summary       string    `json:"summary"`
	ArgumentsJSON string    `json:"argumentsJson"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

type Ledger struct {
	db   *sql.DB
	path string
}

func Open(dir string) (*Ledger, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "bridge.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	l := &Ledger{db: db, path: path}
	if err := l.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return l, nil
}

func (l *Ledger) Close() error { return l.db.Close() }

func (l *Ledger) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS local_grants (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			profile_json TEXT NOT NULL,
			grant_revision INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS attempt_journal (
			attempt_id TEXT PRIMARY KEY,
			job_id TEXT NOT NULL,
			command TEXT NOT NULL,
			call_hash TEXT NOT NULL,
			grant_revision INTEGER NOT NULL,
			prepared_nonce TEXT NOT NULL DEFAULT '',
			permit_id TEXT NOT NULL DEFAULT '',
			execution_phase TEXT NOT NULL,
			external_ref TEXT NOT NULL DEFAULT '',
			receipt_json TEXT NOT NULL DEFAULT '',
			receipt_digest TEXT NOT NULL DEFAULT '',
			acked INTEGER NOT NULL DEFAULT 0,
			timeout_sec INTEGER NOT NULL DEFAULT 60,
			arguments_json TEXT NOT NULL DEFAULT '{}',
			cancel_requested INTEGER NOT NULL DEFAULT 0,
			elevation_reason TEXT NOT NULL DEFAULT '',
			elevation_detail TEXT NOT NULL DEFAULT '',
			elevation_expires_at INTEGER,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS control_inbox (
			message_id TEXT PRIMARY KEY,
			received_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS receipt_outbox (
			attempt_id TEXT PRIMARY KEY,
			payload_json TEXT NOT NULL,
			acked INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := l.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func DefaultTrustProfile() LocalTrustProfile {
	return LocalTrustProfile{
		GrantRevision: 1,
		Shell: ShellGrant{
			Mode:           protocol.ShellModeOff,
			MaxTimeoutSec:  120,
			MaxOutputBytes: 65536,
			AllowedEnvKeys: []string{"PATH", "HOME", "LANG", "TERM", "SYSTEMROOT", "WINDIR", "USERPROFILE", "TEMP", "TMP", "COMSPEC"},
			DeniedEnvPatterns: []string{
				"AWS_*", "OPENAI_*", "ANTHROPIC_*", "YINGCE_*", "GITHUB_TOKEN", "*_TOKEN", "*_KEY", "*_SECRET", "*PASSWORD*",
			},
		},
	}
}

func (l *Ledger) LoadGrant() (LocalTrustProfile, error) {
	var raw string
	err := l.db.QueryRow(`SELECT profile_json FROM local_grants WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		prof := DefaultTrustProfile()
		if serr := l.SaveGrant(prof); serr != nil {
			return prof, serr
		}
		return prof, nil
	}
	if err != nil {
		return LocalTrustProfile{}, err
	}
	var prof LocalTrustProfile
	if err := json.Unmarshal([]byte(raw), &prof); err != nil {
		return LocalTrustProfile{}, err
	}
	return prof, nil
}

func (l *Ledger) SaveGrant(prof LocalTrustProfile) error {
	if prof.Shell.Mode == "" {
		prof.Shell.Mode = protocol.ShellModeOff
	}
	if prof.Shell.MaxTimeoutSec <= 0 {
		prof.Shell.MaxTimeoutSec = 120
	}
	if prof.Shell.MaxOutputBytes <= 0 {
		prof.Shell.MaxOutputBytes = 65536
	}
	if prof.GrantRevision <= 0 {
		prof.GrantRevision = 1
	}
	raw, err := json.Marshal(prof)
	if err != nil {
		return err
	}
	_, err = l.db.Exec(
		`INSERT INTO local_grants (id, profile_json, grant_revision, updated_at)
		 VALUES (1, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET profile_json=excluded.profile_json, grant_revision=excluded.grant_revision, updated_at=excluded.updated_at`,
		string(raw), prof.GrantRevision, time.Now().UTC().Unix(),
	)
	return err
}

func (l *Ledger) RecordInboxMessage(messageID string) (bool, error) {
	res, err := l.db.Exec(`INSERT OR IGNORE INTO control_inbox (message_id, received_at) VALUES (?, ?)`, messageID, time.Now().UTC().Unix())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (l *Ledger) SaveAttempt(rec AttemptRecord) error {
	var exp sql.NullInt64
	if rec.ElevationExpiresAt != nil {
		exp = sql.NullInt64{Int64: rec.ElevationExpiresAt.UTC().Unix(), Valid: true}
	}
	cancel := 0
	if rec.CancelRequested {
		cancel = 1
	}
	acked := 0
	if rec.Acked {
		acked = 1
	}
	_, err := l.db.Exec(
		`INSERT INTO attempt_journal (
			attempt_id, job_id, command, call_hash, grant_revision, prepared_nonce, permit_id,
			execution_phase, external_ref, receipt_json, receipt_digest, acked, timeout_sec,
			arguments_json, cancel_requested, elevation_reason, elevation_detail, elevation_expires_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(attempt_id) DO UPDATE SET
			prepared_nonce=excluded.prepared_nonce,
			permit_id=excluded.permit_id,
			execution_phase=excluded.execution_phase,
			grant_revision=excluded.grant_revision,
			external_ref=excluded.external_ref,
			receipt_json=excluded.receipt_json,
			receipt_digest=excluded.receipt_digest,
			acked=excluded.acked,
			cancel_requested=excluded.cancel_requested,
			elevation_reason=excluded.elevation_reason,
			elevation_detail=excluded.elevation_detail,
			elevation_expires_at=excluded.elevation_expires_at,
			updated_at=excluded.updated_at`,
		rec.AttemptID, rec.JobID, rec.Command, rec.CallHash, rec.GrantRevision, rec.PreparedNonce, rec.PermitID,
		rec.ExecutionPhase, rec.ExternalRef, rec.ReceiptJSON, rec.ReceiptDigest, acked, rec.TimeoutSec,
		rec.ArgumentsJSON, cancel, rec.ElevationReason, rec.ElevationDetail, exp, time.Now().UTC().Unix(),
	)
	return err
}

func (l *Ledger) GetAttempt(attemptID string) (*AttemptRecord, error) {
	var rec AttemptRecord
	var acked, cancel int
	var exp sql.NullInt64
	var updated int64
	err := l.db.QueryRow(
		`SELECT attempt_id, job_id, command, call_hash, grant_revision, prepared_nonce, permit_id,
		        execution_phase, external_ref, receipt_json, receipt_digest, acked, timeout_sec,
		        arguments_json, cancel_requested, elevation_reason, elevation_detail, elevation_expires_at, updated_at
		 FROM attempt_journal WHERE attempt_id = ?`,
		attemptID,
	).Scan(
		&rec.AttemptID, &rec.JobID, &rec.Command, &rec.CallHash, &rec.GrantRevision, &rec.PreparedNonce, &rec.PermitID,
		&rec.ExecutionPhase, &rec.ExternalRef, &rec.ReceiptJSON, &rec.ReceiptDigest, &acked, &rec.TimeoutSec,
		&rec.ArgumentsJSON, &cancel, &rec.ElevationReason, &rec.ElevationDetail, &exp, &updated,
	)
	if err != nil {
		return nil, err
	}
	rec.Acked = acked != 0
	rec.CancelRequested = cancel != 0
	if exp.Valid {
		t := time.Unix(exp.Int64, 0).UTC()
		rec.ElevationExpiresAt = &t
	}
	rec.UpdatedAt = time.Unix(updated, 0).UTC()
	return &rec, nil
}

func (l *Ledger) ListAttemptsForReconcile() ([]protocol.ReconcileAttemptSummary, error) {
	rows, err := l.db.Query(
		`SELECT job_id, attempt_id, execution_phase, receipt_digest, external_ref
		 FROM attempt_journal WHERE acked = 0 ORDER BY updated_at ASC LIMIT 200`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.ReconcileAttemptSummary
	for rows.Next() {
		var item protocol.ReconcileAttemptSummary
		if err := rows.Scan(&item.JobID, &item.AttemptID, &item.ExecutionPhase, &item.ReceiptDigest, &item.ExternalRef); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (l *Ledger) ListRecentAttempts(limit int) ([]AttemptRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := l.db.Query(
		`SELECT attempt_id, job_id, command, call_hash, grant_revision, prepared_nonce, permit_id,
		        execution_phase, external_ref, receipt_json, receipt_digest, acked, timeout_sec,
		        arguments_json, cancel_requested, elevation_reason, elevation_detail, elevation_expires_at, updated_at
		 FROM attempt_journal ORDER BY updated_at DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttemptRecord
	for rows.Next() {
		var rec AttemptRecord
		var acked, cancel int
		var exp sql.NullInt64
		var updated int64
		if err := rows.Scan(
			&rec.AttemptID, &rec.JobID, &rec.Command, &rec.CallHash, &rec.GrantRevision, &rec.PreparedNonce, &rec.PermitID,
			&rec.ExecutionPhase, &rec.ExternalRef, &rec.ReceiptJSON, &rec.ReceiptDigest, &acked, &rec.TimeoutSec,
			&rec.ArgumentsJSON, &cancel, &rec.ElevationReason, &rec.ElevationDetail, &exp, &updated,
		); err != nil {
			return nil, err
		}
		rec.Acked = acked != 0
		rec.CancelRequested = cancel != 0
		if exp.Valid {
			t := time.Unix(exp.Int64, 0).UTC()
			rec.ElevationExpiresAt = &t
		}
		rec.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (l *Ledger) CommitStarting(attemptID, permitID string) (bool, error) {
	res, err := l.db.Exec(
		`UPDATE attempt_journal SET execution_phase = ?, permit_id = ?, updated_at = ?
		 WHERE attempt_id = ? AND execution_phase = ? AND cancel_requested = 0`,
		protocol.PhaseStarting, permitID, time.Now().UTC().Unix(), attemptID, protocol.PhasePrepared,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (l *Ledger) QueueReceipt(receipt protocol.JobReceiptPayload) error {
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Unix()
	if _, err := tx.Exec(
		`UPDATE attempt_journal SET execution_phase = ?, receipt_json = ?, receipt_digest = ?, updated_at = ? WHERE attempt_id = ?`,
		receipt.Outcome, string(raw), receipt.ReceiptDigest, now, receipt.AttemptID,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO receipt_outbox (attempt_id, payload_json, acked, updated_at) VALUES (?, ?, 0, ?)
		 ON CONFLICT(attempt_id) DO NOTHING`,
		receipt.AttemptID, string(raw), now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *Ledger) PendingReceipts() ([]protocol.JobReceiptPayload, error) {
	rows, err := l.db.Query(`SELECT payload_json FROM receipt_outbox WHERE acked = 0 ORDER BY updated_at ASC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.JobReceiptPayload
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var r protocol.JobReceiptPayload
		if json.Unmarshal([]byte(raw), &r) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (l *Ledger) MarkReceiptAcked(attemptID string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Unix()
	_, _ = tx.Exec(`UPDATE receipt_outbox SET acked = 1, updated_at = ? WHERE attempt_id = ?`, now, attemptID)
	_, _ = tx.Exec(`UPDATE attempt_journal SET acked = 1, updated_at = ? WHERE attempt_id = ?`, now, attemptID)
	return tx.Commit()
}
