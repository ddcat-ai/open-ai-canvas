package hostupdate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// erroringRunner 让指定命令失败，其余命令成功；用于观察失败分支的落库结果。
type erroringRunner struct {
	failOn string
	calls  [][]string
}

func (r *erroringRunner) Run(_ context.Context, name string, args, _ []string, _, _ io.Writer) error {
	r.calls = append(r.calls, append([]string{name}, args...))
	if r.failOn != "" && name == r.failOn {
		return errors.New("fixture failure")
	}
	return nil
}

// silentRunner 不向备份条目写入任何字节，用来构造校验失败的 ZIP 备份。
type silentRunner struct{}

func (silentRunner) Run(context.Context, string, []string, []string, io.Writer, io.Writer) error {
	return nil
}

func newStatefulManager(t *testing.T) *Manager {
	t.Helper()
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	installDir := filepath.Join(root, "install")
	for _, directory := range []string{stateDir, installDir} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &Manager{
		config: Config{InstallDir: installDir, StateDir: stateDir, BackupDir: filepath.Join(root, "backups"), ComposeFile: "compose.yml", EnvFile: ".env", ServiceName: "open-ai-canvas-updater", BinaryPath: filepath.Join(root, "bin", "host-updater")},
		runner: &erroringRunner{},
	}
}

// go-ops-02-002：人工介入阶段是回滚失败后唯一留下的提示，版本检查不能把它覆盖掉。
func TestCheckPreservesManualInterventionPhase(t *testing.T) {
	manager := newStatefulManager(t)
	requests := 0
	manager.httpClient = &http.Client{Transport: sourceTransport(func(*http.Request) (*http.Response, error) {
		requests++
		return sourceResponse(http.StatusOK, `[{"tag_name":"v9.9.9"}]`), nil
	})}
	manager.state = persistedState{
		Operation: Operation{Phase: PhaseManualIntervention, Error: "回滚失败，需要人工处理", Logs: []LogEntry{{Message: "manual"}}},
	}
	status, err := manager.Check(context.Background())
	if !errors.Is(err, ErrManualIntervention) {
		t.Fatalf("Check error = %v, want ErrManualIntervention", err)
	}
	if status.Operation.Phase != PhaseManualIntervention || status.Operation.Error != "回滚失败，需要人工处理" {
		t.Fatalf("manual intervention state was overwritten: %+v", status.Operation)
	}
	if requests != 0 {
		t.Fatalf("Check still queried GitHub during manual intervention: %d", requests)
	}
}

// go-ops-02-005：已安排自重启时，新的操作会被 systemd 重启打断，必须按忙碌拒绝。
func TestRestartPendingBlocksNewOperations(t *testing.T) {
	manager := newStatefulManager(t)
	manager.state = persistedState{Operation: Operation{Phase: PhaseIdle, Logs: []LogEntry{}}}
	manager.restartPending = true
	if _, err := manager.Check(context.Background()); !errors.Is(err, ErrBusy) {
		t.Fatalf("Check error = %v, want ErrBusy", err)
	}
	if _, err := manager.StartUpdate("v9.9.9"); !errors.Is(err, ErrBusy) {
		t.Fatalf("StartUpdate error = %v, want ErrBusy", err)
	}
	if _, err := manager.TestSources(); !errors.Is(err, ErrBusy) {
		t.Fatalf("TestSources error = %v, want ErrBusy", err)
	}
}

// go-ops-02-003 / go-ops-02-004：自重启失败要落到人工介入，并还原替换前的二进制。
func TestRestartSelfFailureRestoresPreviousBinaryAndMarksManualIntervention(t *testing.T) {
	manager := newStatefulManager(t)
	binDir := filepath.Dir(manager.config.BinaryPath)
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manager.config.BinaryPath, []byte("old updater binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	previous, err := manager.snapshotUpdaterBinary()
	if err != nil {
		t.Fatalf("snapshotUpdaterBinary: %v", err)
	}
	if previous == "" {
		t.Fatal("previous binary was not kept")
	}
	kept, err := os.ReadFile(previous)
	if err != nil || string(kept) != "old updater binary" {
		t.Fatalf("kept copy = %q, %v", kept, err)
	}
	// 模拟自更新已覆盖磁盘文件。
	if err := os.WriteFile(manager.config.BinaryPath, []byte("new updater binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	manager.runner = &erroringRunner{failOn: "systemd-run"}
	manager.state = persistedState{Operation: Operation{Phase: PhaseSucceeded, Logs: []LogEntry{{Message: "updated"}}}}
	manager.restartPending = true
	manager.restartUpdaterAfterSelfUpdate(previous)

	current, err := os.ReadFile(manager.config.BinaryPath)
	if err != nil || string(current) != "old updater binary" {
		t.Fatalf("binary was not restored after restart failure: %q, %v", current, err)
	}
	operation := manager.state.Operation
	if operation.Phase != PhaseManualIntervention || !strings.Contains(operation.Error, "重启失败") || operation.FinishedAt == nil {
		t.Fatalf("restart failure was not surfaced: %+v", operation)
	}
	if manager.restartPending {
		t.Fatal("restartPending still set after failed restart")
	}
	if err := manager.loadState(); err != nil || manager.state.Operation.Phase != PhaseManualIntervention {
		t.Fatalf("restart failure was not persisted: %v", err)
	}
}

// 自重启必须把重启排给 systemd，否则 systemctl 的失败原因随被停掉的进程一起丢失。
func TestRestartSelfSchedulesViaSystemdRun(t *testing.T) {
	manager := newStatefulManager(t)
	runner := &erroringRunner{failOn: "systemd-run"}
	manager.runner = runner
	if err := manager.restartSelf(); err == nil {
		t.Fatal("restartSelf hid a scheduling failure")
	}
	if len(runner.calls) != 1 || runner.calls[0][1] != "--on-active=1s" {
		t.Fatalf("restart was not scheduled through systemd-run: %v", runner.calls)
	}
	if !slices.Contains(runner.calls[0], manager.config.ServiceName) {
		t.Fatalf("restart did not target the service: %v", runner.calls[0])
	}
}

// go-ops-02-006：非法健康检查地址必须返回错误，不能让 Do(nil) 在后台 panic。
func TestCheckHealthOnceReturnsErrorForInvalidURL(t *testing.T) {
	manager := newStatefulManager(t)
	manager.httpClient = &http.Client{}
	err := manager.checkHealthOnce("http://127.0.0.1:%zz/api/health/ready", "v1.0.0")
	if err == nil || !strings.Contains(err.Error(), "构造健康检查请求") {
		t.Fatalf("checkHealthOnce error = %v", err)
	}
}

// go-ops-02-007：回滚记录写不进 state.json 时，更新必须停在迁移之前。
func TestRecordBackupForRollbackRejectsUnwritableState(t *testing.T) {
	manager := newStatefulManager(t)
	manager.state = persistedState{Operation: Operation{Phase: PhaseBackingUp, Logs: []LogEntry{}}}
	if err := os.Chmod(manager.config.StateDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(manager.config.StateDir, 0o700) })
	backup := Backup{ID: "backup-1", Path: filepath.Join(manager.config.BackupDir, "backup-1.zip"), Checksum: "sha256:00", Version: "v1.0.0"}
	if err := manager.recordBackupForRollback(backup, "v1.0.0"); err == nil {
		t.Fatal("unpersisted backup record was accepted")
	}
	if manager.state.LastBackup != nil || manager.state.RollbackVersion != "" {
		t.Fatalf("in-memory rollback record kept after failed save: %+v", manager.state)
	}
}

// go-ops-02-008：dump 不可读时不能先删库。
func TestRestoreDatabaseDoesNotDropWhenDumpIsUnreadable(t *testing.T) {
	manager, backup, _ := rollbackFixture(t)
	rewriteRollbackBackupDump(t, &backup, []byte("definitely not a pg_dump archive"))
	manager.runRollback(backup.Version, backup, true)
	for _, call := range rollbackCalls(t) {
		if slices.Contains(call.Args, "dropdb") {
			t.Fatalf("database was dropped before the dump was validated: %v", call.Args)
		}
	}
	if manager.state.Operation.Phase != PhaseManualIntervention || !strings.Contains(manager.state.Operation.RollbackError, "不可读") {
		t.Fatalf("unreadable dump was not surfaced: %+v", manager.state.Operation)
	}
}

// go-ops-02-009：校验失败的最终 ZIP 不能留在备份目录里。
func TestCreateBackupRemovesUnverifiedArchive(t *testing.T) {
	manager := newStatefulManager(t)
	if err := os.MkdirAll(manager.config.BackupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	envPath := filepath.Join(manager.config.InstallDir, ".env")
	if err := os.WriteFile(envPath, []byte("POSTGRES_USER=canvas\nPOSTGRES_DB=canvas\nCANVAS_IMAGE_TAG=1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager.runner = silentRunner{}
	if _, err := manager.createBackup("v1.0.0"); err == nil {
		t.Fatal("empty archive passed verification")
	}
	entries, err := os.ReadDir(manager.config.BackupDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".zip") || strings.HasSuffix(entry.Name(), ".partial") {
			t.Fatalf("unverified backup left behind: %s", entry.Name())
		}
	}
}

func rewriteRollbackBackupDump(t *testing.T, backup *Backup, dump []byte) {
	t.Helper()
	if err := os.Remove(backup.Path); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(backup.Path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, data := range map[string][]byte{
		"metadata.json":    []byte(`{"format":1,"version":"v1.0.0"}`),
		"database.dump":    dump,
		"backend-data.tar": []byte("data"),
	} {
		if err := writeZipBytes(archive, name, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(backup.Path)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	backup.Checksum = "sha256:" + hex.EncodeToString(digest[:])
	backup.Size = int64(len(data))
	backup.CreatedAt = time.Now().UTC()
}
