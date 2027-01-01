package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func TestPromotionDebitRoutesAreAdminReadOnly(t *testing.T) {
	r := gin.New()
	registerPromotionStatementRoutes(r.Group("/api"), &service.Service{})
	for _, path := range []string{"/statements/stmt/debit-snapshots", "/debit-snapshots/review"} {
		for _, tc := range []struct {
			method, path string
			status       int
		}{
			{http.MethodGet, "/api/admin/promotion" + path, http.StatusUnauthorized},
			{http.MethodGet, "/api/promotion" + path, http.StatusNotFound},
			{http.MethodPost, "/api/admin/promotion" + path, http.StatusNotFound},
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
			}
		}
	}
}
