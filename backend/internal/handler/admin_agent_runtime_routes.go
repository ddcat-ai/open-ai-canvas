// 管理端 Agent 运行时清单与配置接口。
//
// 清单返回管理员可见的全部可选执行 Agent（含尚未接入的候选）与其启用状态、
// 绑定渠道、默认模型、允许模型范围和可用性原因；配置写入逐项校验，失败给可读原因。
// 权限校验在 service 层（RequireAdmin），这里只做参数解析与响应封装。

package handler

import (
	"errors"
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerAdminAgentRuntimeRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/agent-runtimes", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		list, err := svc.AdminAgentRuntimes(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, list)
	})
	r.PATCH("/admin/agent-runtimes/:key", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.AgentRuntimeConfigRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, errors.New("Agent 运行时配置请求格式错误"))
			return
		}
		view, err := svc.UpdateAgentRuntimeConfig(user, c.Param("key"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"runtime": view})
	})
}
