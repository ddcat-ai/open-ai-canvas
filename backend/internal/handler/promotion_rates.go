package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func registerPromotionRateRoutes(group *gin.RouterGroup, svc *service.Service, admin bool) {
	if admin {
		group.GET("/rate-changes", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			items, err := svc.AdminPromotionRateChangeViews(user, c.DefaultQuery("status", "pending"))
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"items": items})
		})
		group.POST("/rate-changes/:id/review", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var req struct {
				Approve *bool  `json:"approve"`
				Note    string `json:"note"`
			}
			if err := c.ShouldBindJSON(&req); err != nil || req.Approve == nil {
				failService(c, service.BadAuthRequest("请选择批准或拒绝"))
				return
			}
			row, err := svc.ReviewPromotionRateChange(user, c.Param("id"), service.PromotionL2ReviewRequest{Approve: *req.Approve, Note: req.Note})
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, service.PromotionRateChangeResponse(row))
		})
		return
	}
	group.GET("/downlines", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		result, err := svc.PromotionMyDownlineParameters(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	group.POST("/rate-changes", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionL2RateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, service.BadAuthRequest("参数申请无效"))
			return
		}
		row, err := svc.SubmitPromotionRateChange(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, service.PromotionRateChangeResponse(row))
	})
	group.POST("/rate-changes/:id/withdraw", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.WithdrawPromotionRateChange(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"success": true})
	})
}
