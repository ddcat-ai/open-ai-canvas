package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAdminAgentStatusExplainsDeploymentHardCap(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"active":1,"limit":2,"queued":0,"sessionCap":2}`))
	}))
	defer server.Close()
	t.Setenv("YINGCE_AGENT_URL", server.URL)
	svc, _ := newSystemPerformanceTestService(t)
	agents := svc.collectAgentServices(context.Background())
	if len(agents) != 1 || agents[0].Limit != 2 || !strings.Contains(agents[0].StatusMessage, "部署硬上限 2") || strings.Contains(agents[0].StatusMessage, "重新保存") {
		t.Fatalf("hard cap not explained: %+v", agents)
	}
}

func TestAdminSystemPerformanceRequiresAdmin(t *testing.T) {
	svc := &Service{}
	user := &model.User{ID: "user-1", Role: model.UserRoleUser}

	if _, err := svc.AdminSystemPerformance(context.Background(), user); authStatus(err) != 403 {
		t.Fatalf("AdminSystemPerformance() error = %#v, want 403", err)
	}
	if _, err := svc.ClearAdminRuntimeCache(context.Background(), user, AdminCacheClearRequest{Scope: "runtime"}); authStatus(err) != 403 {
		t.Fatalf("ClearAdminRuntimeCache() error = %#v, want 403", err)
	}
	if _, err := svc.AdminSystemPerformance(context.Background(), nil); authStatus(err) != 401 {
		t.Fatalf("AdminSystemPerformance(nil) error = %#v, want 401", err)
	}
}

func TestAdminSystemPerformanceReportsSQLiteWithoutRedis(t *testing.T) {
	svc, db := newSystemPerformanceTestService(t)
	admin := &model.User{ID: "admin-1", Role: model.UserRoleAdmin}

	result, err := svc.AdminSystemPerformance(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "healthy" {
		t.Fatalf("status = %q, want healthy", result.Status)
	}
	if result.Database.Driver != "sqlite" || !result.Database.Connected || result.Database.Postgres != nil {
		t.Fatalf("database = %#v", result.Database)
	}
	if result.Database.DatabaseBytes <= 0 {
		t.Fatalf("database bytes = %d, want > 0", result.Database.DatabaseBytes)
	}
	if result.Database.Schema.Expected != database.CurrentSchemaVersion {
		t.Fatalf("schema = %#v", result.Database.Schema)
	}
	if result.Redis.Configured || result.Redis.Connected || result.Redis.Mode != "local" {
		t.Fatalf("redis = %#v", result.Redis)
	}
	if len(result.Redis.CacheGroups) != 1 || result.Redis.CacheGroups[0].ID != "rateLimits" {
		t.Fatalf("cache groups = %#v", result.Redis.CacheGroups)
	}
	if !result.Disk.Available || !result.Disk.Writable {
		t.Fatalf("disk = %#v", result.Disk)
	}
	if result.Host.CPUCores < 1 || result.Host.GOMAXPROCS < 1 || result.Host.ProcessID < 1 {
		t.Fatalf("host = %#v", result.Host)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if stats := sqlDB.Stats(); result.Database.Pool.OpenConnections != stats.OpenConnections {
		t.Fatalf("pool open connections = %d, want %d", result.Database.Pool.OpenConnections, stats.OpenConnections)
	}
}

func TestClearAdminRuntimeCacheRejectsUnknownScopeAndAuditsLocalClear(t *testing.T) {
	svc, db := newSystemPerformanceTestService(t)
	admin := &model.User{ID: "admin-1", Role: model.UserRoleAdmin}
	if ok, err := svc.coordinator.Allow(context.Background(), "user-1", 10, time.Hour); err != nil || !ok {
		t.Fatalf("seed local rate cache: ok=%v err=%v", ok, err)
	}

	if _, err := svc.ClearAdminRuntimeCache(context.Background(), admin, AdminCacheClearRequest{Scope: "all"}); authStatus(err) != 400 {
		t.Fatalf("unknown scope error = %#v, want 400", err)
	}
	if svc.coordinator.LocalRateCount() != 1 {
		t.Fatal("invalid scope changed local runtime cache")
	}

	svc.initReadCaches()
	if _, err := svc.routeVersionReadCache.Get(context.Background(), "route-version", func(context.Context) (int64, int, error) {
		return 7, 256, nil
	}); err != nil {
		t.Fatal(err)
	}
	svc.routeHealthBlocked["route-1"] = time.Now().Add(time.Minute)
	svc.routeCatalog = &routeCatalogSnapshot{}
	svc.routeCatalogRetryAt = time.Now().Add(time.Minute)
	svc.routeCatalogRefreshError = errors.New("cached refresh failure")

	result, err := svc.ClearAdminRuntimeCache(context.Background(), admin, AdminCacheClearRequest{Scope: "runtime"})
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedKeys != 1 || svc.coordinator.LocalRateCount() != 0 {
		t.Fatalf("local clear result = %#v, remaining = %d", result, svc.coordinator.LocalRateCount())
	}
	if result.MemoryEntries != 3 {
		t.Fatalf("memory entries = %d, want 3", result.MemoryEntries)
	}
	if svc.routeCatalog != nil || !svc.routeCatalogRetryAt.IsZero() || svc.routeCatalogRefreshError != nil || len(svc.routeHealthBlocked) != 0 {
		t.Fatalf("route caches were not reset")
	}
	var audit model.AdminAuditEvent
	if err := db.Where("action = ?", "system.runtime_cache.clear").First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	if audit.ActorUserID != admin.ID || audit.TargetID != "runtime-cache" {
		t.Fatalf("audit = %#v", audit)
	}
}

func TestClearAdminRuntimeCacheUsesRedisWhitelist(t *testing.T) {
	client := startSystemPerformanceRedis(t)
	svc, db := newSystemPerformanceTestService(t)
	svc.coordinator = platform.NewCoordinatorWithRedis(client, "system-performance-test")
	admin := &model.User{ID: "admin-redis", Role: model.UserRoleAdmin}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clearable := []string{
		"canvas:rate:user-1",
		"canvas:circuit:failures:channel-1",
		"canvas:circuit:open:channel-1",
		"canvas:logical-route-health:route-1",
	}
	preserved := []string{
		"canvas:slots:channel:channel-1",
		"canvas:logical-model-route-catalog:version",
		"canvas:task:task-1",
	}
	for _, key := range append(append([]string{}, clearable...), preserved...) {
		if err := client.Set(ctx, key, "1", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}

	before := svc.collectRedisPerformance(ctx)
	if !before.Configured || !before.Connected || before.Mode != "redis" || before.Keys != int64(len(clearable)+len(preserved)) {
		t.Fatalf("redis performance = %#v", before)
	}

	result, err := svc.ClearAdminRuntimeCache(ctx, admin, AdminCacheClearRequest{Scope: "runtime"})
	if err != nil {
		t.Fatal(err)
	}
	if result.DeletedKeys != int64(len(clearable)) || len(result.Groups) != len(runtimeCacheDefinitions) {
		t.Fatalf("clear result = %#v", result)
	}
	if remaining, err := client.Exists(ctx, clearable...).Result(); err != nil || remaining != 0 {
		t.Fatalf("clearable keys remaining = %d, err = %v", remaining, err)
	}
	if remaining, err := client.Exists(ctx, preserved...).Result(); err != nil || remaining != int64(len(preserved)) {
		t.Fatalf("preserved keys remaining = %d, err = %v", remaining, err)
	}
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ?", "system.runtime_cache.clear").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d, want 1", auditCount)
	}
}

func newSystemPerformanceTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	dataDir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, "system-performance.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return &Service{
		repo:                 repository.New(db),
		dataDir:              dataDir,
		coordinator:          platform.NewCoordinatorWithRedis(nil, "local-test"),
		routeCatalogTTL:      30 * time.Second,
		routeCatalogMaxStale: 5 * time.Minute,
		routeHealthBlocked:   map[string]time.Time{},
	}, db
}

func newDatabaseBackupTestService(t *testing.T) (*Service, *gorm.DB, *model.User) {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.DatabaseBackup{}, &model.StorageLocation{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db), dataDir: t.TempDir(), coordinator: platform.NewCoordinatorWithRedis(nil, "backup-test"), workerID: "backup-worker"}
	if err := os.WriteFile(filepath.Join(svc.dataDir, ".settings-key"), bytes.Repeat([]byte{9}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	return svc, db, &model.User{ID: "backup-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
}

func backupSettingRequest(view DatabaseBackupSetting) DatabaseBackupSettingRequest {
	return DatabaseBackupSettingRequest{Enabled: view.Enabled, Schedule: view.Schedule, Storage: BackupStorageRequest{Mode: view.Storage.Mode}, LocalKeepCount: view.LocalKeepCount, RemoteKeepCount: view.RemoteKeepCount, MaxRateMiB: view.MaxRateMiB, TimeoutMinutes: view.TimeoutMinutes, Revision: view.Revision}
}

func initializeBackupTestKey(t *testing.T, svc *Service, actor *model.User) *age.X25519Identity {
	t.Helper()
	if _, err := svc.InitializeDatabaseBackupKey(context.Background(), actor); err != nil {
		t.Fatal(err)
	}
	data, fingerprint, err := svc.DatabaseBackupKeyDownload(actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkDatabaseBackupKeyExported(actor, fingerprint); err != nil {
		t.Fatal(err)
	}
	identity, err := age.ParseX25519Identity(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return identity
}

func TestDatabaseBackupSettingsRequireExportAndCompareRevision(t *testing.T) {
	svc, _, admin := newDatabaseBackupTestService(t)
	if _, err := svc.AdminDatabaseBackupSettings(context.Background(), &model.User{Role: model.UserRoleUser}); authStatus(err) != 403 {
		t.Fatalf("non-admin access: %v", err)
	}
	initial, err := svc.AdminDatabaseBackupSettings(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Setting.Enabled || initial.Setting.Storage.Mode != "local" || initial.Key.Configured || initial.Setting.Revision != "initial" {
		t.Fatalf("unexpected defaults: %+v", initial)
	}
	req := backupSettingRequest(initial.Setting)
	req.Enabled = true
	if _, err := svc.UpdateDatabaseBackupSettings(context.Background(), admin, req); authStatus(err) != 400 {
		t.Fatalf("enabled without key export: %v", err)
	}
	first, err := svc.InitializeDatabaseBackupKey(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.InitializeDatabaseBackupKey(context.Background(), admin)
	if err != nil || first.Fingerprint != second.Fingerprint || second.Exported {
		t.Fatal("key initialization replaced existing identity")
	}
	if _, err := svc.StartDatabaseBackup(context.Background(), admin); authStatus(err) != 400 {
		t.Fatalf("manual backup before export: %v", err)
	}
	initializeBackupTestKey(t, svc, admin)
	saved, err := svc.UpdateDatabaseBackupSettings(context.Background(), admin, req)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Key.Exported || !saved.Setting.Enabled || saved.NextRunAt == nil {
		t.Fatalf("enabled setting=%+v", saved)
	}
	if _, err := svc.UpdateDatabaseBackupSettings(context.Background(), admin, req); authStatus(err) != 409 {
		t.Fatalf("stale revision accepted: %v", err)
	}
	raw, _ := json.Marshal(saved)
	if bytes.Contains(raw, []byte("AGE-SECRET-KEY")) {
		t.Fatal("private recovery identity leaked")
	}
	req = backupSettingRequest(saved.Setting)
	req.LocalKeepCount = 0
	if _, err := svc.UpdateDatabaseBackupSettings(context.Background(), admin, req); authStatus(err) != 400 {
		t.Fatalf("local-only with zero retained accepted: %v", err)
	}
}

func TestDatabaseBackupScheduleSlotsAreStable(t *testing.T) {
	anchor := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		schedule DatabaseBackupSchedule
		after    time.Time
		want     string
	}{
		{DatabaseBackupSchedule{Kind: "daily", Time: "03:00", Timezone: "Asia/Shanghai"}, anchor, "2026-12-06T19:00:00Z"},
		{DatabaseBackupSchedule{Kind: "weekly", Time: "03:00", Weekday: 1, Timezone: "Asia/Shanghai"}, anchor, "2026-12-06T19:00:00Z"},
		{DatabaseBackupSchedule{Kind: "interval", IntervalHours: 6, Timezone: "UTC"}, anchor.Add(7 * time.Hour), "2026-12-06T12:00:00Z"},
	} {
		next, err := nextDatabaseBackupTime(tc.schedule, anchor, tc.after)
		if err != nil || next.Format(time.RFC3339) != tc.want {
			t.Fatalf("next=%s want=%s err=%v", next, tc.want, err)
		}
	}
	settings := defaultDatabaseBackupSettings()
	settings.Enabled = true
	settings.Anchor = anchor
	if _, due := dueDatabaseBackupSlot(settings, anchor.Add(time.Hour)); due {
		t.Fatal("scheduler backfilled before activation")
	}
	slot, due := dueDatabaseBackupSlot(settings, anchor.Add(20*time.Hour))
	if !due || slot.Format(time.RFC3339) != "2026-12-06T19:00:00Z" {
		t.Fatalf("slot=%s due=%v", slot, due)
	}
	settings.Schedule.Timezone = "invalid/timezone"
	if err := validateDatabaseBackupSettings(settings); err == nil {
		t.Fatal("invalid timezone accepted")
	}
}

func TestDatabaseBackupSQLiteEncryptedLifecycleAndRetention(t *testing.T) {
	svc, db, admin := newDatabaseBackupTestService(t)
	identity := initializeBackupTestKey(t, svc, admin)
	if err := os.WriteFile(filepath.Join(svc.dataDir, ".settings-key"), bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE backup_fixture (value TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO backup_fixture(value) VALUES (?)", "preserved-data").Error; err != nil {
		t.Fatal(err)
	}
	initial, err := svc.AdminDatabaseBackupSettings(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	req := backupSettingRequest(initial.Setting)
	req.LocalKeepCount = 1
	if _, err := svc.UpdateDatabaseBackupSettings(context.Background(), admin, req); err != nil {
		t.Fatal(err)
	}
	var latest *model.DatabaseBackup
	for i := 0; i < 3; i++ {
		job, err := svc.StartDatabaseBackup(context.Background(), admin)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.StartDatabaseBackup(context.Background(), admin); authStatus(err) != 409 {
			t.Fatalf("concurrent backup accepted: %v", err)
		}
		if err := svc.runDatabaseBackupTick(context.Background()); err != nil {
			t.Fatal(err)
		}
		latest, err = svc.repo.DatabaseBackup(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if latest.Status != "succeeded" || !latest.LocalAvailable || latest.SHA256 == "" {
			t.Fatalf("backup=%+v", latest)
		}
	}
	page, err := svc.ListDatabaseBackups(admin, 30)
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	for _, job := range page.Items {
		if job.LocalAvailable {
			kept++
		}
	}
	if kept != 1 || len(page.Items) != 3 {
		t.Fatalf("retention kept=%d records=%d", kept, len(page.Items))
	}
	reader, _, _, err := svc.DownloadDatabaseBackup(context.Background(), admin, latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := age.Decrypt(reader, identity)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(decrypted)
	_ = reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		t.Fatal(err)
	}
	restorePath := filepath.Join(t.TempDir(), "restored.db")
	foundDB, foundSettings := false, false
	for _, entry := range archive.File {
		if strings.Contains(entry.Name, "database-backup-key") {
			t.Fatal("recovery private key included in archive")
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name == "database.sqlite" {
			foundDB = true
			if err := os.WriteFile(restorePath, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if entry.Name == ".settings-key" {
			foundSettings = bytes.Equal(data, bytes.Repeat([]byte{7}, 32))
		}
	}
	if !foundDB || !foundSettings {
		t.Fatal("archive missing database or settings decryption key")
	}
	restored, err := gorm.Open(sqlite.Open(restorePath+"?mode=ro"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := restored.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var value string
	if err := restored.Raw("SELECT value FROM backup_fixture").Scan(&value).Error; err != nil || value != "preserved-data" {
		t.Fatalf("restored value=%q err=%v", value, err)
	}
}

func TestDatabaseBackupClaimsCancellationAndExpiredRecovery(t *testing.T) {
	svc, db, admin := newDatabaseBackupTestService(t)
	initializeBackupTestKey(t, svc, admin)
	job, err := svc.StartDatabaseBackup(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repo.ClaimDatabaseBackup("wrong-instance", "different-fingerprint", time.Now().UTC(), time.Minute); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("different recovery key claimed job: %v", err)
	}
	claimed, err := svc.repo.ClaimDatabaseBackup("other-instance", job.KeyFingerprint, time.Now().UTC(), time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatal(err)
	}
	if err := svc.repo.RecoverExpiredDatabaseBackups(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	active, _ := svc.repo.DatabaseBackup(job.ID)
	if active.Status != "exporting" {
		t.Fatal("recovery interrupted another active instance")
	}
	if _, err := svc.CancelDatabaseBackup(admin, job.ID); err != nil {
		t.Fatal(err)
	}
	ok, err := svc.repo.RenewDatabaseBackup(job.ID, "other-instance", time.Now().UTC(), time.Minute)
	if err != nil || ok {
		t.Fatal("cancelled job renewed lease")
	}
	if err := db.Model(&model.DatabaseBackup{}).Where("id = ?", job.ID).Update("lease_expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repo.FinishOwnedDatabaseBackup(job.ID, "other-instance", "succeeded", ""); !errors.Is(err, repository.ErrDatabaseBackupConflict) {
		t.Fatalf("expired lease committed success: %v", err)
	}
	if err := svc.repo.RecoverExpiredDatabaseBackups(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	ended, _ := svc.repo.DatabaseBackup(job.ID)
	if ended.Status != "interrupted" || ended.ActiveSlot != nil {
		t.Fatalf("recovery=%+v", ended)
	}
	queued, err := svc.StartDatabaseBackup(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := svc.CancelDatabaseBackup(admin, queued.ID)
	if err != nil || cancelled.Status != "cancelled" || cancelled.ActiveSlot != nil {
		t.Fatalf("cancel=%+v err=%v", cancelled, err)
	}
}

func TestDatabaseBackupRetentionUsesSnapshotAndKeepsFailedCopies(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, db, _ := newDatabaseBackupTestService(t)
	deleted := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || !strings.HasPrefix(r.URL.Path, "/original/prefix/.yingce-database-backups/") {
			t.Errorf("unexpected retention request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		if strings.HasSuffix(r.URL.Path, "refused.zip.age") {
			w.WriteHeader(403)
			return
		}
		deleted[r.URL.Path] = true
		w.WriteHeader(204)
	}))
	defer server.Close()
	location, err := svc.freezeDatabaseBackupLocation(context.Background(), ossSettingValue{Enabled: true, Provider: s3Provider, Endpoint: server.URL, Region: "us-east-1", Bucket: "original", PathPrefix: "prefix", AccessKeyID: "id", AccessKeySecret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := svc.databaseBackupLocalOwner()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	jobs := []model.DatabaseBackup{
		{ID: "latest", Status: "succeeded", LocalAvailable: true, RemoteAvailable: true, ObjectKey: "prefix/.yingce-database-backups/latest.zip.age", CreatedAt: now},
		{ID: "old", Status: "succeeded", LocalAvailable: true, RemoteAvailable: true, ObjectKey: "prefix/.yingce-database-backups/old.zip.age", CreatedAt: now.Add(-time.Minute)},
		{ID: "refused", Status: "succeeded", RemoteAvailable: true, ObjectKey: "prefix/.yingce-database-backups/refused.zip.age", CreatedAt: now.Add(-2 * time.Minute)},
		{ID: "upload-failed", Status: "failed", LocalAvailable: true, CreatedAt: now.Add(time.Minute)},
		{ID: "other-instance", Status: "succeeded", LocalAvailable: true, LocalOwner: "another-owner", CreatedAt: now.Add(-3 * time.Minute)},
	}
	for i := range jobs {
		jobs[i].ScheduleSlot = jobs[i].ID
		jobs[i].Filename = "backup-" + jobs[i].ID + ".zip.age"
		jobs[i].StorageLocationID = location.ID
		if jobs[i].LocalOwner == "" {
			jobs[i].LocalOwner = owner
		}
		if jobs[i].LocalAvailable && jobs[i].LocalOwner == owner {
			if err := os.WriteFile(filepath.Join(svc.databaseBackupDirectory(), jobs[i].Filename), []byte("encrypted-fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Create(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	settings := defaultDatabaseBackupSettings()
	settings.Storage = BackupStorageConfig{Mode: "independent", LocationID: location.ID}
	settings.LocalKeepCount = 0
	settings.RemoteKeepCount = 1
	if err := svc.cleanupDatabaseBackups(context.Background(), settings, false); err != nil {
		t.Fatal(err)
	}
	old, _ := svc.repo.DatabaseBackup("old")
	if !old.LocalAvailable || !old.RemoteAvailable || len(deleted) != 0 {
		t.Fatal("failed upload pruned prior successful backups")
	}
	if err := svc.cleanupDatabaseBackups(context.Background(), settings, true); err != nil {
		t.Fatal(err)
	}
	latest, _ := svc.repo.DatabaseBackup("latest")
	old, _ = svc.repo.DatabaseBackup("old")
	refused, _ := svc.repo.DatabaseBackup("refused")
	failed, _ := svc.repo.DatabaseBackup("upload-failed")
	other, _ := svc.repo.DatabaseBackup("other-instance")
	if latest.LocalAvailable || !latest.RemoteAvailable || old.LocalAvailable || old.RemoteAvailable || !deleted["/original/prefix/.yingce-database-backups/old.zip.age"] {
		t.Fatal("successful remote backup retention incorrect")
	}
	if !refused.RemoteAvailable || refused.CleanupError == "" {
		t.Fatal("failed remote delete lost tracking")
	}
	if !failed.LocalAvailable || !other.LocalAvailable {
		t.Fatal("retention deleted failed upload or another instance copy")
	}
	for i := 0; i < 4; i++ {
		id := "cancelled-" + string(rune('a'+i))
		job := model.DatabaseBackup{ID: id, Status: "cancelled", ScheduleSlot: id, RemoteAvailable: true, StorageLocationID: location.ID, ObjectKey: "prefix/.yingce-database-backups/" + id + ".zip.age", CreatedAt: now.Add(time.Duration(i) * time.Second)}
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.cleanupDatabaseBackups(context.Background(), settings, false); err != nil {
		t.Fatal(err)
	}
	var retained int64
	if err := db.Model(&model.DatabaseBackup{}).Where("status = ? AND remote_available = ?", "cancelled", true).Count(&retained).Error; err != nil || retained != 3 {
		t.Fatalf("cancelled remote retention=%d err=%v", retained, err)
	}
}

func TestDatabaseBackupKeyCannotBeReplacedByAnotherInstance(t *testing.T) {
	svc, _, admin := newDatabaseBackupTestService(t)
	initializeBackupTestKey(t, svc, admin)
	other := &Service{repo: svc.repo, dataDir: t.TempDir()}
	if _, err := other.InitializeDatabaseBackupKey(context.Background(), admin); authStatus(err) != 409 {
		t.Fatalf("second instance replaced recovery key: %v", err)
	}
	if err := svc.MarkDatabaseBackupKeyExported(admin, "different-fingerprint"); authStatus(err) != 409 {
		t.Fatalf("export binding changed: %v", err)
	}
}

func startSystemPerformanceRedis(t *testing.T) *redis.Client {
	t.Helper()
	binary, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("redis-server unavailable; Redis cache whitelist integration not run")
	}
	dir, err := os.MkdirTemp("", "canvas-performance-redis-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "r.sock")
	cmd := exec.Command(binary, "--port", "0", "--unixsocket", socket, "--unixsocketperm", "700", "--save", "", "--appendonly", "no", "--dir", dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for client.Ping(ctx).Err() != nil {
		if ctx.Err() != nil {
			t.Fatal("temporary Redis did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return client
}

func authStatus(err error) int {
	var authErr *AuthError
	if errors.As(err, &authErr) {
		return authErr.Status
	}
	return 0
}
