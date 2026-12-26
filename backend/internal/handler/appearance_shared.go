package handler

import (
	"mime/multipart"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// appearanceScopeActor 解析外观资源作用域的访问者：public 匿名，personal 需登录，admin 额外要求管理员。
func appearanceScopeActor(c *gin.Context, svc *service.Service, scope string) (*model.User, bool) {
	if scope == "public" {
		return nil, true
	}
	actor, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return nil, false
	}
	if scope == "admin" {
		if err := svc.RequireAdmin(actor); err != nil {
			failService(c, err)
			return nil, false
		}
	}
	return actor, true
}

// appearanceUploadHandler 统一外观资源上传：作用域鉴权、上传限流、multipart 体积上限和临时文件清理。
func appearanceUploadHandler(svc *service.Service, admin bool, rateKey string, maxBytes int64, responseKey string, save func(actor *model.User, file *multipart.FileHeader) (any, error)) gin.HandlerFunc {
	scope := "personal"
	if admin {
		scope = "admin"
	}
	return func(c *gin.Context) {
		actor, allowed := appearanceScopeActor(c, svc, scope)
		if !allowed {
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, rateKey+":"+actor.ID, policy.Request.ResourceUploadPerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes+(1<<20))
		file, err := c.FormFile("file")
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := save(actor, file)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{responseKey: result})
	}
}
