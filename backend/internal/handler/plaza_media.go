package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func RegisterPlazaMediaRoutes(api *gin.RouterGroup, svc *service.Service) {
	api.GET("/plaza/works/:id/media/:slot", func(c *gin.Context) {
		var actor *model.User
		if sessionCookie(c) != "" {
			var err error
			actor, err = currentUser(c, svc)
			if err != nil {
				var authErr *service.AppError
				if !errors.As(err, &authErr) || authErr.Status != http.StatusUnauthorized {
					failService(c, err)
					return
				}
				actor = nil
			}
		}
		if c.Query("access") != "" {
			failService(c, service.BadAuthRequest("此入口仅提供作品媒体播放"))
			return
		}
		delivery, err := svc.PlazaMedia(actor, c.Param("id"), c.Param("slot"), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Content-Security-Policy", "sandbox")
		serveResourceDelivery(c, delivery, "private, no-store", "")
	})
	copyCanvas := func(preview bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			result, err := svc.CopyPlazaCanvas(c.Request.Context(), user, c.Param("id"), preview)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, result)
		}
	}
	api.POST("/plaza/works/:id/remix", copyCanvas(false))
	api.POST("/admin/plaza/works/:id/preview-remix", copyCanvas(true))
}
