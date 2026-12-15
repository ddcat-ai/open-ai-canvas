package handler

import (
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strconv"
	"time"
	"yingce/backend/internal/service"
)

func registerDouyin(r *gin.RouterGroup, s *service.Service) {
	number := func(v string) int { i, _ := strconv.Atoi(v); return i }
	route := func(method, path string, admin bool, run func(*gin.Context, string) (any, error)) {
		r.Handle(method, path, func(c *gin.Context) {
			user, err := currentUser(c, s)
			if err == nil && admin {
				err = s.RequireAdmin(user)
			}
			if err != nil {
				failService(c, err)
				return
			}
			data, err := run(c, user.ID)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, data)
		})
	}
	const base = "/shop/douyin"
	route("GET", base, false, func(c *gin.Context, uid string) (any, error) {
		if c.Query("view") == "library" {
			ok, e := s.AllowRequest(c.Request.Context(), "dy-search:"+uid, 120, time.Minute)
			if e != nil {
				return nil, e
			}
			if !ok {
				return nil, service.NewAppError(429, "请稍后搜索")
			}
			return s.SearchDouyin(c.Query("q"), c.Query("subjects"))
		}
		return s.ListDouyin(number(c.Query("board")), number(c.DefaultQuery("page", "1")), c.Query("q"), c.Query("industry"), c.Query("view") == "snapshot")
	})
	route("GET", base+"/analysis-price", false, func(c *gin.Context, _ string) (any, error) {
		c.Header("Cache-Control", "no-store")
		price, err := s.DouyinAnalysisCredits()
		if err != nil {
			return nil, err
		}
		return gin.H{"hotAnalysisCredits": price}, nil
	})
	route("GET", base+"/:board/:id", false, func(c *gin.Context, _ string) (any, error) {
		v, err := s.DouyinDetail(number(c.Param("board")), c.Param("id"))
		if err != nil {
			return nil, err
		}
		points, err := s.DouyinHistory(v.ID)
		return gin.H{"item": v, "canAnalyzeVideo": v.VideoURL != "", "points": points}, err
	})
	route("GET", base+"/:board/:id/trend", false, func(c *gin.Context, user string) (any, error) {
		ok, e := s.AllowRequest(c.Request.Context(), "dy-history:"+user, 15, time.Minute)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, service.NewAppError(429, "查看过于频繁")
		}
		return s.DouyinLikeHistory(c.Request.Context(), number(c.Param("board")), c.Param("id"))
	})
	r.GET(base+"/:board/:id/play", func(c *gin.Context) {
		user, err := currentUser(c, s)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "douyin-play:"+user.ID, 120, time.Minute) {
			return
		}
		res, err := s.OpenDouyin(c.Request.Context(), number(c.Param("board")), c.Param("id"), c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		defer res.Body.Close()
		for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
			if val := res.Header.Get(k); val != "" {
				c.Header(k, val)
			}
		}
		c.Header("Content-Type", "video/mp4")
		c.Header("Cache-Control", "private, max-age=300")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Status(res.StatusCode)
		_, _ = io.Copy(c.Writer, io.LimitReader(res.Body, 1<<30))
	})
	route("POST", base+"/:board/:id/remix", false, func(c *gin.Context, uid string) (any, error) {
		if c.Query("authorized") != "1" {
			return nil, service.NewAppError(400, "请确认视频使用权")
		}
		ok, e := s.AllowRequest(c.Request.Context(), "douyin-remix:"+uid, 4, time.Minute)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, service.NewAppError(429, "操作频繁，请稍后再试")
		}
		return s.RemixDouyin(c.Request.Context(), uid, number(c.Param("board")), c.Param("id"))
	})
	route("POST", base+"/:board/:id/analyze", false, func(c *gin.Context, uid string) (any, error) {
		if c.Query("video") != "1" {
			return nil, service.NewAppError(400, "请确认有权解析原片")
		}
		// Older open tabs render shots as a string and cannot display the new paid report.
		if c.Query("reportVersion") != "2" {
			return nil, service.NewAppError(409, "解析页面已更新，请刷新后再试。本次未扣积分。")
		}
		var input struct {
			ConfirmedCredits *float64 `json:"confirmedCredits"`
		}
		if err := decodeWorkbenchJSON(c, &input); err != nil {
			return nil, service.NewAppError(400, "解析费用参数无效")
		}
		return s.AnalyzeDouyin(c.Request.Context(), uid, number(c.Param("board")), c.Param("id"), true, c.Query("submissionId"), input.ConfirmedCredits)
	})
	const manage = "/admin/douyin"
	route("POST", manage+"/classify", true, func(c *gin.Context, uid string) (any, error) {
		return s.ClassifyDouyin(c.Request.Context(), uid, number(c.Query("board")))
	})
	route("GET", manage, true, func(*gin.Context, string) (any, error) { return s.DouyinStatus() })
	route("PUT", manage, true, func(c *gin.Context, _ string) (any, error) {
		var in struct {
			Board, MaxPages, IntervalHours int
			Auto                           bool
		}
		if err := decodeWorkbenchJSON(c, &in); err != nil {
			return nil, service.NewAppError(http.StatusBadRequest, "采集参数无效")
		}
		return s.ConfigureDouyin(in.Board, in.MaxPages, in.Auto, in.IntervalHours)
	})
	route("POST", manage+"/sync", true, func(c *gin.Context, _ string) (any, error) { return s.SyncDouyin(c.Request.Context(), false) })
}
