package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gofrs/flock"
	"gorm.io/gorm"
	"yingce/backend/internal/backup"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const databaseBackupLeaseTTL = time.Minute

var databaseBackupOwnerPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`)

type DatabaseBackupPage struct {
	Items     []model.DatabaseBackup `json:"items"`
	NextRunAt *time.Time             `json:"nextRunAt"`
}

func (s *Service) ListDatabaseBackups(actor *model.User, limit int) (*DatabaseBackupPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	items, err := s.repo.DatabaseBackups(limit)
	if err != nil {
		return nil, err
	}
	localOwner := ""
	if len(items) > 0 {
		localOwner, _ = s.databaseBackupLocalOwner()
	}
	for i := range items {
		if items[i].LocalOwner != localOwner || localOwner == "" {
			items[i].LocalAvailable = false
		}
	}
	result := &DatabaseBackupPage{Items: items}
	settings, _, err := s.readDatabaseBackupSettings()
	if err != nil {
		return nil, err
	}
	if settings.Enabled {
		next, err := nextDatabaseBackupTime(settings.Schedule, settings.Anchor, time.Now())
		if err != nil {
			return nil, err
		}
		result.NextRunAt = &next
	}
	return result, nil
}

func (s *Service) StartDatabaseBackup(ctx context.Context, actor *model.User) (*model.DatabaseBackup, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if s.IsDraining() {
		return nil, NewAppError(503, "服务正在维护，请稍后备份")
	}
	settings, raw, err := s.readDatabaseBackupSettings()
	if err != nil {
		return nil, err
	}
	if settings.Anchor.IsZero() {
		settings.Anchor = time.Now().UTC()
	}
	if err := validateDatabaseBackupSettings(settings); err != nil {
		return nil, err
	}
	if _, err := s.requireDatabaseBackupReady(ctx); err != nil {
		return nil, err
	}
	target, err := s.databaseBackupStorageSnapshot(ctx, settings.Storage, "")
	if err != nil {
		return nil, err
	}
	return s.queueDatabaseBackup(settings, "manual", "manual:"+newID(), databaseBackupRevision(raw), target.LocationID)
}

func (s *Service) queueDatabaseBackup(settings databaseBackupSettings, trigger, slot, revision, locationID string) (*model.DatabaseBackup, error) {
	key, _, err := s.databaseBackupKeyStatus()
	if err != nil {
		return nil, err
	}
	if !key.Configured || !key.Exported {
		return nil, BadAuthRequest("请先生成并下载恢复密钥")
	}
	if settings.KeyFingerprint != "" && settings.KeyFingerprint != key.Fingerprint {
		return nil, NewAppError(409, "当前实例恢复密钥与备份配置不匹配，请在持有原密钥的实例执行备份")
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	active := "database"
	job := &model.DatabaseBackup{ID: newID(), Status: "queued", Trigger: trigger, DatabaseType: s.repo.Dialect(), CreatedAt: time.Now().UTC(), KeyFingerprint: key.Fingerprint, ScheduleSlot: revision + ":" + slot, ActiveSlot: &active, SettingsJSON: string(encoded), StorageLocationID: locationID, StorageLabel: settings.Storage.Mode}
	created, err := s.repo.CreateDatabaseBackup(job)
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, NewAppError(409, "已有数据库备份正在等待或执行")
	}
	return job, nil
}

func (s *Service) CancelDatabaseBackup(actor *model.User, id string) (*model.DatabaseBackup, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.repo.DatabaseBackup(id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NewAppError(404, "备份记录不存在")
		}
		return nil, err
	}
	if err := s.repo.CancelDatabaseBackup(id); err != nil {
		return nil, err
	}
	return s.repo.DatabaseBackup(id)
}

func (s *Service) databaseBackupDirectory() string {
	return filepath.Join(s.dataDir, "database-backups")
}

func (s *Service) databaseBackupLocalOwner() (string, error) {
	dir := s.databaseBackupDirectory()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	filename := filepath.Join(dir, ".owner")
	lock := flock.New(filename + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	locked, err := lock.TryLockContext(ctx, 20*time.Millisecond)
	if err != nil || !locked {
		return "", errors.New("backup directory is busy")
	}
	defer lock.Unlock()
	if info, err := os.Lstat(filename); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 80 {
			return "", errors.New("invalid backup directory owner")
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			return "", err
		}
		owner := strings.TrimSpace(string(data))
		if !databaseBackupOwnerPattern.MatchString(owner) {
			return "", errors.New("invalid backup directory owner")
		}
		return owner, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	owner := newID()
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, writeErr := file.WriteString(owner)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	return owner, err
}

func (s *Service) databaseBackupLocalPath(job *model.DatabaseBackup) (string, error) {
	if job.Filename != "backup-"+job.ID+".zip.age" || filepath.Base(job.Filename) != job.Filename || strings.ContainsAny(job.Filename, "/\\") {
		return "", errors.New("invalid encrypted backup filename")
	}
	filename := filepath.Join(s.databaseBackupDirectory(), job.Filename)
	info, err := os.Lstat(filename)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("backup is not a regular file")
	}
	return filename, nil
}

func (s *Service) DownloadDatabaseBackup(ctx context.Context, actor *model.User, id string) (io.ReadCloser, int64, string, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, 0, "", err
	}
	job, err := s.repo.DatabaseBackup(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, "", NewAppError(404, "备份记录不存在")
		}
		return nil, 0, "", err
	}
	if job.LocalAvailable {
		owner, ownerErr := s.databaseBackupLocalOwner()
		if ownerErr == nil && owner == job.LocalOwner {
			filename, err := s.databaseBackupLocalPath(job)
			if err == nil {
				file, err := os.Open(filename)
				if err == nil {
					return file, job.Size, job.Filename, nil
				}
			}
		}
	}
	if job.RemoteAvailable {
		reader, size, err := s.downloadDatabaseBackupObject(ctx, job.StorageLocationID, job.ObjectKey)
		return reader, size, job.Filename, err
	}
	return nil, 0, "", NewAppError(404, "备份密文当前不可下载，可能已按保留策略清理或位于其他实例")
}

func (s *Service) startDatabaseBackupWorker() {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			if err := s.runDatabaseBackupTick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("database backup scheduler failed", "error", "备份调度暂时不可用")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func dueDatabaseBackupSlot(settings databaseBackupSettings, now time.Time) (time.Time, bool) {
	if !settings.Enabled || settings.Anchor.IsZero() || !now.After(settings.Anchor) {
		return time.Time{}, false
	}
	after := now.AddDate(0, 0, -8)
	if settings.Schedule.Kind == "interval" {
		after = now.Add(-time.Duration(settings.Schedule.IntervalHours) * time.Hour)
	}
	if after.Before(settings.Anchor) {
		after = settings.Anchor
	}
	var due time.Time
	for n := 0; n < 16; n++ {
		next, err := nextDatabaseBackupTime(settings.Schedule, settings.Anchor, after)
		if err != nil || next.After(now) {
			break
		}
		due, after = next, next
	}
	return due, !due.IsZero()
}

func (s *Service) runDatabaseBackupTick(ctx context.Context) error {
	if s.IsDraining() || ctx.Err() != nil {
		return nil
	}
	lease, acquired, err := s.coordinator.AcquireLease(ctx, "database-backup", 1, databaseBackupLeaseTTL)
	if err != nil || !acquired {
		return err
	}
	defer lease.Release()
	if err := s.repo.WithContext(ctx).RecoverExpiredDatabaseBackups(time.Now().UTC()); err != nil {
		return err
	}
	if err := s.recoverDatabaseBackupArtifacts(ctx); err != nil {
		return err
	}
	settings, raw, err := s.readDatabaseBackupSettings()
	if err != nil {
		return err
	}
	if due, ok := dueDatabaseBackupSlot(settings, time.Now().UTC()); ok {
		slot, revision := due.Format(time.RFC3339), databaseBackupRevision(raw)
		exists, err := s.repo.DatabaseBackupSlotExists(revision + ":" + slot)
		if err != nil {
			return err
		}
		// Capability is checked once when a job executes. Existing schedule slots
		// must not spawn pg_dump --version every idle tick for the rest of the day.
		if !exists {
			_, _ = s.queueDatabaseBackup(settings, "scheduled", slot, revision, "")
		}
	}
	key, _, keyErr := s.databaseBackupKeyStatus()
	if keyErr != nil || !key.Configured || !key.Exported {
		return s.cleanupDatabaseBackupUploadFailures(ctx)
	}
	job, err := s.repo.WithContext(ctx).ClaimDatabaseBackup(s.workerID, key.Fingerprint, time.Now().UTC(), databaseBackupLeaseTTL)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, repository.ErrDatabaseBackupConflict) {
		return s.cleanupDatabaseBackupUploadFailures(ctx)
	}
	if err != nil {
		return err
	}
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	stopped := make(chan struct{})
	var leaseLost atomic.Bool
	var jobFinished atomic.Bool
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				if err := lease.Renew(jobCtx); err != nil {
					leaseLost.Store(true)
					cancel()
					return
				}
				if jobFinished.Load() {
					continue
				}
				ok, err := s.repo.WithContext(jobCtx).RenewDatabaseBackup(job.ID, s.workerID, time.Now().UTC(), databaseBackupLeaseTTL)
				if err != nil || !ok {
					leaseLost.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	defer func() { close(done); <-stopped }()
	err = s.executeDatabaseBackup(jobCtx, job)
	status, detail := "succeeded", ""
	latest, readErr := s.repo.DatabaseBackup(job.ID)
	if err != nil {
		status, detail = "failed", "备份未完成，请检查数据库工具、存储连接、磁盘空间及超时设置"
		if readErr == nil && latest.Status == "uploading" {
			detail = "对象存储上传或上传校验失败，新生成的本地密文已保留；请检查目标权限、网络与配额"
		} else {
			detail = "数据库导出或加密失败，请检查备份能力、磁盘空间、4 GiB 上限及超时设置"
		}
	}
	if readErr != nil {
		return readErr
	}
	if latest.CancelRequested {
		status, detail = "cancelled", "备份已取消"
	} else if ctx.Err() != nil || leaseLost.Load() {
		status, detail = "interrupted", "服务关闭或备份租约失效，备份已中止"
	}
	jobFinished.Store(true)
	finished, finishErr := s.repo.FinishOwnedDatabaseBackup(job.ID, s.workerID, status, detail)
	if finishErr != nil {
		return finishErr
	}
	if ctx.Err() == nil {
		// A failed upload keeps its newly generated local artifact; old successful
		// backups are pruned only after a fully successful new backup.
		cleanupCtx, cleanupCancel := context.WithTimeout(jobCtx, 2*time.Minute)
		defer cleanupCancel()
		_ = s.cleanupDatabaseBackups(cleanupCtx, settings, finished.Status == "succeeded")
	}
	return nil
}

func (s *Service) executeDatabaseBackup(ctx context.Context, job *model.DatabaseBackup) error {
	var settings databaseBackupSettings
	if json.Unmarshal([]byte(job.SettingsJSON), &settings) != nil {
		return errors.New("invalid backup job settings")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(settings.TimeoutMinutes)*time.Minute)
	defer cancel()
	recipient, err := s.requireDatabaseBackupReady(ctx)
	if err != nil {
		return err
	}
	key, _, err := s.databaseBackupKeyStatus()
	if err != nil || key.Fingerprint != job.KeyFingerprint {
		return errors.New("backup key changed")
	}
	if s.updateManager != nil {
		status, err := s.updateManager.Status(ctx)
		if err != nil || status.Operation.Phase.Active() {
			return errors.New("deployment maintenance is active or unavailable")
		}
	}
	owner, err := s.databaseBackupLocalOwner()
	if err != nil {
		return err
	}
	target, err := s.databaseBackupStorageSnapshot(ctx, settings.Storage, job.StorageLocationID)
	if err != nil {
		return err
	}
	source, err := s.databaseBackupSource()
	if err != nil {
		return err
	}
	job.Filename, job.LocalOwner = "backup-"+job.ID+".zip.age", owner
	if err := s.repo.UpdateOwnedDatabaseBackup(job.ID, s.workerID, map[string]any{"filename": job.Filename, "local_owner": owner}); err != nil {
		return err
	}
	artifact, err := backup.Create(ctx, source, backup.Options{ID: job.ID, Directory: s.databaseBackupDirectory(), Recipient: recipient, MaxBytesPerSecond: int64(settings.MaxRateMiB) << 20, Timeout: time.Duration(settings.TimeoutMinutes) * time.Minute})
	if err != nil {
		return err
	}
	job.Filename, job.Size, job.SHA256, job.LocalOwner, job.LocalAvailable = artifact.Filename, artifact.Size, artifact.SHA256, owner, true
	if err := s.repo.UpdateOwnedDatabaseBackup(job.ID, s.workerID, map[string]any{"filename": artifact.Filename, "size": artifact.Size, "sha256": artifact.SHA256, "local_owner": owner, "local_available": true}); err != nil {
		return err
	}
	if artifact.Size > databaseBackupMaxBytes {
		return errors.New("encrypted backup exceeds 4 GiB limit")
	}
	if settings.Storage.Mode == "local" {
		return nil
	}
	objectKey := path.Join(target.Prefix, ".yingce-database-backups", job.ID+".zip.age")
	if err := s.repo.UpdateOwnedDatabaseBackup(job.ID, s.workerID, map[string]any{"status": "uploading", "storage_location_id": target.LocationID, "object_key": objectKey, "storage_label": target.Label}); err != nil {
		return err
	}
	if err := s.uploadDatabaseBackup(ctx, target.LocationID, objectKey, artifact.Path, settings.MaxRateMiB); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if deleteErr := s.deleteDatabaseBackupObject(cleanupCtx, target.LocationID, objectKey); deleteErr != nil {
			_ = s.repo.UpdateOwnedDatabaseBackup(job.ID, s.workerID, map[string]any{"cleanup_error": "未完成的远端备份对象待清理"})
		}
		return err
	}
	return s.repo.UpdateOwnedDatabaseBackup(job.ID, s.workerID, map[string]any{"remote_available": true})
}

func (s *Service) cleanupDatabaseBackups(ctx context.Context, settings databaseBackupSettings, pruneSuccessful bool) error {
	owner, err := s.databaseBackupLocalOwner()
	if err != nil {
		return err
	}
	items, err := s.repo.DatabaseBackupRetentionCandidates()
	if err != nil {
		return err
	}
	localCount, failedCount, remoteCount, failedRemoteCount := 0, 0, 0, 0
	for i := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		job := &items[i]
		removeLocal, removeRemote := false, false
		if job.Status == "succeeded" {
			if job.LocalAvailable && job.LocalOwner == owner {
				localCount++
				removeLocal = pruneSuccessful && localCount > settings.LocalKeepCount && (settings.LocalKeepCount > 0 || job.RemoteAvailable)
			}
			if job.RemoteAvailable {
				remoteCount++
				removeRemote = pruneSuccessful && remoteCount > settings.RemoteKeepCount
			}
		} else {
			if job.LocalAvailable && job.LocalOwner == owner {
				failedCount++
				removeLocal = failedCount > 3
			}
			if job.RemoteAvailable {
				failedRemoteCount++
				removeRemote = failedRemoteCount > 3
			}
		}
		values := map[string]any{}
		var failures []error
		if removeLocal {
			filename, err := s.databaseBackupLocalPath(job)
			if err == nil {
				err = os.Remove(filename)
			}
			if err == nil || errors.Is(err, os.ErrNotExist) {
				values["local_available"] = false
			} else {
				failures = append(failures, err)
			}
		}
		if removeRemote {
			if err := s.deleteDatabaseBackupObject(ctx, job.StorageLocationID, job.ObjectKey); err != nil {
				failures = append(failures, err)
			} else {
				values["remote_available"] = false
			}
		}
		if removeLocal || removeRemote {
			values["cleanup_error"] = ""
			if len(failures) > 0 {
				values["cleanup_error"] = "部分过期备份清理失败，将在后续成功备份后重试"
			}
			if err := s.repo.UpdateDatabaseBackupRetention(job.ID, values); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) cleanupDatabaseBackupUploadFailures(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	items, err := s.repo.DatabaseBackupUploadCleanupCandidates()
	if err != nil {
		return err
	}
	for _, job := range items {
		if err := s.deleteDatabaseBackupObject(ctx, job.StorageLocationID, job.ObjectKey); err != nil {
			_ = s.repo.UpdateDatabaseBackupRetention(job.ID, map[string]any{"updated_at": time.Now().UTC(), "cleanup_error": "远端未完成备份清理失败，将在 5 分钟后重试"})
			continue
		}
		if err := s.repo.UpdateDatabaseBackupRetention(job.ID, map[string]any{"object_key": "", "cleanup_error": ""}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) recoverDatabaseBackupArtifacts(ctx context.Context) error {
	if _, err := os.Stat(s.databaseBackupDirectory()); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	owner, err := s.databaseBackupLocalOwner()
	if err != nil {
		return err
	}
	items, err := s.repo.DatabaseBackupArtifactRecoveryCandidates(owner)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.databaseBackupDirectory())
	if err != nil {
		return err
	}
	defer root.Close()
	for _, job := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if job.Filename != "backup-"+job.ID+".zip.age" || !databaseBackupOwnerPattern.MatchString(job.ID) {
			continue
		}
		if filename, err := s.databaseBackupLocalPath(&job); err == nil {
			info, err := os.Stat(filename)
			if err != nil {
				return err
			}
			if err := s.repo.UpdateDatabaseBackupRetention(job.ID, map[string]any{"local_available": true, "size": info.Size()}); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(s.databaseBackupDirectory())
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".backup-"+job.ID+"-") || !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			// Root scopes deletion to this terminal job's engine-created workspace;
			// a different instance's live job or unrelated directory cannot match.
			if err := root.RemoveAll(entry.Name()); err != nil {
				return err
			}
		}
		if err := s.repo.UpdateDatabaseBackupRetention(job.ID, map[string]any{"artifact_reconciled": true}); err != nil {
			return err
		}
	}
	return nil
}
