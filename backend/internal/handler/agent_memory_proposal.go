package handler

import (
	"strconv"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func registerAgentMemoryProposalRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/agent/memories/proposals", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, _ := strconv.Atoi(c.Query("limit"))
		views, err := svc.UserAgentMemoryProposals(user.ID, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"proposals": views})
	}))
	r.POST("/agent/memories/proposals/:proposalId/decide", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryProposalDecision
		if err := decodeStrictJSON(c, &req, 4<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.DecideUserAgentMemoryProposal(user.ID, c.Param("proposalId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
	r.GET("/agent/memories/revisions", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, _ := strconv.Atoi(c.Query("limit"))
		views, err := svc.UserAgentMemoryRevisions(user.ID, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revisions": views})
	}))
	r.POST("/agent/memories/revisions/:revisionId/restore", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.AgentMemoryRevisionRestore
		if err := decodeStrictJSON(c, &req, 4<<10); err != nil {
			failBind(c, err)
			return
		}
		view, err := svc.RestoreUserAgentMemoryRevision(user.ID, c.Param("revisionId"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	}))
}
