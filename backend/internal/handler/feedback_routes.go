package handler

import (
	"net/http"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterFeedbackRoutes(r *gin.RouterGroup, svc *service.Service) {
	// 用户提交反馈
	r.POST("/feedbacks", withUser(svc, func(c *gin.Context, user *model.User) {

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.SubmitFeedbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}

		fb, err := svc.SubmitFeedback(user, req)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	}))

	// 用户查看自己的反馈列表（我的收件箱）
	r.GET("/feedbacks/my", withUser(svc, func(c *gin.Context, user *model.User) {

		list, err := svc.MyFeedbacks(user)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, list)
	}))

	// 上传反馈附件（支持图片与视频）
	r.POST("/feedbacks/attachments", withUser(svc, func(c *gin.Context, user *model.User) {

		// 限制请求体上限 55MB（50MB 附件 + 表单头）
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 55*1024*1024)
		file, err := c.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		attachment, err := svc.UploadFeedbackAttachment(user, file)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, attachment)
	}))

	// 管理员获取全量反馈列表
	r.GET("/admin/feedbacks", withUser(svc, func(c *gin.Context, user *model.User) {

		page, limit, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}

		filter := service.FeedbackFilter{
			Type:    c.Query("type"),
			Status:  c.Query("status"),
			Keyword: c.Query("keyword"),
			Page:    page,
			Limit:   limit,
		}

		if arch := c.Query("archived"); arch == "true" || arch == "1" {
			v := true
			filter.Archived = &v
		} else if arch == "false" || arch == "0" {
			v := false
			filter.Archived = &v
		}

		result, err := svc.AdminListFeedbacks(user, filter)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, result)
	}))

	// 管理员更新处理状态及回复
	r.PATCH("/admin/feedbacks/:id", withUser(svc, func(c *gin.Context, user *model.User) {

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.AdminUpdateFeedbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}

		fb, err := svc.AdminUpdateFeedback(user, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	}))

	// 管理员归档反馈
	r.POST("/admin/feedbacks/:id/archive", withUser(svc, func(c *gin.Context, user *model.User) {

		fb, err := svc.AdminArchiveFeedback(user, c.Param("id"), true)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	}))

	// 管理员取消归档
	r.POST("/admin/feedbacks/:id/unarchive", withUser(svc, func(c *gin.Context, user *model.User) {

		fb, err := svc.AdminArchiveFeedback(user, c.Param("id"), false)
		if err != nil {
			failService(c, err)
			return
		}

		ok(c, fb)
	}))

	// 管理员删除反馈
	r.DELETE("/admin/feedbacks/:id", withUser(svc, func(c *gin.Context, user *model.User) {

		if err := svc.AdminDeleteFeedback(user, c.Param("id")); err != nil {
			failService(c, err)
			return
		}

		ok(c, gin.H{"ok": true})
	}))
}
