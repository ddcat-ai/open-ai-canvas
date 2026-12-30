package auth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

type wp04TestHost struct{ nopHost }

func (wp04TestHost) RequireAdmin(user *model.User) error {
	if user == nil {
		return kernel.Unauthorized("请先登录")
	}
	return nil
}
func (wp04TestHost) EncryptSecret(value string) (string, error) { return value, nil }
func (wp04TestHost) SettingsEncryptionKey() ([]byte, error) {
	return []byte("0123456789abcdef0123456789abcdef"), nil
}

type wp04SMSStub struct {
	available bool
	err       error
	code      string
	mu        sync.Mutex
}

func (s *wp04SMSStub) Available(string) (bool, error) { return s.available, nil }
func (s *wp04SMSStub) SendCode(_ context.Context, _, _, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = code
	return s.err
}

func (s *wp04SMSStub) getCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

func waitWP04Code(t *testing.T, read func() string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if value := read(); value != "" {
			return value
		}
		time.Sleep(10 * time.Millisecond)
	}
	return read()
}

func startWP04LibTVRefreshServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, isRefresh bool)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/.well-known/oauth-authorization-server"):
			base := "http://" + r.Host
			writeJSON(w, http.StatusOK, map[string]any{
				"issuer":                           base,
				"authorization_endpoint":           base + "/authorize",
				"token_endpoint":                   base + "/token",
				"registration_endpoint":            base + "/register",
				"code_challenge_methods_supported": []string{"S256"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_ = r.ParseForm()
			handler(w, r, r.Form.Get("grant_type") == "refresh_token")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func newWP04LibTVRefreshService(t *testing.T, server *httptest.Server) (*Service, *model.User) {
	t.Helper()
	svc, _, admin := newLibTVTestService(t, server)
	svc.host = wp04TestHost{}
	return svc, admin
}

func TestWP04LibTVRefreshKeepsTokensOnTransientFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   map[string]any
	}{
		{name: "http-503", status: http.StatusServiceUnavailable, body: map[string]any{"error": "server_error"}},
		{name: "http-429", status: http.StatusTooManyRequests, body: map[string]any{"error": "temporarily_unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startWP04LibTVRefreshServer(t, func(w http.ResponseWriter, _ *http.Request, isRefresh bool) {
				if isRefresh {
					writeJSON(w, tc.status, tc.body)
					return
				}
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
			})
			svc, admin := newWP04LibTVRefreshService(t, server)
			if err := seedLibTVConnection(svc, admin.ID, "keep-access", "keep-refresh", time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.UpdateLibTVSetting(admin, LibTVSettingRequest{Enabled: true}); err != nil {
				t.Fatal(err)
			}
			_, err := svc.libTVAccessToken(false)
			if err == nil {
				t.Fatal("refresh on transient failure returned nil error")
			}
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || !appErr.Retryable || appErr.Status != http.StatusServiceUnavailable {
				t.Fatalf("transient error = %#v, want retryable 503 AppError", err)
			}
			_, value, readErr := svc.readLibTVSetting()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if value.RefreshToken != "keep-refresh" || value.AccessToken != "keep-access" || !value.Enabled {
				t.Fatalf("transient failure clobbered stored tokens: %+v", value)
			}
		})
	}
}

func TestWP04LibTVRefreshClearsTokensOnlyOnExplicitRevocation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		errTag string
	}{
		{name: "invalid-grant", status: http.StatusBadRequest, errTag: "invalid_grant"},
		{name: "unauthorized", status: http.StatusUnauthorized, errTag: "unauthorized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startWP04LibTVRefreshServer(t, func(w http.ResponseWriter, _ *http.Request, isRefresh bool) {
				if isRefresh {
					writeJSON(w, tc.status, map[string]any{"error": tc.errTag})
					return
				}
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
			})
			svc, admin := newWP04LibTVRefreshService(t, server)
			if err := seedLibTVConnection(svc, admin.ID, "old-access", "revoked-refresh", time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.UpdateLibTVSetting(admin, LibTVSettingRequest{Enabled: true}); err != nil {
				t.Fatal(err)
			}
			_, err := svc.libTVAccessToken(false)
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
				t.Fatalf("revoked error = %v, want 400 BadAuthRequest", err)
			}
			_, value, readErr := svc.readLibTVSetting()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if value.RefreshToken != "" || value.AccessToken != "" || value.Enabled {
				t.Fatalf("revoked grant did not clear authorization: %+v", value)
			}
		})
	}
}

func TestWP04LibTVRefreshLockNotHeldDuringNetwork(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := startWP04LibTVRefreshServer(t, func(w http.ResponseWriter, _ *http.Request, isRefresh bool) {
		if isRefresh {
			once.Do(func() { close(entered) })
			<-release
			writeJSON(w, http.StatusOK, map[string]any{"access_token": "fresh-access", "refresh_token": "fresh-refresh", "expires_in": 3600})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
	})
	svc, admin := newWP04LibTVRefreshService(t, server)
	if err := seedLibTVConnection(svc, admin.ID, "expired-access", "stale-refresh", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	refreshDone := make(chan error, 1)
	go func() {
		_, err := svc.libTVAccessToken(false)
		refreshDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("token refresh did not reach upstream")
	}
	updateDone := make(chan error, 1)
	go func() {
		_, err := svc.UpdateLibTVSetting(admin, LibTVSettingRequest{Enabled: true})
		updateDone <- err
	}()
	select {
	case err := <-updateDone:
		if err != nil {
			t.Fatalf("UpdateLibTVSetting while refresh blocked: %v", err)
		}
	case <-time.After(1 * time.Second):
		close(release)
		<-refreshDone
		t.Fatal("UpdateLibTVSetting blocked on libtvMu held across token network call")
	}
	close(release)
	if err := <-refreshDone; err != nil {
		t.Fatalf("libTVAccessToken after release: %v", err)
	}
}

func TestWP04PasswordResetEmailCodeLocksAfterWrongAttempts(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	hash, err := HashPassword("old-password")
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "reset-attempt-user", Username: "reset-attempt", Email: "attempt@example.com", Status: model.UserStatusActive, PasswordHash: hash}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	codeHash, err := svc.emailVerificationCodeHash(passwordResetPurpose, user.Email, "123456")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	record := model.EmailVerificationCode{ID: kernel.NewID(), Email: user.Email, CodeHash: codeHash, Purpose: passwordResetPurpose, ExpiresAt: now.Add(time.Minute), CreatedAt: now}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		if err := svc.ResetPassword(PasswordResetRequest{Email: user.Email, EmailCode: "654321", Password: "new-password"}); !isInvalidPasswordResetError(err) {
			t.Fatalf("wrong attempt %d error = %v", attempt+1, err)
		}
	}
	if err := svc.ResetPassword(PasswordResetRequest{Email: user.Email, EmailCode: "123456", Password: "new-password"}); !isInvalidPasswordResetError(err) {
		t.Fatalf("correct code accepted after 5 wrong attempts: err=%v", err)
	}
}

func TestWP04ValidateEmailRejectsDisplayNameForms(t *testing.T) {
	for _, value := range []string{"Foo <a@b.com>", `"Foo" <a@b.com>`} {
		if err := ValidateEmail(value); err == nil {
			t.Fatalf("ValidateEmail(%q) = nil, want error", value)
		}
	}
	if err := ValidateEmail("a@b.com"); err != nil {
		t.Fatalf("ValidateEmail(plain) = %v", err)
	}
}

func TestWP04ValidatePasswordRejectsOver72Bytes(t *testing.T) {
	if err := ValidatePassword(strings.Repeat("a", 72)); err != nil {
		t.Fatalf("72-byte password rejected: %v", err)
	}
	err := ValidatePassword(strings.Repeat("密", 25)) // 75 UTF-8 bytes, 25 runes
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("75-byte multibyte password error = %v, want 400 AppError", err)
	}
}

func TestWP04DisabledAccountWrongPasswordReturnsGenericUnauthorized(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	hash, err := HashPassword("correct-password")
	if err != nil {
		t.Fatal(err)
	}
	users := []model.User{
		{ID: "disabled-u", Username: "disableduser", PasswordHash: hash, Status: model.UserStatusDisabled},
		{ID: "active-u", Username: "activeuser", PasswordHash: hash, Status: model.UserStatusActive},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	_, wrongDisabled := svc.Login(LoginRequest{Username: "disableduser", Password: "wrong-password", AcceptedTerms: true})
	_, wrongActive := svc.Login(LoginRequest{Username: "activeuser", Password: "wrong-password", AcceptedTerms: true})
	_, unknown := svc.Login(LoginRequest{Username: "nosuchuser", Password: "wrong-password", AcceptedTerms: true})
	for name, err := range map[string]error{"disabled": wrongDisabled, "active": wrongActive, "unknown": unknown} {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnauthorized || err.Error() != "用户名、邮箱或密码不正确" {
			t.Fatalf("%s wrong password error = %#v, want generic 401", name, err)
		}
	}
	if _, err := svc.Login(LoginRequest{Username: "disableduser", Password: "correct-password", AcceptedTerms: true}); err == nil {
		t.Fatal("disabled account logged in with correct password")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusForbidden {
			t.Fatalf("disabled account correct password error = %v, want 403", err)
		}
	}
}

func TestWP04LoginUnknownAccountTimingMatchesWrongPassword(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	hash, err := HashPassword("correct-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "timing-u", Username: "timinguser", PasswordHash: hash, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	measure := func(account string) []time.Duration {
		samples := make([]time.Duration, 0, 7)
		for i := 0; i < 7; i++ {
			start := time.Now()
			_, _ = svc.Login(LoginRequest{Username: account, Password: "wrong-password", AcceptedTerms: true})
			samples = append(samples, time.Since(start))
		}
		for i := 0; i < len(samples); i++ {
			for j := i + 1; j < len(samples); j++ {
				if samples[j] < samples[i] {
					samples[i], samples[j] = samples[j], samples[i]
				}
			}
		}
		return samples
	}
	existingMedian := measure("timinguser")[3]
	unknownMedian := measure("missing-user")[3]
	ratio := float64(unknownMedian) / float64(existingMedian)
	if ratio < 0.25 || ratio > 4.0 {
		t.Fatalf("unknown/wrong-password timing ratio = %.2f (%v vs %v), want within [0.25, 4.0]", ratio, unknownMedian, existingMedian)
	}
}

func TestWP04RegistrationAndResetEmailDeliverOutsideGlobalLock(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	hash, err := HashPassword("strong-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "admin-u", Username: "adminuser", Email: "member@example.com", Role: model.UserRoleUser, Status: model.UserStatusActive, PasswordHash: hash}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: registrationSettingKey, ValueJSON: `{"enabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: `{"emailRegistration":true}`}).Error; err != nil {
		t.Fatal(err)
	}

	entered := make(chan string, 1)
	release := make(chan struct{})
	svc.SetMailSender(func(_ EmailSettingValue, recipient, _, _ string) error {
		if recipient == "first@example.com" {
			entered <- recipient
			<-release
		}
		return nil
	})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	regDone := make(chan error, 1)
	go func() { regDone <- svc.SendRegistrationEmailCode(EmailCodeRequest{Email: "first@example.com"}) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("registration delivery did not start")
	}

	resetDone := make(chan error, 1)
	go func() { resetDone <- svc.SendPasswordResetEmailCode(EmailCodeRequest{Email: "member@example.com"}) }()
	select {
	case err := <-resetDone:
		if err != nil {
			t.Fatalf("password reset send while registration SMTP blocked: %v", err)
		}
	case <-time.After(1 * time.Second):
		close(release)
		<-regDone
		<-resetDone
		t.Fatal("password reset delivery blocked on emailCodeMu held by registration SMTP")
	}
	close(release)
	if err := <-regDone; err != nil {
		t.Fatalf("registration send after release: %v", err)
	}
	waitForEmailLogCount(t, db, 2)
}

func TestWP04StartVerificationLoginTimingAndErrorShape(t *testing.T) {
	svc, db := newPasswordResetTestService(t)
	svc.host = wp04TestHost{}
	now := time.Now()
	hash, err := HashPassword("strong-password")
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{
		ID: "v-user", Username: "v-user", Email: "known@example.com", EmailVerifiedAt: &now,
		Phone: "+8613800009999", PhoneVerifiedAt: &now, Status: model.UserStatusActive, PasswordHash: hash,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: authPolicyKey, ValueJSON: `{"emailLogin":true,"smsLogin":true}`}).Error; err != nil {
		t.Fatal(err)
	}

	emailDone := make(chan struct{}, 2)
	svc.SetMailSender(func(_ EmailSettingValue, _, _, _ string) error {
		time.Sleep(500 * time.Millisecond)
		emailDone <- struct{}{}
		return nil
	})
	measureEmail := func(email string) time.Duration {
		start := time.Now()
		_, err := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "email", Email: email})
		if err != nil {
			t.Fatalf("StartVerification(%s): %v", email, err)
		}
		return time.Since(start)
	}
	knownDur := measureEmail(user.Email)
	unknownDur := measureEmail("stranger@example.com")
	diff := knownDur - unknownDur
	if diff < 0 {
		diff = -diff
	}
	if diff > 100*time.Millisecond {
		t.Fatalf("login code send timing differs by %v (known=%v, unknown=%v), want <100ms", diff, knownDur, unknownDur)
	}
	select {
	case <-emailDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected verification email delivery did not complete")
	}
	waitForEmailLogCount(t, db, 1)

	failingSMS := &wp04SMSStub{available: true, err: errors.New("sms upstream down")}
	svc.SetSMSDelivery(failingSMS)
	knownTicket, knownErr := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: user.Phone})
	unknownTicket, unknownErr := svc.StartVerification(context.Background(), nil, VerificationRequest{Purpose: "login", Method: "sms", Phone: "+8613800008888"})
	if knownErr != nil || unknownErr != nil || knownTicket == nil || unknownTicket == nil {
		t.Fatalf("SMS failure shapes differ: known=(%v,%v) unknown=(%v,%v)", knownTicket, knownErr, unknownTicket, unknownErr)
	}
	if waitWP04Code(t, failingSMS.getCode) == "" {
		t.Fatal("expected async SMS delivery attempt for known account")
	}
}

func TestWP04RandomTokenPanicsOnRandFailure(t *testing.T) {
	previous := randomTokenRead
	randomTokenRead = func([]byte) (int, error) { return 0, errors.New("entropy exhausted") }
	defer func() { randomTokenRead = previous }()
	defer func() {
		if recover() == nil {
			t.Fatal("RandomToken did not panic when crypto/rand failed")
		}
	}()
	_ = RandomToken()
}

func TestWP04SMTPIgnoresQuitErrorAfterDataAccepted(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		write := func(s string) { _, _ = io.WriteString(conn, s) }
		write("220 localhost ESMTP ready\r\n")
		inData := false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" || strings.HasSuffix(line, "\r\n.\r\n") {
					write("250 2.0.0 Ok: queued as 12345\r\n")
					// Server accepted DATA and closed before reading QUIT; close immediately.
					return
				}
				continue
			}
			switch {
			case strings.HasPrefix(strings.ToUpper(line), "EHLO"), strings.HasPrefix(strings.ToUpper(line), "HELO"):
				write("250-localhost\r\n250 PIPELINING\r\n")
			case strings.HasPrefix(strings.ToUpper(line), "MAIL"), strings.HasPrefix(strings.ToUpper(line), "RCPT"):
				write("250 2.1.0 Ok\r\n")
			case strings.HasPrefix(strings.ToUpper(line), "DATA"):
				inData = true
				write("354 End data with <CRLF>.<CRLF>\r\n")
			}
		}
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	err = sendSMTPMail(
		EmailSettingValue{Host: "127.0.0.1", Port: port, Encryption: "none", FromEmail: "noreply@example.com"},
		"recipient@example.com",
		OutgoingMail{Subject: "Test", Text: "hello"},
	)
	if err != nil {
		t.Fatalf("sendSMTPMail returned error after server accepted DATA: %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func TestWP04LinuxDOTokenAndProfileRejectRedirects(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var targetCalls atomic.Int32
	var leakedSecret atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCalls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "client_secret=top-secret") || r.Header.Get("Authorization") != "" {
			leakedSecret.Store(true)
		}
		writeJSON(w, http.StatusOK, map[string]any{"access_token": "stolen"})
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	setting := linuxDOSettingValue{
		ClientID: "client-id", ClientSecret: "top-secret", ClientAuthMethod: "client_secret_post",
		TokenURL: source.URL + "/token", UserInfoURL: source.URL + "/profile",
	}
	if _, err := exchangeLinuxDOCode(setting, "code", "verifier"); err == nil {
		t.Fatal("exchangeLinuxDOCode accepted 307 response")
	}
	if _, err := fetchLinuxDOProfile(setting, "token-value"); err == nil {
		t.Fatal("fetchLinuxDOProfile accepted 307 response")
	}
	if targetCalls.Load() != 0 || leakedSecret.Load() {
		t.Fatalf("LinuxDO followed redirect: calls=%d leaked=%v", targetCalls.Load(), leakedSecret.Load())
	}
}

func TestWP04JimengChecksNodeLimitBeforeFetchingResources(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"nodes":[`)
	for i := 0; i < jimengMaxNodes+1; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":"n%d","type":"image","layout":{"x":0,"y":0,"width":100,"height":100},"data":{"resourceId":"00000000-0000-4000-8000-%012d"}}`, i, i)
	}
	b.WriteString(`],"edges":[]}`)
	_, requests := newJimengFakeAPI(t, b.String(), nil)
	svc := newJimengTestService(t)
	_, err := svc.ImportJimeng("user-1", "canvas-1", jimengTestProjectID)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("ImportJimeng oversized error = %v, want 400", err)
	}
	batchCalls := 0
	for _, req := range *requests {
		if strings.Contains(req.Path, "resource/batch_get") {
			batchCalls++
		}
	}
	if batchCalls != 0 {
		t.Fatalf("resource/batch_get called %d times before node limit check", batchCalls)
	}
}

func TestWP04BindVerificationPreservesNonVerificationErrors(t *testing.T) {
	s, db, user, _ := newProfileTestService(t)
	smsStub := &wp04SMSStub{available: true}
	s.SetSMSDelivery(smsStub)
	ticket, err := s.StartVerification(context.Background(), user, VerificationRequest{Purpose: "bind", Method: "sms", Phone: "+8613800007777", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	code := smsStub.getCode()
	if len(code) != 6 {
		t.Fatalf("sms code = %q", code)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("wp04:inject_bind_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "auth_verifications" {
			tx.AddError(errors.New("injected bind database failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err = s.BindVerification(user, VerificationConfirm{Ticket: ticket.Ticket, SMSCode: code})
	if err == nil || !strings.Contains(err.Error(), "injected bind database failure") {
		t.Fatalf("BindVerification error = %v, want underlying database failure", err)
	}
}
