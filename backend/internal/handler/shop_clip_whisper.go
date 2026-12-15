package handler

import (
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerShopClipWhisper(api *gin.RouterGroup, svc *service.Service) {
	g := api.Group("/admin/shop-clips/whisper")
	g.GET("", ecommerceAdmin(svc, func(_ *gin.Context, actor *model.User) (any, error) {
		return svc.AdminShopClipWhisper(actor)
	}))
	g.PUT("", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		var input service.ShopClipWhisperInput
		if err := decodeAgentJSON(c, &input, 8192); err != nil {
			return nil, service.BadAuthRequest("请检查剪辑语音识别配置")
		}
		return svc.UpdateShopClipWhisper(actor, &input)
	}))
	g.DELETE("", ecommerceAdmin(svc, func(_ *gin.Context, actor *model.User) (any, error) {
		return svc.UpdateShopClipWhisper(actor, nil)
	}))
	g.POST("/test", ecommerceAdmin(svc, func(c *gin.Context, actor *model.User) (any, error) {
		var input service.ShopClipWhisperInput
		if err := decodeAgentJSON(c, &input, 8192); err != nil {
			return nil, service.BadAuthRequest("请检查剪辑语音识别配置")
		}
		if !enforceRateLimit(c, "shop-clip-whisper:"+actor.ID, 6, time.Minute) {
			return nil, nil
		}
		ms, err := svc.TestShopClipWhisper(c.Request.Context(), actor, input)
		return gin.H{"elapsedMs": ms}, err
	}))
}
