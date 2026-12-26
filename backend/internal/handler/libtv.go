package handler

import (
	"net/http"
	"strings"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterLibTVRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/settings/libtv", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminLibTVSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/libtv", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.LibTVSettingRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		setting, err := svc.UpdateLibTVSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.POST("/admin/settings/libtv/test", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.LibTVImportRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		if err := svc.TestLibTV(user, strings.TrimSpace(req.UUID)); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))
	r.POST("/admin/settings/libtv/oauth/start", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.LibTVConnectStartRequest
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				failBind(c, err)
				return
			}
		}
		result, err := svc.StartLibTVOAuth(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/admin/settings/libtv/oauth/callback", func(c *gin.Context) {
		page, status, err := svc.CompleteLibTVOAuthCallback(c.Query("code"), c.Query("state"), c.Query("error"), c.Query("error_description"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Data(status, "text/html; charset=utf-8", []byte(page))
	})
	r.POST("/admin/settings/libtv/oauth/complete", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.LibTVConnectCompleteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		setting, err := svc.CompleteLibTVOAuth(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.POST("/admin/settings/libtv/oauth/disconnect", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.DisconnectLibTV(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.POST("/canvas-projects/:id/import/libtv", withUser(svc, func(c *gin.Context, user *model.User) {
		if user == nil {
			failService(c, service.Unauthorized("请先登录"))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.LibTVImportRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.ImportLibTV(user.ID, c.Param("id"), strings.TrimSpace(req.UUID))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
}
