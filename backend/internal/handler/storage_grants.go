package handler

import (
	"net/http"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterStorageGrantRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/resources/storage-grants", withUser(svc, func(c *gin.Context, user *model.User) {
		grants, err := svc.UserStorageGrants(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"grants": grants})
	}))
	r.GET("/admin/users/:id/storage", withUser(svc, func(c *gin.Context, user *model.User) {
		storage, err := svc.AdminUserStorage(user, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, storage)
	}))
	r.POST("/admin/users/:id/storage-grants", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.AdminStorageGrantRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		grant, err := svc.AdminGrantUserStorage(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"grant": grant})
	}))
	r.POST("/admin/storage-grants/:id/revoke", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.RevokeStorageGrantRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		grant, err := svc.AdminRevokeUserStorageGrant(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"grant": grant})
	}))
}
