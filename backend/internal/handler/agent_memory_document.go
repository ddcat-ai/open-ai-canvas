package handler

import (
	"strconv"
	"strings"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// registerAgentMemoryDocumentRoutes 注册用户长期记忆文件接口；归属校验和容量、泄露检查都在 service 层。
func registerAgentMemoryDocumentRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/agent/memory", withUser(svc, func(c *gin.Context, user *model.User) {
		view, err := svc.AgentMemoryDocument(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.PUT("/agent/memory", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryDocUpdateRequest
		if err := decodeStrictJSON(c, &req, 128<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.UpdateAgentMemoryDocument(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.PATCH("/agent/memory/settings", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryDocSettingsRequest
		if err := decodeStrictJSON(c, &req, 4<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.UpdateAgentMemoryDocumentSettings(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.GET("/agent/memory/revisions", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, _ := strconv.Atoi(c.Query("limit"))
		revisions, err := svc.AgentMemoryDocumentRevisions(user.ID, strings.TrimSpace(c.Query("status")), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revisions": revisions})
	}))
	r.POST("/agent/memory/revisions/:revisionId/undo", withUser(svc, func(c *gin.Context, user *model.User) {
		view, err := svc.UndoAgentMemoryRevision(user.ID, c.Param("revisionId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.POST("/agent/memory/revisions/:revisionId/decide", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryDocDecisionRequest
		if err := decodeStrictJSON(c, &req, 4<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.DecideAgentMemoryRevision(user.ID, c.Param("revisionId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
}

// registerAgentMemoryDocumentAdminRoutes 让管理员按用户只读查看记忆文件正文。
func registerAgentMemoryDocumentAdminRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/admin/agent-memory-documents", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.RequireAdmin(user); err != nil {
			failService(c, err)
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		documents, err := svc.AdminAgentMemoryDocuments(user, strings.TrimSpace(c.Query("userId")), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"documents": documents})
	}))
}
