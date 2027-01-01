package handler

import (
	"net/http"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterReferralRoutes 注册推广中心接口；开放资格和管理员权限都在 service 校验。
func RegisterReferralRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/referral", withUser(svc, func(c *gin.Context, user *model.User) {
		overview, err := svc.ReferralOverview(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, overview)
	}))
	r.GET("/referral/invitees", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.ReferralInvitees(user, page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/referral/commissions", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.ReferralCommissions(user, page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/admin/settings/referral", withUser(svc, func(c *gin.Context, user *model.User) {
		setting, err := svc.AdminReferralSetting(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.PATCH("/admin/settings/referral", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.ReferralSetting
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		setting, err := svc.UpdateReferralSetting(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"setting": setting})
	}))
	r.GET("/admin/referral/members", withUser(svc, func(c *gin.Context, user *model.User) {
		items, err := svc.AdminReferralMembers(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	}))
	r.GET("/admin/referral/invitees", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.AdminReferralInvitees(user, c.Query("inviterUserId"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/admin/referral/commissions", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.AdminReferralCommissions(user, c.Query("inviterUserId"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
}
