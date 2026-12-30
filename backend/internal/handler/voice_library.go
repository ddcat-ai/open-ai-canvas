package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerVoiceLibraryRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/voice-profiles/library", withUser(svc, func(c *gin.Context, user *model.User) {
		sel := service.VoiceSelection{ChannelID: c.Query("channelId"), Model: c.Query("model"), LogicalModelID: c.Query("logicalModelId")}
		result, err := svc.VoiceLibrary(c.Request.Context(), user, sel, "")
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/voice-profiles/sync", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			Selection service.VoiceSelection `json:"selection"`
			TargetID  string                 `json:"targetId"`
		}
		if err := decodeStrictJSON(c, &req, 4096); err != nil {
			failBind(c, err)
			return
		}
		if req.TargetID == "" {
			failBind(c, errors.New("缺少音色库目标"))
			return
		}
		result, err := svc.VoiceLibrary(c.Request.Context(), user, req.Selection, req.TargetID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.POST("/voice-profiles/operations", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.VoiceCreateRequest
		if err := decodeStrictJSON(c, &req, 32<<10); err != nil {
			failBind(c, err)
			return
		}
		id, err := svc.CreateVoiceTask(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"taskId": id})
	}))
	r.PUT("/voice-profiles/rates", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.VoiceRateRequest
		if err := decodeStrictJSON(c, &req, 4096); err != nil {
			failBind(c, err)
			return
		}
		if err := svc.SaveVoiceRates(user, req); err != nil {
			failService(c, err)
			return
		}
		ok(c, req.Rates)
	}))
}
