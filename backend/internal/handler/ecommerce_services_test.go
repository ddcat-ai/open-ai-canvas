package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

type ecommerceTestTransport func(*http.Request) (*http.Response, error)

func (f ecommerceTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAdminEcommerceServicesHTTP(t *testing.T) {
	t.Setenv("SANDBASE_API_KEY", "fixture-sand")
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "fixture-volc")
	t.Setenv("VOLC_WEB_SEARCH_URL", "")
	t.Setenv("BRAVE_SEARCH_API_KEY", "")
	router, svc, db, _ := newDiscoverHandlerTestRouter(t)
	registerEcommerceServices(router.Group("/api"), svc)
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		if err := db.Create(&model.User{ID: string(role), Username: "services_" + string(role), Role: role, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin, member := testSessionCookie(t, db, string(model.UserRoleAdmin)), testSessionCookie(t, db, string(model.UserRoleUser))
	const base = "/api/admin/ecommerce/services"
	send := func(cookie *http.Cookie, method, suffix, body string, expected int) string {
		t.Helper()
		req := httptest.NewRequest(method, base+suffix, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var envelope struct {
			Code int `json:"code"`
		}
		if w.Code != expected || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || (expected == 200) != (envelope.Code == 0) || strings.Contains(w.Body.String(), "fixture-") {
			t.Fatalf("unexpected %s %s response (status=%d)", method, suffix, w.Code)
		}
		return w.Body.String()
	}
	calls := 0
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = ecommerceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.search.brave.com" || r.Header.Get("X-Subscription-Token") != "fixture-brave" || strings.Contains(r.URL.String(), "fixture-") {
			t.Fatal("wrong provider or key")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"web":{"results":[]}}`))}, nil
	})
	for method, suffix := range map[string]string{"GET": "", "PUT": "/brave", "DELETE": "/brave", "POST": "/brave/test"} {
		send(nil, method, suffix, `{"apiKey":"fixture-brave"}`, 401)
		send(member, method, suffix, `{"apiKey":"fixture-brave"}`, 403)
	}
	before := send(admin, "GET", "", "", 200)
	if strings.Count(before, `"source":"environment"`) != 2 || strings.Count(before, `"source":"none"`) != 1 {
		t.Fatal("wrong initial service states")
	}
	for _, raw := range []string{`{}`, `null`, `{"apiKey":null}`, `{"apiKey":" "}`, `{"apiKey":"bad\nkey"}`, `{"apiKey":"fixture-brave","url":"other"}`, `{"apiKey":"fixture-brave"}{}`, `{"apiKey":"` + strings.Repeat("x", 8200) + `"}`} {
		send(admin, "PUT", "/brave", raw, 400)
	}
	send(admin, "PUT", "/other", `{"apiKey":"fixture-brave"}`, 400)
	send(admin, "POST", "/brave/test", `{"useCurrent":true}`, 400)
	send(admin, "POST", "/brave/test", `{}`, 400)
	send(admin, "POST", "/brave/test", `{"useCurrent":true,"apiKey":"fixture-brave"}`, 400)
	if calls != 0 {
		t.Fatal("unexpected external call during validation")
	}
	if !strings.Contains(send(admin, "POST", "/brave/test", `{"apiKey":"fixture-brave"}`, 200), `"source":"draft"`) || send(admin, "GET", "", "", 200) != before {
		t.Fatal("draft test changed configuration")
	}
	send(admin, "PUT", "/brave", `{"apiKey":"fixture-brave"}`, 200)
	if calls != 1 || !strings.Contains(send(admin, "GET", "", "", 200), `"source":"admin"`) {
		t.Fatal("save performed a test or failed to persist")
	}
	for range 4 {
		if !strings.Contains(send(admin, "POST", "/brave/test", `{"useCurrent":true}`, 200), `"source":"admin"`) {
			t.Fatal("did not use stored key")
		}
	}
	send(admin, "POST", "/brave/test", `{"useCurrent":true}`, 429)
	if calls != 5 {
		t.Fatal("unexpected probe count", calls)
	}
	send(admin, "DELETE", "/brave", "", 200)
	if send(admin, "GET", "", "", 200) != before {
		t.Fatal("removal changed other services")
	}
}
