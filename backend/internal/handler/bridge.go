package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/model"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/service"
)

func RegisterBridgeRoutes(r *gin.RouterGroup, svc *service.Service) {
	// SKILL.md and multi-file skill bundle are public read-only docs with dynamic site origin; contain no secrets.
	r.GET("/bridge/download/skill.md", func(c *gin.Context) {
		md := service.BridgeSkillMarkdown(requestPublicOrigin(c))
		c.Header("Content-Disposition", `inline; filename="SKILL.md"`)
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(md))
	})
	r.GET("/bridge/download/skill-bundle.json", func(c *gin.Context) {
		ok(c, service.BridgeSkillBundle(requestPublicOrigin(c)))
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
			failBind(c, err)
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
			failBind(c, err)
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
			failBind(c, err)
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
	r.GET("/bridge/device-authorizations/preview", withUser(svc, func(c *gin.Context, user *model.User) {
		res, err := svc.PreviewBridgePairing(user.ID, c.Query("code"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	r.POST("/bridge/device-authorizations/approve", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			UserCode   string `json:"userCode"`
			Decision   string `json:"decision"`
			DeviceName string `json:"deviceName"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		res, err := svc.DecideBridgePairing(user.ID, req.UserCode, req.Decision, req.DeviceName)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))

	r.GET("/bridge/devices", withUser(svc, func(c *gin.Context, user *model.User) {
		devices, err := svc.ListBridgeDevices(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"devices": devices})
	}))
	r.GET("/bridge/devices/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		dev, err := svc.GetBridgeDevice(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, dev)
	}))
	r.PATCH("/bridge/devices/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeDeviceUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		dev, err := svc.UpdateBridgeDeviceProfile(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, dev)
	}))
	r.DELETE("/bridge/devices/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.RevokeBridgeDevice(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true})
	}))

	r.GET("/bridge/jobs", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, err := parseLimitQuery(c, 30, 100)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		jobs, err := svc.ListBridgeJobs(user.ID, c.Query("deviceId"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"jobs": jobs})
	}))
	r.POST("/bridge/jobs", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.BridgeJobCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		req.PublicOrigin = requestPublicOrigin(c)
		job, err := svc.CreateBridgeJob(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	}))
	r.GET("/bridge/jobs/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		var err error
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
	}))
	// Cross-device artifact management (Web user endpoints).
	r.GET("/bridge/artifacts", withUser(svc, func(c *gin.Context, user *model.User) {
		limit, err := parseLimitQuery(c, 40, 100)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		items, err := svc.ListBridgeArtifacts(user.ID, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"artifacts": items})
	}))
	r.POST("/bridge/artifacts/upload-intent", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			DeviceID string `json:"deviceId"`
			JobID    string `json:"jobId"`
			Filename string `json:"filename"`
			MimeType string `json:"mimeType"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		row, ref, err := svc.CreateBridgeArtifactUploadIntent(user.ID, req.DeviceID, req.JobID, req.Filename, req.MimeType, requestPublicOrigin(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"artifact": row, "upload": ref})
	}))
	r.GET("/bridge/artifacts/:id/download", withUser(svc, func(c *gin.Context, user *model.User) {
		row, file, err := svc.OpenBridgeArtifactForUser(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		defer file.Close()
		c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(row.Filename, `"`, "")+`"`)
		c.Header("X-Artifact-SHA256", row.SHA256)
		c.DataFromReader(http.StatusOK, row.SizeBytes, row.MimeType, file, nil)
	}))
	r.POST("/bridge/artifacts/:id/grant-download", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			TargetDeviceID string `json:"targetDeviceId"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		// 请求体可选（不指定目标设备时为空）；空请求体放行，超限或格式错误必须拒绝。
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			failBind(c, err)
			return
		}
		ref, err := svc.BuildBridgeArtifactDownloadRef(user.ID, c.Param("id"), req.TargetDeviceID, requestPublicOrigin(c))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, ref)
	}))
	r.DELETE("/bridge/artifacts/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.DeleteBridgeArtifact(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": true})
	}))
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
	r.GET("/bridge/session-grants", withUser(svc, func(c *gin.Context, user *model.User) {
		grants, err := svc.ListBridgeSessionGrants(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"grants": grants})
	}))
	r.POST("/bridge/session-grants", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeSessionGrantCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		grant, err := svc.CreateBridgeSessionGrant(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, grant)
	}))
	r.DELETE("/bridge/session-grants/:id", withUser(svc, func(c *gin.Context, user *model.User) {
		if err := svc.RevokeBridgeSessionGrant(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true})
	}))
	r.GET("/bridge/jobs/:id/events", withUser(svc, func(c *gin.Context, user *model.User) {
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
	}))
	r.POST("/bridge/jobs/:id/cancel", withUser(svc, func(c *gin.Context, user *model.User) {
		var req struct {
			Reason string `json:"reason"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		// 取消原因可选；空请求体放行，超限或格式错误必须拒绝。
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			failBind(c, err)
			return
		}
		job, err := svc.CancelBridgeJob(user.ID, c.Param("id"), req.Reason)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	}))
	r.POST("/bridge/jobs/:id/reconcile", withUser(svc, func(c *gin.Context, user *model.User) {
		var req service.BridgeReconcileRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		job, err := svc.ReconcileBridgeJob(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, job)
	}))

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

	// Unified Device API (/bridge/v1/*) + legacy /bridge/v1/mcp/* aliases for CLI, Desktop, and stdio MCP.
	withBridgeDevice := func(fn func(*gin.Context, *model.BridgeDevice)) gin.HandlerFunc {
		return func(c *gin.Context) {
			dev, err := svc.AuthenticateBridgeDevice(extractBearerToken(c.GetHeader("Authorization")))
			if err != nil {
				failService(c, err)
				return
			}
			fn(c, dev)
		}
	}
	v1 := r.Group("/bridge/v1")
	v1.GET("/whoami", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		info, err := svc.GetBridgeDeviceWhoAmI(dev)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, info)
	}))
	v1.GET("/wallet/balance", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		bal, err := svc.GetBridgeWalletBalance(dev)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, bal)
	}))
	v1.POST("/unpair", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		if err := svc.RevokeBridgeDevice(dev.UserID, dev.ID); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"revoked": true, "deviceId": dev.ID})
	}))

	// Canvases (shared by /bridge/v1/canvases and /bridge/v1/mcp/canvases)
	registerCanvasRoutes := func(g *gin.RouterGroup) {
		g.GET("/canvases", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			limit, err := parseLimitQuery(c, 20, 50)
			if err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			page, _ := strconv.Atoi(c.Query("page"))
			res, err := svc.BridgeListCanvasesWithQuery(dev, page, limit, c.Query("search"))
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, res)
		}))
		g.POST("/canvases", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
			var req service.BridgeCreateCanvasRequest
			if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
				failBind(c, err)
				return
			}
			item, err := svc.BridgeCreateCanvas(dev, req)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, item)
		}))
		g.GET("/canvases/:id", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			item, err := svc.BridgeGetCanvasWithOptions(dev, c.Param("id"), service.BridgeGetCanvasOptions{
				Mode:   c.Query("mode"),
				NodeID: c.Query("nodeId"),
			})
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, item)
		}))
		g.POST("/canvases/:id/ops", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
			var req service.BridgeMCPCanvasOpRequest
			if err := c.ShouldBindJSON(&req); err != nil {
				failBind(c, err)
				return
			}
			item, err := svc.BridgeMCPApplyCanvasOps(dev, c.Param("id"), req)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, item)
		}))
		g.GET("/assets", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			limit, err := parseLimitQuery(c, 20, 50)
			if err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			items, err := svc.BridgeMCPListAssets(dev, limit)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"assets": items})
		}))
		g.GET("/tasks/:id", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
			item, err := svc.BridgeMCPGetTask(dev, c.Param("id"))
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, item)
		}))
	}
	registerCanvasRoutes(v1)
	registerCanvasRoutes(v1.Group("/mcp"))

	// Short-drama projects
	v1.GET("/dramas", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		limit, err := parseLimitQuery(c, 20, 50)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		page, _ := strconv.Atoi(c.Query("page"))
		res, err := svc.BridgeListDramas(dev, c.Query("status"), page, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.POST("/dramas", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
		var req service.CreateDramaRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		res, err := svc.BridgeCreateDrama(dev, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/dramas/:id", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeGetDrama(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/dramas/:id/episodes/:epId", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeGetDramaEpisode(dev, c.Param("id"), c.Param("epId"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/dramas/:id/casts", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeListDramaCasts(dev, c.Param("id"), c.Query("kind"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.POST("/dramas/:id/actions", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req service.BridgeDramaActionRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failBind(c, err)
			return
		}
		res, err := svc.BridgeDramaAction(dev, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))

	// Resources (list, detail, download, multipart upload)
	v1.GET("/resources", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		limit, err := parseLimitQuery(c, 30, 100)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		res, err := svc.BridgeListResources(dev, c.Query("kind"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/resources/:id", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeGetResource(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/resources/:id/download", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		row, stream, err := svc.BridgeOpenResource(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		defer stream.Close()
		name := strings.ReplaceAll(strings.TrimSpace(path.Base(strings.TrimSpace(row.ObjectKey))), `"`, "")
		if name == "" || name == "." || name == "/" {
			name = row.ID
		}
		c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
		c.DataFromReader(http.StatusOK, row.Size, row.MimeType, stream, nil)
	}))
	v1.POST("/resources/upload", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		header, err := c.FormFile("file")
		if err != nil {
			failBind(c, err)
			return
		}
		res, err := svc.BridgeUploadResource(dev, header, c.PostForm("kind"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))

	// Dynamic model catalog & schema exploration
	v1.GET("/models", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeListModels(dev, c.Query("capability"), c.Query("search"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
	v1.GET("/models/:id/schema", withBridgeDevice(func(c *gin.Context, dev *model.BridgeDevice) {
		res, err := svc.BridgeGetModelSchema(dev, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	}))
}

func extractBearerToken(header string) string {
	trimmed := strings.TrimSpace(header)
	if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "Bearer ") {
		return strings.TrimSpace(trimmed[7:])
	}
	return ""
}

func requestPublicOrigin(c *gin.Context) string {
	// 对外地址不能信任客户端可伪造的 X-Forwarded-Host。运维配置了公共地址时优先使用，
	// 否则复用 requestOrigin（只取请求 Host，并把转发协议限定为 http/https）。
	if configured := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL")), "/"); configured != "" {
		return configured
	}
	return requestOrigin(c)
}
