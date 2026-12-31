package handler

import (
	"errors"
	"net/http"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterFinanceRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerChannelModelBatchRoutes(r, svc)
	r.GET("/wallet", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 30)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		wallet, err := svc.Wallet(user, c.Query("type"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, wallet)
	}))
	r.POST("/wallet/redeem", withUser(svc, func(c *gin.Context, user *model.User) {
		if !enforceRateLimit(c, "redeem:"+user.ID, 10, time.Hour) {
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		account, err := svc.RedeemCredits(user, req.Code, c.ClientIP())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"account": account})
	}))
	r.POST("/wallet/checkin", withUser(svc, func(c *gin.Context, user *model.User) {
		account, granted, err := svc.CheckinCredits(user)
		if err != nil {
			failService(c, err)
			return
		}
		if !granted {
			fail(c, http.StatusConflict, service.BadAuthRequest("今天已经签到过了"))
			return
		}
		ok(c, gin.H{"account": account, "granted": true})
	}))

	r.GET("/admin/settings/captcha", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminCaptchaSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/captcha", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.CaptchaSettingRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		setting, err := svc.UpdateCaptchaSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))

	r.GET("/admin/settings/linuxdo", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminLinuxDOSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/linuxdo", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.LinuxDOSettingRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		setting, err := svc.UpdateLinuxDOSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.GET("/admin/settings/registration", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminRegistrationSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/registration", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.RegistrationSettingRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		setting, err := svc.UpdateRegistrationSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.GET("/admin/settings/credits", withUser(svc, func(c *gin.Context, user *model.User) {
		policy, err := svc.AdminCreditPolicy(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"policy": policy})
	}))
	r.PATCH("/admin/settings/credits", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.CreditPolicy
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		policy, err := svc.UpdateCreditPolicy(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"policy": policy})
	}))
	r.GET("/admin/settings/billing-auto-refund", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminBillingAutoRefundSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/billing-auto-refund", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.BillingAutoRefundSetting
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		setting, err := svc.UpdateBillingAutoRefundSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.GET("/admin/settings/email", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminEmailSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/email", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.EmailSettingRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		setting, err := svc.UpdateEmailSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))

	r.GET("/admin/channels/:id/models", withUser(svc, func(c *gin.Context, user *model.User) {
		items, err := svc.AdminChannelModels(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		models := make([]adminChannelModelResponse, 0, len(items))
		for _, item := range items {
			models = append(models, adminChannelModel(item))
		}
		ok(c, gin.H{"models": models})
	}))
	// 跨渠道模型列表：用于按模型名称在全部系统渠道中筛选。
	r.GET("/admin/channel-models", withUser(svc, func(c *gin.Context, user *model.User) {
		items, err := svc.AdminAllChannelModels(user)
		if err != nil {
			failService(c, err)
			return
		}
		models := make([]adminChannelModelListResponse, 0, len(items))
		for _, item := range items {
			models = append(models, adminChannelModelListResponse{adminChannelModelResponse: adminChannelModel(item.ChannelModel), ChannelName: item.ChannelName, ChannelEnabled: item.ChannelEnabled})
		}
		ok(c, gin.H{"models": models})
	}))
	r.GET("/admin/channel-models/health", withUser(svc, func(c *gin.Context, user *model.User) {
		report, err := svc.AdminChannelModelHealth(user, c.Query("channelId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, report)
	}))
	r.PATCH("/admin/channels/:id/models/:modelId/enabled", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		if req.Enabled == nil {
			fail(c, http.StatusBadRequest, errors.New("请提供 enabled"))
			return
		}
		item, err := svc.SetAdminChannelModelEnabled(user, c.Param("id"), c.Param("modelId"), *req.Enabled)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"model": adminChannelModel(*item)})
	}))
	r.POST("/admin/channels/:id/models/fetch", withUser(svc, func(c *gin.Context, user *model.User) {
		if !enforceRateLimit(c, "admin-channel-models-fetch:"+user.ID+":"+c.Param("id"), 10, time.Minute) {
			return
		}
		// 上游密钥只在 service 内使用；点击拉取时仅返回目录，确认后才写入渠道模型。
		models, err := svc.ReadAdminChannelCatalog(c.Request.Context(), user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, models)
	}))
	r.POST("/admin/channels/:id/models/import", withUser(svc, func(c *gin.Context, user *model.User) {
		if !enforceRateLimit(c, "admin-channel-models-import:"+user.ID+":"+c.Param("id"), 10, time.Minute) {
			return
		}
		var req service.AdminChannelModelImportRequest
		if !bindFinanceJSON(c, &req, 64<<10) {
			return
		}
		result, err := svc.ImportAdminChannelModels(c.Request.Context(), user, c.Param("id"), req.Models)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/admin/channels/:id/models/test", withUser(svc, func(c *gin.Context, user *model.User) {
		if !enforceRateLimit(c, "admin-channel-model-test:"+user.ID+":"+c.Param("id"), 5, time.Minute) {
			return
		}
		var req service.ChannelModelRequest
		if !bindFinanceJSON(c, &req, 64<<10) {
			return
		}
		result, err := svc.TestAdminChannelModel(c.Request.Context(), user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/admin/channels/:id/models", func(c *gin.Context) {
		saveChannelModel(c, svc, "")
	})
	r.POST("/admin/channels/:id/models/batch-delete", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			ModelIDs []string `json:"modelIds"`
		}
		if !bindFinanceJSON(c, &req, 32<<10) {
			return
		}
		deleted, err := svc.DeleteAdminChannelModels(user, c.Param("id"), req.ModelIDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": deleted})
	}))
	r.POST("/admin/channels/:id/models/batch-reprice", func(c *gin.Context) {
		handleRepriceModels(c, svc, func(user *model.User, models []service.ChannelModelRepriceRequest) (int, error) {
			return svc.RepriceAdminChannelModels(user, c.Param("id"), models)
		})
	})
	r.POST("/admin/channels/:id/models/batch-protocol", func(c *gin.Context) {
		handleChannelModelBatchProtocol(c, svc)
	})
	// 跨渠道批量修改协议：所选模型可来自不同系统渠道，整批提交。
	r.POST("/admin/channel-models/batch-protocol", func(c *gin.Context) {
		handleChannelModelBatchProtocol(c, svc)
	})
	// 跨渠道统一调价：所选模型可来自不同系统渠道，整批提交。
	r.POST("/admin/channel-models/batch-reprice", func(c *gin.Context) {
		handleRepriceModels(c, svc, func(user *model.User, models []service.ChannelModelRepriceRequest) (int, error) {
			return svc.RepriceAdminAllChannelModels(user, models)
		})
	})
	r.PATCH("/admin/channels/:id/models/:modelId", func(c *gin.Context) {
		saveChannelModel(c, svc, c.Param("modelId"))
	})
	r.PATCH("/admin/channels/:id/models/:modelId/sort", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.ChannelModelSortRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		if err := svc.UpdateAdminChannelModelSort(user, c.Param("id"), c.Param("modelId"), req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"updated": true})
	}))
	r.DELETE("/admin/channels/:id/models/:modelId", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteAdminChannelModel(user, c.Param("id"), c.Param("modelId")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))

	r.GET("/admin/redeem-batches", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		items, err := svc.AdminRedeemBatchPage(user, service.AdminListQuery{Keyword: c.Query("keyword"), Status: c.Query("validity"), Page: page, Limit: limit})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, items)
	}))
	r.POST("/admin/redeem-batches", withUser(svc, func(c *gin.Context, user *model.User) {
		if !enforceRateLimit(c, "redeem-batch-create:"+user.ID, 20, time.Hour) {
			return
		}
		var req service.CreateRedeemBatchRequest
		if !bindFinanceJSON(c, &req, 64<<10) {
			return
		}
		result, err := svc.AdminCreateRedeemBatch(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		ok(c, result)
	}))
	r.GET("/admin/redeem-batches/:id/codes", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 50)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.AdminRedeemCodePage(user, c.Param("id"), c.Query("status"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		ok(c, result)
	}))
	r.POST("/admin/redeem-batches/:id/disable", withUser(svc, func(c *gin.Context, user *model.User) {
		count, err := svc.AdminDisableRedeemBatch(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"disabledCount": count})
	}))
	r.POST("/admin/redeem-batches/:id/codes/:codeId/disable", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.AdminDisableRedeemCode(user, c.Param("id"), c.Param("codeId")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	}))
	r.POST("/admin/users/:id/credits/adjust", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AdminCreditAdjustmentRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		account, err := svc.AdminAdjustCredits(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"account": account})
	}))
	r.GET("/admin/billing-orders", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		items, err := svc.AdminBillingOrderPage(user, service.AdminListQuery{Keyword: c.Query("keyword"), Status: c.DefaultQuery("status", "review"), Page: page, Limit: limit})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, items)
	}))
	r.POST("/admin/billing-orders/batch-resolve", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.ResolveBillingBatchRequest
		if !bindFinanceJSON(c, &req, 64<<10) {
			return
		}
		result, err := svc.ResolveBillingOrders(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/admin/billing-orders/:id/resolve", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.ResolveBillingRequest
		if !bindFinanceJSON(c, &req, 16<<10) {
			return
		}
		order, err := svc.ResolveBillingOrder(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"order": order})
	}))
}

func saveChannelModel(c *gin.Context, svc *service.Service, id string) {
	user, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return
	}
	var req service.ChannelModelRequest
	if !bindFinanceJSON(c, &req, 64<<10) {
		return
	}
	item, err := svc.SaveAdminChannelModel(user, c.Param("id"), id, req)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"model": adminChannelModel(*item)})
}

// bindFinanceJSON 在解码前限制请求体大小；超限返回 413，其余绑定错误返回 400。
func bindFinanceJSON(c *gin.Context, dst any, limit int64) bool {
	if limit <= 0 {
		limit = 16 << 10
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	if err := c.ShouldBindJSON(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			fail(c, http.StatusRequestEntityTooLarge, errors.New("请求体超过大小限制"))
		} else {
			fail(c, http.StatusBadRequest, err)
		}
		return false
	}
	return true
}

func handleRepriceModels(c *gin.Context, svc *service.Service, run func(user *model.User, models []service.ChannelModelRepriceRequest) (int, error)) {
	user, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return
	}
	var req struct {
		Models []service.ChannelModelRepriceRequest `json:"models" binding:"required"`
	}
	if !bindFinanceJSON(c, &req, 2<<20) {
		return
	}
	updated, err := run(user, req.Models)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{"updated": updated})
}
