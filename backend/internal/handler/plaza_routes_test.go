package handler

import (
	"encoding/json"
	"net/http"
	"testing"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestPlazaHTTPPublicationGates(t *testing.T) {
	env := setupOfficialAssetTestEnv(t)
	api := env.router.Group("/api")
	svc := service.New(repository.New(env.db), t.TempDir())
	RegisterPlazaRoutes(api, svc)
	RegisterPlazaMediaRoutes(api, svc)
	input := map[string]any{"title": "片场", "author": "导演", "sourcePlatform": "影策原创", "category": "短片", "mediaType": "video", "mediaResourceId": "res-video", "coverResourceId": "res-image", "displayConsent": true, "rightsNote": "自有成片，允许站内展示"}
	call := func(method, path string, body any, cookie string, want int) json.RawMessage {
		t.Helper()
		got, reply := env.call(t, method, "/api"+path, body, cookie)
		if got != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, got, want, reply.Msg)
		}
		return reply.Data
	}
	call("POST", "/plaza/submissions", input, "", http.StatusUnauthorized)
	call("POST", "/plaza/submissions", input, env.userCookie, http.StatusBadRequest)
	result := call("POST", "/plaza/submissions", input, env.adminCookie, http.StatusOK)
	var payload struct {
		Work struct {
			ID string `json:"id"`
		} `json:"work"`
	}
	if err := json.Unmarshal(result, &payload); err != nil || payload.Work.ID == "" {
		t.Fatalf("invalid submission: %s", result)
	}
	path := "/plaza/works/" + payload.Work.ID
	call("GET", path, nil, "", http.StatusNotFound)
	call("GET", "/admin/plaza/works", nil, env.userCookie, http.StatusForbidden)
	review := "/admin/plaza/works/" + payload.Work.ID + "/review"
	call("POST", review, map[string]string{"action": "approve"}, env.adminCookie, http.StatusOK)
	data := call("GET", path, nil, "", http.StatusOK)
	var public struct {
		Work map[string]any `json:"work"`
	}
	if err := json.Unmarshal(data, &public); err != nil || public.Work["mediaUrl"] != "/api"+path+"/media/media" || public.Work["rightsNote"] != nil || public.Work["durationMs"] != float64(5000) {
		t.Fatalf("invalid public response: %s", data)
	}
	call("POST", review, map[string]string{"action": "unpublish"}, env.adminCookie, http.StatusOK)
	call("GET", path, nil, "", http.StatusNotFound)
}
