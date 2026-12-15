package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerShopClipASR(api *gin.RouterGroup, svc *service.Service) {
	g := api.Group("/admin/shop-clips/asr")
	g.GET("", ecommerceAdmin(svc, func(_ *gin.Context, actor *model.User) (any, error) {
		return svc.AdminShopClipASR(actor)
	}))
	g.PUT("", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		var input service.ShopClipASRInput
		if err := decodeAgentJSON(c, &input, 1024); err != nil {
			return nil, service.BadAuthRequest("请检查剪辑语音识别配置")
		}
		return svc.UpdateShopClipASR(actor, &input)
	}))
	g.DELETE("", ecommerceAdmin(svc, func(_ *gin.Context, actor *model.User) (any, error) {
		return svc.UpdateShopClipASR(actor, nil)
	}))
}
