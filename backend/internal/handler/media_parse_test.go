package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMediaParseRoutes(t *testing.T) {
	router, svc, _, _ := newDiscoverHandlerTestRouter(t)
	RegisterWorkbenchRoutes(router.Group("/api"), svc)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/public/media-parse", http.StatusOK},
		{"POST", "/workbench/media-parse", http.StatusUnauthorized},
		{"GET", "/admin/workbench/media-parse", http.StatusUnauthorized},
		{"PUT", "/admin/workbench/media-parse", http.StatusUnauthorized},
		{"POST", "/admin/workbench/media-parse/test", http.StatusUnauthorized},
		{"GET", "/admin/workbench/media-parse/logs", http.StatusUnauthorized},
	} {
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(tc.method, "/api"+tc.path, nil))
		if res.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, res.Code, res.Body.String())
		}
		if tc.status == 200 && (res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), `"enabled":false`) || strings.Contains(res.Body.String(), "endpoint") || strings.Contains(res.Body.String(), "secret")) {
			t.Fatal(res.Body.String())
		}
	}
}
