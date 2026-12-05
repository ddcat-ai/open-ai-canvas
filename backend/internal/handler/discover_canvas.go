package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterDiscoverCanvasRoutes 注册发现广场（公开浏览与资源预览、登录态点赞/方案A深拷贝、管理端上下架与快照维护）。
func RegisterDiscoverCanvasRoutes(r *gin.RouterGroup, svc *service.Service) {
	// 公开浏览与预览（匿名访客可看卡片与只读画布）
	r.GET("/public/discover/canvases", func(c *gin.Context) {
		if !enforceRateLimit(c, "public-discover-list:"+c.ClientIP(), 120, time.Minute) {
			return
		}
		page, pageSize, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		userID := optionalDiscoverUserID(c, svc)
		result, err := svc.ListPublicDiscoverCanvases(userID, page, pageSize, service.DiscoverCanvasFilter{
			Category: c.Query("category"),
			Query:    c.Query("q"),
			Sort:     c.Query("sort"),
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})

	r.GET("/public/discover/canvases/:id", func(c *gin.Context) {
		if !enforceRateLimit(c, "public-discover-detail:"+c.ClientIP(), 120, time.Minute) {
			return
		}
		userID := optionalDiscoverUserID(c, svc)
		detail, err := svc.GetPublicDiscoverCanvas(userID, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		ok(c, detail)
	})

	r.GET("/public/discover/canvases/:id/resources/:resourceId/file", func(c *gin.Context) {
		if !enforceRateLimit(c, "public-discover-resource:"+c.ClientIP(), 300, time.Minute) {
			return
		}
		opts := resourceAccessOptions(c)
		delivery, err := svc.PrepareDiscoverCanvasResourceDelivery(
			strings.TrimSpace(c.Param("id")),
			strings.TrimSpace(c.Param("resourceId")),
			opts,
			c.GetHeader("Range"),
		)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Content-Security-Policy", "sandbox")
		serveResourceDelivery(c, delivery, "public, max-age=300", "")
	})

	// 登录用户操作：点赞、一键同款（方案 A 物理深拷贝）
	userGroup := r.Group("/discover")
	userGroup.POST("/canvases/:id/like", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		liked, likeCount, err := svc.ToggleDiscoverCanvasLike(user.ID, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"liked": liked, "likeCount": likeCount})
	})

	userGroup.POST("/canvases/:id/clone", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "discover-clone:"+user.ID, 20, time.Minute) {
			return
		}
		status, err := svc.StartDiscoverCanvasClone(user.ID, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"clone": status})
	})

	userGroup.GET("/clones/:cloneId", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := svc.GetDiscoverCanvasClone(user.ID, strings.TrimSpace(c.Param("cloneId")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"clone": status})
	})

	// 管理后台操作：一期仅管理员可上架、编辑、刷新快照与上下架
	admin := r.Group("/admin/discover")
	admin.GET("/source-canvases", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit := 30
		if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
			if parsed, convErr := strconv.Atoi(raw); convErr == nil {
				limit = parsed
			}
		}
		items, err := svc.AdminListDiscoverSourceCanvases(user, c.Query("q"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})

	admin.GET("/canvases", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		page, pageSize, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.AdminListDiscoverCanvases(user, page, pageSize, service.DiscoverCanvasFilter{
			Category: c.Query("category"),
			Query:    c.Query("q"),
			Status:   c.Query("status"),
			Sort:     c.Query("sort"),
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})

	admin.GET("/canvases/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		detail, err := svc.AdminGetDiscoverCanvas(user, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, detail)
	})

	admin.GET("/canvases/:id/resources/:resourceId/file", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		opts := resourceAccessOptions(c)
		delivery, err := svc.PrepareAdminDiscoverCanvasResourceDelivery(
			user,
			strings.TrimSpace(c.Param("id")),
			strings.TrimSpace(c.Param("resourceId")),
			opts,
			c.GetHeader("Range"),
		)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Content-Security-Policy", "sandbox")
		serveResourceDelivery(c, delivery, "no-store", "")
	})

	admin.POST("/canvases", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.AdminCreateDiscoverCanvasRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := svc.AdminCreateDiscoverCanvas(user, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})

	admin.PATCH("/canvases/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var body struct {
			Title           *string   `json:"title"`
			Description     *string   `json:"description"`
			CoverResourceID *string   `json:"coverResourceId"`
			Category        *string   `json:"category"`
			Tags            *[]string `json:"tags"`
			SortOrder       *int      `json:"sortOrder"`
			RefreshSnapshot bool      `json:"refreshSnapshot"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		req := service.AdminUpdateDiscoverCanvasRequest{
			Title:           body.Title,
			Description:     body.Description,
			CoverResourceID: body.CoverResourceID,
			Category:        body.Category,
			SortOrder:       body.SortOrder,
			RefreshSnapshot: body.RefreshSnapshot,
		}
		if body.Tags != nil {
			req.Tags = *body.Tags
			req.TagsSet = true
		}
		item, err := svc.AdminUpdateDiscoverCanvas(user, strings.TrimSpace(c.Param("id")), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})

	admin.PATCH("/canvases/:id/publish", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		item, err := svc.AdminPublishDiscoverCanvas(user, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})

	admin.PATCH("/canvases/:id/unpublish", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		item, err := svc.AdminUnpublishDiscoverCanvas(user, strings.TrimSpace(c.Param("id")))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"item": item})
	})

	admin.DELETE("/canvases/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.AdminDeleteDiscoverCanvas(user, strings.TrimSpace(c.Param("id"))); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": strings.TrimSpace(c.Param("id"))})
	})
}

func optionalDiscoverUserID(c *gin.Context, svc *service.Service) string {
	user, err := currentUser(c, svc)
	if err != nil || user == nil {
		return ""
	}
	return user.ID
}
