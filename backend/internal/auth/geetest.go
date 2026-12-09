package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"yingce/backend/internal/kernel"
)

const geetestValidateURL = "https://gcaptcha4.geetest.com/validate"

type GeetestProof struct {
	LotNumber     string `json:"lot_number"`
	CaptchaOutput string `json:"captcha_output"`
	PassToken     string `json:"pass_token"`
	GenTime       string `json:"gen_time"`
}

type geetestValidateResponse struct {
	Status      string `json:"status"`
	Result      string `json:"result"`
	CaptchaArgs struct {
		LotNumber string `json:"lot_number"`
	} `json:"captcha_args"`
}

func (s *Service) verifyGeetest(ctx context.Context, captchaID, captchaKey string, proof *GeetestProof) error {
	if proof == nil {
		return kernel.BadAuthRequest("请完成安全验证")
	}
	for _, field := range []struct {
		value string
		limit int
	}{{proof.LotNumber, 128}, {proof.CaptchaOutput, 8192}, {proof.PassToken, 2048}, {proof.GenTime, 20}} {
		if strings.TrimSpace(field.value) == "" || len(field.value) > field.limit || strings.IndexFunc(field.value, unicode.IsControl) >= 0 {
			return kernel.BadAuthRequest("安全验证无效，请重试")
		}
	}
	if generatedAt, err := strconv.ParseInt(proof.GenTime, 10, 64); err != nil || generatedAt <= 0 {
		return kernel.BadAuthRequest("安全验证无效，请重试")
	}
	signature := hmac.New(sha256.New, []byte(captchaKey))
	_, _ = signature.Write([]byte(proof.LotNumber))
	form := url.Values{
		"lot_number": {proof.LotNumber}, "captcha_output": {proof.CaptchaOutput},
		"pass_token": {proof.PassToken}, "gen_time": {proof.GenTime},
		"sign_token": {hex.EncodeToString(signature.Sum(nil))},
	}
	var result geetestValidateResponse
	// Geetest consumes the proof and checks its lifetime. Every protected action
	// validates independently; a proof used for sending a code cannot log in.
	if err := postCaptchaVerification(ctx, s.geetestHTTPClient, geetestValidateURL+"?"+url.Values{"captcha_id": {captchaID}}.Encode(), form, &result); err != nil {
		return err
	}
	if result.Status != "" && result.Status != "success" {
		return captchaUnavailable(errors.New("Geetest returned an unsuccessful verification status"))
	}
	if result.Result == "fail" || (result.CaptchaArgs.LotNumber != "" && result.CaptchaArgs.LotNumber != proof.LotNumber) {
		return kernel.BadAuthRequest("安全验证已失效，请重新验证")
	}
	if result.Result != "success" {
		return captchaUnavailable(errors.New("Geetest returned an invalid verification result"))
	}
	return nil
}
