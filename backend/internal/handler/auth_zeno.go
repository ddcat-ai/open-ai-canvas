package handler

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/service"
)

const zenoStateCookie = "__Host-yingpix-zeno-state"

func registerZenoRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/auth/zeno/start", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			failService(c, kernel.Forbidden("请从影绘登录页发起 Zeno 授权登录"))
			return
		}
		if !enforceRateLimit(c, "zeno-start:"+c.ClientIP(), 20, 10*time.Minute) {
			return
		}
		target, state, err := svc.BeginZenoLogin(c.Query("next"))
		if err != nil {
			failService(c, err)
			return
		}
		setZenoStateCookie(c, state, 600)
		c.Redirect(http.StatusFound, target)
	})
	r.GET("/auth/zeno/callback", rejectedLoginAudit(svc, "zeno"), func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		if !enforceRateLimit(c, "zeno-callback:"+c.ClientIP(), 30, 10*time.Minute) {
			return
		}
		state := c.Query("state")
		cookie, err := c.Request.Cookie(zenoStateCookie)
		if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
			c.Redirect(http.StatusFound, "/login?oauth_error="+url.QueryEscape("Zeno 授权状态与当前浏览器不匹配，请重新发起登录"))
			return
		}
		setZenoStateCookie(c, "", -1)
		c.Set("login_audit_handled", true)
		result, err := svc.CompleteZenoLogin(c.Request.Context(), state, c.Query("code"), loginRequestContext(c))
		if err != nil {
			message := "Zeno 授权登录失败，请重试"
			var appErr *kernel.AppError
			if errors.As(err, &appErr) {
				message = appErr.Message
			}
			c.Redirect(http.StatusFound, "/login?oauth_error="+url.QueryEscape(message))
			return
		}
		setSessionCookie(c, result.Session.Session, result.Session.MaxAgeSecs)
		c.Redirect(http.StatusFound, result.Next)
	})
}

func setZenoStateCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     zenoStateCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}
