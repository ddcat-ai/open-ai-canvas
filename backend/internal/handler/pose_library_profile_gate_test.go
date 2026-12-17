package handler

import (
	"testing"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/app"
)

// TestLeafDomainRoutesFollowDeployProfile 断言叶子域的路由按部署档位装配：
// 档位开启时路由在册，档位关闭时整组**不注册**（关档是「不装配」，不是 403 ——
// 这个部署里根本没有这个域，不该留一个可被探测的端点）。
//
// 这条判据锁住的是「域可切换但不被下线」：域实现留在编译树内，档位闸决定它是否暴露。
func TestLeafDomainRoutesFollowDeployProfile(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		module    string
		register  func(*gin.RouterGroup)
		probePath string
	}{
		{module: "poselib", register: func(g *gin.RouterGroup) { registerPoselibDomain(g, nil) }, probePath: "/api/admin/pose-library/items"},
		{module: "inspiration", register: func(g *gin.RouterGroup) { registerInspirationFeedDomain(g, nil) }, probePath: "/api/admin/settings/inspiration-feed"},
	}

	for _, tc := range cases {
		router := gin.New()
		group := router.Group("/api")
		tc.register(group)

		registered := false
		for _, route := range router.Routes() {
			if route.Path == tc.probePath {
				registered = true
			}
		}
		if app.ModuleEnabled(tc.module) && !registered {
			t.Errorf("档位 %s 开启时路由 %s 必须在册（既有功能不得下线）", tc.module, tc.probePath)
		}
		if !app.ModuleEnabled(tc.module) && registered {
			t.Errorf("档位 %s 关闭时路由 %s 不得注册（关档是不装配）", tc.module, tc.probePath)
		}
	}
}
