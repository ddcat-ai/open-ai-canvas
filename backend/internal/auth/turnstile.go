package auth

import (
	"context"
	"net/url"
	"strings"

	"yingce/backend/internal/kernel"
)

// Keep the upstream fixed; administrator credentials cannot select an arbitrary
// outbound destination.
const turnstileSiteVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

type turnstileSiteVerifyResponse struct {
	Success bool `json:"success"`
}

func (s *Service) verifyTurnstile(ctx context.Context, secret, token, remoteIP string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return kernel.BadAuthRequest("请完成安全验证")
	}
	if len(token) > 4096 || strings.ContainsAny(token, "\r\n") {
		return kernel.BadAuthRequest("安全验证无效，请重试")
	}
	form := url.Values{"secret": {secret}, "response": {token}}
	if remoteIP = strings.TrimSpace(remoteIP); remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	var result turnstileSiteVerifyResponse
	if err := postCaptchaVerification(ctx, s.turnstileHTTPClient, turnstileSiteVerifyURL, form, &result); err != nil {
		return err
	}
	if !result.Success {
		return kernel.BadAuthRequest("安全验证无效，请重试")
	}
	return nil
}
