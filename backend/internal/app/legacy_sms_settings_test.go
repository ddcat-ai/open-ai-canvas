package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

func seedLegacySMSSetting(t *testing.T, svc *Service, db *gorm.DB, actor *model.User) *model.SystemSetting {
	t.Helper()
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	actor.Username = "legacy-sms-admin"
	actor.PasswordHash = "test-only"
	if err := db.Create(actor).Error; err != nil {
		t.Fatal(err)
	}
	req := smsAppSettingRequest()
	var err error
	req.Aliyun.AccessKeySecret, err = svc.encryptSettingSecret(req.Aliyun.AccessKeySecret)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	setting := &model.SystemSetting{Key: sms.SettingKey, ValueJSON: string(raw), UpdatedBy: actor.ID}
	if err := db.Create(setting).Error; err != nil {
		t.Fatal(err)
	}
	return setting
}

func TestLegacySMSMigrationPreservesCredentialsPolicyAndIsIdempotent(t *testing.T) {
	svc, db, actor := newSmsSettingsAppTestService(t)
	seedLegacySMSSetting(t, svc, db, actor)
	const policy = `{"smsLogin":true,"smsRegistration":false,"emailRegistration":false}`
	if err := db.Create(&model.SystemSetting{Key: "auth_verification_policy", ValueJSON: policy}).Error; err != nil {
		t.Fatal(err)
	}
	keyBefore, err := os.ReadFile(filepath.Join(svc.dataDir, ".settings-key"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || !report.Needed || !report.Migrated {
		t.Fatalf("migration failed: %+v %v", report, err)
	}
	available, err := svc.smsDomain().Available("login")
	if err != nil || !available {
		t.Fatalf("migrated provider unavailable: %v %v", available, err)
	}
	stored, err := svc.repo.SystemSetting(sms.SettingKey)
	if err != nil || !strings.Contains(stored.ValueJSON, "managedChannelIds") || strings.Contains(stored.ValueJSON, "sms-sensitive-test-key") {
		t.Fatal("managed mapping missing or plaintext credential persisted")
	}
	public, err := svc.AdminSmsSetting(actor)
	if err != nil || !public.Enabled || !public.Aliyun.HasAccessKeySecret || public.Aliyun.TemplateCode != "SMS_TEST" {
		t.Fatalf("settings not retained: %v", err)
	}
	channels, err := svc.repo.SMSChannels()
	if err != nil || len(channels) != 1 || !channels[0].Enabled || strings.Contains(channels[0].Credentials, "sms-sensitive-test-key") {
		t.Fatal("managed channel not retained or credential unencrypted")
	}
	afterPolicy, err := svc.repo.SystemSetting("auth_verification_policy")
	if err != nil || afterPolicy.ValueJSON != policy {
		t.Fatal("SMS migration changed authentication policy")
	}
	keyAfter, err := os.ReadFile(filepath.Join(svc.dataDir, ".settings-key"))
	if err != nil || string(keyBefore) != string(keyAfter) {
		t.Fatal("encryption key changed")
	}
	second, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || second.Needed || second.Migrated {
		t.Fatalf("second migration was not a no-op: %+v %v", second, err)
	}
	storedAfter, err := svc.repo.SystemSetting(sms.SettingKey)
	if err != nil || storedAfter.ValueJSON != stored.ValueJSON || !storedAfter.UpdatedAt.Equal(stored.UpdatedAt) {
		t.Fatal("repeated migration rewrote settings")
	}
	var audits, sends int64
	if err := db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil || audits != 1 {
		t.Fatalf("migration audit duplicated: %d %v", audits, err)
	}
	if err := db.Model(&model.SMSRecord{}).Count(&sends).Error; err != nil || sends != 0 {
		t.Fatalf("migration attempted SMS delivery: %d %v", sends, err)
	}
}

func TestLegacySMSMigrationRefusesMissingKeyWithoutRecreatingIt(t *testing.T) {
	svc, db, actor := newSmsSettingsAppTestService(t)
	before := seedLegacySMSSetting(t, svc, db, actor)
	keyPath := filepath.Join(svc.dataDir, ".settings-key")
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.MigrateLegacySMSSetting(true); err == nil {
		t.Fatal("migration accepted a missing encryption key")
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatal("a replacement key was created")
	}
	after, err := svc.repo.SystemSetting(sms.SettingKey)
	if err != nil || after.ValueJSON != before.ValueJSON {
		t.Fatal("failed migration changed original configuration")
	}
	channels, err := svc.repo.SMSChannels()
	if err != nil || len(channels) != 0 {
		t.Fatal("failed migration created a channel")
	}
}

func TestLegacySMSMigrationRequiresTheOriginalActiveAdministrator(t *testing.T) {
	svc, db, actor := newSmsSettingsAppTestService(t)
	seedLegacySMSSetting(t, svc, db, actor)
	if err := db.Model(actor).Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.MigrateLegacySMSSetting(true); err == nil {
		t.Fatal("migration created an artificial administrator")
	}
	var count int64
	if err := db.Model(&model.SMSChannel{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed authorization changed channels")
	}
}

func TestLegacySMSMigrationLeavesDisabledEmptyConfigurationAlone(t *testing.T) {
	svc, db, _ := newSmsSettingsAppTestService(t)
	const empty = `{"enabled":false,"provider":"aliyun","aliyun":{},"tencent":{}}`
	if err := db.Create(&model.SystemSetting{Key: sms.SettingKey, ValueJSON: empty}).Error; err != nil {
		t.Fatal(err)
	}
	report, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || report.Needed || report.Migrated || report.LegacyPolicyInitialized {
		t.Fatalf("disabled empty configuration was not a no-op: %+v %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(svc.dataDir, ".settings-key")); !os.IsNotExist(err) {
		t.Fatal("empty configuration caused a replacement key to be created")
	}
}

func TestLegacySMSMigrationRestoresOnlyMissingLegacyRegistrationPolicy(t *testing.T) {
	svc, db, actor := newSmsSettingsAppTestService(t)
	seedLegacySMSSetting(t, svc, db, actor)
	if err := db.Create(&model.SystemSetting{Key: "email", ValueJSON: `{"enabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	report, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || !report.Migrated || !report.LegacyPolicyInitialized {
		t.Fatalf("legacy policy was not initialized: %+v %v", report, err)
	}
	policy, err := svc.AdminVerificationPolicy(actor)
	if err != nil || !policy.SMSRegistration || !policy.EmailRegistration || policy.SMSLogin || policy.EmailLogin || policy.SMSAndEmailRegistration {
		t.Fatalf("legacy registration choices changed: %+v %v", policy, err)
	}
	user, err := svc.repo.User(actor.ID)
	if err != nil || user.PhoneVerifiedAt != nil || user.EmailVerifiedAt != nil {
		t.Fatal("migration marked unverified contacts as verified")
	}
	second, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || second.Migrated || second.LegacyPolicyInitialized {
		t.Fatal("repeated migration changed the policy")
	}
}

func TestLegacySMSMigrationDoesNotEnableUnverifiedRegistration(t *testing.T) {
	svc, db, actor := newSmsSettingsAppTestService(t)
	setting := seedLegacySMSSetting(t, svc, db, actor)
	var value sms.SettingRequest
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		t.Fatal(err)
	}
	value.Enabled = false
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(setting).Update("value_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.MigrateLegacySMSSetting(true); err != nil {
		t.Fatal(err)
	}
	policy, err := svc.AdminVerificationPolicy(actor)
	if err != nil || policy.SMSRegistration || !policy.EmailRegistration || policy.SMSLogin || policy.EmailLogin {
		t.Fatal("disabled delivery services must not enable unverified registration")
	}
}

func TestLegacySMSPostgresMigrationWithSingleConnection(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to isolated PostgreSQL fixture")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	schema := "legacy_sms_" + strings.ReplaceAll(newID(), "-", "")
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Exec("SET search_path TO public").Error
		_ = db.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		_ = sqlDB.Close()
	})
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.SystemSetting{}, &model.SMSChannel{}, &model.SMSRecord{},
		&model.NotificationQuota{}, &model.PluginPlatformState{}, &model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir())
	actor := &model.User{ID: "pg-legacy-sms-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	seedLegacySMSSetting(t, svc, db, actor)
	if err := svc.repo.WithSMSConfigurationLock(func(repo *repository.Repository) error {
		first, err := repo.SystemSettingOptional(sms.SettingKey)
		if err != nil || first == nil {
			t.Fatal("locked connection could not read the original SMS setting")
		}
		policy, err := repo.SystemSettingOptional("auth_verification_policy")
		if err != nil || policy != nil {
			t.Fatal("locked connection did not isolate the missing policy query")
		}
		again, err := repo.SystemSettingOptional(sms.SettingKey)
		if err != nil || again == nil || again.ValueJSON != first.ValueJSON {
			t.Fatal("locked connection retained a previous setting query condition")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	report, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || !report.Migrated || !report.LegacyPolicyInitialized {
		t.Fatalf("single-connection migration failed: %+v %v", report, err)
	}
	second, err := svc.MigrateLegacySMSSetting(true)
	if err != nil || second.Needed || second.Migrated || second.LegacyPolicyInitialized {
		t.Fatal("PostgreSQL migration was not idempotent")
	}
	var sends, audits int64
	if err := db.Model(&model.SMSRecord{}).Count(&sends).Error; err != nil || sends != 0 {
		t.Fatal("offline migration attempted SMS delivery")
	}
	if err := db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil || audits != 2 {
		t.Fatal("offline migration audit was missing or duplicated")
	}
	req := smsAppSettingRequest()
	req.Aliyun.AccessKeySecret = ""
	req.Provider = sms.Tencent
	req.Tencent = sms.TencentSetting{
		SecretID: "pg-tencent-id", SecretKey: "pg-tencent-test-key",
		SDKAppID: "pg-test-app", SignName: "PG Test", TemplateID: "PG_TEST",
	}
	t.Run("settings-save", func(t *testing.T) {
		view, err := svc.UpdateSmsSetting(actor, req)
		if err != nil || view == nil || view.Provider != sms.Tencent || !view.Tencent.HasSecretKey || !view.Aliyun.HasAccessKeySecret {
			t.Fatalf("PostgreSQL provider change failed: %v", err)
		}
		channels, err := svc.repo.SMSChannels()
		if err != nil || len(channels) != 2 {
			t.Fatal("PostgreSQL provider change lost a managed channel")
		}
		for _, channel := range channels {
			if channel.Enabled != (channel.Provider == sms.Tencent) {
				t.Fatal("PostgreSQL provider change left the wrong channel enabled")
			}
		}
	})
	t.Run("platform-toggle", func(t *testing.T) {
		for _, enabled := range []bool{false, true} {
			if _, err := svc.SetPluginPlatformAvailability(actor, sms.PluginTencent, enabled); err != nil {
				t.Fatalf("single-connection plugin toggle failed: %v", err)
			}
			platform, err := svc.repo.PluginPlatformState(sms.PluginTencent)
			runtime, exists := runtimePluginByID(svc.Plugins(), sms.PluginTencent)
			if err != nil || platform == nil || platform.Available != enabled || !exists || (runtime.Status == "enabled") != enabled {
				t.Fatal("PostgreSQL plugin toggle did not retain its state")
			}
		}
	})
	t.Run("audit-rollback", func(t *testing.T) {
		if _, err := svc.SetPluginPlatformAvailability(actor, sms.PluginTencent, false); err != nil {
			t.Fatal(err)
		}
		before, err := svc.repo.SystemSetting(sms.SettingKey)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Callback().Create().Before("gorm:create").Register("pg-sms-audit-failure", func(tx *gorm.DB) {
			if event, ok := tx.Statement.Dest.(*model.AdminAuditEvent); ok && event.Action == "sms.settings.update" {
				tx.AddError(errors.New("isolated SMS audit failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Callback().Create().Remove("pg-sms-audit-failure") })
		req.Tencent.TemplateID = "PG_FAILED_UPDATE"
		if _, err := svc.UpdateSmsSetting(actor, req); err == nil {
			t.Fatal("PostgreSQL setting update accepted a failed audit")
		}
		after, err := svc.repo.SystemSetting(sms.SettingKey)
		if err != nil || after.ValueJSON != before.ValueJSON || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatal("PostgreSQL audit failure changed the SMS setting")
		}
		platform, err := svc.repo.PluginPlatformState(sms.PluginTencent)
		runtime, exists := runtimePluginByID(svc.Plugins(), sms.PluginTencent)
		if err != nil || platform == nil || platform.Available || !exists || runtime.Status == "enabled" {
			t.Fatal("PostgreSQL audit failure did not restore the plugin state")
		}
		channels, err := svc.repo.SMSChannels()
		if err != nil || len(channels) != 2 {
			t.Fatal("PostgreSQL audit failure changed managed channels")
		}
		for _, channel := range channels {
			if strings.Contains(channel.TemplatesJSON, "PG_FAILED_UPDATE") {
				t.Fatal("PostgreSQL audit failure persisted the rejected template")
			}
		}
	})
}
