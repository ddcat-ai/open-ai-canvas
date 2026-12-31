package handler

import (
	"encoding/json"
	"slices"
	"sync"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/jsonschema-go/jsonschema"
)

var dramaPresetRequestSchema = sync.OnceValues(func() (*jsonschema.Resolved, error) {
	request, err := jsonschema.For[service.CreateDramaSettingsPresetRequest](nil)
	if err != nil {
		return nil, err
	}
	settings := request.Properties["settings"]
	settings.Required = slices.DeleteFunc(settings.Required, func(key string) bool { return key == "novelDialogueMode" || key == "videoContinuity" })
	assets := settings.Properties["assets"]
	assets.Required = slices.DeleteFunc(assets.Required, func(key string) bool { return key == "propPrompt" })
	settings.Properties["models"].Required = []string{"text", "image", "video"}
	for _, key := range []string{"bibleSkill", "planSkill", "scriptSkill", "promptSkill"} {
		ref := settings.Properties[key]
		ref.Type, ref.Types = "object", nil
	}
	return request.Resolve(nil)
})

func decodeDramaSettingsPreset(c *gin.Context) (service.CreateDramaSettingsPresetRequest, error) {
	var req service.CreateDramaSettingsPresetRequest
	var raw json.RawMessage
	if err := decodeStrictJSON(c, &raw, 256<<10); err != nil {
		return req, service.BadAuthRequest("设置方案请求须为一个有效 JSON 对象，最大 256 KiB")
	}
	schema, err := dramaPresetRequestSchema()
	if err != nil {
		return req, err
	}
	var shape map[string]any
	if err := json.Unmarshal(raw, &shape); err != nil || schema.Validate(shape) != nil {
		return req, service.BadAuthRequest("设置方案的字段不完整、类型错误或含有未知字段")
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return req, service.BadAuthRequest("设置方案字段类型错误")
	}
	return req, nil
}

func registerDramaSettingsPresetRoutes(r *gin.RouterGroup, svc *service.Service) {
	presets := r.Group("/dramas/settings-presets")
	presets.GET("/recommended", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RecommendedDramaSettingsPreset(userID)
	}))
	presets.GET("", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		items, err := svc.ListDramaSettingsPresets(userID)
		return gin.H{"presets": items}, err
	}))
	presets.POST("", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		req, err := decodeDramaSettingsPreset(c)
		if err != nil {
			return nil, err
		}
		return svc.CreateDramaSettingsPreset(userID, req)
	}))
	presets.PATCH("/:presetId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		var req struct {
			Name string `json:"name"`
		}
		if err := decodeStrictJSON(c, &req, 4<<10); err != nil {
			return nil, service.BadAuthRequest("设置方案重命名请求格式错误")
		}
		return svc.RenameDramaSettingsPreset(userID, c.Param("presetId"), req.Name)
	}))
	presets.DELETE("/:presetId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"deleted": true}, svc.DeleteDramaSettingsPreset(userID, c.Param("presetId"))
	}))
}
