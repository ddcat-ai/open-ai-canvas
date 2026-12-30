package handler

import (
	"net/http"
	"strings"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterTapNowRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/canvas-projects/:id/import/tapnow", withUser(svc, func(c *gin.Context, user *model.User) {
		if user == nil {
			failService(c, service.Unauthorized("请先登录"))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.TapNowImportRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.ImportTapNow(user.ID, c.Param("id"), strings.TrimSpace(req.ShareID))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
}
