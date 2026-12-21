package handler

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/service"
)

func RegisterBridgeRoutes(r *gin.RouterGroup, svc *service.Service) {
	// SKILL.md is public read-only documentation with dynamic site origin; contains no secrets.
	r.GET("/bridge/download/skill.md", func(c *gin.Context) {
		md := service.BridgeSkillMarkdown(requestPublicOrigin(c))
		c.Header("Content-Disposition", `inline; filename="SKILL.md"`)
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(md))
	})

	// Release manifest is readable by signed-in users viewing /bridge onboarding.
	r.GET("/bridge/releases/latest", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		ok(c, svc.BridgeLatestRelease())
	})

	// Device-side pairing & token endpoints (unauthenticated by Web cookie; secured by rate limits + Ed25519 proof).
	r.POST("/bridge/device-authorizations", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeDeviceAuthRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		res, err := svc.CreateBridgeDeviceAuth(req, c.ClientIP(), requestPublicOrigin(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})
	r.POST("/bridge/device-authorizations/token", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeTokenExchangeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		res, err := svc.ExchangeBridgeDeviceToken(req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})
	r.POST("/bridge/device-tokens/refresh", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeTokenRefreshRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		res, err := svc.RefreshBridgeDeviceToken(req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	// Authenticated Web user pairing confirmation & device/job management.
	r.GET("/bridge/device-authorizations/preview", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		res, err := svc.PreviewBridgePairing(user.ID, c.Query("code"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})
	r.POST("/bridge/device-authorizations/approve", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			UserCode   string `json:"userCode"`
			Decision   string `json:"decision"`
			DeviceName string `json:"deviceName"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		res, err := svc.DecideBridgePairing(user.ID, req.UserCode, req.Decision, req.DeviceName)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	r.GET("/bridge/devices", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		devices, err := svc.ListBridgeDevices(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"devices": devices})
	})
	r.GET("/bridge/devices/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		dev, err := svc.GetBridgeDevice(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, dev)
	})
	r.PATCH("/bridge/devices/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.BridgeDeviceUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		dev, err := svc.UpdateBridgeDeviceProfile(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, dev)
	})
	r.DELETE("/bridge/devices/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RevokeBridgeDevice(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true})
	})

	r.GET("/bridge/jobs", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		jobs, err := svc.ListBridgeJobs(user.ID, c.Query("deviceId"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"jobs": jobs})
	})
	r.POST("/bridge/jobs", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.BridgeJobCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		req.PublicOrigin = requestPublicOrigin(c)
		job, err := svc.CreateBridgeJob(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	})
	r.GET("/bridge/jobs/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		waitSec, _ := strconv.Atoi(c.Query("waitSec"))
		var (
			job *service.BridgeJobView
		)
		if waitSec > 0 {
			job, err = svc.WaitBridgeJob(c.Request.Context(), user.ID, c.Param("id"), waitSec)
		} else {
			job, err = svc.GetBridgeJob(user.ID, c.Param("id"))
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	})
	// Cross-device artifact management (Web user endpoints).
	r.GET("/bridge/artifacts", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		items, err := svc.ListBridgeArtifacts(user.ID, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"artifacts": items})
	})
	r.POST("/bridge/artifacts/upload-intent", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			DeviceID string `json:"deviceId"`
			JobID    string `json:"jobId"`
			Filename string `json:"filename"`
			MimeType string `json:"mimeType"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		row, ref, err := svc.CreateBridgeArtifactUploadIntent(user.ID, req.DeviceID, req.JobID, req.Filename, req.MimeType, requestPublicOrigin(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"artifact": row, "upload": ref})
	})
	r.GET("/bridge/artifacts/:id/download", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		row, file, err := svc.OpenBridgeArtifactForUser(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		defer file.Close()
		c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(row.Filename, `"`, "")+`"`)
		c.Header("X-Artifact-SHA256", row.SHA256)
		c.DataFromReader(http.StatusOK, row.SizeBytes, row.MimeType, file, nil)
	})
	r.POST("/bridge/artifacts/:id/grant-download", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			TargetDeviceID string `json:"targetDeviceId"`
		}
		_ = c.ShouldBindJSON(&req)
		ref, err := svc.BuildBridgeArtifactDownloadRef(user.ID, c.Param("id"), req.TargetDeviceID, requestPublicOrigin(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, ref)
	})
	r.DELETE("/bridge/artifacts/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.DeleteBridgeArtifact(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": true})
	})
	// Short-lived token-authenticated artifact transfer endpoints for paired devices.
	r.PUT("/bridge/v1/artifacts/:id/upload", func(c *gin.Context) {
		row, err := svc.UploadBridgeArtifactByToken(
			c.Param("id"),
			c.Query("token"),
			io.LimitReader(c.Request.Body, bridge.MaxArtifactBytes+1),
			c.GetHeader("X-Artifact-SHA256"),
			c.GetHeader("Content-Type"),
		)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, row)
	})
	r.GET("/bridge/v1/artifacts/:id/download", func(c *gin.Context) {
		row, file, err := svc.OpenBridgeArtifactBySignedDownload(c.Param("id"), c.Query("device"), c.Query("exp"), c.Query("sig"))
		if err != nil {
			failService(c, err)
			return
		}
		defer file.Close()
		c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(row.Filename, `"`, "")+`"`)
		c.Header("X-Artifact-SHA256", row.SHA256)
		c.DataFromReader(http.StatusOK, row.SizeBytes, row.MimeType, file, nil)
	})
	// Project/episode time-bounded batch authorization grants.
	r.GET("/bridge/session-grants", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		grants, err := svc.ListBridgeSessionGrants(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"grants": grants})
	})
	r.POST("/bridge/session-grants", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.BridgeSessionGrantCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		grant, err := svc.CreateBridgeSessionGrant(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, grant)
	})
	r.DELETE("/bridge/session-grants/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RevokeBridgeSessionGrant(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true})
	})
	r.GET("/bridge/jobs/:id/events", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
		if after < 0 {
			after = 0
		}
		events, err := svc.BridgeJobEvents(user.ID, c.Param("id"), after)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"events": events})
	})
	r.POST("/bridge/jobs/:id/cancel", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req struct {
			Reason string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&req)
		job, err := svc.CancelBridgeJob(user.ID, c.Param("id"), req.Reason)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	})
	r.POST("/bridge/jobs/:id/reconcile", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		var req service.BridgeReconcileRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		job, err := svc.ReconcileBridgeJob(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	})

	// Device-authenticated WSS control endpoint (NOT a browser endpoint).
	r.GET("/bridge/v1/connect", func(c *gin.Context) {
		token := extractBearerToken(c.GetHeader("Authorization"))
		dev, err := svc.AuthenticateBridgeDevice(token)
		if err != nil {
			failService(c, err)
			return
		}
		tsRaw := strings.TrimSpace(c.GetHeader("X-Bridge-Timestamp"))
		sig := strings.TrimSpace(c.GetHeader("X-Bridge-Signature"))
		ts, parseErr := strconv.ParseInt(tsRaw, 10, 64)
		now := time.Now().UTC()
		if parseErr != nil || now.Unix()-ts > 120 || now.Unix()-ts < -120 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "msg": "设备连接签名时间戳无效", "reason": "invalid_timestamp"})
			return
		}
		msg := bridge.ConnectProofMessage(dev.ID, bridge.HashToken(token), ts)
		if err := bridge.VerifySignature(dev.PublicKey, msg, sig); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "msg": "设备连接签名无效", "reason": "invalid_signature"})
			return
		}
		sess, err := svc.OpenBridgeSession(dev)
		if err != nil {
			failService(c, err)
			return
		}
		defer svc.CloseBridgeSession(sess)
		conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(bridge.MaxControlFrameBytes)
		ctx, cancel := context.WithCancel(c.Request.Context())
		defer cancel()

		go func() {
			defer cancel()
			for {
				var env bridge.Envelope
				if err := wsjson.Read(ctx, conn, &env); err != nil {
					return
				}
				if err := svc.HandleBridgeMessage(sess, env); err != nil {
					slog.Warn("bridge handle message failed", "deviceId", sess.DeviceID, "type", env.Type, "messageId", env.MessageID, "error", err)
					continue
				}
			}
		}()

		ticker := time.NewTicker(bridge.DefaultHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sess.Done:
				_ = conn.Close(websocket.StatusNormalClosure, "session replaced or revoked")
				return
			case env := <-sess.Out:
				wctx, stop := context.WithTimeout(ctx, 10*time.Second)
				err := wsjson.Write(wctx, conn, env)
				stop()
				if err != nil {
					return
				}
			case <-ticker.C:
				pctx, stop := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Ping(pctx)
				stop()
				if err != nil {
					return
				}
			}
		}
	})

	// Bidirectional MCP proxy routes for `yingce-bridge mcp` (Codex / Claude Code / Cursor -> Online Yingce).
	mcpGroup := r.Group("/bridge/v1/mcp")
	r.GET("/bridge/v1/whoami", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		info, err := svc.GetBridgeDeviceWhoAmI(dev)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, info)
	})
	r.POST("/bridge/v1/unpair", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RevokeBridgeDevice(dev.UserID, dev.ID); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true, "deviceId": dev.ID})
	})
	mcpGroup.GET("/canvases", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		items, err := svc.BridgeMCPListCanvases(dev, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"canvases": items})
	})
	mcpGroup.GET("/canvases/:id", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		item, err := svc.BridgeMCPGetCanvas(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})
	mcpGroup.POST("/canvases/:id/ops", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		var req service.BridgeMCPCanvasOpRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := svc.BridgeMCPApplyCanvasOps(dev, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})
	mcpGroup.GET("/assets", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		items, err := svc.BridgeMCPListAssets(dev, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"assets": items})
	})
	mcpGroup.GET("/tasks/:id", func(c *gin.Context) {
		dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
		if err != nil {
			failService(c, err)
			return
		}
		item, err := svc.BridgeMCPGetTask(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})
}

func extractBearerToken(header string) string {
	trimmed := strings.TrimSpace(header)
	if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "Bearer ") {
		return strings.TrimSpace(trimmed[7:])
	}
	return ""
}

func requestPublicOrigin(c *gin.Context) string {
	scheme := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
	if scheme == "" {
		if c.Request.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = c.Request.Host
	} else {
		host = strings.TrimSpace(strings.Split(host, ",")[0])
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}
