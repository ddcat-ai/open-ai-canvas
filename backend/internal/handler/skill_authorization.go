package handler

import (
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// requireSkillAdministration is the single write boundary for skill routes:
// install, add/remove, edit, delete, upload, sync and category management.
// It rejects before parsing uploads or fetching remote packages.
func requireSkillAdministration(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err == nil {
			err = svc.RequireSkillAdministrator(actor.ID)
		}
		if err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.Next()
	}
}

// requireSkillReader is the single read/use boundary for skill routes: any active
// logged-in user may browse public skills and skills they added themselves. Private
// ownership checks remain in the service layer.
func requireSkillReader(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err == nil {
			err = svc.RequireSkillReader(actor.ID)
		}
		if err != nil {
			failService(c, err)
			c.Abort()
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.Next()
	}
}
