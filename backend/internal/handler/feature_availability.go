package handler

import (
	"net/http"

	"yingce/backend/internal/app"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterFeatureAvailabilityRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/public/welcome", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		setting, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"welcomeEnabled": setting.WelcomeEnabled})
	})

	r.GET("/public/home-hall", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		setting, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{
			"homeHallMode":              setting.HomeHallMode,
			"inspirationSourcesVisible": setting.InspirationSourcesVisible,
		})
	})

	r.GET("/features", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		setting, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		// agent-launcher 不来自 feature flag，从执行体配置派生：管理员把能跑的执行体都停了，
		// 前台拿到的投影里它就是 false，挂件跟着收起。三个下发点用同一个投影，前后台不会各看一份。
		ok(c, gin.H{"features": setting, "widgets": app.WithAgentLauncher(app.ProjectWidgets(setting.FeatureAvailability), svc.AgentLauncherAvailable())})
	})

	r.GET("/admin/settings/features", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		setting, err := svc.AdminFeatureAvailability(user)
		if err != nil {
			failService(c, err)
			return
		}
		// widgets 投影与 /features 同源：管理台改完开关，前台拿到的挂件显隐必须跟着变，
		// 否则只带 features 的响应会把前台的 widgets 留在旧值（实测：任务中心入口关不掉）。
		ok(c, gin.H{"features": setting, "widgets": app.WithAgentLauncher(app.ProjectWidgets(setting.FeatureAvailability), svc.AgentLauncherAvailable())})
	})

	r.PATCH("/admin/settings/features", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		current, err := svc.AdminFeatureAvailability(user)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		req := current.FeatureAvailability
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		setting, err := svc.UpdateFeatureAvailability(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"features": setting, "widgets": app.WithAgentLauncher(app.ProjectWidgets(setting.FeatureAvailability), svc.AgentLauncherAvailable())})
	})
}

// 功能守卫先校验登录态再判断开放状态，避免关闭功能时改变未登录请求的认证语义。
func RequireFeature(svc *service.Service, feature string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		if err := svc.RequireFeature(feature); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Next()
	}
}
