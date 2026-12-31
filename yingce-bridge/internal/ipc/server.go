package ipc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"yingce/bridge/internal/adapters"
	"yingce/bridge/internal/cloudapi"
	"yingce/bridge/internal/gate"
	"yingce/bridge/internal/identity"
	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/protocol"
	"yingce/bridge/internal/runners/mcphost"
	"yingce/bridge/internal/runners/probe"
	"yingce/bridge/internal/skillinstall"
	"yingce/bridge/internal/transport"
)

// Server exposes a strictly typed local control surface for yingpix-bridge-desktop (Tauri 2).
// It emits zero CORS headers so browser tabs on arbitrary origins cannot interact with it.
type Server struct {
	store        *identity.Store
	ledger       *ledger.Ledger
	gate         *gate.Gate
	transport    *transport.Client
	cloud        *cloudapi.Client
	secret       string
	onPair       func(serverOrigin string) (map[string]any, error)
	cloudMu      sync.Mutex
	cloudCache   map[string]any
	cloudCacheAt time.Time
}

func NewServer(store *identity.Store, l *ledger.Ledger, g *gate.Gate, tr *transport.Client, secret string, onPair func(string) (map[string]any, error)) *Server {
	return &Server{store: store, ledger: l, gate: g, transport: tr, cloud: cloudapi.New(store), secret: secret, onPair: onPair}
}

type Handshake struct {
	Network string `json:"network"` // unix | tcp
	Address string `json:"address"`
	Secret  string `json:"secret"`
}

func (s *Server) Listen(ctx context.Context, homeDir string) (Handshake, error) {
	var (
		ln  net.Listener
		hs  Handshake
		err error
	)
	if runtime.GOOS != "windows" {
		sockPath := filepath.Join(homeDir, "ipc.sock")
		_ = os.Remove(sockPath)
		ln, err = net.Listen("unix", sockPath)
		if err != nil {
			return Handshake{}, err
		}
		_ = os.Chmod(sockPath, 0o600)
		hs = Handshake{Network: "unix", Address: sockPath, Secret: s.secret}
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return Handshake{}, err
		}
		hs = Handshake{Network: "tcp", Address: ln.Addr().String(), Secret: s.secret}
	}
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(cctx)
		if hs.Network == "unix" {
			_ = os.Remove(hs.Address)
		}
	}()
	go func() { _ = srv.Serve(ln) }()
	return hs, nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Origin") != "" {
				http.Error(w, `{"error":"browser origin forbidden"}`, http.StatusForbidden)
				return
			}
			got := r.Header.Get("X-Bridge-IPC-Secret")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.secret)) != 1 {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			next(w, r)
		}
	}
	mux.HandleFunc("GET /status", auth(func(w http.ResponseWriter, r *http.Request) {
		binding, _ := s.store.LoadBinding()
		rows, _ := s.ledger.ListRecentAttempts(60)
		elevations := s.gate.PendingElevations()
		var runningCount, pendingCount, completedCount, failedCount int
		for _, row := range rows {
			switch row.ExecutionPhase {
			case protocol.PhaseStarting, protocol.PhaseSubmitted, protocol.PhaseRunning, protocol.PhaseStartAuthorized:
				runningCount++
			case protocol.PhaseQueued, protocol.PhaseOffered, protocol.PhasePrepared:
				pendingCount++
			case protocol.PhaseSucceeded:
				completedCount++
			case protocol.PhaseFailed, protocol.PhaseRejected, protocol.PhaseCancelled:
				failedCount++
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"connection": s.transport.Status(),
			"binding":    binding,
			"elevations": elevations,
			"stats": map[string]int{
				"running":    runningCount,
				"pending":    pendingCount + len(elevations),
				"elevations": len(elevations),
				"completed":  completedCount,
				"failed":     failedCount,
			},
		})
	}))
	mux.HandleFunc("POST /pair/start", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerOrigin string `json:"serverOrigin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		res, err := s.onPair(req.ServerOrigin)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	mux.HandleFunc("POST /unpair", auth(func(w http.ResponseWriter, r *http.Request) {
		s.transport.Unpair(r.Context())
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	mux.HandleFunc("GET /grant", auth(func(w http.ResponseWriter, r *http.Request) {
		grant, err := s.ledger.LoadGrant()
		if err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(grant)
	}))
	mux.HandleFunc("PUT /grant", auth(func(w http.ResponseWriter, r *http.Request) {
		var next ledger.LocalTrustProfile
		if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		cur, _ := s.ledger.LoadGrant()
		next.GrantRevision = cur.GrantRevision + 1
		if err := s.ledger.SaveGrant(next); err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		snap := s.gate.BuildSnapshot(r.Context())
		_ = s.transport.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)
		_ = json.NewEncoder(w).Encode(next)
	}))
	mux.HandleFunc("GET /mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := mcphost.LoadConfig(s.store.Dir())
		if err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(cfg)
	}))
	mux.HandleFunc("PUT /mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		var cfg mcphost.ConfigFile
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		for i := range cfg.Servers {
			if cfg.Servers[i].Revision <= 0 {
				cfg.Servers[i].Revision = 1
			}
			if cfg.Servers[i].ServerID == "" {
				cfg.Servers[i].ServerID = "srv_" + cfg.Servers[i].Alias
			}
		}
		if err := mcphost.SaveConfig(s.store.Dir(), cfg); err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		snap := s.gate.BuildSnapshot(r.Context())
		_ = s.transport.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "servers": snap.MCPServers})
	}))
	mux.HandleFunc("GET /attempts", auth(func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.ledger.ListRecentAttempts(60)
		if err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		views := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			live := s.gate.LiveProgress(row.AttemptID)
			item := map[string]any{
				"AttemptID":       row.AttemptID,
				"JobID":           row.JobID,
				"Command":         row.Command,
				"ExecutionPhase":  row.ExecutionPhase,
				"GrantRevision":   row.GrantRevision,
				"TimeoutSec":      row.TimeoutSec,
				"ArgumentsJSON":   row.ArgumentsJSON,
				"CancelRequested": row.CancelRequested,
				"Acked":           row.Acked,
				"ElevationReason": row.ElevationReason,
				"ElevationDetail": row.ElevationDetail,
				"UpdatedAt":       row.UpdatedAt,
				"ProgressPct":     live.Pct,
				"ProgressMessage": live.Message,
				"OutputTail":      live.OutputTail,
				"Truncated":       live.Truncated,
			}
			if !live.StartedAt.IsZero() {
				item["StartedAt"] = live.StartedAt
			}
			if row.ReceiptJSON != "" {
				var receipt protocol.JobReceiptPayload
				if json.Unmarshal([]byte(row.ReceiptJSON), &receipt) == nil {
					item["Outcome"] = receipt.Outcome
					item["EffectState"] = receipt.EffectState
					item["CancelStatus"] = receipt.CancelStatus
					item["ExitCode"] = receipt.ExitCode
					if receipt.OutputTail != "" {
						item["OutputTail"] = receipt.OutputTail
						item["Truncated"] = receipt.Truncated
					}
					item["ErrorReason"] = receipt.ErrorReason
					item["ErrorMessage"] = receipt.ErrorMessage
					if len(receipt.ResultJSON) > 0 {
						item["ResultJSON"] = string(receipt.ResultJSON)
					}
					if !receipt.FinishedAt.IsZero() {
						item["FinishedAt"] = receipt.FinishedAt
					}
				}
			}
			views = append(views, item)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"attempts": views})
	}))
	mux.HandleFunc("GET /logs", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"logs": s.gate.RecentLogs(0, 250)})
	}))
	mux.HandleFunc("POST /elevations/resolve", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AttemptID string `json:"attemptId"`
			Decision  string `json:"decision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		ok, err := s.gate.ResolveElevation(req.AttemptID, req.Decision)
		if err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": ok})
	}))
	mux.HandleFunc("POST /jobs/cancel", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AttemptID string `json:"attemptId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		s.gate.CancelLocal(req.AttemptID)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	mux.HandleFunc("GET /adapters", auth(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := adapters.LoadConfig(s.store.Dir())
		if err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(cfg)
	}))
	mux.HandleFunc("PUT /adapters", auth(func(w http.ResponseWriter, r *http.Request) {
		var cfg adapters.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if err := adapters.SaveConfig(s.store.Dir(), cfg); err != nil {
			w.WriteHeader(500)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		snap := s.gate.BuildSnapshot(r.Context())
		_ = s.transport.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "config": cfg})
	}))
	mux.HandleFunc("GET /adapters/detect", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(adapters.Detect(r.Context()))
	}))
	mux.HandleFunc("GET /doctor", auth(func(w http.ResponseWriter, r *http.Request) {
		binding, _ := s.store.LoadBinding()
		ks := ""
		if binding != nil {
			ks = s.store.KeystoreStatus(binding.ServerOrigin)
		}
		_ = json.NewEncoder(w).Encode(probe.DetectWithHome(r.Context(), s.store.Dir(), ks))
	}))
	mux.HandleFunc("GET /cloud/overview", auth(func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1"
		s.cloudMu.Lock()
		if !force && s.cloudCache != nil && time.Since(s.cloudCacheAt) < 30*time.Second {
			cached := s.cloudCache
			s.cloudMu.Unlock()
			_ = json.NewEncoder(w).Encode(cached)
			return
		}
		s.cloudMu.Unlock()

		res := s.fetchCloudOverview(r.Context())
		if ok, _ := res["connected"].(bool); ok {
			s.cloudMu.Lock()
			s.cloudCache = res
			s.cloudCacheAt = time.Now()
			s.cloudMu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	mux.HandleFunc("GET /agent-setup/status", auth(func(w http.ResponseWriter, r *http.Request) {
		agents, _ := skillinstall.DetectAgents("")
		cli := skillinstall.CheckCLIPath()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cli":           cli,
			"agents":        agents,
			"bundleVersion": skillinstall.BundleVersion,
		})
	}))
	mux.HandleFunc("POST /agent-setup/install-cli", auth(func(w http.ResponseWriter, r *http.Request) {
		st, err := skillinstall.InstallCLIPath()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cli": st})
	}))
	mux.HandleFunc("POST /agent-setup/install-skill", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Target) == "" {
			req.Target = "all"
		}
		installed, err := skillinstall.InstallSkillPack(r.Context(), s.store, "", req.Target, "")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "installed": installed})
	}))
	mux.HandleFunc("POST /agent-setup/install-mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		cfgPath, err := skillinstall.InstallMCPConfig("", req.Target, "")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "configPath": cfgPath})
	}))
	mux.HandleFunc("POST /agent-setup/test-cloud", auth(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var whoami map[string]any
		err := s.cloud.DoJSON(r.Context(), http.MethodGet, "/whoami", nil, &whoami)
		latencyMs := time.Since(start).Milliseconds()
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "latencyMs": latencyMs, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "latencyMs": latencyMs, "whoami": whoami})
	}))
	mux.HandleFunc("POST /open-url", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		target := strings.TrimSpace(req.URL)
		binding, err := s.store.LoadBinding()
		if err != nil || binding == nil || binding.ServerOrigin == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "未绑定影绘站点"})
			return
		}
		origin := strings.TrimRight(binding.ServerOrigin, "/")
		if !strings.HasPrefix(target, origin+"/") && target != origin {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "仅允许打开当前已绑定的影绘站点链接"})
			return
		}
		openSystemBrowser(target)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	return mux
}

func (s *Server) fetchCloudOverview(ctx context.Context) map[string]any {
	binding, err := s.store.LoadBinding()
	if err != nil || binding == nil || binding.DeviceID == "" {
		return map[string]any{"connected": false, "reason": "unpaired"}
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var whoami map[string]any
	if err := s.cloud.DoJSON(cctx, http.MethodGet, "/whoami", nil, &whoami); err != nil {
		return map[string]any{
			"connected":    false,
			"serverOrigin": binding.ServerOrigin,
			"error":        err.Error(),
		}
	}

	var canvasRes struct {
		Canvases []map[string]any `json:"canvases"`
		Total    int64            `json:"total"`
	}
	_ = s.cloud.DoJSON(cctx, http.MethodGet, "/canvases?limit=5", nil, &canvasRes)

	var dramaRes struct {
		Items []map[string]any `json:"items"`
		List  []map[string]any `json:"list"`
		Total int64            `json:"total"`
	}
	_ = s.cloud.DoJSON(cctx, http.MethodGet, "/dramas?limit=4", nil, &dramaRes)
	dramas := dramaRes.Items
	if len(dramas) == 0 {
		dramas = dramaRes.List
	}

	return map[string]any{
		"connected":    true,
		"serverOrigin": binding.ServerOrigin,
		"whoami":       whoami,
		"wallet":       whoami["wallet"],
		"canvases":     canvasRes.Canvases,
		"canvasTotal":  canvasRes.Total,
		"dramas":       dramas,
		"dramaTotal":   dramaRes.Total,
		"context":      cloudapi.LoadContext(s.store.Dir()),
		"fetchedAt":    time.Now().UTC().Format(time.RFC3339),
	}
}

func openSystemBrowser(target string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", target).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	default:
		_ = exec.Command("xdg-open", target).Start()
	}
}
