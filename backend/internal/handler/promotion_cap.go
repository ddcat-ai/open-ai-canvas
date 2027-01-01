package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/service"
)

func registerPromotionCapRoutes(group *gin.RouterGroup, svc *service.Service, admin bool) {
	group.GET("/cap-policy", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		data, err := svc.ReadPromotionCapPolicy(actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
	if !admin {
		return
	}
	group.PUT("/cap-policy", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionCapRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		data, err := svc.SavePromotionCapPolicy(actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
	group.GET("/statements/:id/pending-costs", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page, size := promotionPagination(c)
		data, err := svc.PromotionPendingCosts(actor, c.Param("id"), page, size)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
	group.POST("/partners/:id/costs", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionCostRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.ResolvePromotionCost(actor, c.Param("id"), req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
}
