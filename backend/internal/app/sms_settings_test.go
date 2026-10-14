package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

func newSmsSettingsAppTestService(t *testing.T) (*Service, *gorm.DB, *model.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.SMSChannel{}, &model.SMSRecord{}, &model.NotificationQuota{}, &model.PluginPlatformState{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	svc := New(repository.New(db), t.TempDir())
	admin := &model.User{ID: "sms-settings-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	return svc, db, admin
}

func smsAppSettingRequest() SmsSettingRequest {
	return SmsSettingRequest{
		Enabled: true, Provider: sms.Aliyun, Risk: sms.DefaultRisk(),
		Aliyun: sms.AliyunSetting{AccessKeyID: "sms-test-id", AccessKeySecret: "sms-sensitive-test-key", SignName: "SMS Test", TemplateCode: "SMS_TEST"},
	}
}

func TestSmsSettingEnablesOnlySelectedPluginAndPreservesAuthPolicy(t *testing.T) {
	svc, db, admin := newSmsSettingsAppTestService(t)
	authPolicy := `{"smsLogin":false,"smsRegistration":false,"emailRegistration":true}`
	if err := db.Create(&model.SystemSetting{Key: "auth_verification_policy", ValueJSON: authPolicy}).Error; err != nil {
		t.Fatal(err)
	}
	tencentBefore, exists := runtimePluginByID(svc.Plugins(), sms.PluginTencent)
	if !exists {
		t.Fatal("missing Tencent plugin")
	}
	result, err := svc.UpdateSmsSetting(admin, smsAppSettingRequest())
	if err != nil || !result.Enabled || !result.Aliyun.HasAccessKeySecret {
		t.Fatalf("save failed: %+v %v", result, err)
	}
	aliyunAfter, exists := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
	if !exists || aliyunAfter.Status != "enabled" {
		t.Fatal("selected plugin not enabled")
	}
	tencentAfter, _ := runtimePluginByID(svc.Plugins(), sms.PluginTencent)
	if tencentAfter.Status != tencentBefore.Status {
		t.Fatal("inactive provider plugin changed")
	}
	available, err := svc.smsDomain().Available("bind")
	if err != nil || !available {
		t.Fatalf("managed channel unavailable: %v %v", available, err)
	}
	after, err := svc.repo.SystemSetting("auth_verification_policy")
	if err != nil || after.ValueJSON != authPolicy {
		t.Fatalf("SMS save changed authentication policy: %+v %v", after, err)
	}
	stored, err := svc.repo.SystemSetting(sms.SettingKey)
	if err != nil || strings.Contains(stored.ValueJSON, "sms-sensitive-test-key") {
		t.Fatalf("setting key stored in plaintext: %+v %v", stored, err)
	}
	channels, err := svc.repo.SMSChannels()
	if err != nil || len(channels) != 1 || strings.Contains(channels[0].Credentials, "sms-sensitive-test-key") {
		t.Fatalf("channel key stored in plaintext: %+v %v", channels, err)
	}
	var audit model.AdminAuditEvent
	if err := db.First(&audit, "action = ?", "sms.settings.update").Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audit.MetadataJSON, "sms-sensitive-test-key") || strings.Contains(audit.MetadataJSON, "sms-test-id") {
		t.Fatal("audit exposes SMS credentials")
	}
}

func TestSmsSettingFailedSaveRestoresPluginAndAllDatabaseChanges(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial-state", true: "runtime-enabled-platform-disabled"}[mixed], func(t *testing.T) {
			svc, db, admin := newSmsSettingsAppTestService(t)
			req := smsAppSettingRequest()
			req.Enabled = false
			if _, err := svc.UpdateSmsSetting(admin, req); err != nil {
				t.Fatal(err)
			}
			if mixed {
				if _, err := svc.SetPluginEnabled(sms.PluginAliyun, true); err != nil {
					t.Fatal(err)
				}
				if err := svc.repo.SavePluginPlatformState(&model.PluginPlatformState{PluginID: sms.PluginAliyun, Available: false, UpdatedBy: "previous-admin"}); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := svc.repo.SystemSetting(sms.SettingKey)
			channelsBefore, _ := svc.repo.SMSChannels()
			pluginBefore, _ := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
			platformBefore, _ := svc.repo.PluginPlatformState(sms.PluginAliyun)
			if err := db.Callback().Create().Before("gorm:create").Register("sms-app-audit-failure", func(tx *gorm.DB) {
				if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "admin_audit_events" {
					tx.AddError(errors.New("audit store unavailable"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			req.Enabled = true
			if _, err := svc.UpdateSmsSetting(admin, req); err == nil {
				t.Fatal("save succeeded despite failed audit")
			}
			after, _ := svc.repo.SystemSetting(sms.SettingKey)
			channelsAfter, _ := svc.repo.SMSChannels()
			pluginAfter, _ := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
			platformAfter, _ := svc.repo.PluginPlatformState(sms.PluginAliyun)
			if after.ValueJSON != before.ValueJSON || !after.UpdatedAt.Equal(before.UpdatedAt) ||
				len(channelsAfter) != len(channelsBefore) || channelsAfter[0].Enabled || channelsAfter[0].Version != channelsBefore[0].Version {
				t.Fatal("failed save changed SMS configuration")
			}
			if pluginAfter.Status != pluginBefore.Status {
				t.Fatalf("failed save changed runtime: before=%s after=%s", pluginBefore.Status, pluginAfter.Status)
			}
			if (platformBefore == nil) != (platformAfter == nil) ||
				(platformBefore != nil && (platformBefore.Available != platformAfter.Available || platformBefore.UpdatedBy != platformAfter.UpdatedBy)) {
				t.Fatalf("failed save changed platform state: before=%+v after=%+v", platformBefore, platformAfter)
			}
		})
	}
}

func TestSmsSettingInvalidInputDoesNotActivatePlugin(t *testing.T) {
	svc, _, admin := newSmsSettingsAppTestService(t)
	before, _ := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
	req := smsAppSettingRequest()
	req.Aliyun.AccessKeySecret = ""
	if _, err := svc.UpdateSmsSetting(admin, req); err == nil {
		t.Fatal("incomplete configuration accepted")
	}
	after, _ := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
	if after.Status != before.Status {
		t.Fatal("validation failure enabled a plugin")
	}
	platform, err := svc.repo.PluginPlatformState(sms.PluginAliyun)
	if err != nil || platform != nil {
		t.Fatalf("validation failure wrote plugin state: %+v %v", platform, err)
	}
}

func TestSmsConcurrentSaveFailureDoesNotUndoAnotherServicesSuccessfulEnable(t *testing.T) {
	svc, db, admin := newSmsSettingsAppTestService(t)
	req := smsAppSettingRequest()
	req.Enabled = false
	if _, err := svc.UpdateSmsSetting(admin, req); err != nil {
		t.Fatal(err)
	}
	secondService := New(svc.repo, svc.dataDir)
	secondAdmin := &model.User{ID: "second-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	firstInsideSave := make(chan struct{})
	releaseFirst := make(chan struct{})
	firstDone := make(chan error, 1)
	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	if err := db.Callback().Create().Before("gorm:create").Register("sms-concurrent-save", func(tx *gorm.DB) {
		event, ok := tx.Statement.Dest.(*model.AdminAuditEvent)
		if !ok || event.Action != "sms.settings.update" {
			return
		}
		if event.ActorUserID == admin.ID {
			close(firstInsideSave)
			<-releaseFirst
		} else if event.ActorUserID == secondAdmin.ID {
			tx.AddError(errors.New("second save failed"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	req.Enabled = true
	go func() {
		_, err := svc.UpdateSmsSetting(admin, req)
		firstDone <- err
	}()
	select {
	case <-firstInsideSave:
	case err := <-firstDone:
		t.Fatalf("first save failed before barrier: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("first save did not reach audit barrier")
	}
	go func() {
		close(secondStarted)
		_, err := secondService.UpdateSmsSetting(secondAdmin, req)
		secondDone <- err
	}()
	<-secondStarted
	select {
	case err := <-secondDone:
		close(releaseFirst)
		t.Fatalf("second save bypassed configuration lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseFirst)
	if err := <-firstDone; err != nil {
		t.Fatalf("first save failed: %v", err)
	}
	if err := <-secondDone; err == nil {
		t.Fatal("second save unexpectedly succeeded")
	}
	for _, instance := range []*Service{svc, secondService} {
		available, err := instance.smsDomain().Available("bind")
		if err != nil || !available {
			t.Fatalf("failed save undid successful enable: available=%v err=%v", available, err)
		}
		plugin, exists := runtimePluginByID(instance.Plugins(), sms.PluginAliyun)
		if !exists || plugin.Status != "enabled" {
			t.Fatal("failed save restored a stale disabled runtime snapshot")
		}
	}
	setting, err := svc.AdminSmsSetting(admin)
	if err != nil || !setting.Enabled {
		t.Fatalf("successful configuration lost: %+v %v", setting, err)
	}
	platform, err := svc.repo.PluginPlatformState(sms.PluginAliyun)
	if err != nil || platform == nil || !platform.Available {
		t.Fatalf("successful provider enable lost: %+v %v", platform, err)
	}
}

func TestSmsFailedSaveAndPluginToggleShareConfigurationLock(t *testing.T) {
	svc, db, admin := newSmsSettingsAppTestService(t)
	req := smsAppSettingRequest()
	req.Enabled = false
	if _, err := svc.UpdateSmsSetting(admin, req); err != nil {
		t.Fatal(err)
	}
	firstInsideSave := make(chan struct{})
	releaseFirst := make(chan struct{})
	saveDone := make(chan error, 1)
	toggleDone := make(chan error, 1)
	if err := db.Callback().Create().Before("gorm:create").Register("sms-save-toggle-interleave", func(tx *gorm.DB) {
		event, ok := tx.Statement.Dest.(*model.AdminAuditEvent)
		if ok && event.Action == "sms.settings.update" {
			close(firstInsideSave)
			<-releaseFirst
			tx.AddError(errors.New("SMS settings audit failed"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	req.Enabled = true
	go func() {
		_, err := svc.UpdateSmsSetting(admin, req)
		saveDone <- err
	}()
	select {
	case <-firstInsideSave:
	case err := <-saveDone:
		t.Fatalf("save failed before barrier: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("save did not reach audit barrier")
	}
	go func() {
		_, err := svc.SetPluginPlatformAvailability(admin, sms.PluginAliyun, true)
		toggleDone <- err
	}()
	select {
	case err := <-toggleDone:
		close(releaseFirst)
		t.Fatalf("plugin toggle bypassed settings lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseFirst)
	if err := <-saveDone; err == nil {
		t.Fatal("failed SMS settings audit accepted")
	}
	if err := <-toggleDone; err != nil {
		t.Fatalf("plugin toggle failed: %v", err)
	}
	plugin, _ := runtimePluginByID(svc.Plugins(), sms.PluginAliyun)
	platform, err := svc.repo.PluginPlatformState(sms.PluginAliyun)
	if err != nil || platform == nil || !platform.Available || plugin.Status != "enabled" {
		t.Fatalf("settings rollback undid plugin toggle: plugin=%s platform=%+v err=%v", plugin.Status, platform, err)
	}
	setting, err := svc.AdminSmsSetting(admin)
	if err != nil || setting.Enabled {
		t.Fatalf("failed save changed the global switch: %+v %v", setting, err)
	}
}
