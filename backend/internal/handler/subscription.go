package handler

import (
	"net/http"
	"strconv"
	"time"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// queryInt 读取整型查询参数，缺省或非法时返回默认值。
func queryInt(c *gin.Context, name string, fallback int) int {
	if raw := c.Query(name); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			return value
		}
	}
	return fallback
}

// RegisterSubscriptionRoutes 注册订阅套餐的用户端与管理端路由。
// 管理端鉴权在 service 层 RequireAdmin 校验；用户端为登录态（公开列表除外）。
func RegisterSubscriptionRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/billing/custom-topup", func(c *gin.Context) {
		value, err := svc.CustomTopupConfig()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	r.GET("/admin/custom-topup", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := svc.AdminCustomTopupConfig(actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	r.PUT("/admin/custom-topup", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.CustomTopupConfig
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := svc.UpdateCustomTopupConfig(actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	r.GET("/billing/copy", func(c *gin.Context) {
		value, err := svc.BillingCopy()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	r.GET("/admin/billing-copy", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		value, err := svc.AdminBillingCopy(actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	r.PUT("/admin/billing-copy", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.BillingCopy
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		value, err := svc.UpdateBillingCopy(actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	})

	// 公开套餐列表：/prices 落地页与积分中心共用；功能关闭时返回空列表。
	r.GET("/subscription-plans", func(c *gin.Context) {
		plans, err := svc.PublicSubscriptionPlans()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"plans": plans})
	})

	r.GET("/subscriptions/me", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		summary, err := svc.MySubscriptionQuota(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, summary)
	})

	r.POST("/subscription-orders", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available {
			return
		}
		if !enforceRateLimit(c, "subscription-orders:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		var req service.CreatePaymentOrderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		order, err := svc.CreateSubscriptionOrder(c.Request.Context(), user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, order)
	})

	r.GET("/admin/subscription-plans", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		query := c.Query("status")
		var status *int
		if query != "" && query != "all" {
			if value, err := strconv.Atoi(query); err == nil {
				status = &value
			}
		}
		result, err := svc.AdminSubscriptionPlans(actor, status, c.Query("keyword"), queryInt(c, "page", 1), queryInt(c, "pageSize", 20))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})

	r.POST("/admin/subscription-plans", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.SubscriptionPlanRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		view, err := svc.AdminCreateSubscriptionPlan(actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"plan": view})
	})

	r.GET("/admin/subscription-plans/:id", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.AdminSubscriptionPlan(actor, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"plan": view})
	})

	r.PATCH("/admin/subscription-plans/:id", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			service.SubscriptionPlanRequest
			Migration *service.PlanMigrationRequest `json:"migration,omitempty"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		view, err := svc.AdminUpdateSubscriptionPlan(actor, c.Param("id"), req.SubscriptionPlanRequest, req.Migration)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"plan": view})
	})

	r.DELETE("/admin/subscription-plans/:id", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.AdminDeleteSubscriptionPlan(actor, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})

	r.POST("/admin/subscription-plans/:id/migrate", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PlanMigrationRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.AdminMigrateSubscriptionPlan(actor, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})

	r.GET("/admin/subscription-plans/:id/subscribers", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page := queryInt(c, "page", 1)
		pageSize := queryInt(c, "pageSize", 20)
		items, total, err := svc.AdminSubscriptionPlanSubscribers(actor, c.Param("id"), page, pageSize)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"subscribers": items, "total": total, "page": page, "pageSize": pageSize})
	})
}
