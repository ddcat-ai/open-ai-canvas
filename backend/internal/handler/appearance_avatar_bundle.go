package handler

import (
	"bytes"
	"net/http"
	"strings"
	"time"

	"mime/multipart"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerAgentAvatarBundleRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/admin/settings/appearance/avatar-bundles", appearanceUploadHandler(svc, true, "avatar-bundle-upload", service.AgentAvatarBundleMaxBytes, "bundle", func(actor *model.User, file *multipart.FileHeader) (any, error) {
		return svc.UploadAgentAvatarBundle(actor, file)
	}))
	r.POST("/appearance/avatar-bundles", appearanceUploadHandler(svc, false, "avatar-bundle-upload", service.AgentAvatarBundleMaxBytes, "bundle", func(actor *model.User, file *multipart.FileHeader) (any, error) {
		return svc.UploadPersonalAgentAvatarBundle(actor, file)
	}))

	serve := func(scope string) gin.HandlerFunc {
		return func(c *gin.Context) {
			actor, allowed := appearanceScopeActor(c, svc, scope)
			if !allowed {
				return
			}
			name := strings.TrimPrefix(c.Param("file"), "/")
			var data []byte
			var mimeType string
			var err error
			if scope == "personal" {
				data, mimeType, err = svc.PersonalAgentAvatarBundleAsset(actor, c.Param("id"), name)
			} else {
				data, mimeType, err = svc.AgentAvatarBundleAsset(actor, c.Param("id"), name)
			}
			if err != nil {
				failService(c, err)
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Content-Security-Policy", "default-src 'none'; media-src 'self'")
			c.Header("Content-Type", mimeType)
			if scope != "public" {
				c.Header("Cache-Control", "private, no-store")
			} else {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
		}
	}
	r.GET("/public/appearance/avatar/:id/*file", serve("public"))
	r.GET("/admin/settings/appearance/avatar/:id/*file", serve("admin"))
	r.GET("/appearance/avatar/:id/*file", serve("personal"))
}
