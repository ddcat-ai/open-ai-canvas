package handler

import (
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerLive2DRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/admin/settings/appearance/live2d", appearanceUploadHandler(svc, true, "live2d-upload", service.Live2DMaxBytes, "model", func(actor *model.User, file *multipart.FileHeader) (any, error) {
		return svc.UploadLive2D(actor, file)
	}))
	r.POST("/appearance/live2d", appearanceUploadHandler(svc, false, "live2d-upload", service.Live2DMaxBytes, "model", func(actor *model.User, file *multipart.FileHeader) (any, error) {
		return svc.UploadPersonalLive2D(actor, file)
	}))
	serve := func(scope string) gin.HandlerFunc {
		return func(c *gin.Context) {
			actor, allowed := appearanceScopeActor(c, svc, scope)
			if !allowed {
				return
			}
			var data []byte
			var mime string
			var err error
			name := strings.TrimPrefix(c.Param("file"), "/")
			if scope == "personal" {
				data, mime, err = svc.PersonalLive2DAsset(actor, c.Param("id"), name)
			} else {
				data, mime, err = svc.Live2DAsset(actor, c.Param("id"), name)
			}
			if err != nil {
				failService(c, err)
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cache-Control", "private, no-cache")
			c.Header("Content-Security-Policy", "default-src 'none'")
			c.Data(http.StatusOK, mime, data)
		}
	}
	r.GET("/public/appearance/live2d/:id/*file", serve("public"))
	r.GET("/admin/settings/appearance/live2d/:id/*file", serve("admin"))
	r.GET("/appearance/live2d/:id/*file", serve("personal"))
}
