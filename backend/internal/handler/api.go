package handler

import (
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterCanvasAPI 注册当前公开 HTTP API。main 把它挂在 /api。前后端一起发布，不做路径版本前缀。
func RegisterCanvasAPI(api *gin.RouterGroup, svc *service.Service) {
	// 必须先于所有业务路由挂载；Gin 只把中间件应用到之后注册的路由。
	api.Use(StorageReadOnlyGuard(svc))
	RegisterOpenAPIRoutes(api)
	RegisterAuthRoutes(api, svc)
	RegisterAppearanceRoutes(api, svc)
	RegisterAgreementsRoutes(api, svc)
	RegisterFeatureAvailabilityRoutes(api, svc)
	RegisterAgentRoutes(api, svc)
	RegisterAgentMemoryRoutes(api, svc)
	RegisterMCPRoutes(api, svc)
	RegisterResponseInterceptionRoutes(api, svc)
	RegisterAdminRoutes(api, svc)
	RegisterOfficialAssetRoutes(api, svc)
	RegisterOfficialAssetRecommendationRoutes(api, svc)
	RegisterAgentLessonAdminRoutes(api, svc)
	RegisterAdminAnalyticsRoutes(api, svc)
	RegisterSiteTrafficRoutes(api, svc)
	RegisterAdminStorageRoutes(api, svc)
	RegisterAdminUpdateRoutes(api, svc)
	RegisterAdminDatabaseBackupRoutes(api, svc)
	RegisterAdminSystemPerformanceRoutes(api, svc)
	RegisterAnnouncementRoutes(api, svc)
	RegisterFinanceRoutes(api, svc)
	RegisterCreationRoutes(api, svc)
	RegisterPaymentRoutes(api, svc)
	RegisterSubscriptionRoutes(api, svc)
	RegisterInviteRoutes(api, svc)
	RegisterTeamWorkspaceRoutes(api, svc)
	RegisterLibTVRoutes(api, svc)
	RegisterTapNowRoutes(api, svc)
	RegisterJimengRoutes(api, svc)
	RegisterChannelModelRoutes(api, svc)
	RegisterLogicalModelRoutes(api, svc)
	RegisterModelCatalogRoutes(api, svc)
	RegisterSystemProxyRoutes(api, svc)
	RegisterCustomRelayRoutes(api, svc)
	RegisterTaskRoutes(api, svc)
	RegisterWorkbenchRoutes(api, svc)
	RegisterVideoReplicationRoutes(api, svc)
	RegisterVideoReplicationAdminRoutes(api, svc)
	RegisterEcommerceRoutes(api, svc)
	RegisterShopWorkflowRoutes(api, svc)
	RegisterCanvasTemplateRoutes(api, svc)
	registerDouyin(api, svc)
	registerEcommerceServices(api, svc)
	RegisterStudioRoutes(api, svc)
	RegisterEcommerceAgentRoutes(api, svc)
	RegisterRunningHubRoutes(api, svc)
	RegisterSkillRoutes(api, svc)
	RegisterAdminSkillRoutes(api, svc)
	RegisterToolRoutes(api, svc)
	RegisterPoseLibraryRoutes(api, svc)
	RegisterInspirationFeedRoutes(api, svc)
	RegisterDiscoverCanvasRoutes(api, svc)
	RegisterUserDataRoutes(api, svc)
	RegisterCanvasRealtimeRoutes(api, svc)
	RegisterChunkedUploadRoutes(api, svc)
	RegisterDiagnosticsRoutes(api, svc)
	RegisterPluginRoutes(api, svc)
	RegisterLibraryRoutes(api, svc)
	RegisterFeedbackRoutes(api, svc)
	RegisterFeishuFeedbackRoutes(api, svc)
	RegisterStorageGrantRoutes(api, svc)
	RegisterArkPortraitRoutes(api, svc)
	projectAPI := api.Group("")
	projectAPI.Use(RequireFeature(svc, service.FeatureShortDrama))
	RegisterProjectRoutes(projectAPI, svc)
	RegisterCanvasShareRoutes(api, svc)
}

func RegisterOpenAPIRoutes(api *gin.RouterGroup) {
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
	})
}
