package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerUserAppearanceRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/user-data/appearance", withUser(svc, func(c *gin.Context, user *model.User) {
		value, err := svc.UserAppearance(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	}))
	r.PATCH("/user-data/appearance", withUser(svc, func(c *gin.Context, user *model.User) {
		var patch service.UserAppearancePatch
		if err := decodeStrictJSON(c, &patch, 8<<10); err != nil {
			failBind(c, err)
			return
		}
		value, err := svc.PatchUserAppearance(user, patch)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, value)
	}))
}
