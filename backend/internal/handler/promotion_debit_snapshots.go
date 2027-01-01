package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func registerPromotionDebitRoutes(admin *gin.RouterGroup, svc *service.Service) {
	admin.GET("/statements/:id/debit-snapshots", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page, size := promotionPagination(c)
		data, err := svc.PromotionStatementDebits(c.Request.Context(), user, c.Param("id"), page, size)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
	admin.GET("/debit-snapshots/review", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page, size := promotionPagination(c)
		data, err := svc.PromotionReviewDebits(c.Request.Context(), user, page, size)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
}
