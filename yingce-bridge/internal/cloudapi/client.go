package cloudapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/protocol"
)

const (
	ExitOK                 = 0
	ExitGeneralError       = 1
	ExitInvalidArgs        = 2
	ExitAuthRequired       = 3
	ExitRevisionConflict   = 4
	ExitInsufficientCredit = 5
)

// APIError represents a structured error from the Yingce backend or device auth layer.
type APIError struct {
	StatusCode int
	Code       int
	Reason     string
	Message    string
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Reason)
	}
	return e.Message
}

func (e *APIError) ExitCode() int {
	if e == nil {
		return ExitOK
	}
	if e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden ||
		strings.Contains(strings.ToUpper(e.Reason), "UNAUTHORIZED") ||
		strings.Contains(strings.ToUpper(e.Reason), "UNPAIRED") {
		return ExitAuthRequired
	}
	if e.StatusCode == http.StatusConflict || strings.Contains(strings.ToUpper(e.Reason), "CONFLICT") {
		return ExitRevisionConflict
	}
	if e.StatusCode == http.StatusPaymentRequired || strings.Contains(strings.ToUpper(e.Reason), "CREDIT") {
		return ExitInsufficientCredit
	}
	if e.StatusCode == http.StatusBadRequest {
		return ExitInvalidArgs
	}
	return ExitGeneralError
}

// ExitCodeOf maps any error to a CLI exit code.
func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.ExitCode()
	}
	return ExitGeneralError
}

// SkillFile represents one file in the cloud-served modular skill bundle.
type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillBundle is returned by GET /api/bridge/download/skill-bundle.json.
type SkillBundle struct {
	Version      string      `json:"version"`
	Name         string      `json:"name"`
	ServerOrigin string      `json:"serverOrigin"`
	Files        []SkillFile `json:"files"`
}

// Client talks to Online Yingce /api/bridge/v1/* endpoints using the local paired device credential.
// It automatically refreshes expired access tokens using Ed25519-signed token rotation.
type Client struct {
	store     *identity.Store
	http      *http.Client
	refreshMu sync.Mutex
}

func New(store *identity.Store) *Client {
	return &Client{
		store: store,
		http:  &http.Client{Timeout: 45 * time.Second},
	}
}

func (c *Client) Store() *identity.Store { return c.store }

// Binding returns the currently paired server binding or an ExitAuthRequired error.
func (c *Client) Binding() (*identity.ServerBinding, error) {
	b, err := c.store.LoadBinding()
	if err != nil || b == nil || strings.TrimSpace(b.DeviceID) == "" || strings.TrimSpace(b.ServerOrigin) == "" {
		return nil, &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "DEVICE_UNPAIRED",
			Message:    "尚未绑定影绘账号，请先运行 `yingpix-bridge login --server <影绘域名>` 或在桌面客户端完成绑定",
		}
	}
	return b, nil
}

func (c *Client) loadAuth() (*identity.ServerBinding, *identity.SecretBundle, error) {
	b, err := c.Binding()
	if err != nil {
		return nil, nil, err
	}
	sec, _, err := c.store.LoadSecrets(b.ServerOrigin)
	if err != nil || sec == nil || strings.TrimSpace(sec.AccessToken) == "" {
		return nil, nil, &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "CREDENTIALS_MISSING",
			Message:    "设备访问凭证不可用，请重新运行 `yingpix-bridge login` 绑定账号",
		}
	}
	return b, sec, nil
}

func (c *Client) resolveURL(origin, apiPath string) string {
	base := strings.TrimRight(strings.TrimSpace(origin), "/")
	if strings.HasPrefix(apiPath, "http://") || strings.HasPrefix(apiPath, "https://") {
		return apiPath
	}
	if strings.HasPrefix(apiPath, "/api/") {
		return base + apiPath
	}
	if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	return base + "/api/bridge/v1" + apiPath
}

// DoRaw sends an authenticated JSON request to /api/bridge/v1/* and returns the unwrapped `data` field.
func (c *Client) DoRaw(ctx context.Context, method, apiPath string, body any) (json.RawMessage, error) {
	var bodyBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyBytes = b
	}

	b, sec, err := c.loadAuth()
	if err != nil {
		return nil, err
	}
	raw, status, err := c.executeJSON(ctx, method, c.resolveURL(b.ServerOrigin, apiPath), sec.AccessToken, bodyBytes)
	if err != nil && status == http.StatusUnauthorized {
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			raw, _, err = c.executeJSON(ctx, method, c.resolveURL(b.ServerOrigin, apiPath), refreshed, bodyBytes)
		}
	}
	return raw, err
}

// DoJSON calls DoRaw and unmarshals the `data` payload into out when out != nil.
func (c *Client) DoJSON(ctx context.Context, method, apiPath string, body any, out any) error {
	raw, err := c.DoRaw(ctx, method, apiPath, body)
	if err != nil {
		return err
	}
	if out == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) executeJSON(ctx context.Context, method, fullURL, token string, bodyBytes []byte) (json.RawMessage, int, error) {
	var r io.Reader
	if len(bodyBytes) > 0 {
		r = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, r)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return parseEnvelope(resp.StatusCode, raw)
}

func parseEnvelope(statusCode int, raw []byte) (json.RawMessage, int, error) {
	var env struct {
		Code   int             `json:"code"`
		Msg    string          `json:"msg"`
		Reason string          `json:"reason"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		return nil, statusCode, &APIError{
			StatusCode: statusCode,
			Message:    fmt.Sprintf("服务响应解析失败 (HTTP %d): %s", statusCode, msg),
		}
	}
	if statusCode >= 400 || env.Code != 0 {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("请求失败 (HTTP %d)", statusCode)
		}
		return nil, statusCode, &APIError{
			StatusCode: statusCode,
			Code:       env.Code,
			Reason:     env.Reason,
			Message:    msg,
		}
	}
	return env.Data, statusCode, nil
}

// refreshAccessToken performs Ed25519-signed token rotation under refreshMu so concurrent
// callers never double-spend the single-use refresh token.
func (c *Client) refreshAccessToken(ctx context.Context, binding *identity.ServerBinding, failedToken string) (string, error) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	// Re-read secrets from disk/keystore in case another goroutine or process just rotated it.
	latest, _, err := c.store.LoadSecrets(binding.ServerOrigin)
	if err != nil {
		return "", err
	}
	if latest.AccessToken != "" && latest.AccessToken != failedToken {
		return latest.AccessToken, nil
	}
	if strings.TrimSpace(latest.RefreshToken) == "" || strings.TrimSpace(latest.PrivateKeyB64) == "" {
		return "", &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "REFRESH_TOKEN_MISSING",
			Message:    "设备刷新凭证缺失，请重新执行 `yingpix-bridge login`",
		}
	}

	ts := time.Now().UTC().Unix()
	msg := protocol.TokenRefreshMessage(binding.DeviceID, protocol.HashToken(latest.RefreshToken), ts)
	sig, err := c.store.Sign(latest, msg)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{
		"deviceId":     binding.DeviceID,
		"refreshToken": latest.RefreshToken,
		"timestamp":    ts,
		"signature":    sig,
	})
	url := strings.TrimRight(binding.ServerOrigin, "/") + "/api/bridge/device-tokens/refresh"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	data, _, err := parseEnvelope(resp.StatusCode, raw)
	if err != nil {
		return "", err
	}
	var rotated struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.Unmarshal(data, &rotated); err != nil {
		return "", err
	}
	if rotated.AccessToken == "" || rotated.RefreshToken == "" {
		return "", errors.New("refresh response missing tokens")
	}
	latest.AccessToken = rotated.AccessToken
	latest.RefreshToken = rotated.RefreshToken
	if _, err := c.store.SaveSecrets(binding.ServerOrigin, latest); err != nil {
		return "", err
	}
	return rotated.AccessToken, nil
}

// Download streams a binary file from /api/bridge/v1/* to destPath (or a derived filename in destPath if it's a directory).
func (c *Client) Download(ctx context.Context, apiPath, destPath string) (string, int64, error) {
	b, sec, err := c.loadAuth()
	if err != nil {
		return "", 0, err
	}
	fullURL := c.resolveURL(b.ServerOrigin, apiPath)
	doReq := func(tok string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		return (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	}
	resp, err := doReq(sec.AccessToken)
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			resp, err = doReq(refreshed)
			if err != nil {
				return "", 0, err
			}
		} else {
			return "", 0, &APIError{StatusCode: http.StatusUnauthorized, Message: "设备访问凭证已过期，请重新登录"}
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_, _, parseErr := parseEnvelope(resp.StatusCode, raw)
		return "", 0, parseErr
	}

	target := strings.TrimSpace(destPath)
	if target == "" {
		target = "."
	}
	if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
		name := parseDispositionFilename(resp.Header.Get("Content-Disposition"))
		if name == "" {
			name = "resource.bin"
		}
		target = filepath.Join(target, filepath.Base(name))
	} else {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", 0, err
		}
	}
	tmp := target + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return "", 0, closeErr
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	return target, n, nil
}

func parseDispositionFilename(cd string) string {
	idx := strings.Index(strings.ToLower(cd), "filename=")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(cd[idx+len("filename="):])
	rest = strings.Trim(rest, `"`)
	if semi := strings.Index(rest, ";"); semi >= 0 {
		rest = strings.Trim(rest[:semi], `" `)
	}
	return filepath.Base(strings.TrimSpace(rest))
}

// UploadMultipart uploads a local file via multipart/form-data to /api/bridge/v1/*.
func (c *Client) UploadMultipart(ctx context.Context, apiPath, fieldName, filePath string, extraFields map[string]string, out any) error {
	b, sec, err := c.loadAuth()
	if err != nil {
		return err
	}
	fullURL := c.resolveURL(b.ServerOrigin, apiPath)
	attempt := func(tok string) (json.RawMessage, int, error) {
		f, err := os.Open(filePath)
		if err != nil {
			return nil, 0, err
		}
		defer f.Close()

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range extraFields {
			if strings.TrimSpace(v) != "" {
				_ = w.WriteField(k, v)
			}
		}
		part, err := w.CreateFormFile(fieldName, filepath.Base(filePath))
		if err != nil {
			return nil, 0, err
		}
		if _, err := io.Copy(part, f); err != nil {
			return nil, 0, err
		}
		if err := w.Close(); err != nil {
			return nil, 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, &buf)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return parseEnvelope(resp.StatusCode, raw)
	}
	raw, status, err := attempt(sec.AccessToken)
	if err != nil && status == http.StatusUnauthorized {
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			raw, _, err = attempt(refreshed)
		}
	}
	if err != nil {
		return err
	}
	if out == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// FetchSkillBundle downloads the multi-file skill pack from the target Yingce server (public endpoint).
func FetchSkillBundle(ctx context.Context, serverOrigin string) (*SkillBundle, error) {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		return nil, errors.New("server origin is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/bridge/download/skill-bundle.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	data, _, err := parseEnvelope(resp.StatusCode, raw)
	if err != nil {
		return nil, err
	}
	var bundle SkillBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, err
	}
	if len(bundle.Files) == 0 {
		return nil, errors.New("empty skill bundle from server")
	}
	return &bundle, nil
}
