package handler

import (
	"yingce/backend/internal/model"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func registerChannelWebsiteRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/channels/:id/catalog-status", withUser(svc, func(c *gin.Context, user *model.User) {
		result, err := svc.AdminChannelCatalogStatus(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/admin/channel-websites", withUser(svc, func(c *gin.Context, user *model.User) {
		sites, err := svc.AdminChannelWebsites(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"websites": sites})
	}))
	save := func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.ChannelWebsiteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		site, err := svc.SaveAdminChannelWebsite(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"website": site})
	}
	r.POST("/admin/channel-websites", save)
	r.PATCH("/admin/channel-websites/:id", save)
	r.DELETE("/admin/channel-websites/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteAdminChannelWebsite(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))
	r.GET("/admin/channels/:id/protocol-suggestion", withUser(svc, func(c *gin.Context, user *model.User) {
		result, err := svc.AdminChannelProtocolSuggestion(user, c.Param("id"), c.Query("providerModelKey"), c.Query("capability"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
}
