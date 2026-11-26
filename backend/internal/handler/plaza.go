package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func plazaActor(c *gin.Context, svc *service.Service) *model.User {
	actor, err := currentUser(c, svc)
	if err != nil {
		failService(c, err)
		return nil
	}
	return actor
}

func plazaInput(c *gin.Context, body any, limit int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	if err := c.ShouldBindJSON(body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return false
	}
	return true
}

func plazaReply(c *gin.Context, key string, value any, err error) {
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, gin.H{key: value})
}

func RegisterPlazaRoutes(api *gin.RouterGroup, svc *service.Service) {
	plaza := api.Group("/plaza")
	plaza.GET("/works", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		rows, err := svc.PublicPlazaWorks()
		plazaReply(c, "items", rows, err)
	})
	plaza.GET("/works/:id", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		work, err := svc.PublicPlazaDetail(c.Param("id"))
		plazaReply(c, "work", work, err)
	})
	list := func(admin bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			actor := plazaActor(c, svc)
			if actor == nil {
				return
			}
			rows, err := svc.PlazaSubmissions(actor, admin, c.Query("status"))
			plazaReply(c, "items", rows, err)
		}
	}
	plaza.GET("/submissions", list(false))
	submit := func(c *gin.Context) {
		actor := plazaActor(c, svc)
		if actor == nil {
			return
		}
		var input service.PlazaSubmission
		if !plazaInput(c, &input, 512<<10) {
			return
		}
		work, err := svc.SubmitPlazaWork(actor, c.Param("id"), input)
		plazaReply(c, "work", work, err)
	}
	plaza.POST("/submissions", submit)
	plaza.PUT("/submissions/:id", submit)
	admin := api.Group("/admin/plaza")
	admin.GET("/works", list(true))
	admin.POST("/works/:id/review", func(c *gin.Context) {
		actor := plazaActor(c, svc)
		if actor == nil {
			return
		}
		var input service.PlazaReview
		if !plazaInput(c, &input, 32<<10) {
			return
		}
		work, err := svc.ReviewPlazaWork(actor, c.Param("id"), input)
		plazaReply(c, "work", work, err)
	})
	admin.GET("/candidates", func(c *gin.Context) {
		actor := plazaActor(c, svc)
		if actor == nil {
			return
		}
		rows, err := svc.PlazaCandidates(actor)
		plazaReply(c, "items", rows, err)
	})
	admin.POST("/candidates/import", func(c *gin.Context) {
		actor := plazaActor(c, svc)
		if actor == nil {
			return
		}
		if err := svc.RequireAdmin(actor); err != nil {
			failService(c, err)
			return
		}
		var body struct {
			Items []service.PlazaCandidateInput `json:"items"`
		}
		if !plazaInput(c, &body, 8<<20) {
			return
		}
		count, total, err := svc.ImportPlazaCandidates(actor, body.Items)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"imported": count, "total": total})
	})
	admin.POST("/candidates/:id/draft", func(c *gin.Context) {
		actor := plazaActor(c, svc)
		if actor == nil {
			return
		}
		work, err := svc.PlazaCandidateDraft(actor, c.Param("id"))
		plazaReply(c, "work", work, err)
	})
}
