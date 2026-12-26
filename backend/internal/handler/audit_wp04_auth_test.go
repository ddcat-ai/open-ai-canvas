package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
)

func TestWP04LoginAccountLimitAppliesAcrossIPs(t *testing.T) {
	router, _, _ := profileHandlerFixture(t)
	for i := 1; i <= 11; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"profile-user","password":"wrong-password","acceptedTerms":true}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:12345", i)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if i <= 10 && rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401 (%s)", i, rec.Code, rec.Body.String())
		}
		if i == 11 {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("11th attempt from a fresh IP status = %d, want 429 (%s)", rec.Code, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["reason"] != "rate_limited" {
				t.Fatalf("429 reason = %v, want rate_limited", body["reason"])
			}
		}
	}
}

func TestWP04AuthSessionReportsDatabaseErrorInsteadOfNullUser(t *testing.T) {
	router, db, cookie := profileHandlerFixture(t)
	if err := db.Exec("DROP TABLE auth_sessions").Error; err != nil {
		t.Fatal(err)
	}
	failed := profileRequest(router, http.MethodGet, "/api/auth/session", "", cookie)
	if failed.Code != http.StatusInternalServerError {
		t.Fatalf("session on DB failure status = %d, want 500 (%s)", failed.Code, failed.Body.String())
	}
	if strings.Contains(failed.Body.String(), "no such table") {
		t.Fatalf("session DB failure leaked raw error: %s", failed.Body.String())
	}
	anonymous := profileRequest(router, http.MethodGet, "/api/auth/session", "", "")
	if anonymous.Code != http.StatusOK {
		t.Fatalf("anonymous session status = %d, want 200", anonymous.Code)
	}
}

func TestWP04LinuxDOCallbackDoesNotLeakRawError(t *testing.T) {
	router, db, _ := profileHandlerFixture(t)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"upstream_internal_refused"}`))
	}))
	defer tokenServer.Close()
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")

	settingJSON := `{"enabled":true,"clientId":"linuxdo-client","tokenUrl":` + strconvQuote(tokenServer.URL+"/token") + `,"authorizationUrl":` + strconvQuote(tokenServer.URL+"/authorize") + `,"userInfoUrl":` + strconvQuote(tokenServer.URL+"/profile") + `,"redirectUrl":"https://canvas.example.com/api/auth/linuxdo/callback"}`
	if err := db.Create(&model.SystemSetting{Key: "linuxdo_oauth", ValueJSON: settingJSON}).Error; err != nil {
		t.Fatal(err)
	}
	stateValue := "wp04-linuxdo-state"
	if err := db.Create(&model.OAuthState{ID: "wp04-linuxdo-state", Provider: "linuxdo", StateHash: auth.HashToken(stateValue), CodeVerifier: "verifier", ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	rec := profileRequest(router, http.MethodGet, "/api/auth/linuxdo/callback?state="+url.QueryEscape(stateValue)+"&code=abc", "", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("callback status = %d, want 302 (%s)", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("Location")
	if strings.Contains(location, "Token") || strings.Contains(location, "502") || strings.Contains(location, "upstream") {
		t.Fatalf("redirect leaked raw error details: %s", location)
	}
	if !strings.Contains(location, url.QueryEscape("Linux.do 登录失败，请重试")) {
		t.Fatalf("redirect error message = %s, want generic LinuxDO failure message", location)
	}
}

func TestWP04RegisterOverlongPasswordReturns400(t *testing.T) {
	router, _, _ := profileHandlerFixture(t)
	body := `{"username":"overlongpw","password":"` + strings.Repeat("a", 73) + `","acceptedTerms":true}`
	rec := profileRequest(router, http.MethodPost, "/api/auth/register", body, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("register 73-byte password status = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func strconvQuote(s string) string {
	encoded, _ := json.Marshal(s)
	return string(encoded)
}
