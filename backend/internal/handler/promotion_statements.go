package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func promotionPagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	return page, size
}

func registerPromotionStatementRoutes(r *gin.RouterGroup, svc *service.Service) {
	for _, base := range []string{"/promotion", "/admin/promotion"} {
		admin := base == "/admin/promotion"
		group := r.Group(base)
		group.Use(func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				c.Abort()
				return
			}
			if admin {
				if err := svc.RequireAdmin(user); err != nil {
					failService(c, err)
					c.Abort()
					return
				}
			}
			limit := 60
			if c.Request.Method != http.MethodGet {
				limit = 6
			}
			if !enforceRateLimit(c, "promotion:"+c.Request.Method+":"+user.ID, limit, time.Minute) {
				c.Abort()
				return
			}
			c.Header("Cache-Control", "private, no-store")
			c.Next()
		})
		registerPromotionCapRoutes(group, svc, admin)
		registerPromotionOnboardingRoutes(group, svc, admin)
		registerPromotionRateRoutes(group, svc, admin)
		if admin {
			registerPromotionAdminManagementRoutes(group, svc)
			registerPromotionDebitRoutes(group, svc)
		}
		if !admin {
			registerPromotionInvitationRoutes(group, svc)
		}
		listPath := "/statements"
		if admin {
			listPath = "/partners/:id/statements"
		}
		group.GET(listPath, func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			partnerID := user.ID
			if admin {
				partnerID = c.Param("id")
			}
			page, size := promotionPagination(c)
			data, err := svc.PromotionStatementList(user, partnerID, page, size)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.GET("/statements/:id", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			page, size := promotionPagination(c)
			data, err := svc.PromotionStatementDetails(user, c.Param("id"), page, size)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.GET("/statements/:id/refunds", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			page, size := promotionPagination(c)
			data, err := svc.PromotionStatementRefunds(user, c.Param("id"), page, size)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.GET("/statements/:id/proof", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			proof, err := svc.ReadPromotionProof(user, c.Param("id"))
			if err != nil {
				failService(c, err)
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
			c.Header("Content-Disposition", `inline; filename="payment-proof.png"`)
			c.Data(http.StatusOK, proof.MimeType, proof.Data)
		})
		if !admin {
			continue
		}
		group.POST("/partners/:id/statements", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var req struct {
				Month string `json:"month"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			data, err := svc.RefreshPromotionStatement(user, c.Param("id"), req.Month)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.POST("/statements/:id/approve", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var req struct {
				Version int64 `json:"version"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			data, err := svc.ApprovePromotionMonth(user, c.Param("id"), req.Version)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.POST("/statements/:id/payment", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*1024*1024)
			if err := c.Request.ParseMultipartForm(3 * 1024 * 1024); err != nil {
				failService(c, service.BadAuthRequest("凭证上传格式无效或文件过大"))
				return
			}
			if c.Request.MultipartForm != nil {
				defer c.Request.MultipartForm.RemoveAll()
			}
			file, err := c.FormFile("proof")
			if err != nil && !errors.Is(err, http.ErrMissingFile) {
				failService(c, service.BadAuthRequest("凭证上传格式无效"))
				return
			}
			version, _ := strconv.ParseInt(c.PostForm("version"), 10, 64)
			data, err := svc.RecordPromotionPayment(user, c.Param("id"), service.PromotionPaidRequest{PayoutAccountID: c.PostForm("payoutAccountId"), Version: version, AmountCents: c.PostForm("amountCents"), PaidAt: c.PostForm("paidAt"), Method: c.PostForm("method"), Reference: c.PostForm("reference"), Note: c.PostForm("note")}, file)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
		group.POST("/partners/:id/refunds", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var req service.PromotionRefundRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			data, err := svc.RefundPromotionOrder(user, c.Param("id"), req)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
	}
}
