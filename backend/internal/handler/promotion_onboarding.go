package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"yingce/backend/internal/service"
)

func registerPromotionOnboardingRoutes(group *gin.RouterGroup, svc *service.Service, admin bool) {
	path := "/payout-account"
	if admin {
		path = "/partners/:id/payout-account"
	}
	group.GET(path, func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		partner := user.ID
		if admin {
			partner = c.Param("id")
		}
		row, err := svc.ReadPromotionPayout(user, partner, c.Query("accountId"), false)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, row)
	})
	group.GET(path+"/image", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		partner := user.ID
		if admin {
			partner = c.Param("id")
		}
		row, err := svc.ReadPromotionPayout(user, partner, c.Query("accountId"), true)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
		c.Data(http.StatusOK, "image/png", row.ImageData)
	})
	if admin {
		group.POST(path+"/review", func(c *gin.Context) {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var req struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Note   string `json:"note"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			row, err := svc.ReviewPromotionPayout(user, c.Param("id"), req.ID, req.Status, req.Note)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, row)
		})
		return
	}
	group.POST(path, func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*1024*1024)
		if err := c.Request.ParseMultipartForm(3 * 1024 * 1024); err != nil {
			failService(c, service.BadAuthRequest("收款资料格式无效或文件过大"))
			return
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}
		file, err := c.FormFile("image")
		if err != nil && !errors.Is(err, http.ErrMissingFile) {
			failService(c, service.BadAuthRequest("收款码上传失败"))
			return
		}
		version, err := strconv.ParseInt(c.PostForm("version"), 10, 64)
		if err != nil {
			failService(c, service.BadAuthRequest("收款资料版本无效"))
			return
		}
		row, err := svc.SubmitPromotionPayout(user, service.PromotionPayoutRequest{Version: version, Method: c.PostForm("method"), Holder: c.PostForm("holder"), Account: c.PostForm("account"), Bank: c.PostForm("bank")}, file)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, row)
	})
	group.GET("/notice", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		data, err := svc.ReadPromotionNotice(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
	group.POST("/notice/accept", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Token     string `json:"token"`
			Confirmed bool   `json:"confirmed"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		data, err := svc.AcceptPromotionNotice(user, req.Token, req.Confirmed)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	})
}
