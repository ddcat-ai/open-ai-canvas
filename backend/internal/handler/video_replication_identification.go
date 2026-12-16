package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

func videoReplicationIdentification(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "replication-identify:"+user.ID, 12, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var input service.VideoReplicationIdentificationInput
		if err := decodeWorkbenchJSON(c, &input); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		name, err := svc.IdentifyVideoReplicationProduct(c.Request.Context(), user.ID, input)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"name": name})
	}
}
