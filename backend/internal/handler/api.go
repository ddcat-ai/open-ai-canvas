package handler

import (
	"net/http"

	"yingce/backend/internal/app"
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
	RegisterFeatureAvailabilityRoutes(api, svc)
	RegisterAgentRoutes(api, svc)
	RegisterAgentMemoryRoutes(api, svc)
	RegisterMCPRoutes(api, svc)
	RegisterResponseInterceptionRoutes(api, svc)
	RegisterAdminRoutes(api, svc)
	RegisterAdminAPIKeyRoutes(api, svc)
	RegisterOfficialAssetRoutes(api, svc)
	RegisterOfficialAssetRecommendationRoutes(api, svc)
	RegisterAgentLessonAdminRoutes(api, svc)
	RegisterAdminAnalyticsRoutes(api, svc)
	registerTrafficDomain(api, svc)
	RegisterAdminStorageRoutes(api, svc)
	RegisterAdminUpdateRoutes(api, svc)
	RegisterAdminDatabaseBackupRoutes(api, svc)
	RegisterAdminSystemPerformanceRoutes(api, svc)
	RegisterAnnouncementRoutes(api, svc)
	RegisterFinanceRoutes(api, svc)
	RegisterCreationRoutes(api, svc)
	RegisterPaymentRoutes(api, svc)
	RegisterReferralRoutes(api, svc)
	registerTeamsDomain(api, svc)
	RegisterLibTVRoutes(api, svc)
	RegisterTapNowRoutes(api, svc)
	RegisterJimengRoutes(api, svc)
	RegisterChannelModelRoutes(api, svc)
	RegisterLogicalModelRoutes(api, svc)
	RegisterModelCatalogRoutes(api, svc)
	RegisterSystemProxyRoutes(api, svc)
	RegisterCustomRelayRoutes(api, svc)
	RegisterTaskRoutes(api, svc)
	registerWorkbenchDomain(api, svc)
	registerEcommerceDomain(api, svc)
	RegisterRunningHubRoutes(api, svc)
	RegisterSkillRoutes(api, svc)
	RegisterAdminSkillRoutes(api, svc)
	RegisterToolRoutes(api, svc)
	registerPoselibDomain(api, svc)
	registerInspirationFeedDomain(api, svc)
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
	registerArkDomain(api, svc)
	registerDramaDomain(api, svc)
	RegisterCanvasShareRoutes(api, svc)
}

// 部署档位的路由装配点：域路由按域收拢成一个分组函数，档位关闭时整组不注册
// （关档是「不装配」而非 403；运行期 feature_availability 第二道闸照旧，D-10 两层并存）。
// 调用顺序与改动前逐条注册的顺序一致，避免中间件与路由优先级变化。

// registerDramaDomain 注册短剧域路由（档位关闭时整组不注册）。
func registerDramaDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("drama") {
		return
	}
	projectAPI := api.Group("")
	projectAPI.Use(RequireFeature(svc, service.FeatureShortDrama))
	RegisterProjectRoutes(projectAPI, svc)
}

// registerEcommerceDomain 注册电商域路由（档位关闭时整组不注册）。
func registerEcommerceDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("ecommerce") {
		return
	}
	RegisterEcommerceRoutes(api, svc)
	RegisterEcommerceAgentRoutes(api, svc)
}

// registerPoselibDomain 注册姿势库域路由（档位关闭时整组不注册）。
// 姿势库是既有功能，档位只决定「装不装」——域实现留在编译树内，不因档位下线。
func registerPoselibDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("poselib") {
		return
	}
	RegisterPoseLibraryRoutes(api, svc)
}

// registerInspirationFeedDomain 注册灵感上新域路由（档位关闭时整组不注册）。
// 灵感域分两半：core 半（静态目录 / 每日排序）任何档位都装，feed 半可摘。
func registerInspirationFeedDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("inspiration") {
		return
	}
	RegisterInspirationFeedRoutes(api, svc)
}

// registerTeamsDomain 注册团队协作域路由（档位关闭时整组不注册）。
func registerTeamsDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("teams") {
		return
	}
	RegisterTeamWorkspaceRoutes(api, svc)
}

// registerWorkbenchDomain 注册创建台域路由（档位关闭时整组不注册）。
func registerWorkbenchDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("workbench") {
		return
	}
	RegisterWorkbenchRoutes(api, svc)
}

// registerTrafficDomain 注册站点流量域路由（档位关闭时整组不注册）。
func registerTrafficDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("traffic") {
		return
	}
	RegisterSiteTrafficRoutes(api, svc)
}

// registerArkDomain 注册方舟资产域路由（档位关闭时整组不注册）。
func registerArkDomain(api *gin.RouterGroup, svc *service.Service) {
	if !app.ModuleEnabled("ark") {
		return
	}
	RegisterArkPortraitRoutes(api, svc)
}

func RegisterOpenAPIRoutes(api *gin.RouterGroup) {
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
	})
}
