package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// TestAuthHostAspect 断言宿主侧鉴权切面（auth.Host）的装配点与行为等价：
// 默认装配宿主适配器（现状行为），可切到 auth.Direct（第二个实现），关掉切面时装配 auth.Noop；
// 换实现不改变管理员校验结果，也不改变设置密钥的密文格式。
//
// 反例：若装配点改回恒选宿主适配器、或两个实现的密文格式漂移，本用例会失败。
func TestAuthHostAspect(t *testing.T) {
	t.Run("assembly_point_selects_implementation", func(t *testing.T) {
		svc := &Service{}
		if _, ok := svc.authHostFor().(authHost); !ok {
			t.Fatalf("默认装配 = %T, want authHost（现状行为）", svc.authHostFor())
		}

		original := authHostMode
		authHostMode = "direct"
		defer func() { authHostMode = original }()
		if _, ok := svc.authHostFor().(auth.Direct); !ok {
			t.Fatalf("CANVAS_AUTH_HOST=direct 装配 = %T, want auth.Direct（第二个实现）", svc.authHostFor())
		}

		// 显式注入优先于开关。
		svc.SetAuthHost(auth.Noop{})
		if _, ok := svc.authHostFor().(auth.Noop); !ok {
			t.Fatalf("显式注入后装配 = %T, want auth.Noop", svc.authHostFor())
		}
	})

	t.Run("aspect_off_assembles_noop_and_keeps_auth_domain", func(t *testing.T) {
		restore := withAspectsOff(t, "auth")
		defer restore()

		svc := &Service{}
		host := svc.authHostFor()
		if _, ok := host.(auth.Noop); !ok {
			t.Fatalf("关掉鉴权切面后装配 = %T, want auth.Noop", host)
		}
		// 关掉鉴权切面只关宿主能力：auth 域自身的登录态判定照常工作（生成路径不受影响）。
		domain := svc.authDomain()
		if domain == nil {
			t.Fatal("关掉鉴权切面后 auth 域必须仍可装配")
		}
		if _, err := domain.CurrentUser(""); err == nil {
			t.Fatal("关掉鉴权切面后 currentUser 对空会话仍应拒绝（未登录）")
		}
	})

	t.Run("admin_check_parity_between_implementations", func(t *testing.T) {
		svc := &Service{}
		host := svc.authHostFor()
		direct := auth.Direct{}
		users := []*model.User{nil, {Role: model.UserRoleUser}, {Role: model.UserRoleAdmin}}
		for _, user := range users {
			hostErr := host.RequireAdmin(user)
			directErr := direct.RequireAdmin(user)
			if aspectErrorStatus(hostErr) != aspectErrorStatus(directErr) || aspectErrorMessage(hostErr) != aspectErrorMessage(directErr) {
				t.Fatalf("管理员校验不一致（user=%+v）：宿主适配器 = (%d,%q)，第二实现 = (%d,%q)",
					user, aspectErrorStatus(hostErr), aspectErrorMessage(hostErr), aspectErrorStatus(directErr), aspectErrorMessage(directErr))
			}
		}
	})

	t.Run("secret_wire_format_shared", func(t *testing.T) {
		if auth.EncryptedSettingPrefix != encryptedSettingPrefix {
			t.Fatalf("密文前缀漂移：auth = %q, app = %q（换实现会让已落库密钥读不出来）", auth.EncryptedSettingPrefix, encryptedSettingPrefix)
		}
		svc := &Service{dataDir: t.TempDir()}
		direct := auth.Direct{Key: settingsKeySource{svc: svc}}

		hostCiphertext, err := svc.encryptSettingSecret("secret-value")
		if err != nil {
			t.Fatalf("宿主加密失败：%v", err)
		}
		plaintext, err := direct.DecryptSecret(hostCiphertext)
		if err != nil || plaintext != "secret-value" {
			t.Fatalf("第二实现解宿主密文 = (%q, %v), want (\"secret-value\", nil)", plaintext, err)
		}

		directCiphertext, err := direct.EncryptSecret("secret-value")
		if err != nil {
			t.Fatalf("第二实现加密失败：%v", err)
		}
		plaintext, err = svc.decryptSettingSecret(directCiphertext)
		if err != nil || plaintext != "secret-value" {
			t.Fatalf("宿主解第二实现密文 = (%q, %v), want (\"secret-value\", nil)", plaintext, err)
		}
	})
}

// aspectErrorStatus 返回错误的 HTTP 状态（无错误时为 0）。
func aspectErrorStatus(err error) int {
	if err == nil {
		return 0
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		return -1
	}
	return appErr.Status
}

// aspectErrorMessage 返回错误的用户可见文案（无错误时为空串）。
func aspectErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		return err.Error()
	}
	return appErr.Message
}
