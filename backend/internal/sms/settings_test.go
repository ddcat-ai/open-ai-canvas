package sms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sender "github.com/casdoor/go-sms-sender"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type settingsTestHost struct {
	encryptErr bool
}

func (*settingsTestHost) RequireAdmin(actor *model.User) error {
	if actor == nil {
		return kernel.Unauthorized("login required")
	}
	if actor.Role != model.UserRoleAdmin || actor.Status != model.UserStatusActive {
		return kernel.Forbidden("admin required")
	}
	return nil
}
func (h *settingsTestHost) EncryptSecret(value string) (string, error) {
	if h.encryptErr {
		return "", errors.New("encryption unavailable")
	}
	if value == "" {
		return "", nil
	}
	return "enc:" + base64.StdEncoding.EncodeToString([]byte(value)), nil
}
func (*settingsTestHost) DecryptSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, "enc:") {
		return "", errors.New("invalid ciphertext")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "enc:"))
	return string(raw), err
}
func (*settingsTestHost) SettingsEncryptionKey() ([]byte, error) {
	return []byte("sms-test-encryption-key-32-bytes!!"), nil
}

func newSettingsTestService(t *testing.T) (*Service, *gorm.DB, *settingsTestHost, *model.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.SMSChannel{}, &model.SMSRecord{}, &model.NotificationQuota{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	host := &settingsTestHost{}
	svc := New(repository.New(db), host, func(string) (bool, error) { return true, nil })
	// Every test uses a local sender; no test can contact a real SMS provider.
	svc.send = func(context.Context, model.SMSChannel, Template, string, string, string, string) (sender.SendResult, error) {
		return sender.SendResult{State: "accepted"}, nil
	}
	admin := &model.User{ID: "sms-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	return svc, db, host, admin
}

func configuredSettingRequest() SettingRequest {
	return SettingRequest{
		Enabled: true, Provider: Aliyun, Risk: DefaultRisk(),
		Aliyun:  AliyunSetting{AccessKeyID: "aliyun-id", AccessKeySecret: "aliyun-secret", SignName: "SMS Test", TemplateCode: "SMS_12345"},
		Tencent: TencentSetting{SecretID: "tencent-id", SecretKey: "tencent-secret", SDKAppID: "1400000000", SignName: "SMS Test", TemplateID: "12345"},
	}
}

func TestSmsMissingSettingsPreserveNativeChannels(t *testing.T) {
	svc, db, _, admin := newSettingsTestService(t)
	setting, err := svc.AdminSetting(admin)
	if err != nil || setting.Enabled || setting.Risk != DefaultRisk() {
		t.Fatalf("empty settings: %+v %v", setting, err)
	}
	native, err := svc.SaveChannel(admin, "", ChannelRequest{
		Name: "Manually created", Provider: Aliyun, Enabled: true, DailyLimit: 25, Priority: 7,
		SignName: "Manual", AccessID: "manual-id", AccessKey: "manual-key", Templates: managedTemplates(Aliyun, "SMS_MANUAL"),
	})
	if err != nil {
		t.Fatal(err)
	}
	setting, err = svc.AdminSetting(admin)
	if err != nil || !setting.Enabled {
		t.Fatalf("native channel not reflected: %+v %v", setting, err)
	}
	policy, err := ReadPolicy(svc.repo)
	if err != nil || !policy.Enabled || policy.Risk != DefaultRisk() {
		t.Fatalf("default policy: %+v %v", policy, err)
	}
	if err := svc.SendCode(context.Background(), "bind", "13800138000", "123456"); err != nil {
		t.Fatalf("native channel blocked: %v", err)
	}
	var count int64
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", SettingKey).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("reading created a switch: %d %v", count, err)
	}
	if err := db.First(&model.SMSChannel{}, "id = ?", native.ID).Error; err != nil {
		t.Fatal(err)
	}
}

func TestManagedSmsPasswordResetAvailability(t *testing.T) {
	svc, _, _, admin := newSettingsTestService(t)
	req := configuredSettingRequest()
	for _, enabled := range []bool{true, false} {
		req.Enabled = enabled
		if _, err := svc.UpdateSetting(admin, req); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.Available("password_reset"); err != nil || got != enabled {
			t.Fatalf("password reset availability=%v want=%v err=%v", got, enabled, err)
		}
	}
}

func TestSmsSettingsRetainSecretsAndManualChannels(t *testing.T) {
	svc, db, _, admin := newSettingsTestService(t)
	native, err := svc.SaveChannel(admin, "", ChannelRequest{
		Name: "Manually created", Provider: Tencent, Enabled: true, DailyLimit: 25, Priority: 7,
		SignName: "Manual", AppID: "1400000001", AccessID: "manual-id", AccessKey: "manual-key", Templates: managedTemplates(Tencent, "MANUAL"),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := configuredSettingRequest()
	initial, err := svc.UpdateSetting(admin, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Aliyun.AccessKeySecret, req.Tencent.SecretKey, req.Provider = "", "", Tencent
	switched, err := svc.UpdateSetting(admin, req)
	if err != nil || !switched.Aliyun.HasAccessKeySecret || !switched.Tencent.HasSecretKey {
		t.Fatalf("secret retention: %+v %v", switched, err)
	}
	req.Enabled = false
	disabled, err := svc.UpdateSetting(admin, req)
	if err != nil || disabled.Enabled || !disabled.Aliyun.HasAccessKeySecret || !disabled.Tencent.HasSecretKey || !disabled.CreatedAt.Equal(initial.CreatedAt) {
		t.Fatalf("disable lost configuration: %+v %v", disabled, err)
	}
	got, err := svc.repo.SMSChannel(native.ID)
	if err != nil || !got.Enabled || got.Version != native.Version || got.Credentials != native.Credentials {
		t.Fatalf("manual channel changed: %+v %v", got, err)
	}
	var managed []model.SMSChannel
	if err := db.Where("id <> ?", native.ID).Find(&managed).Error; err != nil || len(managed) != 2 {
		t.Fatalf("managed channels: %+v %v", managed, err)
	}
	for _, row := range managed {
		if row.Enabled {
			t.Fatal("disabled managed channel is still enabled")
		}
		if _, err := svc.SaveChannel(admin, row.ID, ChannelRequest{}); err == nil {
			t.Fatal("managed channel can be edited outside its settings")
		}
		if err := svc.DeleteChannel(admin, row.ID); err == nil {
			t.Fatal("managed channel can be deleted outside its settings")
		}
	}
	if available, err := svc.Available("bind"); err != nil || available {
		t.Fatalf("global switch ignored by availability: %v %v", available, err)
	}
	sent := false
	svc.send = func(context.Context, model.SMSChannel, Template, string, string, string, string) (sender.SendResult, error) {
		sent = true
		return sender.SendResult{State: "accepted"}, nil
	}
	if err := svc.SendCode(context.Background(), "bind", "13800138000", "123456"); err == nil || sent {
		t.Fatalf("global switch ignored by send: sent=%v err=%v", sent, err)
	}
	raw, _ := json.Marshal(disabled)
	if strings.Contains(string(raw), "aliyun-secret") || strings.Contains(string(raw), "tencent-secret") || strings.Contains(string(raw), "managedChannelIds") {
		t.Fatalf("response exposes secrets: %s", raw)
	}
	stored, err := svc.repo.SystemSetting(SettingKey)
	if err != nil || strings.Contains(stored.ValueJSON, "aliyun-secret") || strings.Contains(stored.ValueJSON, "tencent-secret") {
		t.Fatalf("unencrypted setting: %+v %v", stored, err)
	}
}

func TestSmsInvalidSettingsDoNotChangeSavedConfiguration(t *testing.T) {
	svc, _, host, admin := newSettingsTestService(t)
	if _, err := svc.UpdateSetting(admin, configuredSettingRequest()); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.repo.SystemSetting(SettingKey)
	for _, tc := range []struct {
		name   string
		change func(*SettingRequest)
	}{
		{"missing risk", func(req *SettingRequest) { req.Risk = RiskSetting{} }},
		{"invalid provider", func(req *SettingRequest) { req.Provider = "smtp" }},
		{"too few attempts", func(req *SettingRequest) { req.Risk.MaxVerifyAttempts = -1 }},
		{"too many attempts", func(req *SettingRequest) { req.Risk.MaxVerifyAttempts = 11 }},
		{"short cooldown", func(req *SettingRequest) { req.Risk.SendIntervalSeconds = 29 }},
		{"high cooldown", func(req *SettingRequest) { req.Risk.SendIntervalSeconds = 601 }},
		{"high daily limit", func(req *SettingRequest) { req.Risk.DailySendLimit = 101 }},
		{"newline signature", func(req *SettingRequest) { req.Aliyun.SignName = "bad\nsign" }},
		{"changed ID without key", func(req *SettingRequest) { req.Aliyun.AccessKeyID = "new-id"; req.Aliyun.AccessKeySecret = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := configuredSettingRequest()
			tc.change(&req)
			if _, err := svc.UpdateSetting(admin, req); err == nil {
				t.Fatal("invalid setting accepted")
			}
			after, _ := svc.repo.SystemSetting(SettingKey)
			if after.ValueJSON != before.ValueJSON || !after.UpdatedAt.Equal(before.UpdatedAt) {
				t.Fatal("invalid save changed stored setting")
			}
		})
	}
	host.encryptErr = true
	req := configuredSettingRequest()
	req.Risk.DailySendLimit = 3
	if _, err := svc.UpdateSetting(admin, req); err == nil {
		t.Fatal("failed encryption accepted")
	}
	after, _ := svc.repo.SystemSetting(SettingKey)
	if after.ValueJSON != before.ValueJSON || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("failed encryption changed stored setting")
	}
}

func TestSmsSettingsRequireAdmin(t *testing.T) {
	svc, db, _, _ := newSettingsTestService(t)
	for _, actor := range []*model.User{nil, {ID: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}, {ID: "disabled-admin", Role: model.UserRoleAdmin, Status: model.UserStatusDisabled}} {
		if _, err := svc.AdminSetting(actor); err == nil {
			t.Fatal("settings readable without active administrator")
		}
		if _, err := svc.UpdateSetting(actor, configuredSettingRequest()); err == nil {
			t.Fatal("settings writable without active administrator")
		}
		if _, err := svc.TestSetting(actor, context.Background(), TestSettingRequest{}, "123456"); err == nil {
			t.Fatal("test allowed without active administrator")
		}
	}
	var count int64
	if err := db.Model(&model.SystemSetting{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unauthorized settings write: %d %v", count, err)
	}
}

func TestSmsDraftTestsUseSenderAndPersistSafeAcceptanceRecords(t *testing.T) {
	for _, state := range []string{"accepted", "rejected", "unknown"} {
		t.Run(state, func(t *testing.T) {
			svc, db, _, admin := newSettingsTestService(t)
			req := configuredSettingRequest()
			if _, err := svc.UpdateSetting(admin, req); err != nil {
				t.Fatal(err)
			}
			before, _ := svc.repo.SystemSetting(SettingKey)
			var gotChannel model.SMSChannel
			var gotTemplate Template
			calls := 0
			svc.send = func(_ context.Context, row model.SMSChannel, tmpl Template, id, key, phone, code string) (sender.SendResult, error) {
				calls++
				gotChannel, gotTemplate = row, tmpl
				if id != "aliyun-id" || key != "aliyun-secret" || phone != "+8613800138000" || code != "654321" {
					t.Fatalf("wrong sender input: %q %q %q %q", id, key, phone, code)
				}
				return sender.SendResult{State: state, RequestID: "request_test", MessageID: "message_test", Code: "secret 654321 13800138000"}, nil
			}
			draft := req.Aliyun
			draft.AccessKeySecret, draft.TemplateCode, draft.SignName = "", "SMS_DRAFT", "Draft Sign"
			record, err := svc.TestSetting(admin, context.Background(), TestSettingRequest{Phone: "+8613800138000", Provider: Aliyun, Aliyun: draft}, "654321")
			if (err == nil) != (state == "accepted") || record == nil || record.State != state || calls != 1 {
				t.Fatalf("acceptance handling: record=%+v err=%v calls=%d", record, err, calls)
			}
			if gotChannel.SignName != draft.SignName || gotTemplate.TemplateID != draft.TemplateCode {
				t.Fatal("draft was replaced by saved configuration")
			}
			var stored model.SMSRecord
			if err := db.First(&stored, "id = ?", record.ID).Error; err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(stored)
			if stored.State != state || stored.ErrorCode != "" || stored.Purpose != "test:login" || stored.TargetHash == "" || strings.Contains(string(raw), "654321") || strings.Contains(string(raw), "13800138000") || strings.Contains(string(raw), "aliyun-secret") {
				t.Fatalf("unsafe or incorrect record: %s", raw)
			}
			var tickets int64
			if err := db.Model(&model.NotificationQuota{}).Where("key LIKE ?", "auth-%").Count(&tickets).Error; err != nil || tickets != 0 {
				t.Fatalf("test consumed recipient quota: %d %v", tickets, err)
			}
			after, _ := svc.repo.SystemSetting(SettingKey)
			if before.ValueJSON != after.ValueJSON || !before.UpdatedAt.Equal(after.UpdatedAt) {
				t.Fatal("draft test persisted configuration")
			}
		})
	}
}

func TestSmsDraftTestDoesNotReuseAnotherProvidersKey(t *testing.T) {
	svc, _, _, admin := newSettingsTestService(t)
	req := configuredSettingRequest()
	req.Tencent = TencentSetting{}
	if _, err := svc.UpdateSetting(admin, req); err != nil {
		t.Fatal(err)
	}
	draft := TestSettingRequest{Phone: "13800138000", Provider: Tencent, Tencent: configuredSettingRequest().Tencent}
	draft.Tencent.SecretKey = ""
	if _, err := svc.TestSetting(admin, context.Background(), draft, "123456"); err == nil {
		t.Fatal("test reused another provider's secret")
	}
	draft = TestSettingRequest{Phone: "13800138000", Provider: Aliyun, Aliyun: req.Aliyun}
	draft.Aliyun.AccessKeyID, draft.Aliyun.AccessKeySecret = "changed-id", ""
	if _, err := svc.TestSetting(admin, context.Background(), draft, "123456"); err == nil {
		t.Fatal("test reused old key with changed ID")
	}
}

func TestSmsAtomicSaveRollsBackChannelsOnAuditFailure(t *testing.T) {
	svc, db, _, admin := newSettingsTestService(t)
	if _, err := svc.UpdateSetting(admin, configuredSettingRequest()); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.repo.SystemSetting(SettingKey)
	channels, _ := svc.repo.SMSChannels()
	if err := db.Callback().Create().Before("gorm:create").Register("sms-test-audit-failure", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "admin_audit_events" {
			tx.AddError(errors.New("audit unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	req := configuredSettingRequest()
	req.Provider, req.Risk.DailySendLimit = Tencent, 3
	event := &model.AdminAuditEvent{ID: kernel.NewID(), ActorUserID: admin.ID, CreatedAt: time.Now()}
	if _, err := svc.UpdateSetting(admin, req, event); err == nil {
		t.Fatal("audit failure accepted")
	}
	after, _ := svc.repo.SystemSetting(SettingKey)
	afterChannels, _ := svc.repo.SMSChannels()
	if before.ValueJSON != after.ValueJSON || !before.UpdatedAt.Equal(after.UpdatedAt) || len(afterChannels) != len(channels) {
		t.Fatal("failed atomic save changed settings or channels")
	}
	for i, beforeChannel := range channels {
		afterChannel := afterChannels[i]
		if beforeChannel.ID != afterChannel.ID || beforeChannel.Version != afterChannel.Version || beforeChannel.Enabled != afterChannel.Enabled || beforeChannel.Credentials != afterChannel.Credentials {
			t.Fatal("failed atomic save changed a channel")
		}
	}
}
