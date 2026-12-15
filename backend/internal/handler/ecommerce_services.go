package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func ecommerceAdmin(svc *service.Service, run func(*gin.Context, *model.User) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		actor, err := currentUser(c, svc)
		if err == nil {
			err = svc.RequireAdmin(actor)
		}
		if err != nil {
			failService(c, err)
			return
		}
		data, err := run(c, actor)
		if err != nil {
			failService(c, err)
			return
		}
		if !c.Writer.Written() {
			ok(c, data)
		}
	}
}

func registerEcommerceServices(api *gin.RouterGroup, svc *service.Service) {
	group := api.Group("/admin/ecommerce/services")
	group.GET("", ecommerceAdmin(svc, func(_ *gin.Context, actor *model.User) (any, error) {
		return svc.AdminEcommerceServices(actor)
	}))
	group.PUT("/:provider", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		var input struct {
			APIKey *string `json:"apiKey"`
		}
		if err := decodeAgentJSON(c, &input, 8192); err != nil || input.APIKey == nil {
			return nil, service.NewAppError(http.StatusBadRequest, "请提交服务密钥")
		}
		return nil, svc.UpdateEcommerceServiceKey(actor, c.Param("provider"), input.APIKey)
	}))
	group.DELETE("/:provider", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		return nil, svc.UpdateEcommerceServiceKey(actor, c.Param("provider"), nil)
	}))
	group.POST("/:provider/test", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		var input struct {
			APIKey     *string `json:"apiKey"`
			UseCurrent bool    `json:"useCurrent"`
		}
		if err := decodeAgentJSON(c, &input, 8192); err != nil || input.UseCurrent == (input.APIKey != nil) {
			return nil, service.NewAppError(http.StatusBadRequest, "请选择测试当前密钥或新输入的密钥")
		}
		if !enforceRateLimit(c, "ecommerce-service-test:"+actor.ID, 6, time.Minute) {
			return nil, nil
		}
		return svc.TestEcommerceService(c.Request.Context(), actor, c.Param("provider"), input.APIKey)
	}))
}
