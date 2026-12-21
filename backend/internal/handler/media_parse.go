package handler

import (
	"net/http"
	"strconv"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerMediaParseRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/public/media-parse", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		result, err := svc.PublicMediaParse()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	bind := func(c *gin.Context, dest any, limit int64) bool {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		if err := decodeWorkbenchJSON(c, dest); err != nil {
			fail(c, 400, err)
			return false
		}
		return true
	}
	r.POST("/workbench/media-parse", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.MediaParseRequest
		if !bind(c, &req, 32<<10) {
			return
		}
		result, err := svc.ParseMedia(c.Request.Context(), user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin := r.Group("/admin/workbench/media-parse")
	admin.GET("", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := svc.AdminMediaParse(actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	admin.PUT("", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.MediaParseSettingsRequest
		if !bind(c, &req, 64<<10) {
			return
		}
		if err = svc.SaveMediaParse(actor, req); err != nil {
			failService(c, err)
			return
		}
		ok(c, true)
	})
	admin.POST("/test", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Endpoint string `json:"endpoint"`
		}
		if !bind(c, &req, 8192) {
			return
		}
		if err = svc.TestMediaParse(c.Request.Context(), actor, req.Endpoint); err != nil {
			failService(c, err)
			return
		}
		ok(c, true)
	})
	admin.GET("/logs", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
		if err != nil {
			fail(c, 400, err)
			return
		}
		logs, err := svc.AdminMediaParseHistory(actor, page, c.Query("user"), c.Query("platform"), c.Query("status"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, logs)
	})
}
