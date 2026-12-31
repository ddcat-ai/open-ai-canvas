package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// withUser 统一“取当前登录用户 → 失败返回 → 执行业务”的路由外壳，避免每个 handler 重复同一段前置代码。
func withUser(svc *service.Service, handler func(c *gin.Context, user *model.User)) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		handler(c, user)
	}
}
