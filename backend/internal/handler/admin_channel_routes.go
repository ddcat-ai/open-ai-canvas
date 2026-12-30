// 管理端系统渠道与提示词模板接口。

package handler

import (
	"net/http"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerAdminChannelRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerChannelWebsiteRoutes(r, svc)
	r.GET("/admin/channels", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		channels, err := svc.AdminSystemChannelPage(user, service.AdminListQuery{Keyword: c.Query("keyword"), Status: c.Query("status"), Page: page, Limit: limit})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, channels)
	}))
	r.POST("/admin/channels", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.ChannelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		channel, err := svc.CreateSystemChannel(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"channel": channel})
	}))
	r.POST("/admin/channels/:id/duplicate", withUser(svc, func(c *gin.Context, user *model.User) {
		channel, err := svc.DuplicateSystemChannel(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"channel": channel})
	}))
	r.PATCH("/admin/channels/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.ChannelRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		channel, err := svc.UpdateSystemChannel(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"channel": channel})
	}))
	r.DELETE("/admin/channels/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteSystemChannel(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))
	// 导出不含任何密钥；ids 为空时导出全部系统渠道。
	r.POST("/admin/channels/export", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req struct {
			IDs []string `json:"ids"`
		}
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				failBind(c, err)
				return
			}
		}
		exported, err := svc.ExportSystemChannels(user, req.IDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, exported)
	}))
	r.POST("/admin/channels/import", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
		var req service.SystemChannelExport
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.ImportSystemChannels(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/admin/provider-catalog", withUser(svc, func(c *gin.Context, user *model.User) {
		view, err := svc.AdminProviderCatalog(c.Request.Context(), user, false)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.POST("/admin/provider-catalog/refresh", withUser(svc, func(c *gin.Context, user *model.User) {
		view, err := svc.AdminProviderCatalog(c.Request.Context(), user, true)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.POST("/admin/provider-catalog/:id/verify", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.ProviderCatalogVerifyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.VerifyProviderCatalogKey(c.Request.Context(), user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/admin/provider-catalog/:id/install", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.ProviderCatalogInstallRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		channel, err := svc.InstallProviderCatalog(c.Request.Context(), user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"channel": channel})
	}))
	r.GET("/admin/prompt-templates", withUser(svc, func(c *gin.Context, user *model.User) {
		templates, definitions, err := svc.AdminPromptTemplates(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"templates": templates, "definitions": definitions})
	}))
	r.POST("/admin/prompt-templates", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.PromptTemplateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		template, err := svc.CreatePromptTemplate(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"template": template})
	}))
	r.PATCH("/admin/prompt-templates/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.PromptTemplateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		template, err := svc.UpdatePromptTemplate(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"template": template})
	}))
	r.DELETE("/admin/prompt-templates/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeletePromptTemplate(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))
}
