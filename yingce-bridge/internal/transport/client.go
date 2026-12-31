package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"yingce/bridge/internal/gate"
	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/protocol"
)

type StatusSnapshot struct {
	State           string    `json:"state"` // disconnected | connecting | connected | revoked | unpaired
	ServerOrigin    string    `json:"serverOrigin,omitempty"`
	DeviceID        string    `json:"deviceId,omitempty"`
	LastError       string    `json:"lastError,omitempty"`
	ConnectedAt     time.Time `json:"connectedAt,omitempty"`
	LastHeartbeatAt time.Time `json:"lastHeartbeatAt,omitempty"`
	LastSyncAt      time.Time `json:"lastSyncAt,omitempty"`
	ReconnectCount  int       `json:"reconnectCount,omitempty"`
}

type Client struct {
	store    *identity.Store
	ledger   *ledger.Ledger
	gate     *gate.Gate
	bootID   string
	daemonID string

	mu       sync.Mutex
	conn     *websocket.Conn
	status   StatusSnapshot
	onStatus func(StatusSnapshot)
}

func NewClient(store *identity.Store, l *ledger.Ledger, g *gate.Gate, bootID, daemonID string) *Client {
	return &Client{
		store:    store,
		ledger:   l,
		gate:     g,
		bootID:   bootID,
		daemonID: daemonID,
		status:   StatusSnapshot{State: "disconnected"},
	}
}

func (c *Client) SetStatusListener(fn func(StatusSnapshot)) {
	c.mu.Lock()
	c.onStatus = fn
	c.mu.Unlock()
}

func (c *Client) Status() StatusSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Unpair notifies the server to revoke this device, wipes local credentials,
// and immediately closes the live WebSocket connection so no zombie heartbeats or jobs continue.
func (c *Client) Unpair(ctx context.Context) {
	binding, _ := c.store.LoadBinding()
	if binding != nil && binding.ServerOrigin != "" {
		if bundle, _, err := c.store.LoadSecrets(binding.ServerOrigin); err == nil && bundle.AccessToken != "" {
			rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			req, rerr := http.NewRequestWithContext(rctx, http.MethodPost, strings.TrimRight(binding.ServerOrigin, "/")+"/api/bridge/v1/unpair", nil)
			if rerr == nil {
				req.Header.Set("Authorization", "Bearer "+bundle.AccessToken)
				resp, derr := (&http.Client{Timeout: 5 * time.Second}).Do(req)
				if derr == nil && resp != nil {
					_ = resp.Body.Close()
				}
			}
			cancel()
		}
	}
	_ = c.store.ClearBinding()

	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "client unpaired")
	}
	c.setStatus(StatusSnapshot{State: "unpaired"})
	c.gate.Log("warn", "wss", "", "", "", "已解除账号绑定并立即断开连接")
}

func (c *Client) setStatus(next StatusSnapshot) {
	c.mu.Lock()
	c.status = next
	fn := c.onStatus
	c.mu.Unlock()
	if fn != nil {
		fn(next)
	}
}

func (c *Client) Run(ctx context.Context) {
	backoff := 1 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		binding, err := c.store.LoadBinding()
		if err != nil || binding.DeviceID == "" {
			c.setStatus(StatusSnapshot{State: "unpaired"})
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		c.setStatus(StatusSnapshot{State: "connecting", ServerOrigin: binding.ServerOrigin, DeviceID: binding.DeviceID})
		c.gate.Log("info", "wss", "", "", "", "正在连接在线影策："+binding.ServerOrigin)
		err = c.connectOnce(ctx, binding)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("bridge wss disconnected", "error", err)
			c.gate.Log("warn", "wss", "", "", "", "连接中断，准备重试："+err.Error())
			state := "disconnected"
			if strings.Contains(err.Error(), "撤销") || strings.Contains(err.Error(), "revoked") {
				state = "revoked"
			}
			c.mu.Lock()
			reconnects := c.status.ReconnectCount + 1
			c.mu.Unlock()
			c.setStatus(StatusSnapshot{State: state, ServerOrigin: binding.ServerOrigin, DeviceID: binding.DeviceID, LastError: err.Error(), ReconnectCount: reconnects})
		}
		jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
		sleep := backoff + jitter
		if sleep > 30*time.Second {
			sleep = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(sleep):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (c *Client) SendMessage(msgType string, payload any) error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("wss not connected")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	id, err := protocol.GenerateOpaqueToken("msg_", 12)
	if err != nil {
		return err
	}
	env := protocol.Envelope{
		Protocol:  protocol.ControlProtocolVersion,
		MessageID: id,
		Type:      msgType,
		Payload:   raw,
		IssuedAt:  time.Now().UTC(),
	}
	wctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return wsjson.Write(wctx, conn, env)
}

func (c *Client) connectOnce(ctx context.Context, binding *identity.ServerBinding) error {
	bundle, _, err := c.store.LoadSecrets(binding.ServerOrigin)
	if err != nil {
		return fmt.Errorf("无法读取本机设备密钥: %w", err)
	}
	if bundle.AccessToken == "" {
		return errors.New("设备未持有访问凭证，请重新绑定")
	}
	wsURL, err := buildWSEndpoint(binding.ServerOrigin)
	if err != nil {
		return err
	}
	ts := time.Now().UTC().Unix()
	sig, err := c.store.Sign(bundle, protocol.ConnectProofMessage(binding.DeviceID, protocol.HashToken(bundle.AccessToken), ts))
	if err != nil {
		return err
	}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+bundle.AccessToken)
	headers.Set("X-Bridge-Timestamp", strconv.FormatInt(ts, 10))
	headers.Set("X-Bridge-Signature", sig)

	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, resp, err := websocket.Dial(dctx, wsURL, &websocket.DialOptions{HTTPHeader: headers})
	cancel()
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized && bundle.RefreshToken != "" {
			if rerr := c.refreshToken(ctx, binding, bundle); rerr != nil {
				return rerr
			}
			return errors.New("访问凭证已刷新，正在重连")
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(protocol.MaxControlFrameBytes)

	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.mu.Unlock()
	}()

	c.gate.SetSender(c.SendMessage)
	now := time.Now().UTC()
	c.mu.Lock()
	reconnects := c.status.ReconnectCount
	c.mu.Unlock()
	c.setStatus(StatusSnapshot{
		State:           "connected",
		ServerOrigin:    binding.ServerOrigin,
		DeviceID:        binding.DeviceID,
		ConnectedAt:     now,
		LastHeartbeatAt: now,
		LastSyncAt:      now,
		ReconnectCount:  reconnects,
	})
	c.gate.Log("info", "wss", "", "", "", "已建立安全加密连接，正在同步本机能力与历史回执")
	go c.syncWhoAmI(ctx, binding, bundle)

	// Reconcile pending local receipts and publish sanitized capability snapshot before accepting new work.
	if attempts, err := c.ledger.ListAttemptsForReconcile(); err == nil {
		_ = c.SendMessage(protocol.MsgReconcileSnapshot, protocol.ReconcileSnapshotPayload{
			BootID:      c.bootID,
			DaemonID:    c.daemonID,
			Attempts:    attempts,
			RequestedAt: time.Now().UTC(),
		})
	}
	if receipts, err := c.ledger.PendingReceipts(); err == nil {
		for _, r := range receipts {
			_ = c.SendMessage(protocol.MsgJobReceipt, r)
		}
	}
	snap := c.gate.BuildSnapshot(ctx)
	_ = c.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)

	hbCtx, hbCancel := context.WithCancel(ctx)
	defer hbCancel()
	go func() {
		ticker := time.NewTicker(protocol.DefaultHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				cur, err := c.store.LoadBinding()
				if err != nil || cur == nil || cur.DeviceID == "" {
					return
				}
				if err := c.SendMessage(protocol.MsgDeviceHeartbeat, map[string]any{"ts": time.Now().UTC().Unix()}); err != nil {
					return
				}
				c.mu.Lock()
				if c.conn == conn {
					c.status.LastHeartbeatAt = time.Now().UTC()
				}
				c.mu.Unlock()
				if cur.UserDisplayName == "" && cur.Username == "" {
					go c.syncWhoAmI(hbCtx, cur, bundle)
				}
			}
		}
	}()

	for {
		var env protocol.Envelope
		if err := wsjson.Read(ctx, conn, &env); err != nil {
			return err
		}
		switch env.Type {
		case protocol.MsgJobOffer:
			go func(e protocol.Envelope) {
				if err := c.gate.HandleOffer(e); err != nil {
					slog.Warn("bridge handle offer failed", "messageId", e.MessageID, "error", err)
				}
			}(env)
		case protocol.MsgJobStartPermit:
			go func(e protocol.Envelope) {
				if err := c.gate.HandleStartPermit(e); err != nil {
					slog.Warn("bridge handle start permit failed", "messageId", e.MessageID, "error", err)
				}
			}(env)
		case protocol.MsgJobCancel:
			if err := c.gate.HandleCancel(env); err != nil {
				slog.Warn("bridge handle cancel failed", "messageId", env.MessageID, "error", err)
			}
		case protocol.MsgReceiptCommitted:
			var ack protocol.ReceiptCommittedPayload
			if json.Unmarshal(env.Payload, &ack) == nil && ack.AttemptID != "" {
				_ = c.ledger.MarkReceiptAcked(ack.AttemptID)
				c.gate.Log("info", "job", ack.JobID, ack.AttemptID, "", "任务回执已确认送达云端")
			}
		case protocol.MsgDeviceRevoke:
			return errors.New("设备已被账号撤销，请重新绑定")
		}
	}
}

func (c *Client) refreshToken(ctx context.Context, binding *identity.ServerBinding, bundle *identity.SecretBundle) error {
	ts := time.Now().UTC().Unix()
	sig, err := c.store.Sign(bundle, protocol.TokenRefreshMessage(binding.DeviceID, protocol.HashToken(bundle.RefreshToken), ts))
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"deviceId":     binding.DeviceID,
		"refreshToken": bundle.RefreshToken,
		"timestamp":    ts,
		"signature":    sig,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(binding.ServerOrigin, "/")+"/api/bridge/device-tokens/refresh", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			AccessToken  string `json:"accessToken"`
			RefreshToken string `json:"refreshToken"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return err
	}
	if env.Code != 0 || env.Data.AccessToken == "" {
		return fmt.Errorf("令牌刷新失败: %s", env.Msg)
	}
	bundle.AccessToken = env.Data.AccessToken
	bundle.RefreshToken = env.Data.RefreshToken
	_, err = c.store.SaveSecrets(binding.ServerOrigin, bundle)
	return err
}

func (c *Client) syncWhoAmI(ctx context.Context, binding *identity.ServerBinding, bundle *identity.SecretBundle) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(binding.ServerOrigin, "/")+"/api/bridge/v1/whoami", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+bundle.AccessToken)
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			UserID          string `json:"userId"`
			Username        string `json:"username"`
			UserDisplayName string `json:"userDisplayName"`
			UserEmail       string `json:"userEmail"`
			DeviceName      string `json:"deviceName"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.Code != 0 {
		return
	}
	updated := *binding
	if env.Data.UserID != "" {
		updated.UserID = env.Data.UserID
	}
	if env.Data.Username != "" {
		updated.Username = env.Data.Username
	}
	if env.Data.UserDisplayName != "" {
		updated.UserDisplayName = env.Data.UserDisplayName
	}
	if env.Data.UserEmail != "" {
		updated.UserEmail = env.Data.UserEmail
	}
	if env.Data.DeviceName != "" {
		updated.DeviceName = env.Data.DeviceName
	}
	if err := c.store.SaveBinding(&updated); err == nil {
		label := updated.UserDisplayName
		if label == "" {
			label = updated.Username
		}
		if label != "" {
			c.gate.Log("info", "system", "", "", "", "已同步当前登录账号："+label)
		}
	}
}

func buildWSEndpoint(origin string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(origin), "/"))
	if err != nil || u.Host == "" {
		return "", errors.New("服务地址无效")
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return "", errors.New("服务地址必须为 http 或 https")
	}
	u.Path = "/api/bridge/v1/connect"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}
