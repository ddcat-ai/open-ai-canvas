package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestVideoReplicationTemplateRouteRemoved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	svc := &service.Service{}
	RegisterCanvasAPI(router.Group("/api"), svc)
	router.NoRoute(SystemProxyNoRouteHandler(svc))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/video-replication/template-remix", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("retired endpoint returned %d, want 404", recorder.Code)
	}

	for _, route := range router.Routes() {
		if route.Method == http.MethodPost && route.Path == "/api/video-replication/projects" {
			return
		}
	}
	t.Fatal("video replication project creation route is missing")
}
