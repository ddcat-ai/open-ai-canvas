package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func registerPromotionAdminManagementRoutes(group *gin.RouterGroup, svc *service.Service) {
	group.GET("/partners/:id/daily-status", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := svc.AdminPromotionDailyStatus(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	group.GET("/partners/:id/ownership-history", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		rows, err := svc.AdminPromotionOwnershipHistory(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": rows})
	})
	group.POST("/partners/:id/disable-l2", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Confirmed bool `json:"confirmed"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || !req.Confirmed {
			failService(c, service.BadAuthRequest("请明确确认停用二级推广人"))
			return
		}
		if err := svc.DisablePromotionLevel2(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"success": true})
	})
}
