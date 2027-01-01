package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/service"
)

func RegisterPromotionRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/promotion/access", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		access, err := svc.PromotionAccessDetails(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, access)
	})
	registerPromotionStatementRoutes(r, svc)
	r.GET("/promotion/customers", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		items, err := svc.PromotionMyCustomers(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})
	r.POST("/promotion/customers/transfer", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionTransferRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.TransferPromotionCustomer(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.GET("/admin/promotion/partners", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		items, err := svc.AdminPromotionPartners(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})
	r.PUT("/admin/promotion/partners", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionPartnerRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.ConfigurePromotionPartner(user, req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
	r.GET("/admin/promotion/companies", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		items, err := svc.AdminPromotionCompanies(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})
	r.POST("/admin/promotion/companies/:id/transfer", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			ExpectedPartnerID string `json:"expectedPartnerId"`
			TargetPartnerID   string `json:"targetPartnerId"`
			Reason            string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.TransferPromotionCompany(user, c.Param("id"), req.ExpectedPartnerID, req.TargetPartnerID, req.Reason); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
	r.POST("/admin/promotion/customers", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionBindingRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.BindPromotionCustomer(user, req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
	r.GET("/admin/promotion/partners/:id/customers", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		items, err := svc.PromotionCustomers(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})
}
