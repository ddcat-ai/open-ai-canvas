package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// bindEmailCodeRequest 解析邮箱验证码请求体并做 IP 维度限流：
// 限制请求体大小、绑定 {email} 与人机验证凭据（captchaProof）、按策略对 IP 限流，
// 并回填 service 层要用到的请求上下文与来源 IP。
//
// ipRateLimitKeyPrefix 区分两条路由的限流键（email-code: / password-reset-code-ip:）。
// 账号维度限流与业务调用由调用方各自完成——两条路由的账号限流键与限额不同。
// 返回 policy 供调用方的账号维度限流复用，避免二次读取策略。
func bindEmailCodeRequest(c *gin.Context, svc *service.Service, ipRateLimitKeyPrefix string) (service.EmailCodeRequest, service.RuntimePolicySetting, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req service.EmailCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err)
		return service.EmailCodeRequest{}, service.RuntimePolicySetting{}, false
	}
	policy, available := loadRuntimePolicy(c, svc)
	if !available || !enforceRateLimit(c, ipRateLimitKeyPrefix+c.ClientIP(), policy.Request.EmailCodePerHour, time.Hour) {
		return service.EmailCodeRequest{}, policy, false
	}
	// 人机验证与邮件发送都要请求上下文与来源 IP，随请求绑定一次，调用方不再各写一遍。
	req.Context = c.Request.Context()
	req.RemoteIP = c.ClientIP()
	return req, policy, true
}

func RegisterAuthRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerChannelOrderRoutes(r, svc)
	registerNotificationRoutes(r, svc)
	registerAuthProfileRoutes(r, svc)
	registerWechatRoutes(r, svc)
	r.GET("/auth/settings", func(c *gin.Context) {
		settings, err := svc.PublicAuthSettings()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, settings)
	})
	r.POST("/auth/register", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.RegisterRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "register:"+c.ClientIP(), policy.Request.RegisterPerHour, time.Hour) {
			return
		}
		req.LoginContext = loginRequestContext(c)
		req.Context = c.Request.Context()
		result, err := svc.Register(req)
		if err != nil {
			failService(c, err)
			return
		}
		setSessionCookie(c, result.Session, result.MaxAgeSecs)
		ok(c, gin.H{"user": result.User})
	})
	r.POST("/auth/email-code", func(c *gin.Context) {
		req, _, proceed := bindEmailCodeRequest(c, svc, "email-code:")
		if !proceed {
			return
		}
		if !enforceRateLimit(c, "registration-email-account:"+passwordResetRateLimitSubject(req.Email), 10, time.Hour) {
			return
		}
		if err := svc.SendRegistrationEmailCode(req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"sent": true})
	})
	r.POST("/auth/password-reset-code", func(c *gin.Context) {
		req, policy, proceed := bindEmailCodeRequest(c, svc, "password-reset-code-ip:")
		if !proceed {
			return
		}
		if !enforceRateLimit(c, "password-reset-code-account:"+passwordResetRateLimitSubject(req.Email), policy.Request.EmailCodePerHour, time.Hour) {
			return
		}
		if err := svc.SendPasswordResetEmailCode(req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"sent": true})
	})
	r.POST("/auth/password-reset", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.PasswordResetRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "password-reset-ip:"+c.ClientIP(), policy.Request.LoginIPPerTenMinutes, 10*time.Minute) {
			return
		}
		target := req.Email
		if req.Phone != "" || req.Ticket != "" || req.SMSCode != "" {
			target = "sms:" + strings.TrimPrefix(strings.TrimSpace(req.Phone), "+86")
		}
		if !enforceRateLimit(c, "password-reset-account:"+passwordResetRateLimitSubject(target), policy.Request.LoginAccountPerTenMinutes, 10*time.Minute) {
			return
		}
		if err := svc.ResetPassword(req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"reset": true})
	})
	r.POST("/auth/login", rejectedLoginAudit(svc, "password"), func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.LoginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "login-ip:"+c.ClientIP(), policy.Request.LoginIPPerTenMinutes, 10*time.Minute) {
			return
		}
		subject, err := svc.LoginRateLimitSubject(req.Username)
		if err != nil {
			failService(c, err)
			return
		}
		if !enforceRateLimit(c, "login:"+c.ClientIP()+":"+subject, policy.Request.LoginAccountPerTenMinutes, 10*time.Minute) {
			return
		}
		req.LoginContext = loginRequestContext(c)
		req.Context = c.Request.Context()
		c.Set("login_audit_handled", true)
		result, err := svc.Login(req)
		if err != nil {
			failService(c, err)
			return
		}
		setSessionCookie(c, result.Session, result.MaxAgeSecs)
		ok(c, gin.H{"user": result.User})
	})
	r.GET("/auth/linuxdo/start", func(c *gin.Context) {
		if !enforceRateLimit(c, "linuxdo-start:"+c.ClientIP(), 20, 10*time.Minute) {
			return
		}
		acceptedTerms := c.Query("acceptedTerms") == "true"
		target, err := svc.BeginLinuxDOLogin(c.Query("next"), acceptedTerms)
		if err != nil {
			failService(c, err)
			return
		}
		c.Redirect(http.StatusFound, target)
	})
	r.GET("/auth/linuxdo/callback", rejectedLoginAudit(svc, "linuxdo"), linuxDOCallbackHandler(svc))
	registerOIDCRoutes(r, svc)
	r.POST("/auth/logout", func(c *gin.Context) {
		if err := svc.LogoutForExpectedUser(sessionCookie(c), c.GetHeader("X-Canvas-Expected-User"), loginRequestContext(c)); err != nil {
			failService(c, err)
			return
		}
		clearSessionCookie(c)
		ok(c, gin.H{"ok": true})
	})
	r.GET("/auth/session", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			ok(c, gin.H{"user": nil})
			return
		}
		publicUser, err := svc.PublicAuthUser(user)
		if err != nil {
			failService(c, err)
			return
		}
		limits, err := svc.PublicRuntimeLimits()
		if err != nil {
			failService(c, err)
			return
		}
		drawingEngine, err := svc.DrawingEngineSetting()
		if err != nil {
			failService(c, err)
			return
		}
		features, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		referralAvailable, err := svc.ReferralAvailable(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"user": publicUser, "userGroup": svc.PublicUserGroupFor(user), "runtimeLimits": limits, "drawingEngine": drawingEngine, "features": features, "referralAvailable": referralAvailable})
	})
	r.GET("/channels/system", func(c *gin.Context) {
		actor, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.RequireAdmin(actor); err != nil {
			failService(c, err)
			return
		}
		channels, err := svc.PublicSystemChannels()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"channels": channels})
	})
}

// 兼容已在 Linux.do OAuth 应用中登记的传统回调地址，处理逻辑与 /api/auth/linuxdo/callback 完全一致。
func RegisterOAuthCallbackRoutes(r gin.IRoutes, svc *service.Service) {
	r.GET("/oauth/linuxdo/callback", rejectedLoginAudit(svc, "linuxdo"), linuxDOCallbackHandler(svc))
}

func linuxDOCallbackHandler(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !enforceRateLimit(c, "linuxdo-callback:"+c.ClientIP(), 30, 10*time.Minute) {
			return
		}
		reauthentication, stateErr := svc.LinuxDOReauthenticationState(c.Query("state"))
		if stateErr != nil {
			if err := svc.RecordRejectedLogin("linuxdo", loginRequestContext(c), 400); err != nil {
				log.Printf("OAuth rejected login audit write failed: error=%v", err)
			}
			c.Redirect(http.StatusFound, "/login?oauth_error="+url.QueryEscape("无法读取身份验证状态，请重试"))
			return
		}
		c.Set("login_audit_handled", true)
		result, err := svc.CompleteLinuxDOLogin(c.Query("state"), c.Query("code"), sessionCookie(c), loginRequestContext(c))
		if err != nil {
			if reauthentication {
				c.Redirect(http.StatusFound, "/settings?section=profile&reauth=error")
				return
			}
			c.Redirect(http.StatusFound, "/login?oauth_error="+url.QueryEscape(err.Error()))
			return
		}
		if !result.Reauthenticated {
			setSessionCookie(c, result.Session.Session, result.Session.MaxAgeSecs)
		}
		c.Redirect(http.StatusFound, result.Next)
	}
}

func RegisterAdminRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerAdminUserRoutes(r, svc)
	registerAdminUserGroupRoutes(r, svc)
	registerAdminChannelRoutes(r, svc)
	registerAdminAgentRuntimeRoutes(r, svc)
	registerModelGroupOrderRoutes(r, svc)
	registerAdminSettingRoutes(r, svc)
	registerAdminAPILogRoutes(r, svc)
	registerAdminLoginLogRoutes(r, svc)
	registerEmailRoutes(r, svc)
}

func RegisterSystemProxyRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.Any("/ai/system/:channelId/*path", func(c *gin.Context) {
		user, err := systemProxyCurrentUser(c, svc, c.Param("channelId"))
		if err != nil {
			failService(c, err)
			return
		}
		channel, err := svc.SystemChannel(c.Param("channelId"))
		if err != nil {
			fail(c, http.StatusNotFound, errors.New("系统渠道不存在或已停用"))
			return
		}
		proxySystemRequest(c, svc, user, channel)
	})
}

// SystemProxyNoRouteHandler handles the short public proxy form
// /api/{channelId}/{providerPath}. It deliberately runs from NoRoute so it
// cannot shadow existing business routes such as /api/tasks or /api/plugins.
func SystemProxyNoRouteHandler(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, providerPath, ok := shortSystemProxyPath(c.Request.URL.Path)
		if !ok {
			fail(c, http.StatusNotFound, errors.New("请求不存在"))
			return
		}
		user, err := systemProxyCurrentUser(c, svc, channelID)
		if err != nil {
			failService(c, err)
			return
		}
		channel, err := svc.SystemChannel(channelID)
		if err != nil {
			fail(c, http.StatusNotFound, errors.New("系统渠道不存在或已停用"))
			return
		}
		proxySystemRequestPath(c, svc, user, channel, providerPath)
	}
}

func shortSystemProxyPath(rawPath string) (string, string, bool) {
	const prefix = "/api/"
	if !strings.HasPrefix(rawPath, prefix) {
		return "", "", false
	}
	remainder := strings.TrimPrefix(rawPath, prefix)
	separator := strings.IndexByte(remainder, '/')
	if separator <= 0 || separator == len(remainder)-1 {
		return "", "", false
	}
	channelID := remainder[:separator]
	providerPath := remainder[separator:]
	if strings.ContainsAny(channelID, "?#\\") || strings.Contains(providerPath, "\\") || isReservedAPIPathPrefix(channelID) {
		return "", "", false
	}
	return channelID, providerPath, true
}

// NoRoute also sees unmatched descendants of registered API routes. Keep the
// short proxy from interpreting /api/tasks/unknown (or /api/plugins/unknown)
// as a channel request when a business route returns 404.
func isReservedAPIPathPrefix(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "admin", "agent", "ai", "announcements", "banner-announcements", "assets", "auth", "canvas-projects", "channels", "diagnostics", "discover", "dramas", "features", "files", "model-catalog", "models", "oauth", "plugins", "projects", "public", "resources", "sessions", "settings", "skills", "style-profiles", "tasks", "team-invitations", "teams", "timeline", "user-data", "voice-profiles", "wallet":
		return true
	default:
		return false
	}
}

// 系统渠道失败的机器可读原因码：管理台据此区分「上游真的不确定」与「宿主侧读/写失败」。
// 待核对备注同时写人话原因，便于人工核对。
const (
	systemProxyReasonConnectFailed    = "system_proxy_connect_failed"
	systemProxyReasonUpstreamRead     = "system_proxy_upstream_read_failed"
	systemProxyReasonClientWrite      = "system_proxy_client_write_failed"
	systemProxyReasonResponseTooLarge = "system_proxy_response_too_large"
	systemProxyReasonUpstreamTimeout  = "system_proxy_upstream_524"
	systemProxyReasonSettleFailed     = "system_proxy_settle_failed"
	systemProxyReasonLogWriteFailed   = "system_proxy_log_write_failed"
	systemProxyReasonRefundFailed     = "system_proxy_refund_failed"
)

// systemProxyUncertainNote 拼出待核对备注：机器可读原因码在前，人话原因在后。
func systemProxyUncertainNote(reason string, text string) string {
	return reason + ": " + text
}

// systemProxyReadFailureNote 把流式与非流式的读取失败映射成可区分的待核对备注。
func systemProxyReadFailureNote(readErr error) string {
	switch {
	case errors.Is(readErr, errSystemProxyResponseTooLarge):
		return systemProxyUncertainNote(systemProxyReasonResponseTooLarge, "上游已响应但流式响应体超过限制，费用状态待核对")
	case errors.Is(readErr, errSystemProxyClientWriteFailed):
		return systemProxyUncertainNote(systemProxyReasonClientWrite, "响应写回客户端失败，费用状态待核对")
	default:
		return systemProxyUncertainNote(systemProxyReasonUpstreamRead, "上游响应读取中断，费用状态待核对")
	}
}

// systemProxyResponseTooLargeNote 是非流式响应体超过上限时的待核对备注。
func systemProxyResponseTooLargeNote() string {
	return systemProxyUncertainNote(systemProxyReasonResponseTooLarge, "上游已响应但响应体超过限制，费用状态待核对")
}

func proxySystemRequest(c *gin.Context, svc *service.Service, user *model.User, channel *model.ModelChannel) {
	proxySystemRequestPath(c, svc, user, channel, c.Param("path"))
}

func proxySystemRequestPath(c *gin.Context, svc *service.Service, user *model.User, channel *model.ModelChannel, providerPath string) {
	startedAt := time.Now()
	// 分组只能使用绑定的系统渠道；中转入口与任务准入同样失败关闭。
	if err := svc.RequireUserChannelAccess(user, channel.ID); err != nil {
		failService(c, err)
		return
	}
	policy, available := loadRuntimePolicy(c, svc)
	if !available || !enforceRateLimit(c, "system-proxy:"+user.ID, policy.Request.SystemRelayPerMinute, time.Minute) {
		return
	}
	path := providerPath
	if path == "" {
		path = "/"
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, policy.Request.SystemRelayRequestMB<<20)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	modelName := proxyRequestModelForPath(path, c.GetHeader("Content-Type"), body)
	if modelName == "" && c.Request.Method == http.MethodGet && path == "/agnesapi" {
		modelName = strings.TrimSpace(c.Query("model_name"))
	}
	protocol := model.ChannelInterfaceType("")
	capability := "text"
	var channelModel *model.ChannelModel
	if !(c.Request.Method == http.MethodGet && path == "/models") {
		if c.Request.Method == http.MethodGet && systemMiniMaxTaskPath.MatchString(path) && modelName == "" {
			supported, supportErr := svc.SystemChannelHasProtocol(channel.ID, model.ChannelInterfaceMiniMaxVideo)
			if supportErr != nil {
				failService(c, supportErr)
				return
			}
			if !supported {
				fail(c, http.StatusForbidden, errors.New("当前系统渠道未授权 MiniMax 视频协议"))
				return
			}
			protocol = model.ChannelInterfaceMiniMaxVideo
			capability = "video"
		} else {
			var modelErr error
			channelModel, modelErr = svc.SystemChannelModel(channel.ID, modelName)
			if modelErr != nil || channelModel.Protocol == "" {
				fail(c, http.StatusForbidden, errors.New("当前系统渠道未授权该模型或模型协议尚未配置"))
				return
			}
			protocol = channelModel.Protocol
			capability = channelModel.Capability
		}
	}
	var digest string
	if channelModel != nil {
		digest = channelModel.ProtocolRelease
	}
	contract, err := svc.ResolveSystemProxyContract(protocol, digest)
	if err != nil {
		fail(c, http.StatusForbidden, err)
		return
	}
	if err := authorizeSystemProxy(channel, protocol, contract.DeclaredPostPaths(), c.Request.Method, path, c.GetHeader("Content-Type"), body); err != nil {
		fail(c, http.StatusForbidden, err)
		return
	}
	// 按 Token 计费的 Chat Completions 流式请求需要上游最后返回 usage 块；是否属于 Chat Completions
	// 看实际转发的路径，不看协议 ID，插件协议（deepseek-chat 等）同样能拿到用量结算。
	clientBody := body
	if channelModel != nil && channelModel.BillingMode == "token" && service.SystemProxyChatCompletionPath(path) {
		body, err = service.EnsureChatCompletionStreamUsageRequest(body)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	streamUsageInjected := !bytes.Equal(clientBody, body)
	billingOrderID := ""
	imageUsageBilling := false
	query := c.Request.URL.Query()
	for _, key := range []string{"key", "api_key", "access_token", "token"} {
		query.Del(key)
	}
	target := service.ChannelAPIURLForProtocol(channel.BaseURL, path, protocol)
	if encodedQuery := query.Encode(); encodedQuery != "" {
		target += "?" + encodedQuery
	}
	validatedTarget, err := svc.ValidateChannelOutboundURL(target)
	if err != nil {
		failService(c, err)
		return
	}
	channelHeaders, err := service.ParseOutboundHeadersJSON(channel.HeadersJSON)
	if err != nil {
		failService(c, err)
		return
	}
	// 同步代理与后台任务必须共享渠道槽位，否则两条入口会共同超过供应商并发上限。
	releaseChannel, concurrencyLimit, err := svc.AcquireChannelSlot(c.Request.Context(), channel.ID, "", 36*time.Minute)
	if err != nil {
		log := apiCallLog(user, channel, billingOrderID, capability, protocol, c.Request.Method, path, target, body, c.GetHeader("Content-Type"), model.ApiCallStatusFailed, 0, time.Since(startedAt), err.Error(), concurrencyLimit)
		log.ErrorCode, log.Error = service.ChannelSlotFailureDetails(err)
		logSystemProxyCall(svc, log, nil)
		failInternal(c, http.StatusServiceUnavailable, err)
		return
	}
	defer releaseChannel()
	if c.Request.Method == http.MethodPost {
		order, err := svc.ReserveProxyBillingWithBody(user.ID, channel.ID, strings.TrimPrefix(modelName, "models/"), capability, c.GetHeader("X-Canvas-Scene"), c.GetHeader("X-Idempotency-Key"), proxyRequestVideoSeconds(c.GetHeader("Content-Type"), body), body)
		if err != nil {
			failService(c, err)
			return
		}
		if order != nil {
			billingOrderID = order.ID
			imageUsageBilling = order.BillingMode == "image_usage"
			if err := svc.MarkBillingRunning(billingOrderID); err != nil {
				refundSystemProxyBilling(svc, billingOrderID, "系统渠道请求尚未发出")
				failService(c, err)
				return
			}
		}
	}
	newUpstreamRequest := func(payload []byte) (*http.Request, error) {
		upstreamReq, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, validatedTarget.String(), bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		if contentType := c.GetHeader("Content-Type"); contentType != "" {
			upstreamReq.Header.Set("Content-Type", contentType)
		}
		if accept := c.GetHeader("Accept"); accept != "" {
			upstreamReq.Header.Set("Accept", accept)
		}
		service.ApplyOutboundHeaders(upstreamReq, channelHeaders)
		service.ApplyDefaultOutboundHeaders(upstreamReq)
		// 鉴权按插件声明写（bearer / header / anthropic / google-api-key / 签名等），未声明时沿用内置写法。
		if err := contract.ApplyAuth(upstreamReq, channel); err != nil {
			return nil, err
		}
		return upstreamReq, nil
	}
	upstreamReq, err := newUpstreamRequest(body)
	if err != nil {
		refundSystemProxyBilling(svc, billingOrderID, "系统渠道请求构造失败")
		fail(c, http.StatusBadRequest, err)
		return
	}

	status := model.ApiCallStatusSucceeded
	statusCode := 0
	errorText := ""
	logAttempt := func(response []byte) error {
		entry := apiCallLog(user, channel, billingOrderID, capability, protocol, c.Request.Method, path, target, body, c.GetHeader("Content-Type"), status, statusCode, time.Since(startedAt), errorText, concurrencyLimit)
		entry.APICallProtocol = contract.LogProtocol()
		return logSystemProxyCall(svc, entry, response)
	}
	responseLimit := policy.Request.SystemRelayResponseMB << 20
	client := svc.OutboundHTTPClientForChannel(35*time.Minute, validatedTarget, channel.ProxyURL)
	resp, err := client.Do(upstreamReq)
	if err == nil && streamUsageInjected {
		resp, err = resendIfStreamUsageRejected(resp, responseLimit, func() (*http.Response, error) {
			body = clientBody
			retryReq, buildErr := newUpstreamRequest(body)
			if buildErr != nil {
				return nil, buildErr
			}
			return client.Do(retryReq)
		})
	}
	if err != nil {
		status = model.ApiCallStatusFailed
		errorText = err.Error()
		markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyUncertainNote(systemProxyReasonConnectFailed, "系统渠道连接中断，费用状态待核对"))
		logAttempt(nil)
		fail(c, http.StatusBadGateway, errors.New("系统渠道连接失败"))
		return
	}
	defer resp.Body.Close()
	statusCode = resp.StatusCode
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status = model.ApiCallStatusFailed
	}
	streamed := isSystemProxyEventStream(resp)
	var responseBody []byte
	var readErr error
	if streamed {
		responseBody, readErr = streamSystemProxyResponse(c, resp, responseLimit)
	} else {
		responseBody, readErr = io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	}
	if readErr != nil {
		status = model.ApiCallStatusFailed
		errorText = readErr.Error()
		markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyReadFailureNote(readErr))
		logAttempt(responseBody)
		// SSE 响应头已经发送，流中断后只能关闭连接；非流式响应仍返回结构化错误。
		if !streamed {
			fail(c, http.StatusBadGateway, errors.New("系统渠道响应读取失败"))
		}
		return
	}
	if int64(len(responseBody)) > responseLimit {
		markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyResponseTooLargeNote())
		fail(c, http.StatusBadGateway, fmt.Errorf("系统渠道响应超过 %dMB 限制", policy.Request.SystemRelayResponseMB))
		return
	}
	logErr := logAttempt(responseBody)
	if status == model.ApiCallStatusSucceeded {
		if logErr != nil {
			markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyUncertainNote(systemProxyReasonLogWriteFailed, "上游成功但调用日志写入失败，费用状态待核对"))
		} else if err := svc.SettleBilling(billingOrderID, ""); err != nil {
			markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyUncertainNote(systemProxyReasonSettleFailed, "上游成功但积分结算失败："+err.Error()))
		}
	} else if statusCode == 524 || imageUsageBilling {
		markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyUncertainNote(systemProxyReasonUpstreamTimeout, "上游返回 524，费用状态待核对"))
	} else {
		refundSystemProxyBilling(svc, billingOrderID, "上游明确返回失败")
	}
	if streamed {
		return
	}
	copySystemProxyResponseHeaders(c, resp)
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), responseBody)
}

// resendIfStreamUsageRejected 处理严格 schema 上游（如 Mistral）拒收宿主补上的 stream_options：
// 400/422 且错误里点名该字段时，按浏览器原始请求体重发一次。被拒的请求没有进入生成，不会重复计费；
// 其他响应原样交回，错误体已读出的部分会放回 Body，后续读取和日志不受影响。
func resendIfStreamUsageRejected(resp *http.Response, limit int64, resend func() (*http.Response, error)) (*http.Response, error) {
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		return resp, nil
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	_ = resp.Body.Close()
	if readErr == nil && service.StreamUsageOptionRejectedResponse(resp.StatusCode, data) {
		return resend()
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

func refundSystemProxyBilling(svc *service.Service, billingOrderID string, reason string) {
	if billingOrderID == "" {
		return
	}
	if err := svc.RefundBilling(billingOrderID, reason); err != nil {
		log.Printf("system proxy billing refund failed: billing_order_id=%s error=%v", billingOrderID, err)
		// 退款写失败不能当没发生：转待核对，避免订单停在 running 被当成已扣费。
		markSystemProxyBillingUncertain(svc, billingOrderID, systemProxyUncertainNote(systemProxyReasonRefundFailed, "退款失败，费用状态待核对："+err.Error()))
	}
}

func markSystemProxyBillingUncertain(svc *service.Service, billingOrderID string, reason string) {
	if billingOrderID == "" {
		return
	}
	if err := svc.MarkBillingUncertain(billingOrderID, reason); err != nil {
		log.Printf("system proxy billing uncertainty update failed: billing_order_id=%s error=%v", billingOrderID, err)
	}
}

func apiCallLog(user *model.User, channel *model.ModelChannel, billingOrderID string, capability string, protocol model.ChannelInterfaceType, method string, path string, target string, body []byte, contentType string, status model.ApiCallStatus, statusCode int, duration time.Duration, errorText string, concurrencyLimit int) model.ApiCallLog {
	requestKind := "create"
	apiFormat := "openai"
	if protocol == model.ChannelInterfaceGeminiVeo || protocol == model.ChannelInterfaceGeminiImage {
		apiFormat = "gemini"
	}
	if method == http.MethodGet {
		requestKind = "poll"
		if strings.HasSuffix(strings.TrimRight(path, "/"), "/content") {
			requestKind = "download"
		}
	}
	return model.ApiCallLog{
		UserID:             user.ID,
		ChannelID:          channel.ID,
		BillingOrderID:     billingOrderID,
		Source:             "system-channel",
		Capability:         capability,
		RequestKind:        requestKind,
		Billable:           method == http.MethodPost,
		APIFormat:          apiFormat,
		Method:             method,
		Path:               path,
		Model:              readPayloadModel(body),
		Status:             status,
		StatusCode:         statusCode,
		DurationMs:         duration.Milliseconds(),
		Error:              errorText,
		ConcurrencyLimit:   concurrencyLimit,
		UpstreamURL:        target,
		RequestContentType: contentType,
		RequestBody:        service.SanitizeAPICallPayload(body, contentType),
	}
}

func logSystemProxyCall(svc *service.Service, log model.ApiCallLog, responseBody []byte) error {
	log.ResponseBody = service.SanitizeAPICallPayload(responseBody, "")
	svc.EnrichAPICallLog(&log, responseBody)
	if err := svc.LogAPICall(log); err != nil {
		return err
	}
	return svc.RecordProxyImageBillingUsage(log, responseBody)
}

func readPayloadModel(body []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if modelName, ok := payload["model"].(string); ok {
		return modelName
	}
	return ""
}

func currentUser(c *gin.Context, svc *service.Service) (*model.User, error) {
	user, err := svc.CurrentUser(sessionCookie(c))
	if err != nil {
		return nil, err
	}
	if expected := c.GetHeader("X-Canvas-Expected-User"); expected != "" && expected != user.ID {
		return nil, service.Forbidden("账号已切换，请重新加载后重试")
	}
	return user, nil
}

// systemProxyCurrentUser 解析系统渠道代理的调用者：先认 session cookie（现状路径），
// cookie 不成立时再认 Authorization: Bearer <API Key>。API Key 通道默认关闭，
// 未按渠道开启时 Bearer 头不生效。两者都失败时返回 cookie 路径的错误，
// 保持既有错误码与文案不变。限流与渠道准入仍在 proxySystemRequestPath 内按 user.ID 统一执行。
func systemProxyCurrentUser(c *gin.Context, svc *service.Service, channelID string) (*model.User, error) {
	user, cookieErr := currentUser(c, svc)
	if cookieErr == nil {
		return user, nil
	}
	// 先看有没有 Bearer 头再读配置：只带 cookie（或什么都不带）的请求不增加任何数据库读取。
	rawKey, ok := bearerCredential(c)
	if !ok {
		return nil, cookieErr
	}
	if !svc.APIKeyAuthChannelEnabled(channelID) {
		return nil, cookieErr
	}
	apiKeyUser, keyErr := svc.APIKeyAuthUser(c.Request.Context(), rawKey, channelID)
	if keyErr != nil || apiKeyUser == nil {
		// 频次超限有自己的原因码；其余失败沿用 cookie 路径的错误，保持既有错误码与文案不变。
		var appErr *service.AppError
		if errors.As(keyErr, &appErr) && appErr.Reason == service.ReasonRateLimited {
			return nil, appErr
		}
		return nil, cookieErr
	}
	if expected := c.GetHeader("X-Canvas-Expected-User"); expected != "" && expected != apiKeyUser.ID {
		return nil, service.Forbidden("账号已切换，请重新加载后重试")
	}
	return apiKeyUser, nil
}

// bearerCredential 取出 Authorization 头里的 Bearer 凭据；形状不对直接拒绝。
// 前缀与格式校验由 service 侧统一负责，这里不复制 Key 规则。
func bearerCredential(c *gin.Context) (string, bool) {
	scheme, value, ok := strings.Cut(strings.TrimSpace(c.GetHeader("Authorization")), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 512 || strings.ContainsAny(value, "\r\n") {
		return "", false
	}
	return value, true
}

func sessionCookie(c *gin.Context) string {
	value, _ := c.Cookie(service.SessionCookieName)
	return value
}

func passwordResetRateLimitSubject(value string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(value))))
	return fmt.Sprintf("%x", sum[:])
}

func setSessionCookie(c *gin.Context, value string, maxAge int) {
	secure := c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https")
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     service.SessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

func clearSessionCookie(c *gin.Context) {
	secure := c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https")
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     service.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}
