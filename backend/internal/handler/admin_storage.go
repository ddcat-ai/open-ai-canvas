package handler

import (
	"net/http"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterAdminStorageRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/admin/resources/delete", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AdminResourceDeleteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, service.BadAuthRequest("删除资源请求无效"))
			return
		}
		result, err := svc.DeleteAdminResources(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))

	r.GET("/admin/storage/stats", withUser(svc, func(c *gin.Context, user *model.User) {
		stats, err := svc.AdminStorageStats(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"stats": stats})
	}))

	r.GET("/admin/storage/s3-migration/candidates", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 0)
		if err != nil {
			failBind(c, err)
			return
		}
		page, err := svc.AdminS3MigrationCandidates(c.Request.Context(), user, c.Query("cursor"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, page)
	}))

	r.POST("/admin/storage/s3-migration/verify", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AdminS3MigrationVerifyRequest
		if err := decodeStrictJSON(c, &req, 128<<10); err != nil {
			failBind(c, err)
			return
		}
		page, err := svc.AdminS3MigrationVerify(c.Request.Context(), user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, page)
	}))

	r.POST("/admin/storage/s3-migration/switch", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AdminS3MigrationSwitchRequest
		if err := decodeStrictJSON(c, &req, 128<<10); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.AdminS3MigrationSwitch(c.Request.Context(), user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))

	r.GET("/admin/resources", withUser(svc, func(c *gin.Context, user *model.User) {
		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		userQuery := c.Query("user")
		if userQuery == "" {
			userQuery = c.Query("userId")
		}
		result, err := svc.AdminResourcePage(user, service.AdminResourceQuery{
			Keyword: c.Query("keyword"), Kind: c.Query("kind"), Status: c.Query("status"),
			Provider: c.Query("provider"), UserQuery: userQuery, Page: page, Limit: limit,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))

	r.GET("/admin/resources/:id/file", withUser(svc, func(c *gin.Context, user *model.User) {
		delivery, err := svc.PrepareResourceDeliveryAsAdmin(user, c.Param("id"), resourceAccessOptions(c), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		disposition := ""
		if c.Query("download") == "1" {
			disposition = "attachment"
		}
		serveResourceDelivery(c, delivery, "private, no-cache", disposition)
	}))
}
