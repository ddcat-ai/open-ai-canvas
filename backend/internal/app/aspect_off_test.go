package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

// withAspectsOff 临时关掉指定切面（改写包级开关表），返回恢复函数。
//
// 四个切面共用这一个开关来源（CANVAS_ASPECTS_OFF），测试与部署走同一条路径。
func withAspectsOff(t *testing.T, names ...string) func() {
	t.Helper()
	original := aspectsOff
	next := make(map[string]bool, len(original)+len(names))
	for name, off := range original {
		next[name] = off
	}
	for _, name := range names {
		next[name] = true
	}
	aspectsOff = next
	return func() { aspectsOff = original }
}

// TestNotifyAspect 断言通知切面的形态与「关掉它主流程仍跑通」：
// 默认沿用 auth 内置 SMTP 与短信域（现状行为）；关掉后邮件明确跳过、短信明确不可用，
// 注册验证码与找回密码验证码两条主流程仍然返回成功，只是不发信。
//
// 反例：若关掉切面后邮件投递报错（主流程被打断），或默认实现改成接管邮件投递
// （丢掉 HTML 正文等现状行为），本用例会失败。
func TestNotifyAspect(t *testing.T) {
	t.Run("default_keeps_builtin_delivery", func(t *testing.T) {
		svc := &Service{}
		aspect := svc.notifyAspectFor()
		if _, ok := aspect.(liveNotify); !ok {
			t.Fatalf("默认装配 = %T, want liveNotify（现状行为）", aspect)
		}
		if aspect.MailSender() != nil {
			t.Fatal("默认实现必须返回 nil 投递函数：邮件继续走 auth 内置 SMTP")
		}
		if !aspect.Enabled() {
			t.Fatal("默认实现必须报告切面开启")
		}
		if aspect.SMSDelivery() == nil {
			t.Fatal("默认实现必须装配短信域")
		}
	})

	t.Run("aspect_off_skips_delivery_explicitly", func(t *testing.T) {
		restore := withAspectsOff(t, "notify")
		defer restore()

		svc := &Service{}
		aspect := svc.notifyAspectFor()
		if _, ok := aspect.(noopNotify); !ok {
			t.Fatalf("关掉通知切面后装配 = %T, want noopNotify", aspect)
		}
		if aspect.Enabled() {
			t.Fatal("关闭态必须报告切面关闭")
		}
		sender := aspect.MailSender()
		if sender == nil {
			t.Fatal("关闭态必须接管邮件投递（明确跳过），不能留 nil 走内置 SMTP")
		}
		before := NotifySkippedDeliveries()
		if err := sender(auth.EmailSettingValue{}, "user@example.com", "标题", "正文"); err != nil {
			t.Fatalf("关闭态邮件投递必须返回 nil（主流程不被打断），got %v", err)
		}
		if NotifySkippedDeliveries() != before+1 {
			t.Fatalf("跳过的邮件必须留痕：计数 %d → %d", before, NotifySkippedDeliveries())
		}

		smsDelivery := aspect.SMSDelivery()
		available, err := smsDelivery.Available("login")
		if err != nil || available {
			t.Fatalf("关闭态短信可用性 = (%v, %v), want (false, nil)", available, err)
		}
		if err := smsDelivery.SendCode(context.Background(), "login", "13800000000", "123456"); !errors.Is(err, ErrNotifyDisabled) {
			t.Fatalf("关闭态短信投递 = %v, want ErrNotifyDisabled（不静默成功）", err)
		}
	})

	t.Run("registration_and_password_reset_survive_aspect_off", func(t *testing.T) {
		requireSQLiteDriver(t)
		restore := withAspectsOff(t, "notify")
		defer restore()

		db := newNotifyAspectTestDB(t)
		svc := &Service{repo: repository.New(db), dataDir: t.TempDir()}
		before := NotifySkippedDeliveries()

		// 验证码请求体是结构体（邮箱 + 人机验证凭据 + 上下文 + IP）：上游把签名从字符串改成请求体。
		if err := svc.SendPasswordResetEmailCode(EmailCodeRequest{Email: "creator@example.com", Context: context.Background()}); err != nil {
			t.Fatalf("关掉通知切面后找回密码验证码主流程必须跑通：%v", err)
		}
		if err := svc.SendRegistrationEmailCode(EmailCodeRequest{Email: "newcomer@example.com", Context: context.Background()}); err != nil {
			t.Fatalf("关掉通知切面后注册验证码主流程必须跑通：%v", err)
		}
		if NotifySkippedDeliveries() < before+2 {
			t.Fatalf("两次投递都应被明确跳过：计数 %d → %d", before, NotifySkippedDeliveries())
		}

		// 验证码照常落库（只是没人收到）：主流程的状态机没有被切面关掉改写。
		var codes int64
		if err := db.Model(&model.EmailVerificationCode{}).Count(&codes).Error; err != nil {
			t.Fatalf("统计验证码失败：%v", err)
		}
		if codes == 0 {
			t.Fatal("关掉通知切面后验证码仍应落库")
		}
	})
}

// TestStorageAspectOffKeepsLocalPath 断言存储切面关掉时的语义边界：
// 对象操作明确报错（不静默成功、不静默改存储位置），本地存储路径照常写入。
//
// 反例：若 Noop 改成返回 nil / 空 ETag（把对象写入伪装成成功），本用例会失败。
func TestStorageAspectOffKeepsLocalPath(t *testing.T) {
	restore := withAspectsOff(t, "storage")
	defer restore()

	if _, ok := storageAspectFor().(storage.Noop); !ok {
		t.Fatalf("关掉存储切面后装配 = %T, want storage.Noop", storageAspectFor())
	}

	setting := ossSettingValue{Provider: tencentCOSProvider}
	if _, err := putOSSObject(setting, "key", "text/plain", 1, bytes.NewReader([]byte("x"))); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("putOSSObject = %v, want storage.ErrAspectDisabled", err)
	}
	if _, err := putOSSObjectContext(context.Background(), setting, "key", "text/plain", 1, bytes.NewReader([]byte("x"))); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("putOSSObjectContext = %v, want storage.ErrAspectDisabled", err)
	}
	if _, err := getOSSObjectRange(setting, "key", ""); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("getOSSObjectRange = %v, want storage.ErrAspectDisabled", err)
	}
	if _, err := getOriginOSSObjectRange(setting, "key", ""); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("getOriginOSSObjectRange = %v, want storage.ErrAspectDisabled", err)
	}
	if err := deleteAliyunOSSObject(setting, "key"); !errors.Is(err, storage.ErrAspectDisabled) {
		t.Fatalf("deleteAliyunOSSObject = %v, want storage.ErrAspectDisabled", err)
	}

	// 本地存储不经过对象存储切面：关掉切面后本地写入照常落盘。
	dataDir := t.TempDir()
	svc := &Service{dataDir: dataDir}
	resource := &model.Resource{Provider: "local", ObjectKey: "local/object.txt"}
	if _, err := svc.storeResourceObject(resource, "object.txt", bytes.NewReader([]byte("payload"))); err != nil {
		t.Fatalf("本地存储写入失败：%v", err)
	}
	written, err := os.ReadFile(filepath.Join(dataDir, "resources", filepath.FromSlash("local/object.txt")))
	if err != nil || string(written) != "payload" {
		t.Fatalf("本地存储内容 = (%q, %v), want (\"payload\", nil)", written, err)
	}
}

// newNotifyAspectTestDB 准备通知主流程所需的表与设置：邮件已启用、注册已开放、已有一个账号。
func newNotifyAspectTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开 sqlite 测试库失败：%v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.LoginLog{}, &model.EmailVerificationCode{}, &model.EmailLog{}, &model.SystemSetting{}, &model.UserIdentity{}, &model.AuthVerification{}, &model.NotificationQuota{}, &model.OAuthState{}); err != nil {
		t.Fatalf("迁移通知主流程所需表失败：%v", err)
	}

	emailSetting, err := json.Marshal(auth.EmailSettingValue{Enabled: true, Host: "smtp.example.com", Port: 587, Encryption: "starttls", FromEmail: "noreply@example.com", FromName: "影策", RegistrationAllowedDomains: []string{"example.com"}})
	if err != nil {
		t.Fatalf("编码邮件设置失败：%v", err)
	}
	registrationSetting, err := json.Marshal(map[string]any{"enabled": true})
	if err != nil {
		t.Fatalf("编码注册设置失败：%v", err)
	}
	settings := []model.SystemSetting{
		{Key: "email", ValueJSON: string(emailSetting)},
		{Key: "registration", ValueJSON: string(registrationSetting)},
	}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("写入系统设置失败：%v", err)
	}

	hash, err := auth.HashPassword("Passw0rd#2026")
	if err != nil {
		t.Fatalf("生成密码哈希失败：%v", err)
	}
	user := model.User{ID: "user-1", Username: "creator", Email: "creator@example.com", DisplayName: "Creator", Role: model.UserRoleUser, Status: model.UserStatusActive, PasswordHash: hash}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("写入账号失败：%v", err)
	}
	return db
}
