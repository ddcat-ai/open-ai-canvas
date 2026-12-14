package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func RegisterStudioRoutes(r *gin.RouterGroup, svc *service.Service) {
	for _, kind := range []string{"image", "audio"} {
		for _, action := range []string{"quote", "submit"} {
			r.POST("/studio/"+kind+"/"+action, func(c *gin.Context) {
				user, err := currentUser(c, svc)
				if err != nil {
					failService(c, err)
					return
				}
				policy, available := loadRuntimePolicy(c, svc)
				if !available || !enforceRateLimit(c, "studio-asset:"+action+":"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
					return
				}
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
				var req service.CreateTaskRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					fail(c, http.StatusBadRequest, err)
					return
				}
				req.TraceID, req.RequestID = TraceID(c), RequestID(c)
				if action == "quote" {
					data, err := svc.QuoteStudioMedia(user.ID, req, kind)
					if err != nil {
						failService(c, err)
						return
					}
					ok(c, data)
					return
				}
				task, err := svc.SubmitStudioMedia(user.ID, req, kind)
				if err != nil {
					failService(c, err)
					return
				}
				ok(c, task)
			})
		}
	}
	r.GET("/studio/catalog", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		setting, err := svc.StudioCatalog()
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, gin.H{"catalog": setting})
	})
}
