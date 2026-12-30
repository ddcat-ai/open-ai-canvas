package handler

import (
	"net/http"
	"strings"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterAgentMemoryRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerAgentMemoryProposalRoutes(r, svc)
	registerAgentMemoryDocumentRoutes(r, svc)
	r.GET("/agent/memories", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, err := parseLimitQuery(c, 100, 500)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		memories, err := svc.UserAgentMemories(user.ID, strings.TrimSpace(c.Query("status")), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"memories": memories})
	}))
	r.POST("/agent/memories", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryRequest
		if err := decodeStrictJSON(c, &req, 64<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.CreateUserAgentMemory(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.GET("/agent/memories/export", withUser(svc, func(c *gin.Context, user *model.User) {
		bundle, err := svc.ExportUserAgentMemories(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, bundle)
	}))
	r.POST("/agent/memories/import", withUser(svc, func(c *gin.Context, user *model.User) {
		var bundle service.AgentMemoryBundle
		if err := decodeStrictJSON(c, &bundle, 512<<10); err != nil {
			failBind(c, err)
			return
		}
		result, err := svc.ImportUserAgentMemories(user.ID, bundle)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}))
	r.GET("/agent/memories/settings", withUser(svc, func(c *gin.Context, user *model.User) {
		view, err := svc.UserAgentMemoryCompact(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.PATCH("/agent/memories/settings", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemorySettingRequest
		if err := decodeStrictJSON(c, &req, 8<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.UpdateUserAgentMemorySetting(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.POST("/agent/memories/compact", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryCompactRequest
		if err := decodeStrictJSON(c, &req, 8<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.CompactUserAgentMemories(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.PATCH("/agent/memories/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryRequest
		if err := decodeStrictJSON(c, &req, 64<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.UpdateUserAgentMemory(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.POST("/agent/memories/:id/decide", withUser(svc, func(c *gin.Context, user *model.User) {
		var request struct {
			Decision string `json:"decision"`
		}
		if err := decodeStrictJSON(c, &request, 4<<10); err != nil {
			failBind(c, err)
			return
		}
		if err := svc.DecideUserAgentMemory(user.ID, c.Param("id"), request.Decision); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id"), "decision": request.Decision})
	}))
	r.DELETE("/agent/memories/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteUserAgentMemory(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	}))
}

func RegisterAgentLessonAdminRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerAgentMemoryDocumentAdminRoutes(r, svc)
	admin := r.Group("/admin/agent-lessons")

	admin.GET("", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		limit, err := parseLimitQuery(c, 100, 200)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		lessons, err := svc.AdminAgentLessons(
			user,
			strings.TrimSpace(c.Query("status")),
			strings.TrimSpace(c.Query("userId")),
			strings.TrimSpace(c.Query("keyword")),
			limit,
		)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"lessons": lessons})
	})

	admin.DELETE("/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		if err := svc.AdminDeleteAgentLesson(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
}
