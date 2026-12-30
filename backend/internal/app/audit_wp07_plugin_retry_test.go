package app

import (
	"testing"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

func wp07PluginRetryArchive(t *testing.T) []byte {
	t.Helper()
	return testPluginPackage(t, []byte(`{"apiVersion":"yingce.plugin/v2","id":"wp07-retry","version":"1.0.0","name":"Retry","author":"Test","documentation":"# Retry","contributes":{"providers":[{"id":"wp07-retry-video","label":"Retry Video","capabilities":["video"],"scopes":["admin.system-channel","canvas"],"create":{"method":"POST","path":"/create"},"poll":{"method":"GET","path":"/poll/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"]}}]}}`))
}

func newWP07PluginRetryService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	svc, db := newChannelModelTestService(t)
	if err := db.AutoMigrate(&model.PluginPlatformState{}, &model.UserPluginState{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	runtime, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime = runtime
	return svc, db
}

func TestInstallPluginForAdminRetryPersistsPlatformState(t *testing.T) {
	svc, db := newWP07PluginRetryService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	archive := wp07PluginRetryArchive(t)
	if err := db.Exec(`CREATE TRIGGER wp07_fail_plugin_state BEFORE INSERT ON plugin_platform_states BEGIN SELECT RAISE(ABORT, 'injected platform state failure'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallPluginForAdmin(admin, archive, "retry.yingce-plugin"); err == nil {
		t.Fatal("first install must fail when platform state cannot be saved")
	}
	if err := db.Exec(`DROP TRIGGER wp07_fail_plugin_state`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallPluginForAdmin(admin, archive, "retry.yingce-plugin"); err != nil {
		t.Fatalf("retry InstallPluginForAdmin() error = %v", err)
	}
	var state model.PluginPlatformState
	if err := db.First(&state, "plugin_id = ?", "wp07-retry").Error; err != nil {
		t.Fatalf("plugin platform state missing after retry: %v", err)
	}
	var audits int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("target_id = ? AND action = ?", "wp07-retry", "plugin.install").Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("plugin.install audit count = %d, want 1 after retry", audits)
	}
}

func TestUninstallPluginForAdminRetriesCleanupAfterStateDeleteFailure(t *testing.T) {
	svc, db := newWP07PluginRetryService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	archive := wp07PluginRetryArchive(t)
	if _, err := svc.InstallPluginForAdmin(admin, archive, "retry.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserPluginState{UserID: "u1", PluginID: "wp07-retry"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER wp07_fail_plugin_state_delete BEFORE DELETE ON plugin_platform_states BEGIN SELECT RAISE(ABORT, 'injected platform state delete failure'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.UninstallPluginForAdmin(admin, "wp07-retry"); err == nil {
		t.Fatal("first uninstall must fail when platform state delete fails")
	}
	if err := db.Exec(`DROP TRIGGER wp07_fail_plugin_state_delete`).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.UninstallPluginForAdmin(admin, "wp07-retry"); err != nil {
		t.Fatalf("retry UninstallPluginForAdmin() error = %v", err)
	}
	var states int64
	db.Model(&model.PluginPlatformState{}).Where("plugin_id = ?", "wp07-retry").Count(&states)
	if states != 0 {
		t.Fatalf("plugin platform state rows = %d, want 0", states)
	}
	var userStates int64
	db.Model(&model.UserPluginState{}).Where("plugin_id = ?", "wp07-retry").Count(&userStates)
	if userStates != 0 {
		t.Fatalf("user plugin state rows = %d, want 0", userStates)
	}
	var audits int64
	db.Model(&model.AdminAuditEvent{}).Where("target_id = ? AND action = ?", "wp07-retry", "plugin.uninstall").Count(&audits)
	if audits != 1 {
		t.Fatalf("plugin.uninstall audit count = %d, want 1", audits)
	}
}
