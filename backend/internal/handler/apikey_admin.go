// 管理端系统渠道 API Key 接口：列出、签发与吊销。
//
// 所有接口在 service 层通过 RequireAdmin 校验身份；这里只做参数解析与响应封装。
// 明文只在签发响应里出现一次；列表响应只有元数据，既不含明文也不含哈希。
package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterAdminAPIKeyRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/system-channel-api-keys", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		list, err := svc.AdminListAPIKeys(user)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, list)
	})

	r.POST("/admin/system-channel-api-keys", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req struct {
			UserID             string   `json:"userId"`
			Label              string   `json:"label"`
			Channels           []string `json:"channels"`
			RateLimitPerMinute int      `json:"rateLimitPerMinute"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, service.BadAuthRequest("签发参数格式无效"))
			return
		}
		issued, err := svc.AdminIssueAPIKey(user, req.UserID, req.Label, req.Channels, req.RateLimitPerMinute)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, issued)
	})

	r.PATCH("/admin/system-channel-api-keys/settings", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
			failService(c, service.BadAuthRequest("请指定 enabled"))
			return
		}
		if err := svc.AdminSetAPIKeyAuthEnabled(user, *req.Enabled); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"enabled": *req.Enabled})
	})

	r.PATCH("/admin/system-channel-api-keys/channels/:channelId", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
			failService(c, service.BadAuthRequest("请指定 enabled"))
			return
		}
		if err := svc.AdminSetAPIKeyChannelEnabled(user, c.Param("channelId"), *req.Enabled); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"enabled": *req.Enabled})
	})

	r.POST("/admin/system-channel-api-keys/:id/revoke", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		if err := svc.AdminRevokeAPIKey(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true})
	})
}
