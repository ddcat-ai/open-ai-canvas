package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type turnstileRoundTripper func(*http.Request) (*http.Response, error)

func (f turnstileRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func captchaResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func captchaErrorStatus(t *testing.T, err error, status int) {
	t.Helper()
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != status {
		t.Fatalf("error = %v, want HTTP %d", err, status)
	}
}

func TestCaptchaSkipsWhenDisabled(t *testing.T) {
	svc, _ := newPasswordResetTestService(t)
	client := &http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("disabled captcha contacted an upstream")
		return nil, nil
	})}
	svc.SetTurnstileHTTPClient(client)
	svc.SetGeetestHTTPClient(client)
	if err := svc.VerifyCaptcha(context.Background(), CaptchaProof{}, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
}

func TestCaptchaRetainsLegacyTurnstileAndChecksUpstream(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	if err := db.Create(&model.SystemSetting{Key: captchaSettingKey, ValueJSON: `{"enabled":true,"siteKey":"site-key","secretKey":"secret-key"}`}).Error; err != nil {
		t.Fatal(err)
	}
	setting, err := svc.PublicAuthSettings()
	if err != nil || setting.Captcha.Provider != CaptchaTurnstile || setting.Captcha.SiteKey != "site-key" {
		t.Fatalf("public settings=%+v err=%v", setting, err)
	}
	if strings.Contains(string(mustJSON(t, setting)), "secret-key") {
		t.Fatal("public auth settings exposed secret")
	}
	calls := 0
	svc.SetTurnstileHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != turnstileSiteVerifyURL {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if req.PostForm.Get("secret") != "secret-key" || req.PostForm.Get("response") != "token" {
			t.Fatal("incorrect Turnstile proof")
		}
		if calls == 1 && req.PostForm.Get("remoteip") != "192.0.2.1" {
			t.Fatal("trusted visitor IP was not forwarded")
		}
		if calls == 2 {
			if _, exists := req.PostForm["remoteip"]; exists {
				t.Fatal("missing IP must be omitted")
			}
			return captchaResponse(`{"success":false}`), nil
		}
		return captchaResponse(`{"success":true}`), nil
	})})
	captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), CaptchaProof{}, ""), 400)
	if err := svc.VerifyCaptcha(context.Background(), CaptchaProof{TurnstileToken: "token"}, "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), CaptchaProof{TurnstileToken: "token"}, ""), 400)
	if calls != 2 {
		t.Fatalf("upstream calls=%d", calls)
	}
}

type captchaSecretHost struct{ nopHost }

func (captchaSecretHost) RequireAdmin(actor *model.User) error {
	if actor == nil || actor.Role != model.UserRoleAdmin {
		return kernel.Forbidden("admin required")
	}
	return nil
}
func (captchaSecretHost) EncryptSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	return "sealed:" + base64.StdEncoding.EncodeToString([]byte(value)), nil
}
func (captchaSecretHost) DecryptSecret(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "sealed:"))
	return string(decoded), err
}

func TestCaptchaSettingsProtectSecretsAndSelectOnlyOneProvider(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	svc.host = captchaSecretHost{}
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	if _, err := svc.AdminCaptchaSetting(nil); err == nil {
		t.Fatal("anonymous settings read accepted")
	}
	if _, err := svc.UpdateCaptchaSetting(nil, CaptchaSettingRequest{Provider: CaptchaNone}); err == nil {
		t.Fatal("anonymous settings write accepted")
	}
	input := CaptchaSettingRequest{Provider: CaptchaTurnstile, SiteKey: "site-key", SecretKey: "turnstile-secret", CaptchaID: "captcha-id", CaptchaKey: "geetest-secret"}
	updated, err := svc.UpdateCaptchaSetting(actor, input)
	if err != nil || !updated.HasSecretKey || !updated.HasCaptchaKey {
		t.Fatalf("setting=%+v err=%v", updated, err)
	}
	stored, err := svc.repo.SystemSetting(captchaSettingKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"turnstile-secret", "geetest-secret"} {
		if strings.Contains(stored.ValueJSON, secret) || strings.Contains(string(mustJSON(t, updated)), secret) {
			t.Fatal("setting exposed an unencrypted credential")
		}
	}
	input.Provider, input.SecretKey, input.CaptchaKey = CaptchaGeetest, "", ""
	if _, err := svc.UpdateCaptchaSetting(actor, input); err != nil {
		t.Fatal(err)
	}
	public, err := svc.publicCaptchaConfig()
	if err != nil || public.Provider != CaptchaGeetest || public.CaptchaID != "captcha-id" || public.SiteKey != "" {
		t.Fatalf("public config=%+v err=%v", public, err)
	}
	_, saved, err := svc.readCaptchaSetting()
	if err != nil || saved.SecretKey != "turnstile-secret" || saved.CaptchaKey != "geetest-secret" {
		t.Fatal("provider switch lost saved credentials")
	}
	captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), CaptchaProof{TurnstileToken: "token"}, ""), 400)
	input.Provider = CaptchaNone
	if _, err := svc.UpdateCaptchaSetting(actor, input); err != nil {
		t.Fatal(err)
	}
	if err := svc.VerifyCaptcha(context.Background(), CaptchaProof{}, ""); err != nil {
		t.Fatal(err)
	}
	input.Provider = CaptchaTurnstile
	if _, err := svc.UpdateCaptchaSetting(actor, input); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []CaptchaSettingRequest{{Provider: "unknown"}, {Provider: CaptchaGeetest}, {Provider: CaptchaTurnstile, SiteKey: "bad\nkey"}} {
		if _, err := svc.UpdateCaptchaSetting(actor, bad); err == nil {
			t.Fatal("invalid settings accepted")
		}
	}
	var count int64
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", captchaSettingKey).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("configuration must stay in one row, count=%d err=%v", count, err)
	}
}

func configureGeetest(t *testing.T, svc *Service) {
	t.Helper()
	_, err := svc.UpdateCaptchaSetting(&model.User{ID: "admin", Role: model.UserRoleAdmin}, CaptchaSettingRequest{Provider: CaptchaGeetest, CaptchaID: "captcha-id", CaptchaKey: "geetest-secret"})
	if err != nil {
		t.Fatal(err)
	}
}

func geetestTestProof() CaptchaProof {
	return CaptchaProof{Geetest: &GeetestProof{LotNumber: "lot-number", CaptchaOutput: "output", PassToken: "token", GenTime: "1796490000"}}
}

func TestGeetestSignsAndValidatesEveryAction(t *testing.T) {
	svc, _ := newPasswordResetTestService(t)
	configureGeetest(t, svc)
	calls := 0
	svc.SetTurnstileHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("Geetest configuration invoked Turnstile")
		return nil, nil
	})})
	svc.SetGeetestHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "gcaptcha4.geetest.com" || req.URL.Path != "/validate" || req.URL.Query().Get("captcha_id") != "captcha-id" {
			t.Fatalf("unexpected verification destination %s", req.URL)
		}
		if req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Fatal("wrong content type")
		}
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			t.Fatal("missing bounded request timeout")
		}
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		want := url.Values{"lot_number": {"lot-number"}, "captcha_output": {"output"}, "pass_token": {"token"}, "gen_time": {"1796490000"}, "sign_token": {"3d8f2b79487a2e5dade3e93e7212114a6c42c3672d99089f06d52184a5d3257b"}}
		if req.PostForm.Encode() != want.Encode() {
			t.Fatal("Geetest signature or proof form differs from expected protocol")
		}
		if calls > 1 {
			return captchaResponse(`{"result":"fail","reason":"pass_token expire","code":-50003}`), nil
		}
		return captchaResponse(`{"status":"success","result":"success","captcha_args":{"lot_number":"lot-number"}}`), nil
	})})
	if err := svc.VerifyCaptcha(context.Background(), geetestTestProof(), "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), geetestTestProof(), ""), 400)
	if calls != 2 {
		t.Fatal("a prior success bypassed a subsequent upstream validation")
	}
}

func TestGeetestRejectsIncompleteOrMalformedProofBeforeNetwork(t *testing.T) {
	svc, _ := newPasswordResetTestService(t)
	configureGeetest(t, svc)
	svc.SetGeetestHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("malformed proof contacted upstream")
		return nil, nil
	})})
	captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), CaptchaProof{}, ""), 400)
	for _, mutate := range []func(*GeetestProof){
		func(p *GeetestProof) { p.LotNumber = "" },
		func(p *GeetestProof) { p.CaptchaOutput = "" },
		func(p *GeetestProof) { p.PassToken = "" },
		func(p *GeetestProof) { p.GenTime = "" },
		func(p *GeetestProof) { p.GenTime = "not-a-time" },
		func(p *GeetestProof) { p.PassToken = "line\nbreak" },
		func(p *GeetestProof) { p.CaptchaOutput = strings.Repeat("a", 8193) },
	} {
		proof := geetestTestProof()
		mutate(proof.Geetest)
		captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), proof, ""), 400)
	}
}

func TestGeetestFailsClosedOnUpstreamErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		status, want int
	}{
		{"rejected", `{"result":"fail"}`, 200, 400},
		{"expired", `{"result":"fail","reason":"lot_number expire","code":-50305}`, 200, 400},
		{"error-cannot-claim-success", `{"status":"error","result":"success"}`, 200, 503},
		{"missing-result", `{"status":"success"}`, 200, 503},
		{"wrong-lot", `{"result":"success","captcha_args":{"lot_number":"other"}}`, 200, 400},
		{"null", "null", 200, 503},
		{"invalid-json", "<html>unavailable</html>", 200, 503},
		{"oversized", strings.Repeat(" ", (1<<20)+1), 200, 503},
		{"http-error", `{"result":"success"}`, 500, 503},
		{"redirect", "", 302, 503},
		{"network", "", 0, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newPasswordResetTestService(t)
			configureGeetest(t, svc)
			calls := 0
			svc.SetGeetestHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
				calls++
				if tc.status == 0 {
					return nil, errors.New("upstream unavailable")
				}
				resp := captchaResponse(tc.body)
				resp.StatusCode = tc.status
				if tc.status == 302 {
					resp.Header.Set("Location", "https://untrusted.example/collect")
				}
				return resp, nil
			})})
			captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), geetestTestProof(), ""), tc.want)
			if calls != 1 {
				t.Fatal("verification followed an upstream redirect")
			}
		})
	}
}

func TestCaptchaProtectsAuthAndPublicCodeSendEntrypoints(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*Service) error
	}{
		{"password-login", func(s *Service) error { _, err := s.Login(LoginRequest{}); return err }},
		{"first-admin-registration", func(s *Service) error { _, err := s.Register(RegisterRequest{AcceptedTerms: true}); return err }},
		{"code-login", func(s *Service) error { _, err := s.LoginVerification(VerificationConfirm{}); return err }},
		{"registration-email", func(s *Service) error {
			return s.SendRegistrationEmailCode(EmailCodeRequest{Email: "member@example.com"})
		}},
		{"password-reset-email", func(s *Service) error {
			return s.SendPasswordResetEmailCode(EmailCodeRequest{Email: "member@example.com"})
		}},
		{"login-email", func(s *Service) error {
			_, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "email", Email: "member@example.com"})
			return err
		}},
		{"register-email", func(s *Service) error {
			_, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "register", Method: "email", Email: "member@example.com"})
			return err
		}},
		{"login-sms", func(s *Service) error {
			_, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: "13800000000"})
			return err
		}},
		{"register-sms", func(s *Service) error {
			_, err := s.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "register", Method: "sms", Phone: "13800000000"})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := newPasswordResetTestService(t)
			configureGeetest(t, svc)
			svc.SetMailSender(func(EmailSettingValue, string, string, string) error {
				t.Fatal("unverified request sent a message")
				return nil
			})
			err := tc.run(svc)
			captchaErrorStatus(t, err, 400)
			if err.Error() != "请完成安全验证" {
				t.Fatalf("entrypoint did not reject at captcha boundary: %v", err)
			}
			var count int64
			if err := db.Model(&model.User{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("unverified request created a user")
			}
			if err := db.Model(&model.EmailVerificationCode{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("unverified request created an email code")
			}
		})
	}
	svc, _ := newPasswordResetTestService(t)
	configureGeetest(t, svc)
	_, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "bind", Method: "email", Email: "member@example.com"})
	captchaErrorStatus(t, err, 401)
}

func TestWechatCompletionRequiresCaptchaWithoutConsumingPendingRegistration(t *testing.T) {
	svc, _, _ := newWechatTestService(t)
	stubWechat(t, svc, "captcha-openid")
	pending, err := svc.CompleteWechatLogin(context.Background(), beginWechatTestLogin(t, svc), "code", "", LoginContext{})
	if err != nil || pending.RegistrationToken == "" {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	configureGeetest(t, svc)
	_, err = svc.CompleteWechatRegistration(pending.RegistrationToken, RegisterRequest{AcceptedTerms: true})
	captchaErrorStatus(t, err, 400)
	svc.SetGeetestHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(*http.Request) (*http.Response, error) {
		return captchaResponse(`{"result":"success"}`), nil
	})})
	result, err := svc.CompleteWechatRegistration(pending.RegistrationToken, RegisterRequest{AcceptedTerms: true, CaptchaProof: geetestTestProof()})
	if err != nil || result.Session == "" {
		t.Fatalf("validated completion failed: result=%+v err=%v", result, err)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestCaptchaDamagedStoredConfigFailsClosed(t *testing.T) {
	for _, raw := range []string{"null", "{}", `{"provider":"unknown"}`, `{"provider":"geetest"}`, `{"provider":"turnstile","siteKey":"site-key"}`} {
		t.Run(raw, func(t *testing.T) {
			svc, db := newPasswordResetTestService(t)
			if err := db.Create(&model.SystemSetting{Key: captchaSettingKey, ValueJSON: raw}).Error; err != nil {
				t.Fatal(err)
			}
			proof := geetestTestProof()
			proof.TurnstileToken = "token"
			captchaErrorStatus(t, svc.VerifyCaptcha(context.Background(), proof, ""), 503)
		})
	}
}

func TestCaptchaFirstAdminRegistrationAndPasswordLogin(t *testing.T) {
	svc, _ := newRegistrationTestService(t)
	configureGeetest(t, svc)
	used := map[string]bool{}
	svc.SetGeetestHTTPClient(&http.Client{Transport: turnstileRoundTripper(func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		lot := req.PostForm.Get("lot_number")
		if used[lot] {
			return captchaResponse(`{"result":"fail","reason":"pass_token expire"}`), nil
		}
		used[lot] = true
		return captchaResponse(`{"result":"success"}`), nil
	})})
	proof := geetestTestProof()
	created, err := svc.Register(RegisterRequest{Username: "creator", Password: "strong-password", AcceptedTerms: true, CaptchaProof: proof})
	if err != nil || created.User.Role != model.UserRoleAdmin || created.Session == "" {
		t.Fatalf("first admin registration failed: result=%+v err=%v", created, err)
	}
	login := LoginRequest{Username: "creator", Password: "strong-password", AcceptedTerms: true, CaptchaProof: proof}
	_, err = svc.Login(login)
	captchaErrorStatus(t, err, 400)
	login.Geetest = &GeetestProof{LotNumber: "fresh-login-proof", CaptchaOutput: "output", PassToken: "token", GenTime: "1796490000"}
	session, err := svc.Login(login)
	if err != nil || session.User.ID != created.User.ID || session.Session == "" {
		t.Fatalf("fresh captcha login failed: result=%+v err=%v", session, err)
	}
}
