package handler

import (
	"net/http"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterStyleProfileRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/style-profiles", withUser(svc, func(c *gin.Context, user *model.User) {
		profiles, err := svc.ListStyleProfiles(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"profiles": profiles})
	}))
	r.POST("/style-profiles", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 320<<10)
		var req service.StyleProfileRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		profile, err := svc.CreateStyleProfile(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"profile": profile})
	}))
	r.PATCH("/style-profiles/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 320<<10)
		var req service.StyleProfileRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		profile, err := svc.UpdateStyleProfile(user.ID, c.Param("id"), req)
		if service.IsProjectNotFound(err) {
			fail(c, http.StatusNotFound, err)
			return
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"profile": profile})
	}))
	r.PATCH("/style-profiles/:id/favorite", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.StyleProfileFavoriteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		if err := svc.SetStyleProfileFavorite(user.ID, c.Param("id"), req.Favorite); service.IsProjectNotFound(err) {
			fail(c, http.StatusNotFound, err)
			return
		} else if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id"), "favorite": req.Favorite})
	}))
	r.POST("/style-profiles/:id/use", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.TouchStyleProfile(user.ID, c.Param("id")); service.IsProjectNotFound(err) {
			fail(c, http.StatusNotFound, err)
			return
		} else if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	}))
	r.DELETE("/style-profiles/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteStyleProfile(user.ID, c.Param("id")); service.IsProjectNotFound(err) {
			fail(c, http.StatusNotFound, err)
			return
		} else if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	}))
}
