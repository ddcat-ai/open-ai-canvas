package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

// Registered under the authenticated promotion read/write rate limiter, before
// the UI onboarding gate so ordinary invitees can respond.
func registerPromotionInvitationRoutes(group *gin.RouterGroup, svc *service.Service) {
	for _, sent := range []bool{false, true} {
		sent := sent
		path := "/invitations"
		if sent {
			path = "/invitations/sent"
		}
		group.GET(path, func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			items, err := svc.PromotionInvitationListView(user, sent)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"items": items})
		})
	}
	group.POST("/invitations", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.PromotionL2InviteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, service.BadAuthRequest("邀请参数无效"))
			return
		}
		row, err := svc.InvitePromotionLevel2(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, service.PromotionInvitationResponse(row))
	})
	for _, action := range []string{"accept", "reject", "revoke"} {
		action := action
		group.POST("/invitations/:id/"+action, func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			switch action {
			case "accept":
				var req struct {
					Confirmed bool `json:"confirmed"`
				}
				if bindErr := c.ShouldBindJSON(&req); bindErr != nil || !req.Confirmed {
					failService(c, service.BadAuthRequest("请勾选并确认建立二级推广关系"))
					return
				}
				_, err = svc.AcceptPromotionInvitation(user, c.Param("id"))
			case "reject":
				err = svc.RejectPromotionInvitation(user, c.Param("id"))
			case "revoke":
				err = svc.RevokePromotionInvitation(user, c.Param("id"))
			}
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"success": true})
		})
	}
}
