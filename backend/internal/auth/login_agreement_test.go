package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func assertAgreementRejection(t *testing.T, err error) {
	t.Helper()
	var appErr *AuthError
	if !errors.As(err, &appErr) || appErr.Status != 400 || appErr.Message != "请先同意影策服务协议" {
		t.Fatalf("error = %v, want agreement rejection", err)
	}
}

func TestPasswordLoginRequiresAcceptedAgreement(t *testing.T) {
	svc, db := newRegistrationTestService(t)
	hash, err := HashPassword("password")
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "member", Username: "member", PasswordHash: hash, Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	// 缺省字段和显式 false 在 Go 中是同一个零值，二者都必须被拒绝。
	for _, accepted := range []bool{false} {
		_, err := svc.Login(LoginRequest{Username: user.Username, Password: "password", AcceptedTerms: accepted})
		assertAgreementRejection(t, err)
	}

	var sessions int64
	if err := db.Model(&model.AuthSession{}).Count(&sessions).Error; err != nil || sessions != 0 {
		t.Fatalf("rejected login sessions = %d err=%v", sessions, err)
	}
	var stored model.User
	if err := db.First(&stored, "id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.LastLoginAt != nil {
		t.Fatal("rejected login updated last_login_at")
	}

	result, err := svc.Login(LoginRequest{Username: user.Username, Password: "password", AcceptedTerms: true})
	if err != nil || result == nil || result.Session == "" {
		t.Fatalf("accepted login result=%#v err=%v", result, err)
	}
	if err := db.Model(&model.AuthSession{}).Count(&sessions).Error; err != nil || sessions != 1 {
		t.Fatalf("accepted login sessions = %d err=%v", sessions, err)
	}
}

func TestVerificationLoginRequiresAcceptedAgreement(t *testing.T) {
	s, db, user, _ := newProfileTestService(t)
	policy := VerificationPolicy{SMSLogin: true, EmailLogin: true}
	raw, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("s", 64)
	v := model.AuthVerification{ID: "agreement-login", TokenHash: HashToken(secret), Purpose: "login", Method: "email", UserID: user.ID, CredentialHash: repository.ProfileCredentialHash(user.PasswordHash), PolicyHash: policy.hash(), Ready: true, ExpiresAt: time.Now().Add(time.Hour)}
	v.Email = user.Email
	v.EmailHash, err = s.verificationHash(v.ID + ":email:" + v.Email + ":123456")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(user).Update("email_verified_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	confirm := VerificationConfirm{Ticket: v.ID + "." + secret, EmailCode: "123456", LoginContext: LoginContext{IP: "192.0.2.4"}}

	_, err = s.LoginVerification(confirm)
	assertAgreementRejection(t, err)

	var stored model.AuthVerification
	if err := db.First(&stored, "id = ?", v.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.UsedAt != nil {
		t.Fatal("rejected code login consumed the verification ticket")
	}
	var sessions int64
	if err := db.Model(&model.AuthSession{}).Where("user_id = ?", user.ID).Count(&sessions).Error; err != nil || sessions != 2 {
		t.Fatalf("rejected code login sessions = %d err=%v", sessions, err)
	}

	confirm.AcceptedTerms = true
	result, err := s.LoginVerification(confirm)
	if err != nil || result == nil || result.Session == "" || result.User.ID != user.ID {
		t.Fatalf("accepted code login result=%#v err=%v", result, err)
	}
	if err := db.First(&stored, "id = ?", v.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.UsedAt == nil {
		t.Fatal("accepted code login did not consume the verification ticket")
	}
}

// OIDC 回调在联系提供方之前就拒绝未同意协议的 state，同时保持 state 一次性消费与过期约束。
func TestOIDCLoginStateRequiresAcceptedAgreement(t *testing.T) {
	s, db := newRegistrationTestService(t)
	state := model.OAuthState{ID: "oidc-state", Provider: oidcProvider, StateHash: HashToken("oidc-state-value"), CodeVerifier: "verifier", AcceptedTerms: false, ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	_, err := s.CompleteOIDCLogin(context.Background(), "oidc-state-value", "code", LoginContext{})
	assertAgreementRejection(t, err)
	var stored model.OAuthState
	if err := db.First(&stored, "id = ?", state.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.UsedAt == nil {
		t.Fatal("rejected OIDC callback did not consume state")
	}
	_, err = s.CompleteOIDCLogin(context.Background(), "oidc-state-value", "code", LoginContext{})
	var appErr *AuthError
	if !errors.As(err, &appErr) || appErr.Message != "OIDC 登录状态无效或已过期" {
		t.Fatalf("replayed OIDC state error = %v", err)
	}
	expired := model.OAuthState{ID: "oidc-expired", Provider: oidcProvider, StateHash: HashToken("oidc-expired-value"), CodeVerifier: "verifier", AcceptedTerms: true, ExpiresAt: time.Now().Add(-time.Minute)}
	if err := db.Create(&expired).Error; err != nil {
		t.Fatal(err)
	}
	_, err = s.CompleteOIDCLogin(context.Background(), "oidc-expired-value", "code", LoginContext{})
	if !errors.As(err, &appErr) || appErr.Message != "OIDC 登录状态无效或已过期" {
		t.Fatalf("expired OIDC state error = %v", err)
	}
	var sessions int64
	if err := db.Model(&model.AuthSession{}).Count(&sessions).Error; err != nil || sessions != 0 {
		t.Fatalf("rejected OIDC logins created sessions = %d err=%v", sessions, err)
	}
}

// 绑定复用同一验证码结构，但属于已登录的账号操作，不要求协议字段。
func TestBindVerificationDoesNotRequireAgreement(t *testing.T) {
	s, _, user, _ := newProfileTestService(t)
	sender := &captureResetSMS{}
	s.SetSMSDelivery(sender)
	ticket, err := s.StartVerification(context.Background(), user, VerificationRequest{Purpose: "bind", Method: "sms", Phone: "+8613812345678", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.BindVerification(user, VerificationConfirm{Ticket: ticket.Ticket, SMSCode: sender.code})
	if err != nil {
		t.Fatalf("bind without agreement field failed: %v", err)
	}
	if updated.Phone != "+8613812345678" {
		t.Fatalf("bound phone = %q", updated.Phone)
	}
}
