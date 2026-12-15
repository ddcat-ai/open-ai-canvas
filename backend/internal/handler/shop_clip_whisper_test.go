package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestAdminShopClipWhisperHTTP(t *testing.T) {
	router, svc, db, _ := newDiscoverHandlerTestRouter(t)
	registerShopClipWhisper(router.Group("/api"), svc)
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		if err := db.Create(&model.User{ID: string(role), Username: "clip_speech_" + string(role), Role: role, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := testSessionCookie(t, db, string(model.UserRoleAdmin))
	user := testSessionCookie(t, db, string(model.UserRoleUser))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || r.Method != http.MethodGet {
			t.Error("unexpected upstream request")
		}
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	t.Setenv("CANVAS_SHOP_CLIP_WHISPER_BASE_URL", server.URL)
	request := func(cookie *http.Cookie, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/shop-clips/whisper"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var out struct {
			Code int `json:"code"`
		}
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil || (out.Code == 0) != (status == 200) || strings.Contains(w.Body.String(), server.URL) {
			t.Fatalf("%s %s: status=%d code=%d", method, path, w.Code, out.Code)
		}
		return w.Body.String()
	}
	const valid = `{"baseUrl":"","language":"zh"}`
	for method, path := range map[string]string{"GET": "", "PUT": "", "POST": "/test", "DELETE": ""} {
		request(nil, method, path, valid, 401)
		request(user, method, path, valid, 403)
	}
	original := request(admin, "GET", "", "", 200)
	request(admin, "POST", "/test", `{"baseUrl":"http://127.0.0.1:1","language":"zh"}`, 422)
	for _, body := range []string{`{}`, `null`, `{"language":"xx"}`, `{"language":"zh","other":"1"}`, valid + valid, `{"baseUrl":"` + strings.Repeat("a", 8200) + `","language":"zh"}`} {
		request(admin, "PUT", "", body, 400)
	}
	if !strings.Contains(request(admin, "POST", "/test", valid, 200), "elapsedMs") || request(admin, "GET", "", "", 200) != original {
		t.Error("connection test changed settings")
	}
	if !strings.Contains(request(admin, "PUT", "", valid, 200), `"source":"admin"`) || !strings.Contains(request(admin, "GET", "", "", 200), `"language":"zh"`) {
		t.Error("update did not persist")
	}
	if request(admin, "DELETE", "", "", 200) != original {
		t.Error("reset did not restore server")
	}
}
