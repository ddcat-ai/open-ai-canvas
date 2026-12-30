package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestRegisterCanvasAPIExposesOpenAPIAndProjects(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterCanvasAPI(router.Group("/api"), &service.Service{})

	wanted := map[string]bool{
		"POST /api/agent/quote":                                             false,
		"POST /api/agent/analyze":                                           false,
		"POST /api/agent/recommend":                                         false,
		"POST /api/agent/generate":                                          false,
		"POST /api/agent/generate/stream":                                   false,
		"GET /api/openapi.yaml":                                             false,
		"GET /api/auth/settings":                                            false,
		"POST /api/auth/login":                                              false,
		"POST /api/auth/register":                                           false,
		"GET /api/admin/settings/captcha":                                   false,
		"PATCH /api/admin/settings/captcha":                                 false,
		"GET /api/admin/settings/database-backup":                           false,
		"PATCH /api/admin/settings/database-backup":                         false,
		"POST /api/admin/settings/database-backup/test-storage":             false,
		"POST /api/admin/database-backups/key":                              false,
		"GET /api/admin/database-backups/key/download":                      false,
		"POST /api/admin/database-backups":                                  false,
		"GET /api/admin/database-backups":                                   false,
		"POST /api/admin/database-backups/:id/cancel":                       false,
		"GET /api/admin/database-backups/:id/download":                      false,
		"GET /api/workbench/tools":                                          false,
		"GET /api/workbench/tasks":                                          false,
		"POST /api/workbench/tasks":                                         false,
		"GET /api/projects":                                                 false,
		"POST /api/dramas/:id/jobs/:jobId/cancel":                           false,
		"POST /api/dramas/:id/episodes/:episodeId/rewrite":                  false,
		"GET /api/teams":                                                    false,
		"GET /api/teams/credit-overview":                                    false,
		"POST /api/teams/:teamId/groups":                                    false,
		"POST /api/team-invitations/:id/accept":                             false,
		"GET /api/teams/:teamId/wallet":                                     false,
		"POST /api/teams/:teamId/asset-publications":                        false,
		"POST /api/teams/:teamId/workspace/tasks/quote":                     false,
		"PATCH /api/teams/:teamId/workspace/canvas-projects/:id/operations": false,
		"GET /api/teams/:teamId/workspace/assets":                           false,
		"POST /api/tasks":                                                   false,
		"GET /api/voice-profiles/library":                                   false,
		"POST /api/voice-profiles/sync":                                     false,
		"POST /api/voice-profiles/operations":                               false,
		"PUT /api/voice-profiles/rates":                                     false,
		"POST /api/tasks/:id/recover-media":                                 false,
		"GET /api/resources":                                                false,
		"POST /api/developer/api-keys":                                      false,
		"GET /api/developer/api-keys":                                       false,
		"DELETE /api/developer/api-keys/:id":                                false,
		"GET /api/v1/models":                                                false,
		"POST /api/v1/generations":                                          false,
		"GET /api/v1/generations/:id":                                       false,
		"GET /api/skills/presets":                                           false,
		"GET /api/agent/skills/usage":                                       false,
		"GET /api/admin/request-protocols":                                  false,
		"POST /api/admin/request-protocols":                                 false,
		"POST /api/admin/request-protocols/check":                           false,
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := wanted[key]; exists {
			wanted[key] = true
		}
	}
	for route, found := range wanted {
		if !found {
			t.Errorf("route %s is not registered", route)
		}
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/openapi.yaml", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "openapi: 3.0.3") || !strings.Contains(recorder.Body.String(), "url: /api") {
		t.Fatalf("openapi.yaml status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/skills/presets", nil))
	if recorder.Code != http.StatusUnauthorized || strings.Contains(recorder.Body.String(), `"presets"`) {
		t.Fatalf("skills presets status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPublicAPIReturnsBearerErrorShape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterPublicAPIRoutes(router.Group("/api"), &service.Service{})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"error"`) || strings.Contains(recorder.Body.String(), `"code":0`) {
		t.Fatalf("unexpected public API error body: %s", recorder.Body.String())
	}
}
