package auth

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// fixedSecretKey 是测试用的设置密钥来源：固定 32 字节密钥，不触碰真实密钥文件。
type fixedSecretKey struct{ key []byte }

func (k fixedSecretKey) SettingsEncryptionKey() ([]byte, error) { return k.key, nil }

// recordingLimiter 记录限流调用次数，用于证明 Direct 把限流交给注入的实现。
type recordingLimiter struct {
	allowed bool
	calls   int
}

func (l *recordingLimiter) AllowRequest(context.Context, string, int, time.Duration) (bool, error) {
	l.calls++
	return l.allowed, nil
}

func (l *recordingLimiter) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 0
}

// TestAuthHostAspect 断言鉴权切面有两个可装配实现，且换实现不改变 auth 的调用面行为。
//
// 反例：若 Direct 改回嵌入 Noop、漏掉某个方法，或换实现后登录 / 注册 / currentUser /
// 管理员校验结果变了，本用例会失败。
func TestAuthHostAspect(t *testing.T) {
	t.Run("host_method_set_unchanged", func(t *testing.T) {
		want := []string{
			"AllowRequest", "BindReferral", "BrandName", "DecryptSecret", "EncryptSecret",
			"EnsureSignupBonus", "RecordActivity", "RequestRetryAfter", "RequireAdmin", "SettingsEncryptionKey",
		}
		hostType := reflect.TypeOf((*Host)(nil)).Elem()
		got := make([]string, 0, hostType.NumMethod())
		for i := 0; i < hostType.NumMethod(); i++ {
			got = append(got, hostType.Method(i).Name)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("auth.Host 方法集变了：got %v, want %v（切面化不得改动方法集）", got, want)
		}
	})

	t.Run("two_assemblable_implementations", func(t *testing.T) {
		var _ Host = Noop{}
		var _ Host = Direct{}

		directType := reflect.TypeOf(Direct{})
		for i := 0; i < directType.NumField(); i++ {
			if field := directType.Field(i); field.Anonymous {
				t.Fatalf("Direct 不得嵌入其它实现（匿名字段 %s）：第二实现必须逐个方法实现", field.Name)
			}
		}
		if directType.NumMethod() != 10 {
			t.Fatalf("Direct 方法数 = %d, want 10（不嵌入默认实现，逐个实现）", directType.NumMethod())
		}
		if noopMethods := reflect.TypeOf(Noop{}).NumMethod(); noopMethods != 10 {
			t.Fatalf("Noop 方法数 = %d, want 10（默认实现必须覆盖整个方法集）", noopMethods)
		}
	})

	t.Run("admin_check_parity", func(t *testing.T) {
		direct := Direct{}
		var appErr *kernel.AppError
		if err := direct.RequireAdmin(nil); !errors.As(err, &appErr) || appErr.Status != 401 {
			t.Fatalf("Direct.RequireAdmin(nil) = %v, want 401 未登录", err)
		}
		appErr = nil
		if err := direct.RequireAdmin(&model.User{Role: model.UserRoleUser}); !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("Direct.RequireAdmin(普通用户) = %v, want 403 需要管理员权限", err)
		}
		if err := direct.RequireAdmin(&model.User{Role: model.UserRoleAdmin}); err != nil {
			t.Fatalf("Direct.RequireAdmin(管理员) = %v, want nil", err)
		}
		// 关闭态：默认实现放行，不做管理员门禁。
		if err := (Noop{}).RequireAdmin(nil); err != nil {
			t.Fatalf("Noop.RequireAdmin(nil) = %v, want nil（切面关闭时不设门禁）", err)
		}
	})

	t.Run("secret_round_trip_matches_host_format", func(t *testing.T) {
		key := make([]byte, 32)
		for i := range key {
			key[i] = byte(i + 1)
		}
		other := make([]byte, 32)
		for i := range other {
			other[i] = byte(200 - i)
		}
		direct := Direct{Key: fixedSecretKey{key: key}}
		ciphertext, err := direct.EncryptSecret("secret-value")
		if err != nil {
			t.Fatalf("Direct.EncryptSecret 失败：%v", err)
		}
		if !strings.HasPrefix(ciphertext, EncryptedSettingPrefix) {
			t.Fatalf("密文前缀 = %q, want %q（与宿主实现同一密文格式）", ciphertext, EncryptedSettingPrefix)
		}
		if strings.Contains(ciphertext, "secret-value") {
			t.Fatalf("密文里出现了明文：%q", ciphertext)
		}
		plaintext, err := direct.DecryptSecret(ciphertext)
		if err != nil || plaintext != "secret-value" {
			t.Fatalf("Direct.DecryptSecret = (%q, %v), want (\"secret-value\", nil)", plaintext, err)
		}
		if got, err := direct.DecryptSecret("plain-value"); err != nil || got != "plain-value" {
			t.Fatalf("非密文必须原样返回：got (%q, %v)", got, err)
		}
		if _, err := (Direct{Key: fixedSecretKey{key: other}}).DecryptSecret(ciphertext); err == nil {
			t.Fatal("换密钥解密必须报错，不能静默返回明文")
		}
		if _, err := (Direct{}).EncryptSecret("secret-value"); err == nil {
			t.Fatal("未装配密钥来源时加密必须明确报错")
		}
		if got, err := (Noop{}).EncryptSecret("secret-value"); err != nil || got != "secret-value" {
			t.Fatalf("Noop.EncryptSecret = (%q, %v), want 原样返回（切面关闭时不加密）", got, err)
		}
	})

	t.Run("injected_capabilities_are_used", func(t *testing.T) {
		limiter := &recordingLimiter{allowed: false}
		bonusCalls, referralCalls, activityCalls := 0, 0, 0
		direct := Direct{
			Limiter:  limiter,
			Bonus:    func(string) error { bonusCalls++; return nil },
			Referral: func(string, string) { referralCalls++ },
			Activity: func(string, string, int) { activityCalls++ },
		}
		allowed, err := direct.AllowRequest(context.Background(), "login:user", 1, time.Minute)
		if err != nil || allowed || limiter.calls != 1 {
			t.Fatalf("Direct.AllowRequest = (%v, %v)，限流调用 %d 次，want 走注入实现一次", allowed, err, limiter.calls)
		}
		if err := direct.EnsureSignupBonus("user-1"); err != nil || bonusCalls != 1 {
			t.Fatalf("Direct.EnsureSignupBonus = %v，调用 %d 次，want 走注入实现一次", err, bonusCalls)
		}
		direct.BindReferral("user-1", "code")
		direct.RecordActivity("user-1", "login", 1)
		if referralCalls != 1 || activityCalls != 1 {
			t.Fatalf("推广 / 活跃度调用 = %d / %d，want 各一次", referralCalls, activityCalls)
		}

		// 域能力未装配：无副作用、无错误（与默认实现同语义）。
		empty := Direct{}
		if allowed, err := empty.AllowRequest(context.Background(), "k", 1, time.Minute); err != nil || !allowed {
			t.Fatalf("未装配限流时 AllowRequest = (%v, %v), want (true, nil)", allowed, err)
		}
		if wait := empty.RequestRetryAfter(context.Background(), "k", time.Minute); wait != 0 {
			t.Fatalf("未装配限流时 RequestRetryAfter = %v, want 0", wait)
		}
		if err := empty.EnsureSignupBonus("user-1"); err != nil {
			t.Fatalf("未装配赠金域时 EnsureSignupBonus = %v, want nil", err)
		}
		empty.BindReferral("user-1", "code")
		empty.RecordActivity("user-1", "login", 1)
	})

	t.Run("login_register_current_user_invariant", func(t *testing.T) {
		key := make([]byte, 32)
		for i := range key {
			key[i] = byte(i + 7)
		}
		noop := authAspectFlow(t, func(*Service) Host { return Noop{} })
		direct := authAspectFlow(t, func(svc *Service) Host {
			return Direct{Repo: svc.repo, Key: fixedSecretKey{key: key}}
		})
		if !reflect.DeepEqual(noop, direct) {
			t.Fatalf("换实现后主流程结果不一致：\n Noop   = %v\n Direct = %v", noop, direct)
		}
	})
}

// authAspectFlow 用给定实现跑一遍「注册 → 登录 → currentUser → 管理员校验」，
// 返回可比较的结果序列（随机 ID 归一化为占位符）。
func authAspectFlow(t *testing.T, build func(*Service) Host) []string {
	t.Helper()
	svc, db := newPasswordResetTestService(t)
	// 注册 / 登录 / currentUser 链路还会读身份与验证码相关表，这里补齐迁移。
	if err := db.AutoMigrate(&model.UserIdentity{}, &model.AuthVerification{}, &model.NotificationQuota{}, &model.OAuthState{}); err != nil {
		t.Fatalf("迁移注册链路所需表失败：%v", err)
	}
	svc.host = build(svc)

	registered, err := svc.Register(RegisterRequest{Username: "creator", Password: "Passw0rd#2026", AcceptedTerms: true})
	if err != nil {
		t.Fatalf("注册失败：%v", err)
	}
	logged, err := svc.Login(LoginRequest{Username: "creator", Password: "Passw0rd#2026"})
	if err != nil {
		t.Fatalf("登录失败：%v", err)
	}
	user, err := svc.CurrentUser(logged.Session)
	if err != nil {
		t.Fatalf("currentUser 失败：%v", err)
	}
	if registered.User.ID != logged.User.ID || user.ID != registered.User.ID {
		t.Fatalf("注册 / 登录 / currentUser 指向不同账号：%s / %s / %s", registered.User.ID, logged.User.ID, user.ID)
	}
	if registered.Session == "" || logged.Session == "" {
		t.Fatal("注册与登录都必须签发会话")
	}
	adminErr := svc.host.RequireAdmin(user)
	return []string{
		"username=" + user.Username,
		"role=" + string(user.Role),
		"status=" + string(user.Status),
		"admin=" + fmt.Sprint(adminErr == nil),
	}
}
