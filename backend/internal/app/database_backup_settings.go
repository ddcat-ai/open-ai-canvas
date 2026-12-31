package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/gofrs/flock"
	"gorm.io/gorm"
	"yingce/backend/internal/backup"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const databaseBackupSettingKey = "database_backup"
const databaseBackupExportedKey = "database_backup_key_exported"
const databaseBackupIdentityFile = "database-backup-key.txt"
const databaseBackupMaxBytes int64 = 4 << 30

type DatabaseBackupSchedule struct {
	Kind          string `json:"kind"`
	Time          string `json:"time"`
	Weekday       int    `json:"weekday"`
	IntervalHours int    `json:"intervalHours"`
	Timezone      string `json:"timezone"`
}

type DatabaseBackupSettingRequest struct {
	Enabled         bool                   `json:"enabled"`
	Schedule        DatabaseBackupSchedule `json:"schedule"`
	Storage         BackupStorageRequest   `json:"storage"`
	LocalKeepCount  int                    `json:"localKeepCount"`
	RemoteKeepCount int                    `json:"remoteKeepCount"`
	MaxRateMiB      int                    `json:"maxRateMiB"`
	TimeoutMinutes  int                    `json:"timeoutMinutes"`
	Revision        string                 `json:"revision"`
}

type DatabaseBackupSetting struct {
	Enabled         bool                   `json:"enabled"`
	Schedule        DatabaseBackupSchedule `json:"schedule"`
	Storage         BackupStorageView      `json:"storage"`
	LocalKeepCount  int                    `json:"localKeepCount"`
	RemoteKeepCount int                    `json:"remoteKeepCount"`
	MaxRateMiB      int                    `json:"maxRateMiB"`
	TimeoutMinutes  int                    `json:"timeoutMinutes"`
	Revision        string                 `json:"revision"`
}

type databaseBackupSettings struct {
	Enabled         bool                   `json:"enabled"`
	Schedule        DatabaseBackupSchedule `json:"schedule"`
	Storage         BackupStorageConfig    `json:"storage"`
	LocalKeepCount  int                    `json:"localKeepCount"`
	RemoteKeepCount int                    `json:"remoteKeepCount"`
	MaxRateMiB      int                    `json:"maxRateMiB"`
	TimeoutMinutes  int                    `json:"timeoutMinutes"`
	Anchor          time.Time              `json:"anchor"`
	KeyFingerprint  string                 `json:"keyFingerprint"`
}

type DatabaseBackupKeyStatus struct {
	Configured  bool   `json:"configured"`
	Fingerprint string `json:"fingerprint"`
	Exported    bool   `json:"exported"`
}

type DatabaseBackupCapability struct {
	DatabaseType string `json:"databaseType"`
	Available    bool   `json:"available"`
	Message      string `json:"message"`
}

type DatabaseBackupSettingsResult struct {
	Setting    DatabaseBackupSetting    `json:"setting"`
	Capability DatabaseBackupCapability `json:"capability"`
	Key        DatabaseBackupKeyStatus  `json:"key"`
	NextRunAt  *time.Time               `json:"nextRunAt"`
}

func defaultDatabaseBackupSettings() databaseBackupSettings {
	return databaseBackupSettings{Schedule: DatabaseBackupSchedule{Kind: "daily", Time: "03:00", IntervalHours: 24, Timezone: "Asia/Shanghai"}, Storage: BackupStorageConfig{Mode: "local"}, LocalKeepCount: 3, RemoteKeepCount: 7, MaxRateMiB: 5, TimeoutMinutes: 60}
}

func databaseBackupRevision(raw string) string {
	if raw == "" {
		return "initial"
	}
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

func (s *Service) readDatabaseBackupSettings() (databaseBackupSettings, string, error) {
	record, err := s.repo.SystemSetting(databaseBackupSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return defaultDatabaseBackupSettings(), "", nil
	}
	if err != nil {
		return databaseBackupSettings{}, "", err
	}
	var value databaseBackupSettings
	if json.Unmarshal([]byte(record.ValueJSON), &value) != nil || value.Schedule.Kind == "" || value.Anchor.IsZero() {
		return value, "", NewAppError(503, "数据库备份配置无效，请联系管理员")
	}
	if err := validateDatabaseBackupSettings(value); err != nil {
		return value, "", NewAppError(503, "数据库备份配置无效，请联系管理员")
	}
	return value, record.ValueJSON, nil
}

func validateDatabaseBackupSettings(value databaseBackupSettings) error {
	if value.Storage.Mode != "local" && value.Storage.Mode != "platform" && value.Storage.Mode != "independent" {
		return BadAuthRequest("请选择有效的备份目的地")
	}
	if value.LocalKeepCount < 0 || value.LocalKeepCount > 100 || value.RemoteKeepCount < 1 || value.RemoteKeepCount > 100 {
		return BadAuthRequest("本地保留份数须为 0–100，云端保留份数须为 1–100")
	}
	if value.Storage.Mode == "local" && value.LocalKeepCount == 0 {
		return BadAuthRequest("仅本地备份至少保留 1 份")
	}
	if value.MaxRateMiB < 1 || value.MaxRateMiB > 100 || value.TimeoutMinutes < 1 || value.TimeoutMinutes > 1440 {
		return BadAuthRequest("传输上限须为 1–100 MiB/s，超时须为 1–1440 分钟")
	}
	_, err := nextDatabaseBackupTime(value.Schedule, value.Anchor, value.Anchor)
	return err
}

// The anchor makes interval schedules stable across restart and skips slots
// predating the administrator's most recent schedule change.
func nextDatabaseBackupTime(schedule DatabaseBackupSchedule, anchor, after time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(schedule.Timezone)
	if err != nil || strings.TrimSpace(schedule.Timezone) == "" {
		return time.Time{}, BadAuthRequest("请选择有效的备份时区")
	}
	if after.Before(anchor) {
		after = anchor
	}
	if schedule.Kind == "interval" {
		if schedule.IntervalHours < 1 || schedule.IntervalHours > 720 {
			return time.Time{}, BadAuthRequest("备份间隔须为 1–720 小时")
		}
		interval := time.Duration(schedule.IntervalHours) * time.Hour
		return anchor.Add((after.Sub(anchor)/interval + 1) * interval), nil
	}
	if schedule.Kind != "daily" && schedule.Kind != "weekly" {
		return time.Time{}, BadAuthRequest("请选择每日、每周或按间隔备份")
	}
	parts := strings.Split(schedule.Time, ":")
	if len(parts) != 2 || len(schedule.Time) != 5 {
		return time.Time{}, BadAuthRequest("备份时间格式须为 HH:mm")
	}
	hour, e1 := strconv.Atoi(parts[0])
	minute, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 || schedule.Weekday < 0 || schedule.Weekday > 6 {
		return time.Time{}, BadAuthRequest("备份时间或星期无效")
	}
	local := after.In(loc)
	for days := 0; days < 15; days++ {
		day := local.AddDate(0, 0, days)
		if schedule.Kind == "weekly" && int(day.Weekday()) != schedule.Weekday {
			continue
		}
		candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		if candidate.Hour() != hour || candidate.Minute() != minute {
			continue
		}
		if candidate.After(after) {
			return candidate.UTC(), nil
		}
	}
	return time.Time{}, BadAuthRequest("无法计算下次备份时间")
}

func (s *Service) databaseBackupSource() (backup.Source, error) {
	db, err := s.repo.BackupSQLDB()
	return backup.Source{Driver: s.repo.Dialect(), DSN: os.Getenv("DATABASE_URL"), DataDir: s.dataDir, DB: db}, err
}

func (s *Service) databaseBackupCapability(ctx context.Context) DatabaseBackupCapability {
	capability := DatabaseBackupCapability{DatabaseType: s.repo.Dialect()}
	source, err := s.databaseBackupSource()
	if err == nil {
		err = backup.Capability(ctx, source)
	}
	if err != nil {
		// Capability returns controlled diagnostics (no raw connection strings or
		// provider bodies), including the required PostgreSQL client major version.
		capability.Message = err.Error()
		return capability
	}
	capability.Available = true
	capability.Message = "单份加密备份最大 4 GiB；数据库导出与上传单任务执行"
	return capability
}

func (s *Service) AdminDatabaseBackupSettings(ctx context.Context, actor *model.User) (*DatabaseBackupSettingsResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	value, raw, err := s.readDatabaseBackupSettings()
	if err != nil {
		return nil, err
	}
	storage, err := s.databaseBackupStorageView(value.Storage)
	if err != nil {
		return nil, err
	}
	key, _, err := s.databaseBackupKeyStatus()
	if err != nil {
		return nil, err
	}
	result := &DatabaseBackupSettingsResult{Setting: DatabaseBackupSetting{Enabled: value.Enabled, Schedule: value.Schedule, Storage: storage, LocalKeepCount: value.LocalKeepCount, RemoteKeepCount: value.RemoteKeepCount, MaxRateMiB: value.MaxRateMiB, TimeoutMinutes: value.TimeoutMinutes, Revision: databaseBackupRevision(raw)}, Capability: s.databaseBackupCapability(ctx), Key: key}
	if value.Enabled {
		next, err := nextDatabaseBackupTime(value.Schedule, value.Anchor, time.Now())
		if err != nil {
			return nil, err
		}
		result.NextRunAt = &next
	}
	return result, nil
}

func (s *Service) UpdateDatabaseBackupSettings(ctx context.Context, actor *model.User, req DatabaseBackupSettingRequest) (*DatabaseBackupSettingsResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	previous, raw, err := s.readDatabaseBackupSettings()
	if err != nil {
		return nil, err
	}
	if req.Revision != databaseBackupRevision(raw) {
		return nil, NewAppError(409, "备份配置已被修改，请刷新后重试")
	}
	next := databaseBackupSettings{Enabled: req.Enabled, Schedule: req.Schedule, Storage: BackupStorageConfig{Mode: req.Storage.Mode}, LocalKeepCount: req.LocalKeepCount, RemoteKeepCount: req.RemoteKeepCount, MaxRateMiB: req.MaxRateMiB, TimeoutMinutes: req.TimeoutMinutes, Anchor: time.Now().UTC()}
	if err := validateDatabaseBackupSettings(next); err != nil {
		return nil, err
	}
	key, _, err := s.databaseBackupKeyStatus()
	if err != nil {
		return nil, err
	}
	next.KeyFingerprint = key.Fingerprint
	if next.Enabled {
		if _, err := s.requireDatabaseBackupReady(ctx); err != nil {
			return nil, err
		}
	}
	unchangedStorage := false
	if !next.Enabled && req.Storage.Mode == previous.Storage.Mode {
		view, viewErr := s.databaseBackupStorageView(previous.Storage)
		if viewErr == nil {
			a, b := req.Storage.Independent, view.Independent
			unchangedStorage = req.Storage.Mode != "independent" || (a.AccessKeySecret == "" && a.SessionToken == "" && a.Provider == b.Provider && a.Endpoint == b.Endpoint && a.Region == b.Region && a.Bucket == b.Bucket && a.PathPrefix == b.PathPrefix && a.AccessKeyID == b.AccessKeyID && a.S3Preset == b.S3Preset && a.PathStyle == b.PathStyle)
		}
	}
	if unchangedStorage {
		next.Storage = previous.Storage
	} else {
		storage, err := s.prepareDatabaseBackupStorage(ctx, actor, req.Storage, previous.Storage)
		if err != nil {
			return nil, err
		}
		next.Storage = storage
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SaveDatabaseBackupSetting(&model.SystemSetting{Key: databaseBackupSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}, raw, raw != ""); err != nil {
		if errors.Is(err, repository.ErrDatabaseBackupConflict) {
			return nil, NewAppError(409, "备份配置已被修改，请刷新后重试")
		}
		return nil, err
	}
	return s.AdminDatabaseBackupSettings(ctx, actor)
}

func (s *Service) TestDatabaseBackupStorage(ctx context.Context, actor *model.User, req BackupStorageRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	previous, _, err := s.readDatabaseBackupSettings()
	if err != nil {
		return err
	}
	_, err = s.prepareDatabaseBackupStorage(ctx, actor, req, previous.Storage)
	return err
}

func (s *Service) readDatabaseBackupIdentity() (*age.X25519Identity, error) {
	filename := filepath.Join(s.dataDir, databaseBackupIdentityFile)
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1024 {
		return nil, errors.New("invalid database backup identity file")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return age.ParseX25519Identity(strings.TrimSpace(string(data)))
}

func (s *Service) databaseBackupKeyStatus() (DatabaseBackupKeyStatus, string, error) {
	identity, err := s.readDatabaseBackupIdentity()
	if errors.Is(err, os.ErrNotExist) {
		return DatabaseBackupKeyStatus{}, "", nil
	}
	if err != nil {
		return DatabaseBackupKeyStatus{}, "", NewAppError(503, "恢复密钥文件不可用，请检查服务器备份密钥")
	}
	recipient := identity.Recipient().String()
	hash := sha256.Sum256([]byte(recipient))
	status := DatabaseBackupKeyStatus{Configured: true, Fingerprint: hex.EncodeToString(hash[:])}
	record, err := s.repo.SystemSetting(databaseBackupExportedKey)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return status, "", err
	}
	if err == nil {
		status.Exported = record.ValueJSON == status.Fingerprint
	}
	return status, recipient, nil
}

func (s *Service) requireDatabaseBackupReady(ctx context.Context) (string, error) {
	key, recipient, err := s.databaseBackupKeyStatus()
	if err != nil {
		return "", err
	}
	if !key.Configured || !key.Exported {
		return "", BadAuthRequest("请先生成并下载恢复密钥，妥善保存后再开启备份")
	}
	if !s.databaseBackupCapability(ctx).Available {
		return "", NewAppError(503, "当前数据库备份工具不可用，请检查服务器环境")
	}
	return recipient, nil
}

func (s *Service) InitializeDatabaseBackupKey(ctx context.Context, actor *model.User) (DatabaseBackupKeyStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return DatabaseBackupKeyStatus{}, err
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return DatabaseBackupKeyStatus{}, err
	}
	lock := flock.New(filepath.Join(s.dataDir, databaseBackupIdentityFile+".lock"))
	locked, err := lock.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil || !locked {
		return DatabaseBackupKeyStatus{}, NewAppError(409, "恢复密钥正在初始化，请重试")
	}
	defer lock.Unlock()
	status, _, err := s.databaseBackupKeyStatus()
	if err != nil || status.Configured {
		return status, err
	}
	if _, err := s.repo.SystemSetting(databaseBackupExportedKey); err == nil {
		return status, NewAppError(409, "此数据库已有恢复密钥，请将原密钥安全配置到当前实例，不要重新生成")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return status, err
	}
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return status, err
	}
	file, err := os.CreateTemp(s.dataDir, ".database-backup-key-*")
	if err != nil {
		return status, err
	}
	defer os.Remove(file.Name())
	_, writeErr := fmt.Fprintln(file, identity.String())
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return status, NewAppError(503, "无法保存恢复密钥，请检查磁盘权限与空间")
	}
	if err := os.Link(file.Name(), filepath.Join(s.dataDir, databaseBackupIdentityFile)); err != nil {
		return status, NewAppError(503, "无法原子保存恢复密钥，已有密钥未被覆盖")
	}
	if runtime.GOOS != "windows" {
		directory, err := os.Open(s.dataDir)
		if err != nil {
			return status, err
		}
		if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
			return status, NewAppError(503, "恢复密钥目录同步失败，请检查磁盘")
		}
	}
	status, _, err = s.databaseBackupKeyStatus()
	return status, err
}

func (s *Service) DatabaseBackupKeyDownload(actor *model.User) ([]byte, string, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, "", err
	}
	status, _, err := s.databaseBackupKeyStatus()
	if err != nil {
		return nil, "", err
	}
	if !status.Configured {
		return nil, "", BadAuthRequest("请先生成恢复密钥")
	}
	bound, bindingErr := s.repo.SystemSetting(databaseBackupExportedKey)
	if bindingErr != nil && !errors.Is(bindingErr, gorm.ErrRecordNotFound) {
		return nil, "", bindingErr
	}
	if bindingErr == nil && bound.ValueJSON != status.Fingerprint {
		return nil, "", NewAppError(409, "当前实例恢复密钥与数据库已绑定密钥不一致，请使用原密钥")
	}
	identity, err := s.readDatabaseBackupIdentity()
	if err != nil {
		return nil, "", err
	}
	return []byte(identity.String() + "\n"), status.Fingerprint, nil
}

func (s *Service) MarkDatabaseBackupKeyExported(actor *model.User, fingerprint string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	status, _, err := s.databaseBackupKeyStatus()
	if err != nil {
		return err
	}
	if !status.Configured || status.Fingerprint != fingerprint {
		return NewAppError(409, "恢复密钥已变化，请重新下载")
	}
	current, err := s.repo.SystemSetting(databaseBackupExportedKey)
	if err == nil {
		if current.ValueJSON != fingerprint {
			return NewAppError(409, "此数据库已绑定另一恢复密钥，请使用原密钥")
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err := s.repo.SaveDatabaseBackupSetting(&model.SystemSetting{Key: databaseBackupExportedKey, ValueJSON: fingerprint, UpdatedBy: actor.ID}, "", false); err != nil {
		if errors.Is(err, repository.ErrDatabaseBackupConflict) {
			current, readErr := s.repo.SystemSetting(databaseBackupExportedKey)
			if readErr == nil && current.ValueJSON == fingerprint {
				return nil
			}
			return NewAppError(409, "恢复密钥绑定已变化，请刷新后重试")
		}
		return err
	}
	return nil
}
