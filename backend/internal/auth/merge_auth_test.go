package auth

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestWechatRegistrationPreservesSiteConsentAndTurnstile(t *testing.T) {
	svc, db, admin := newWechatTestService(t)
	publishConsentTestDocs(t, db, "# Terms", "# Privacy")
	stubWechat(t, svc, "merge-consent")
	pending, err := svc.CompleteWechatLogin(context.Background(), beginWechatTestLogin(t, svc), "code", "", LoginContext{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateCaptchaSetting(admin, CaptchaSettingRequest{Provider: CaptchaTurnstile, SiteKey: "site-key", SecretKey: "secret-key"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc.SetTurnstileHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true}`)), Header: make(http.Header)}, nil
	})})
	if _, err := svc.CompleteWechatRegistration(pending.RegistrationToken, RegisterRequest{AcceptedTerms: true, AgreeToTerms: true}); err == nil {
		t.Fatal("missing Turnstile token must reject WeChat registration")
	}
	_, err = svc.CompleteWechatRegistration(pending.RegistrationToken, RegisterRequest{AcceptedTerms: true, CaptchaProof: CaptchaProof{TurnstileToken: "consent-check"}})
	requireConsentFailure(t, err)
	var users int64
	if err := db.Model(&model.User{}).Count(&users).Error; err != nil || users != 1 {
		t.Fatalf("rejected registration changed accounts: users=%d err=%v", users, err)
	}
	result, err := svc.CompleteWechatRegistration(pending.RegistrationToken, RegisterRequest{AcceptedTerms: true, AgreeToTerms: true, CaptchaProof: CaptchaProof{TurnstileToken: "fresh-token"}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || result.User.IdentityProvider != "wechat" || result.User.InviteCode == "" {
		t.Fatalf("lost merged authentication behavior: calls=%d identity=%q invite=%q", calls, result.User.IdentityProvider, result.User.InviteCode)
	}
}
