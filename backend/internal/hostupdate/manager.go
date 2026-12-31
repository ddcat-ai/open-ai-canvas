package hostupdate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxReleaseResponseBytes = 4 << 20

type Config struct {
	Repository   string
	InstallDir   string
	ComposeFile  string
	EnvFile      string
	StateDir     string
	BackupDir    string
	HealthURL    string
	GitHubToken  string
	StableWindow time.Duration
	StepTimeout  time.Duration
	BinaryPath   string
	ServiceName  string
	SelfUpdate   bool
}

type commandRunner interface {
	Run(context.Context, string, []string, []string, io.Writer, io.Writer) error
}

type execRunner struct{ dir string }

func (r execRunner) Run(ctx context.Context, name string, args, environment []string, stdout, stderr io.Writer) error {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = r.dir
	command.Env = append(os.Environ(), environment...)
	command.Stdout = stdout
	command.Stderr = stderr
	return command.Run()
}

type persistedState struct {
	Sources         Sources      `json:"sources"`
	SourceProbe     *SourceProbe `json:"sourceProbe,omitempty"`
	LatestRelease   *Release     `json:"latestRelease,omitempty"`
	LastBackup      *Backup      `json:"lastBackup,omitempty"`
	RollbackVersion string       `json:"rollbackVersion,omitempty"`
	Operation       Operation    `json:"operation"`
}

type Manager struct {
	mu         sync.Mutex
	config     Config
	runner     commandRunner
	httpClient *http.Client
	state      persistedState
	// restartPending 表示已安排 Host Updater 自重启但进程仍在运行：此时新的操作会被
	// systemd 的重启打断，必须按忙碌处理。
	restartPending bool
}

func NewManager(config Config) (*Manager, error) {
	config.Repository = strings.TrimSpace(config.Repository)
	if config.Repository == "" {
		config.Repository = "ddcat-ai/open-ai-canvas"
	}
	if config.InstallDir == "" {
		config.InstallDir = "/opt/open-ai-canvas"
	}
	if config.ComposeFile == "" {
		config.ComposeFile = "docker-compose.deploy.yml"
	}
	if config.EnvFile == "" {
		config.EnvFile = ".env"
	}
	if config.StateDir == "" {
		config.StateDir = "/var/lib/open-ai-canvas-updater"
	}
	if config.BackupDir == "" {
		config.BackupDir = filepath.Join(config.InstallDir, "backups")
	}
	if config.StableWindow <= 0 {
		config.StableWindow = 30 * time.Second
	}
	if config.StepTimeout <= 0 {
		config.StepTimeout = 20 * time.Minute
	}
	if err := os.MkdirAll(config.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建更新器状态目录：%w", err)
	}
	if err := os.MkdirAll(config.BackupDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建备份目录：%w", err)
	}
	manager := &Manager{
		config:     config,
		runner:     execRunner{dir: config.InstallDir},
		httpClient: &http.Client{Timeout: 30 * time.Second},
		state:      persistedState{Operation: Operation{Phase: PhaseIdle, Logs: []LogEntry{}}},
	}
	if err := manager.loadState(); err != nil {
		return nil, err
	}
	if manager.state.Sources == (Sources{}) {
		manager.state.Sources = Sources{GitHubSource: "direct", ImageSource: "ghcr"}
	}
	if err := manager.state.Sources.Validate(); err != nil {
		return nil, fmt.Errorf("读取更新来源配置：%w", err)
	}
	if probe := manager.state.SourceProbe; probe != nil && probe.Status == "running" {
		now := time.Now().UTC()
		probe.Status, probe.FinishedAt = "failed", &now
		for i := range probe.Checks {
			if probe.Checks[i].Status == "pending" {
				probe.Checks[i].Status, probe.Checks[i].Detail = "failed", "更新器已重启，请重新检测"
			}
		}
		if err := manager.saveStateLocked(); err != nil {
			return nil, err
		}
	}
	if manager.state.Operation.Phase == PhaseChecking {
		manager.state.Operation.Phase = PhaseIdle
		manager.state.LatestRelease = nil
		manager.appendLogLocked(PhaseIdle, "更新器已重启，请重新检查版本")
		_ = manager.saveStateLocked()
	} else if manager.state.Operation.Phase.Active() {
		manager.state.Operation.Phase = PhaseManualIntervention
		manager.state.Operation.Error = "更新器进程在操作期间退出，请检查容器与数据库状态后手动处理"
		manager.appendLogLocked(PhaseManualIntervention, manager.state.Operation.Error)
		_ = manager.saveStateLocked()
	}
	return manager, nil
}

func (m *Manager) Snapshot() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *Manager) Check(ctx context.Context) (Status, error) {
	m.mu.Lock()
	// manual_intervention 是回滚失败或自更新失败留下的唯一提示，版本检查不能把它
	// 覆盖成 checking/ready/no_update。
	if m.state.Operation.Phase == PhaseManualIntervention {
		status := m.snapshotLocked()
		m.mu.Unlock()
		return status, ErrManualIntervention
	}
	if m.busyLocked() {
		status := m.snapshotLocked()
		m.mu.Unlock()
		return status, ErrBusy
	}
	sources := m.state.Sources
	previous := m.state
	m.state.Operation.Phase = PhaseChecking
	m.state.Operation.Error = ""
	m.state.LatestRelease = nil
	m.appendLogLocked(PhaseChecking, "正在读取 GitHub Release："+sources.description())
	if err := m.saveStateLocked(); err != nil {
		m.state = previous
		status := m.snapshotLocked()
		m.mu.Unlock()
		return status, fmt.Errorf("保存版本检查任务：%w", err)
	}
	m.mu.Unlock()

	release, err := m.latestRelease(ctx, sources)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.state.Operation.Phase = PhaseFailed
		m.state.Operation.Error = err.Error()
		m.appendLogLocked(PhaseFailed, "检查更新失败")
		_ = m.saveStateLocked()
		return m.snapshotLocked(), err
	}
	m.state.LatestRelease = release
	current, currentErr := m.currentVersion()
	if currentErr != nil {
		m.state.Operation.Phase = PhaseFailed
		m.state.Operation.Error = currentErr.Error()
		_ = m.saveStateLocked()
		return m.snapshotLocked(), currentErr
	}
	if CompareVersions(current, release.Version) < 0 {
		m.state.Operation.Phase = PhaseReady
		if IsReleaseVersion(current) {
			m.appendLogLocked(PhaseReady, fmt.Sprintf("发现新版本 %s", release.Version))
		} else {
			m.appendLogLocked(PhaseReady, fmt.Sprintf("当前部署为 %s，可更新到正式版 %s", current, release.Version))
		}
	} else {
		m.state.Operation.Phase = PhaseNoUpdate
		m.appendLogLocked(PhaseNoUpdate, "当前已是最新版本")
	}
	_ = m.saveStateLocked()
	return m.snapshotLocked(), nil
}

func (m *Manager) StartUpdate(targetVersion string) (Status, error) {
	targetVersion = strings.TrimSpace(targetVersion)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busyLocked() {
		return m.snapshotLocked(), ErrBusy
	}
	if m.state.LatestRelease == nil || m.state.LatestRelease.Version != targetVersion {
		return m.snapshotLocked(), errors.New("目标版本与最近一次检查结果不一致，请重新检查更新")
	}
	current, err := m.currentVersion()
	if err != nil {
		return m.snapshotLocked(), err
	}
	if CompareVersions(current, targetVersion) >= 0 {
		return m.snapshotLocked(), errors.New("目标版本必须高于当前版本")
	}
	now := time.Now().UTC()
	sources := m.state.Sources
	previous := m.state.Operation
	m.state.Operation = Operation{
		Sources:       &sources,
		ID:            randomID(),
		Phase:         PhasePreflight,
		FromVersion:   current,
		TargetVersion: targetVersion,
		StartedAt:     &now,
		Logs:          []LogEntry{{At: now, Phase: PhasePreflight, Message: "开始更新前检查，来源：" + sources.description()}},
	}
	if err := m.saveStateLocked(); err != nil {
		m.state.Operation = previous
		return m.snapshotLocked(), fmt.Errorf("保存更新任务：%w", err)
	}
	go m.runUpdate(current, targetVersion, sources)
	return m.snapshotLocked(), nil
}

func (m *Manager) StartRollback(reason string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busyLocked() {
		return m.snapshotLocked(), ErrBusy
	}
	if m.state.RollbackVersion == "" || m.state.LastBackup == nil {
		return m.snapshotLocked(), errors.New("没有可用的回退版本或已校验备份")
	}
	current, err := m.currentVersion()
	if err != nil {
		return m.snapshotLocked(), err
	}
	now := time.Now().UTC()
	target := m.state.RollbackVersion
	m.state.Operation = Operation{
		ID:            randomID(),
		Phase:         PhaseRollingBack,
		FromVersion:   current,
		TargetVersion: target,
		StartedAt:     &now,
		Logs:          []LogEntry{{At: now, Phase: PhaseRollingBack, Message: "管理员发起人工回退：" + strings.TrimSpace(reason)}},
	}
	_ = m.saveStateLocked()
	backup := *m.state.LastBackup
	go m.runRollback(target, backup, false)
	return m.snapshotLocked(), nil
}

func (m *Manager) runUpdate(fromVersion, targetVersion string, sources Sources) {
	nextCompose, err := m.prepareTargetCompose(targetVersion, sources)
	if err != nil {
		m.failWithoutRollback(PhaseFailed, err)
		return
	}
	defer os.Remove(nextCompose)
	if err := m.preflight(nextCompose, targetVersion, sources); err != nil {
		m.failWithoutRollback(PhaseFailed, err)
		return
	}
	updaterBinary, err := m.prepareUpdaterBinary(targetVersion, sources)
	if err != nil {
		m.failWithoutRollback(PhaseFailed, err)
		return
	}
	if updaterBinary != "" {
		defer os.Remove(updaterBinary)
	}

	m.setPhase(PhasePulling, "拉取目标版本镜像："+sources.description())
	targetImages := sources.images(m.config.Repository, targetVersion)
	if err := m.composeWithImages(nextCompose, targetVersion, targetImages, m.config.StepTimeout, nil, "pull", "backend", "web", "yingce-agent"); err != nil {
		m.failWithoutRollback(PhaseFailed, err)
		return
	}
	targetImages, err = m.verifyImages(targetImages)
	if err != nil {
		m.failWithoutRollback(PhaseFailed, err)
		return
	}

	m.setPhase(PhaseDraining, "停止 Web、Backend 与 Agent，等待后台任务优雅退出")
	if err := m.compose(m.composePath(), fromVersion, m.config.StepTimeout, nil, "stop", "web", "backend", "yingce-agent"); err != nil {
		m.failBeforeMigration(err, fromVersion)
		return
	}

	// 最终备份必须包含旧服务退出前的全部写入；镜像下载不占用停服窗口。
	m.setPhase(PhaseBackingUp, "创建停服后的 PostgreSQL 与数据目录 ZIP 备份")
	backup, err := m.createBackup(fromVersion)
	if err != nil {
		m.failBeforeMigration(err, fromVersion)
		return
	}
	if err := replaceFile(m.composePath(), m.previousComposePath(), 0o600); err != nil {
		m.failBeforeMigration(fmt.Errorf("保存旧 Compose 配置：%w", err), fromVersion)
		return
	}
	if err := replaceFile(m.envPath(), m.previousEnvPath(), 0o600); err != nil {
		m.failBeforeMigration(fmt.Errorf("保存旧部署环境：%w", err), fromVersion)
		return
	}
	if err := m.recordBackupForRollback(backup, fromVersion); err != nil {
		// 备份本身已经校验通过，但回滚记录写不进 state.json 时更新器重启后找不到它，
		// 迁移一旦失败就无法自动回退，所以这里停下来恢复旧服务。
		m.failBeforeMigration(fmt.Errorf("保存回滚备份记录：%w", err), fromVersion)
		return
	}

	m.setPhase(PhaseMigrating, "执行目标版本数据库迁移")
	if err := m.composeWithImages(nextCompose, targetVersion, targetImages, m.config.StepTimeout, nil, "run", "--rm", "migrate"); err != nil {
		m.failWithRollback(err, fromVersion, backup)
		return
	}

	m.setPhase(PhaseSwitching, "切换 Compose 配置与镜像版本")
	if err := setDeploymentImages(m.envPath(), targetVersion, targetImages); err != nil {
		m.failWithRollback(err, fromVersion, backup)
		return
	}
	if err := replaceFile(nextCompose, m.composePath(), 0o600); err != nil {
		_ = setEnvValue(m.envPath(), "CANVAS_IMAGE_TAG", strings.TrimPrefix(fromVersion, "v"))
		m.failWithRollback(err, fromVersion, backup)
		return
	}
	if err := m.composeWithImages(m.composePath(), targetVersion, targetImages, m.config.StepTimeout, nil, "up", "-d", "--remove-orphans", "--wait", "--wait-timeout", "600"); err != nil {
		m.failWithRollback(err, fromVersion, backup)
		return
	}

	m.setPhase(PhaseVerifying, "验证健康状态、运行版本和稳定窗口")
	if err := m.verifyHealthy(targetVersion); err != nil {
		m.failWithRollback(err, fromVersion, backup)
		return
	}
	if updaterBinary != "" {
		previousBinary, snapshotErr := m.snapshotUpdaterBinary()
		if snapshotErr != nil {
			// 没有旧二进制副本就无法在新版本启动失败时回退更新器，宁可不替换。
			m.enterManualIntervention("应用已更新，但未能保留旧 Host Updater 副本，已跳过更新器自更新：" + safeOperationError(snapshotErr))
			return
		}
		if err := replaceFile(updaterBinary, m.config.BinaryPath, 0o755); err != nil {
			m.enterManualIntervention("应用已更新，但 Host Updater 自更新失败：" + safeOperationError(err))
			return
		}
		m.mu.Lock()
		now := time.Now().UTC()
		m.state.Operation.Phase = PhaseSucceeded
		m.state.Operation.FinishedAt = &now
		m.state.Operation.Error = ""
		m.appendLogLocked(PhaseSucceeded, fmt.Sprintf("已成功更新到 %s", targetVersion))
		m.appendLogLocked(PhaseSucceeded, "Host Updater 二进制已同步到目标 Release")
		m.restartPending = m.config.ServiceName != ""
		saveErr := m.saveStateLocked()
		m.mu.Unlock()
		if saveErr != nil {
			slog.Error("保存更新成功状态失败", "phase", PhaseSucceeded, "error", saveErr)
		}
		if m.config.ServiceName != "" {
			go m.restartUpdaterAfterSelfUpdate(previousBinary)
		}
		return
	}
	m.mu.Lock()
	now := time.Now().UTC()
	m.state.Operation.Phase = PhaseSucceeded
	m.state.Operation.FinishedAt = &now
	m.state.Operation.Error = ""
	m.appendLogLocked(PhaseSucceeded, fmt.Sprintf("已成功更新到 %s", targetVersion))
	m.saveStateLockedOrLog("update_succeeded")
	m.mu.Unlock()
}

// enterManualIntervention 把已替换应用的更新器问题落成人工介入状态，保留既有错误信息。
func (m *Manager) enterManualIntervention(message string) {
	m.mu.Lock()
	now := time.Now().UTC()
	m.state.Operation.Phase = PhaseManualIntervention
	m.state.Operation.FinishedAt = &now
	m.state.Operation.Error = message
	m.appendLogLocked(PhaseManualIntervention, "应用版本已切换，更新器二进制需要人工处理")
	m.saveStateLockedOrLog("manual_intervention")
	m.mu.Unlock()
}

// saveStateLockedOrLog 在关键阶段持久化状态并暴露写入失败；静默丢弃会让磁盘或权限
// 问题伪装成正常进度，重启后运维看不到真实阶段。
func (m *Manager) saveStateLockedOrLog(context string) {
	if err := m.saveStateLocked(); err != nil {
		slog.Error("保存更新器状态失败", "context", context, "error", err)
	}
}

// recordBackupForRollback 记录本次备份与回退版本；写失败时回滚内存状态并返回错误，
// 让调用方在迁移前停下。
func (m *Manager) recordBackupForRollback(backup Backup, fromVersion string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	previousBackup, previousRollbackVersion := m.state.LastBackup, m.state.RollbackVersion
	m.state.LastBackup = &backup
	m.state.RollbackVersion = fromVersion
	if err := m.saveStateLocked(); err != nil {
		m.state.LastBackup, m.state.RollbackVersion = previousBackup, previousRollbackVersion
		return err
	}
	return nil
}

func (m *Manager) failWithoutRollback(phase Phase, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	m.state.Operation.Phase = phase
	m.state.Operation.Error = safeOperationError(err)
	m.state.Operation.FinishedAt = &now
	m.appendLogLocked(phase, "更新已中止，尚未修改运行版本")
	m.saveStateLockedOrLog(string(phase))
}

// 迁移前只有容器被停止，恢复旧容器即可，不能恢复更早的数据库快照。
func (m *Manager) failBeforeMigration(cause error, version string) {
	err := m.compose(m.composePath(), version, m.config.StepTimeout, nil, "start", "backend", "yingce-agent", "web")
	if err == nil {
		err = m.verifyHealthy(version)
	}
	if err != nil {
		m.failWithoutRollback(PhaseManualIntervention, errors.Join(cause, fmt.Errorf("恢复旧服务：%w", err)))
		return
	}
	m.failWithoutRollback(PhaseFailed, cause)
}

func (m *Manager) failWithRollback(cause error, targetVersion string, backup Backup) {
	m.mu.Lock()
	m.state.Operation.Error = safeOperationError(cause)
	m.state.Operation.AutomaticRollback = true
	m.state.Operation.Phase = PhaseRollingBack
	m.appendLogLocked(PhaseRollingBack, "更新失败，正在自动恢复旧版本和数据库备份")
	m.saveStateLockedOrLog("fail_with_rollback")
	m.mu.Unlock()
	m.runRollback(targetVersion, backup, true)
}

func (m *Manager) runRollback(targetVersion string, backup Backup, automatic bool) {
	rollbackErr := m.restorePreviousVersion(targetVersion, backup)
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	m.state.Operation.FinishedAt = &now
	m.state.Operation.AutomaticRollback = automatic
	if rollbackErr != nil {
		m.state.Operation.Phase = PhaseManualIntervention
		m.state.Operation.RollbackError = safeOperationError(rollbackErr)
		m.appendLogLocked(PhaseManualIntervention, "自动回退未能完成，需要人工介入")
	} else {
		m.state.Operation.Phase = PhaseRolledBack
		m.state.Operation.RollbackError = ""
		m.appendLogLocked(PhaseRolledBack, fmt.Sprintf("已恢复到 %s", targetVersion))
	}
	m.saveStateLockedOrLog("rollback")
}

func (m *Manager) restorePreviousVersion(targetVersion string, backup Backup) error {
	// 只有前置恢复全部成功，才允许旧服务接触恢复后的数据库。
	if err := m.compose(m.composePath(), targetVersion, 5*time.Minute, nil, "stop", "web", "backend", "yingce-agent"); err != nil {
		return fmt.Errorf("停止待回退服务：%w", err)
	}
	if err := replaceFile(m.previousComposePath(), m.composePath(), 0o600); err != nil {
		return fmt.Errorf("恢复旧 Compose 配置：%w", err)
	}
	if err := replaceFile(m.previousEnvPath(), m.envPath(), 0o600); err != nil {
		return fmt.Errorf("恢复旧部署环境：%w", err)
	}
	if err := m.compose(m.composePath(), targetVersion, 2*time.Minute, nil, "config", "--quiet"); err != nil {
		return fmt.Errorf("校验旧 Compose 配置：%w", err)
	}
	if err := m.restoreDatabase(backup); err != nil {
		return err
	}
	if err := m.compose(m.composePath(), targetVersion, m.config.StepTimeout, nil, "up", "-d", "--pull", "never", "--remove-orphans", "--wait", "--wait-timeout", "600"); err != nil {
		return err
	}
	return m.verifyHealthy(targetVersion)
}

func (m *Manager) snapshotLocked() Status {
	current, err := m.currentVersion()
	checks := m.checks(current, err)
	status := Status{
		Sources:         cloneSources(&m.state.Sources),
		SourceProbe:     cloneSourceProbe(m.state.SourceProbe),
		Supported:       true,
		Connected:       true,
		Repository:      m.config.Repository,
		Deployment:      "docker-compose-host-updater",
		CurrentVersion:  current,
		LatestRelease:   cloneRelease(m.state.LatestRelease),
		Checks:          checks,
		LastBackup:      cloneBackup(m.state.LastBackup),
		RollbackVersion: m.state.RollbackVersion,
		Operation:       cloneOperation(m.state.Operation),
	}
	if status.LatestRelease != nil && err == nil {
		status.UpdateAvailable = CompareVersions(current, status.LatestRelease.Version) < 0
	}
	return status
}

func (m *Manager) checks(current string, currentErr error) []Check {
	items := []Check{
		{Key: "updater", Label: "Host Updater", Status: "passed", Detail: runtime.GOOS + "/" + runtime.GOARCH, Blocking: true},
		{Key: "version", Label: "当前版本", Status: "passed", Detail: current, Blocking: true},
		{Key: "backup", Label: "数据库备份 ZIP", Status: "pending", Detail: "开始更新后自动创建并校验", Blocking: true},
		{Key: "images", Label: "目标镜像", Status: "pending", Detail: "拉取后校验仓库摘要", Blocking: true},
		{Key: "migration", Label: "数据库迁移", Status: "pending", Detail: "在旧服务完全停止后执行", Blocking: true},
	}
	if currentErr != nil {
		items[1].Status = "failed"
		items[1].Detail = currentErr.Error()
	} else if current != "" && !IsReleaseVersion(current) {
		items[1].Detail = current + " · 非正式镜像标签，可切换到正式 Release"
	}
	if m.state.LastBackup != nil {
		items[2].Status = "passed"
		items[2].Detail = m.state.LastBackup.ID + " · " + m.state.LastBackup.Checksum
	}
	return items
}

func (m *Manager) setPhase(phase Phase, message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.Operation.Phase = phase
	m.appendLogLocked(phase, message)
	m.saveStateLockedOrLog(string(phase))
}

func (m *Manager) appendLogLocked(phase Phase, message string) {
	m.state.Operation.Logs = append(m.state.Operation.Logs, LogEntry{At: time.Now().UTC(), Phase: phase, Message: message})
	if len(m.state.Operation.Logs) > 200 {
		m.state.Operation.Logs = append([]LogEntry(nil), m.state.Operation.Logs[len(m.state.Operation.Logs)-200:]...)
	}
}

func (m *Manager) loadState() error {
	data, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取更新器状态：%w", err)
	}
	if err := json.Unmarshal(data, &m.state); err != nil {
		return fmt.Errorf("解析更新器状态：%w", err)
	}
	if m.state.Operation.Phase == "" {
		m.state.Operation.Phase = PhaseIdle
	}
	return nil
}

func (m *Manager) saveStateLocked() error {
	data, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(m.config.StateDir, ".state-*.json")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, m.statePath())
}

func (m *Manager) statePath() string { return filepath.Join(m.config.StateDir, "state.json") }
func (m *Manager) composePath() string {
	return filepath.Join(m.config.InstallDir, m.config.ComposeFile)
}
func (m *Manager) envPath() string { return filepath.Join(m.config.InstallDir, m.config.EnvFile) }
func (m *Manager) previousComposePath() string {
	return filepath.Join(m.config.StateDir, "previous-compose.yml")
}
func (m *Manager) previousEnvPath() string {
	return filepath.Join(m.config.StateDir, "previous.env")
}

func randomID() string {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buffer)
}

func safeOperationError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if len(message) > 1200 {
		message = message[:1200]
	}
	return message
}

func cloneRelease(value *Release) *Release {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneBackup(value *Backup) *Backup {
	if value == nil {
		return nil
	}
	cloned := *value
	cloned.Path = ""
	return &cloned
}

func cloneOperation(value Operation) Operation {
	value.Sources = cloneSources(value.Sources)
	value.Logs = append([]LogEntry(nil), value.Logs...)
	return value
}

func cloneSources(value *Sources) *Sources {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneSourceProbe(value *SourceProbe) *SourceProbe {
	if value == nil {
		return nil
	}
	cloned := *value
	cloned.Checks = append([]Check(nil), value.Checks...)
	return &cloned
}
