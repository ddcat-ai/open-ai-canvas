package app

import (
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// fakeAuthProvider 返回固定标记值，用于证明调用穿过了认证切面而不是落到 authDomain()。
// 反例：如果 Service.Register / Login / CurrentUser 改回直调 authDomain()（绕过切面），
// TestAuthProviderSubstitutable 会失败——fake 的标记值不会出现在返回结果里。
type fakeAuthProvider struct {
	registerResult    *AuthSessionResult
	loginResult       *AuthSessionResult
	currentUserResult *model.User
}

func (f fakeAuthProvider) Register(req RegisterRequest) (*AuthSessionResult, error) {
	return f.registerResult, nil
}

func (f fakeAuthProvider) Login(req LoginRequest) (*AuthSessionResult, error) {
	return f.loginResult, nil
}

func (f fakeAuthProvider) CurrentUser(cookieValue string) (*model.User, error) {
	return f.currentUserResult, nil
}

// TestAuthProviderSubstitutable 断言认证切面可整体替换：注入 fake 后，
// Service 三个认证入口返回 fake 的标记值，而不是默认实现的 authDomain() 结果。
func TestAuthProviderSubstitutable(t *testing.T) {
	fake := fakeAuthProvider{
		registerResult:    &AuthSessionResult{Session: "fake-register-session"},
		loginResult:       &AuthSessionResult{Session: "fake-login-session"},
		currentUserResult: &model.User{ID: "fake-user-id"},
	}
	svc := &Service{}
	svc.SetAuthProvider(fake)

	registerResult, err := svc.Register(RegisterRequest{})
	if err != nil {
		t.Fatalf("Register via substituted provider returned error: %v", err)
	}
	if registerResult == nil || registerResult.Session != "fake-register-session" {
		t.Fatalf("Register bypassed the auth aspect: got %+v, want fake marker session", registerResult)
	}

	loginResult, err := svc.Login(LoginRequest{})
	if err != nil {
		t.Fatalf("Login via substituted provider returned error: %v", err)
	}
	if loginResult == nil || loginResult.Session != "fake-login-session" {
		t.Fatalf("Login bypassed the auth aspect: got %+v, want fake marker session", loginResult)
	}

	currentUser, err := svc.CurrentUser("fake-cookie")
	if err != nil {
		t.Fatalf("CurrentUser via substituted provider returned error: %v", err)
	}
	if currentUser == nil || currentUser.ID != "fake-user-id" {
		t.Fatalf("CurrentUser bypassed the auth aspect: got %+v, want fake marker user", currentUser)
	}
}

// TestAuthProviderSubstitutableDefaultDelegatesAuthDomain 断言未注入替身时
// authProviderFor() 惰性回退到 defaultAuthProvider，且默认实现走 authDomain() 路径：
// 对 nil-repo 的 Service 字面量，authDomain() 会兜底装配（auth.New(nil, ...)），
// CurrentUser("") 应在触碰数据库前返回 401 未登录错误而不 panic。
func TestAuthProviderSubstitutableDefaultDelegatesAuthDomain(t *testing.T) {
	svc := &Service{}
	provider := svc.authProviderFor()
	if _, ok := provider.(defaultAuthProvider); !ok {
		t.Fatalf("authProviderFor() should fall back to defaultAuthProvider, got %T", provider)
	}

	user, err := provider.CurrentUser("")
	if err == nil {
		t.Fatalf("default provider CurrentUser(\"\") with nil repo should fail, got user %+v", user)
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 401 {
		t.Fatalf("expected 401 Unauthorized AppError, got %T: %v", err, err)
	}
	if user != nil {
		t.Fatalf("expected nil user on unauthorized, got %+v", user)
	}
}

// TestAuthProviderSubstitutableHandlerCallShape 是 handler 调用面零改动的形状断言：
// handler 层 currentUser 单入口依赖 svc.CurrentUser(cookie string) (*model.User, error)，
// 认证实现整体替换不得改变该方法签名。绑定后的方法值类型不含接收者参数，
// 正好等于 handler 依赖的函数形状；类型方法（reflect.Type.Method）会多出接收者，不参与比对。
func TestAuthProviderSubstitutableHandlerCallShape(t *testing.T) {
	svc := &Service{}
	if _, ok := reflect.TypeOf(svc).MethodByName("CurrentUser"); !ok {
		t.Fatal("Service.CurrentUser method is missing")
	}
	var wantFn func(string) (*model.User, error)
	want := reflect.TypeOf(wantFn)
	bound := reflect.ValueOf(svc).MethodByName("CurrentUser")
	if got := bound.Type(); got != want {
		t.Fatalf("Service.CurrentUser signature changed: got %v, want %v", got, want)
	}
}
