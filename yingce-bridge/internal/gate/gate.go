package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"yingce/bridge/internal/adapters"
	"yingce/bridge/internal/artifacts"
	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/protocol"
	"yingce/bridge/internal/runners/comfyui"
	"yingce/bridge/internal/runners/jianying"
	"yingce/bridge/internal/runners/mcphost"
	"yingce/bridge/internal/runners/mediaqa"
	"yingce/bridge/internal/runners/probe"
	"yingce/bridge/internal/runners/rag"
	"yingce/bridge/internal/runners/shell"
)

type OutboundFunc func(msgType string, payload any) error

type transferRefs struct {
	inputs  []protocol.ArtifactRef
	uploads []protocol.ArtifactRef
}

type LiveProgress struct {
	Pct        int       `json:"progressPct,omitempty"`
	Message    string    `json:"progressMessage,omitempty"`
	OutputTail string    `json:"outputTail,omitempty"`
	Truncated  bool      `json:"truncated,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
}

type Gate struct {
	mu          sync.Mutex
	homeDir     string
	ledger      *ledger.Ledger
	bootID      string
	daemonID    string
	keystore    string
	send        OutboundFunc
	running     map[string]context.CancelFunc
	elevations  map[string]*pendingElevation
	overrides   map[string]string // attemptId -> approved callHash (one-shot local override)
	preparedAt  map[string]time.Time
	transfers   map[string]transferRefs
	progress    map[string]LiveProgress
	logs        *LogBuffer
	onElevation func([]ledger.ElevationItem)
}

type pendingElevation struct {
	item  ledger.ElevationItem
	offer protocol.JobOfferPayload
	timer *time.Timer
}

func New(homeDir string, l *ledger.Ledger, bootID, daemonID, keystoreStatus string, send OutboundFunc) *Gate {
	return &Gate{
		homeDir:    homeDir,
		ledger:     l,
		bootID:     bootID,
		daemonID:   daemonID,
		keystore:   keystoreStatus,
		send:       send,
		running:    make(map[string]context.CancelFunc),
		elevations: make(map[string]*pendingElevation),
		overrides:  make(map[string]string),
		preparedAt: make(map[string]time.Time),
		transfers:  make(map[string]transferRefs),
		progress:   make(map[string]LiveProgress),
		logs:       NewLogBuffer(),
	}
}

func (g *Gate) Log(level, source, jobID, attemptID, command, message string) {
	g.logs.Add(level, source, jobID, attemptID, command, message)
}

func (g *Gate) RecentLogs(afterID int64, limit int) []LogEntry {
	return g.logs.List(afterID, limit)
}

func (g *Gate) LiveProgress(attemptID string) LiveProgress {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.progress[attemptID]
}

func (g *Gate) SetElevationListener(fn func([]ledger.ElevationItem)) {
	g.mu.Lock()
	g.onElevation = fn
	g.mu.Unlock()
}

func (g *Gate) SetSender(send OutboundFunc) {
	g.mu.Lock()
	g.send = send
	g.mu.Unlock()
}

func (g *Gate) emit(msgType string, payload any) error {
	g.mu.Lock()
	fn := g.send
	g.mu.Unlock()
	if fn == nil {
		return errors.New("outbound sender not connected")
	}
	return fn(msgType, payload)
}

func (g *Gate) BuildSnapshot(ctx context.Context) protocol.CapabilitySnapshot {
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		grant = ledger.DefaultTrustProfile()
	}
	roots := make([]protocol.WorkspaceAlias, 0, len(grant.WorkspaceRoots))
	for _, r := range grant.WorkspaceRoots {
		roots = append(roots, protocol.WorkspaceAlias{
			Alias:         r.Alias,
			AllowRead:     r.AllowRead,
			AllowWrite:    r.AllowWrite,
			AllowShellCwd: r.AllowShellCwd,
		})
	}
	presets := make([]protocol.ShellPresetSummary, 0, len(grant.Shell.Presets))
	for _, p := range grant.Shell.Presets {
		presets = append(presets, protocol.ShellPresetSummary{
			ID:          p.ID,
			Title:       p.Title,
			Description: p.Description,
			InputSchema: p.InputSchema,
		})
	}
	wl := make(map[string]map[string]bool)
	for _, srv := range grant.MCPServers {
		set := make(map[string]bool)
		for _, t := range srv.AllowedTools {
			set[t] = true
		}
		wl[srv.Alias] = set
	}
	snap := protocol.CapabilitySnapshot{
		Protocol:      protocol.CapabilityProtocolVersion,
		GrantRevision: grant.GrantRevision,
		Probe:         probe.DetectWithHome(ctx, g.homeDir, g.keystore),
		TrustProfile: protocol.TrustProfileSummary{
			GrantRevision:  grant.GrantRevision,
			ExpiresAt:      grant.ExpiresAt,
			WorkspaceRoots: roots,
			Shell: protocol.ShellCapabilitySummary{
				Mode:           grant.Shell.Mode,
				AllowedShells:  grant.Shell.AllowedShells,
				MaxTimeoutSec:  grant.Shell.MaxTimeoutSec,
				MaxOutputBytes: grant.Shell.MaxOutputBytes,
				Presets:        presets,
			},
		},
		MCPServers: mcphost.DiscoverAll(ctx, g.homeDir, wl),
		ObservedAt: time.Now().UTC(),
	}
	snap.ManifestDigest = protocol.ComputeManifestDigest(snap)
	return snap
}

func (g *Gate) PendingElevations() []ledger.ElevationItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]ledger.ElevationItem, 0, len(g.elevations))
	for _, e := range g.elevations {
		out = append(out, e.item)
	}
	return out
}

func (g *Gate) HandleOffer(env protocol.Envelope) error {
	var offer protocol.JobOfferPayload
	if err := json.Unmarshal(env.Payload, &offer); err != nil {
		return err
	}
	if len(offer.InputArtifacts) > 0 || len(offer.UploadTargets) > 0 {
		g.mu.Lock()
		g.transfers[offer.AttemptID] = transferRefs{inputs: offer.InputArtifacts, uploads: offer.UploadTargets}
		g.mu.Unlock()
	}
	if existing, err := g.ledger.GetAttempt(offer.AttemptID); err == nil {
		// Server outbox redelivers the same MessageID until OFFER is acknowledged.
		// Re-send PREPARED if we are still awaiting start_permit so a dropped frame self-heals.
		if existing.ExecutionPhase == protocol.PhasePrepared && existing.PermitID == "" && !existing.CancelRequested {
			g.mu.Lock()
			g.preparedAt[offer.AttemptID] = time.Now()
			g.mu.Unlock()
			return g.sendPrepared(offer, existing.PreparedNonce, existing.GrantRevision)
		}
		return nil
	}
	inserted, err := g.ledger.RecordInboxMessage(env.MessageID)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return err
	}
	reason, detail := g.evaluateEnvelope(grant, offer)
	if reason != "" {
		g.Log("warn", "elevation", offer.JobID, offer.AttemptID, offer.Command, "任务超出当前信任范围，等待你在本机确认："+detail)
		return g.queueElevation(offer, grant, reason, detail)
	}
	g.Log("info", "job", offer.JobID, offer.AttemptID, offer.Command, "收到来自在线影策的任务，正在校验本地策略")
	return g.prepareAttempt(offer, grant.GrantRevision)
}

func (g *Gate) evaluateEnvelope(grant ledger.LocalTrustProfile, offer protocol.JobOfferPayload) (string, string) {
	now := time.Now().UTC()
	if grant.ExpiresAt != nil && !now.Before(*grant.ExpiresAt) {
		return protocol.ReasonGrantExpired, "本地信任范围已过期，请在电脑端续期或仅本次放行"
	}
	switch offer.Command {
	case protocol.CmdProbeSystem, protocol.CmdMCPListTools, protocol.CmdMediaInspect:
		return "", ""
	case protocol.CmdJianyingCreateDraft:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if !cfg.Jianying.Enabled {
			return protocol.ReasonAdapterDisabled, "本机未开启「剪映草稿引擎」适配器，请在桌面客户端「垂类能力」页一键启用"
		}
		return "", ""
	case protocol.CmdRAGSearch, protocol.CmdRAGIngest:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if !cfg.RAG.Enabled {
			return protocol.ReasonAdapterDisabled, "本机未开启「本地 RAG 知识库」适配器，请在桌面客户端「垂类能力」页一键启用"
		}
		return "", ""
	case protocol.CmdComfyUIRun:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if !cfg.ComfyUI.Enabled {
			return protocol.ReasonAdapterDisabled, "本机未开启「ComfyUI 算力桥接」适配器，请在桌面客户端「垂类能力」页一键启用"
		}
		return "", ""
	case protocol.CmdShellExec:
		if grant.Shell.Mode != protocol.ShellModeWorkspaceConfirm {
			return protocol.ReasonShellDisabled, fmt.Sprintf("当前本机 Shell 模式为 %s，未开放自由命令执行", grant.Shell.Mode)
		}
		if offer.TimeoutSec > grant.Shell.MaxTimeoutSec && grant.Shell.MaxTimeoutSec > 0 {
			return protocol.ReasonTimeoutExceeded, fmt.Sprintf("请求超时 %d 秒超出本机上限 %d 秒", offer.TimeoutSec, grant.Shell.MaxTimeoutSec)
		}
		var args shell.ExecArgs
		if err := json.Unmarshal(offer.Arguments, &args); err != nil {
			return protocol.ReasonInvalidPayload, "Shell 参数无法解析"
		}
		if !hasShellWorkspace(grant, args.WorkspaceAlias) {
			return protocol.ReasonWorkspaceNotAuthorized, fmt.Sprintf("工作目录别名 %q 未在本机信任范围内授权 Shell 执行", args.WorkspaceAlias)
		}
		if args.Shell != "" && len(grant.Shell.AllowedShells) > 0 && !slices.Contains(grant.Shell.AllowedShells, args.Shell) {
			return protocol.ReasonShellNotAllowed, fmt.Sprintf("Shell 类型 %q 不在允许列表中", args.Shell)
		}
		return "", ""
	case protocol.CmdShellPreset:
		if grant.Shell.Mode == protocol.ShellModeOff {
			return protocol.ReasonShellDisabled, "当前本机 Shell 模式已关闭"
		}
		var args shell.PresetArgs
		if err := json.Unmarshal(offer.Arguments, &args); err != nil {
			return protocol.ReasonInvalidPayload, "预设参数无法解析"
		}
		for _, p := range grant.Shell.Presets {
			if p.ID == args.PresetID {
				return "", ""
			}
		}
		return protocol.ReasonPresetNotFound, fmt.Sprintf("未找到本机预设命令 %q", args.PresetID)
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		if err := json.Unmarshal(offer.Arguments, &args); err != nil {
			return protocol.ReasonInvalidPayload, "MCP 参数无法解析"
		}
		for _, srv := range grant.MCPServers {
			if srv.Alias != args.ServerAlias {
				continue
			}
			if args.Revision > 0 && srv.Revision != args.Revision {
				return protocol.ReasonMCPRevisionChanged, fmt.Sprintf("本地 MCP %s 版本已变更（本机 %d，请求 %d）", srv.Alias, srv.Revision, args.Revision)
			}
			if !slices.Contains(srv.AllowedTools, args.ToolName) {
				return protocol.ReasonToolNotWhitelisted, fmt.Sprintf("本地 MCP 工具 %s/%s 未加入本机信任白名单", args.ServerAlias, args.ToolName)
			}
			return "", ""
		}
		return protocol.ReasonToolNotWhitelisted, fmt.Sprintf("本地 MCP 服务 %q 未加入本机信任范围", args.ServerAlias)
	default:
		return protocol.ReasonCapabilityMismatch, "不支持的命令: " + offer.Command
	}
}

func hasShellWorkspace(grant ledger.LocalTrustProfile, alias string) bool {
	for _, r := range grant.WorkspaceRoots {
		if r.Alias == alias && r.AllowShellCwd && r.CanonicalPath != "" {
			return true
		}
	}
	return false
}

func (g *Gate) resolveWorkspacePath(grant ledger.LocalTrustProfile, alias string) (string, bool) {
	for _, r := range grant.WorkspaceRoots {
		if r.Alias == alias && r.CanonicalPath != "" {
			return filepath.Clean(r.CanonicalPath), true
		}
	}
	return "", false
}

func (g *Gate) queueElevation(offer protocol.JobOfferPayload, grant ledger.LocalTrustProfile, reason, detail string) error {
	exp := time.Now().UTC().Add(protocol.ElevationWaitTimeout)
	rec := ledger.AttemptRecord{
		AttemptID:          offer.AttemptID,
		JobID:              offer.JobID,
		Command:            offer.Command,
		CallHash:           offer.CallHash,
		GrantRevision:      grant.GrantRevision,
		ExecutionPhase:     protocol.PhaseAwaitingLocalElevation,
		TimeoutSec:         offer.TimeoutSec,
		ArgumentsJSON:      string(offer.Arguments),
		ElevationReason:    reason,
		ElevationDetail:    detail,
		ElevationExpiresAt: &exp,
	}
	if err := g.ledger.SaveAttempt(rec); err != nil {
		return err
	}
	item := ledger.ElevationItem{
		AttemptID:     offer.AttemptID,
		JobID:         offer.JobID,
		Command:       offer.Command,
		Reason:        reason,
		Detail:        detail,
		Summary:       summarizeOffer(offer),
		ArgumentsJSON: string(offer.Arguments),
		ExpiresAt:     exp,
	}
	g.mu.Lock()
	timer := time.AfterFunc(protocol.ElevationWaitTimeout, func() {
		_, _ = g.ResolveElevation(offer.AttemptID, "deny")
	})
	g.elevations[offer.AttemptID] = &pendingElevation{item: item, offer: offer, timer: timer}
	listener := g.onElevation
	items := make([]ledger.ElevationItem, 0, len(g.elevations))
	for _, e := range g.elevations {
		items = append(items, e.item)
	}
	g.mu.Unlock()
	if listener != nil {
		listener(items)
	}
	return g.emit(protocol.MsgJobElevationRequired, protocol.JobElevationRequiredPayload{
		JobID:         offer.JobID,
		AttemptID:     offer.AttemptID,
		Reason:        reason,
		Detail:        detail,
		GrantRevision: grant.GrantRevision,
		ExpiresInSec:  int(protocol.ElevationWaitTimeout.Seconds()),
	})
}

func summarizeOffer(offer protocol.JobOfferPayload) string {
	switch offer.Command {
	case protocol.CmdShellExec:
		var args shell.ExecArgs
		_ = json.Unmarshal(offer.Arguments, &args)
		return fmt.Sprintf("Shell [%s]: %s", args.WorkspaceAlias, args.Command)
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		_ = json.Unmarshal(offer.Arguments, &args)
		return fmt.Sprintf("MCP: %s / %s", args.ServerAlias, args.ToolName)
	default:
		return offer.Command
	}
}

// ResolveElevation handles local user clicks: "allow_once" | "allow_and_trust" | "deny".
func (g *Gate) ResolveElevation(attemptID, decision string) (bool, error) {
	g.mu.Lock()
	pending, ok := g.elevations[attemptID]
	if ok {
		delete(g.elevations, attemptID)
		pending.timer.Stop()
	}
	listener := g.onElevation
	items := make([]ledger.ElevationItem, 0, len(g.elevations))
	for _, e := range g.elevations {
		items = append(items, e.item)
	}
	g.mu.Unlock()
	if listener != nil {
		listener(items)
	}
	if !ok {
		return false, errors.New("未找到待确认的提权请求或已处理")
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	if decision == "deny" {
		g.Log("warn", "elevation", pending.offer.JobID, attemptID, pending.offer.Command, "你已在电脑端拒绝此次越界请求")
		rec, err := g.ledger.GetAttempt(attemptID)
		if err == nil {
			rec.ExecutionPhase = protocol.PhaseRejected
			_ = g.ledger.SaveAttempt(*rec)
		}
		_ = g.emit(protocol.MsgJobRejected, protocol.JobRejectedPayload{
			JobID:     pending.offer.JobID,
			AttemptID: attemptID,
			Reason:    protocol.ReasonDeniedByLocalPolicy,
			Detail:    "用户已在电脑端拒绝此次越界请求",
		})
		return true, nil
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return false, err
	}
	if decision == "allow_and_trust" {
		if err := g.expandGrantForOffer(&grant, pending.offer); err != nil {
			return false, err
		}
		grant.GrantRevision++
		if err := g.ledger.SaveGrant(grant); err != nil {
			return false, err
		}
		// Immediately notify cloud of the updated sanitized trust profile.
		snap := g.BuildSnapshot(context.Background())
		_ = g.emit(protocol.MsgCapabilitiesSnapshot, snap)
	}
	g.mu.Lock()
	g.overrides[attemptID] = pending.offer.CallHash
	g.mu.Unlock()
	g.Log("info", "elevation", pending.offer.JobID, attemptID, pending.offer.Command, "已确认放行，正在通知云端启动任务")
	return true, g.prepareAttempt(pending.offer, grant.GrantRevision)
}

func (g *Gate) expandGrantForOffer(grant *ledger.LocalTrustProfile, offer protocol.JobOfferPayload) error {
	switch offer.Command {
	case protocol.CmdShellExec:
		if grant.Shell.Mode == protocol.ShellModeOff {
			grant.Shell.Mode = protocol.ShellModeWorkspaceConfirm
		}
		if offer.TimeoutSec > grant.Shell.MaxTimeoutSec && offer.TimeoutSec <= 600 {
			grant.Shell.MaxTimeoutSec = offer.TimeoutSec
		}
		var args shell.ExecArgs
		if json.Unmarshal(offer.Arguments, &args) == nil && args.WorkspaceAlias != "" {
			for i := range grant.WorkspaceRoots {
				if grant.WorkspaceRoots[i].Alias == args.WorkspaceAlias {
					grant.WorkspaceRoots[i].AllowShellCwd = true
				}
			}
		}
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		if json.Unmarshal(offer.Arguments, &args) != nil {
			return errors.New("MCP 参数无效")
		}
		found := false
		for i := range grant.MCPServers {
			if grant.MCPServers[i].Alias == args.ServerAlias {
				if !slices.Contains(grant.MCPServers[i].AllowedTools, args.ToolName) {
					grant.MCPServers[i].AllowedTools = append(grant.MCPServers[i].AllowedTools, args.ToolName)
				}
				if args.Revision > 0 {
					grant.MCPServers[i].Revision = args.Revision
				}
				found = true
				break
			}
		}
		if !found {
			grant.MCPServers = append(grant.MCPServers, ledger.MCPServerGrant{
				ServerID:     "srv_" + args.ServerAlias,
				Alias:        args.ServerAlias,
				Revision:     max(args.Revision, 1),
				AllowedTools: []string{args.ToolName},
			})
		}
	}
	return nil
}

func (g *Gate) prepareAttempt(offer protocol.JobOfferPayload, grantRevision int64) error {
	nonce, err := protocol.GenerateOpaqueToken("np_", 16)
	if err != nil {
		return err
	}
	rec := ledger.AttemptRecord{
		AttemptID:      offer.AttemptID,
		JobID:          offer.JobID,
		Command:        offer.Command,
		CallHash:       offer.CallHash,
		GrantRevision:  grantRevision,
		PreparedNonce:  nonce,
		ExecutionPhase: protocol.PhasePrepared,
		TimeoutSec:     offer.TimeoutSec,
		ArgumentsJSON:  string(offer.Arguments),
	}
	if err := g.ledger.SaveAttempt(rec); err != nil {
		return err
	}
	// Record monotonic anchor before transmitting PREPARED so network delay never extends permit TTL.
	g.mu.Lock()
	g.preparedAt[offer.AttemptID] = time.Now()
	g.mu.Unlock()
	g.Log("info", "job", offer.JobID, offer.AttemptID, offer.Command, "本地校验通过，已就绪等待云端派发许可")
	return g.sendPrepared(offer, nonce, grantRevision)
}

func (g *Gate) sendPrepared(offer protocol.JobOfferPayload, nonce string, grantRevision int64) error {
	return g.emit(protocol.MsgJobPrepared, protocol.JobPreparedPayload{
		JobID:         offer.JobID,
		AttemptID:     offer.AttemptID,
		PreparedNonce: nonce,
		GrantRevision: grantRevision,
		BootID:        g.bootID,
		DaemonID:      g.daemonID,
	})
}

func (g *Gate) HandleStartPermit(env protocol.Envelope) error {
	var permit protocol.JobStartPermitPayload
	if err := json.Unmarshal(env.Payload, &permit); err != nil {
		return err
	}
	rec, err := g.ledger.GetAttempt(permit.AttemptID)
	if err != nil {
		return nil
	}
	if rec.ReceiptDigest != "" {
		// Already finished; replay immutable receipt instead of re-executing.
		var r protocol.JobReceiptPayload
		if json.Unmarshal([]byte(rec.ReceiptJSON), &r) == nil {
			return g.emit(protocol.MsgJobReceipt, r)
		}
		return nil
	}
	if rec.ExecutionPhase != protocol.PhasePrepared || rec.CancelRequested {
		return nil
	}
	if rec.PreparedNonce != permit.PreparedNonce || rec.CallHash != permit.CallHash {
		return g.rejectPermit(permit, protocol.ReasonCapabilityMismatch, "启动许可校验失败（nonce 或 callHash 不匹配）")
	}
	// Check monotonic window from when we created PREPARED (defends against wall-clock rollback).
	g.mu.Lock()
	prepTime, hasPrep := g.preparedAt[permit.AttemptID]
	delete(g.preparedAt, permit.AttemptID)
	overrideHash, hasOverride := g.overrides[permit.AttemptID]
	delete(g.overrides, permit.AttemptID)
	g.mu.Unlock()
	if !hasPrep || time.Since(prepTime) > protocol.MaxStartPermitWindow+5*time.Second {
		return g.rejectPermit(permit, protocol.ReasonGrantExpired, "启动许可单调时钟窗口已过期，请重新发起")
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return err
	}
	if grant.GrantRevision != permit.GrantRevision && !(hasOverride && overrideHash == permit.CallHash) {
		return g.rejectPermit(permit, protocol.ReasonGrantRevisionMismatch, "本机信任范围已更新，旧启动许可已作废")
	}
	// Persist STARTING strictly BEFORE launching any external process or MCP tool call.
	committed, err := g.ledger.CommitStarting(permit.AttemptID, permit.PermitID)
	if err != nil || !committed {
		return err
	}
	startedAt := time.Now().UTC()
	g.mu.Lock()
	g.progress[permit.AttemptID] = LiveProgress{StartedAt: startedAt, Message: "正在执行"}
	g.mu.Unlock()
	g.Log("info", "job", permit.JobID, permit.AttemptID, rec.Command, "开始执行任务")
	_ = g.emit(protocol.MsgJobStarted, protocol.JobStartedPayload{
		JobID:     permit.JobID,
		AttemptID: permit.AttemptID,
		PermitID:  permit.PermitID,
		StartedAt: startedAt,
	})
	// Execution context is deliberately detached from WSS context so transient drops don't kill bounded local work.
	runCtx, cancel := context.WithCancel(context.Background())
	g.mu.Lock()
	g.running[permit.AttemptID] = cancel
	g.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			g.mu.Lock()
			delete(g.running, permit.AttemptID)
			g.mu.Unlock()
		}()
		g.executeCommittedAttempt(runCtx, *rec, grant, permit)
	}()
	return nil
}

func (g *Gate) rejectPermit(permit protocol.JobStartPermitPayload, reason, detail string) error {
	if rec, err := g.ledger.GetAttempt(permit.AttemptID); err == nil {
		rec.ExecutionPhase = protocol.PhaseRejected
		_ = g.ledger.SaveAttempt(*rec)
	}
	return g.emit(protocol.MsgJobRejected, protocol.JobRejectedPayload{
		JobID:     permit.JobID,
		AttemptID: permit.AttemptID,
		Reason:    reason,
		Detail:    detail,
	})
}

func (g *Gate) HandleCancel(env protocol.Envelope) error {
	var cancelReq protocol.JobCancelPayload
	if err := json.Unmarshal(env.Payload, &cancelReq); err != nil {
		return err
	}
	g.mu.Lock()
	if pending, ok := g.elevations[cancelReq.AttemptID]; ok {
		delete(g.elevations, cancelReq.AttemptID)
		pending.timer.Stop()
	}
	cancelFn := g.running[cancelReq.AttemptID]
	g.mu.Unlock()

	if rec, err := g.ledger.GetAttempt(cancelReq.AttemptID); err == nil {
		rec.CancelRequested = true
		if rec.ExecutionPhase == protocol.PhasePrepared || rec.ExecutionPhase == protocol.PhaseAwaitingLocalElevation {
			rec.ExecutionPhase = protocol.PhaseCancelled
		}
		_ = g.ledger.SaveAttempt(*rec)
	}
	if cancelFn != nil {
		cancelFn()
	}
	return nil
}

func (g *Gate) executeCommittedAttempt(ctx context.Context, rec ledger.AttemptRecord, grant ledger.LocalTrustProfile, permit protocol.JobStartPermitPayload) {
	timeout := time.Duration(max(permit.TimeoutSec, 1)) * time.Second
	receipt := protocol.JobReceiptPayload{
		JobID:         rec.JobID,
		AttemptID:     rec.AttemptID,
		CallHash:      rec.CallHash,
		Outcome:       protocol.PhaseFailed,
		EffectState:   protocol.EffectPossible,
		CancelStatus:  protocol.CancelNotRequested,
		UntrustedData: true,
	}
	onProgress := func(tail string, trunc bool) {
		g.mu.Lock()
		p := g.progress[rec.AttemptID]
		p.OutputTail = tail
		p.Truncated = trunc
		g.progress[rec.AttemptID] = p
		g.mu.Unlock()
		_ = g.emit(protocol.MsgJobProgress, protocol.JobProgressPayload{
			JobID:      rec.JobID,
			AttemptID:  rec.AttemptID,
			OutputTail: tail,
			Truncated:  trunc,
		})
	}
	switch rec.Command {
	case protocol.CmdProbeSystem:
		p := probe.DetectWithHome(ctx, g.homeDir, g.keystore)
		raw, _ := json.Marshal(p)
		receipt.Outcome = protocol.PhaseSucceeded
		receipt.EffectState = protocol.EffectNoneProven
		receipt.ResultJSON = raw
	case protocol.CmdJianyingCreateDraft:
		g.executeJianyingDraft(ctx, rec, &receipt)
	case protocol.CmdRAGSearch:
		g.executeRAGSearch(ctx, rec, &receipt)
	case protocol.CmdRAGIngest:
		g.executeRAGIngest(rec, &receipt)
	case protocol.CmdComfyUIRun:
		g.executeComfyUI(ctx, rec, &receipt)
	case protocol.CmdMediaInspect:
		g.executeMediaInspect(ctx, rec, &receipt)
	case protocol.CmdMCPListTools:
		wl := make(map[string]map[string]bool)
		for _, srv := range grant.MCPServers {
			set := make(map[string]bool)
			for _, t := range srv.AllowedTools {
				set[t] = true
			}
			wl[srv.Alias] = set
		}
		servers := mcphost.DiscoverAll(ctx, g.homeDir, wl)
		raw, _ := json.Marshal(map[string]any{"servers": servers})
		receipt.Outcome = protocol.PhaseSucceeded
		receipt.EffectState = protocol.EffectNoneProven
		receipt.ResultJSON = raw
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
			receipt.ErrorReason = protocol.ReasonInvalidPayload
			receipt.ErrorMessage = err.Error()
		} else {
			res, err := mcphost.CallTool(ctx, g.homeDir, args, timeout)
			if err != nil {
				if ctx.Err() != nil {
					receipt.Outcome = protocol.PhaseCancelled
					receipt.CancelStatus = protocol.CancelConfirmed
				}
				receipt.ErrorMessage = err.Error()
			} else {
				receipt.Outcome = protocol.PhaseSucceeded
				receipt.EffectState = protocol.EffectConfirmed
				receipt.ResultJSON = res
			}
		}
	case protocol.CmdShellExec:
		var args shell.ExecArgs
		if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
			receipt.ErrorReason = protocol.ReasonInvalidPayload
			receipt.ErrorMessage = err.Error()
		} else {
			cwd, ok := g.resolveWorkspacePath(grant, args.WorkspaceAlias)
			if !ok {
				cwd = g.homeDir
			}
			res, err := shell.RunExec(ctx, grant.Shell, cwd, args.Shell, args.Command, timeout, onProgress)
			receipt.ExitCode = &res.ExitCode
			receipt.OutputTail = res.OutputTail
			receipt.Truncated = res.Truncated
			if err != nil {
				if ctx.Err() != nil {
					receipt.Outcome = protocol.PhaseCancelled
					receipt.CancelStatus = protocol.CancelConfirmed
				} else {
					receipt.ErrorMessage = err.Error()
				}
			} else {
				receipt.Outcome = protocol.PhaseSucceeded
				receipt.EffectState = protocol.EffectConfirmed
			}
		}
	case protocol.CmdShellPreset:
		var args shell.PresetArgs
		if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
			receipt.ErrorReason = protocol.ReasonInvalidPayload
			receipt.ErrorMessage = err.Error()
		} else {
			var preset *ledger.ShellPreset
			for i := range grant.Shell.Presets {
				if grant.Shell.Presets[i].ID == args.PresetID {
					preset = &grant.Shell.Presets[i]
					break
				}
			}
			if preset == nil {
				receipt.ErrorReason = protocol.ReasonPresetNotFound
				receipt.ErrorMessage = "未找到预设命令"
			} else {
				cwd := g.homeDir
				if preset.CwdAlias != "" {
					if resolved, ok := g.resolveWorkspacePath(grant, preset.CwdAlias); ok {
						cwd = resolved
					}
				}
				res, err := shell.RunPreset(ctx, grant.Shell, *preset, cwd, args.Args, timeout, onProgress)
				receipt.ExitCode = &res.ExitCode
				receipt.OutputTail = res.OutputTail
				receipt.Truncated = res.Truncated
				if err != nil {
					if ctx.Err() != nil {
						receipt.Outcome = protocol.PhaseCancelled
						receipt.CancelStatus = protocol.CancelConfirmed
					} else {
						receipt.ErrorMessage = err.Error()
					}
				} else {
					receipt.Outcome = protocol.PhaseSucceeded
					receipt.EffectState = protocol.EffectConfirmed
				}
			}
		}
	default:
		receipt.ErrorReason = protocol.ReasonCapabilityMismatch
		receipt.ErrorMessage = "未知命令"
	}
	if fresh, err := g.ledger.GetAttempt(rec.AttemptID); err == nil && fresh.CancelRequested && receipt.Outcome == protocol.PhaseSucceeded {
		receipt.CancelStatus = protocol.CancelTooLate
	}
	receipt.FinishedAt = time.Now().UTC()
	receipt.ReceiptDigest = protocol.ComputeReceiptDigest(receipt)
	if err := g.ledger.QueueReceipt(receipt); err != nil {
		return
	}
	g.mu.Lock()
	delete(g.progress, rec.AttemptID)
	g.mu.Unlock()
	switch receipt.Outcome {
	case protocol.PhaseSucceeded:
		g.Log("info", "job", rec.JobID, rec.AttemptID, rec.Command, "任务执行成功，正在回传结果至云端")
	case protocol.PhaseCancelled:
		g.Log("warn", "job", rec.JobID, rec.AttemptID, rec.Command, "任务已停止并取消")
	default:
		msg := receipt.ErrorMessage
		if msg == "" {
			msg = receipt.ErrorReason
		}
		if msg == "" {
			msg = "未知原因"
		}
		g.Log("error", "job", rec.JobID, rec.AttemptID, rec.Command, "任务执行失败："+msg)
	}
	_ = g.emit(protocol.MsgJobReceipt, receipt)
}

func (g *Gate) popTransfers(attemptID string) transferRefs {
	g.mu.Lock()
	defer g.mu.Unlock()
	tr := g.transfers[attemptID]
	delete(g.transfers, attemptID)
	return tr
}

func (g *Gate) emitProgressPct(jobID, attemptID string, pct int, msg string) {
	g.mu.Lock()
	p := g.progress[attemptID]
	p.Pct = pct
	p.Message = msg
	g.progress[attemptID] = p
	g.mu.Unlock()
	g.Log("info", "job", jobID, attemptID, "", fmt.Sprintf("进度 %d%%：%s", pct, msg))
	_ = g.emit(protocol.MsgJobProgress, protocol.JobProgressPayload{
		JobID:       jobID,
		AttemptID:   attemptID,
		ProgressPct: pct,
		Message:     msg,
	})
}

func (g *Gate) downloadInputArtifacts(ctx context.Context, inputs []protocol.ArtifactRef) (map[string]string, error) {
	files := make(map[string]string, len(inputs))
	for _, ref := range inputs {
		localPath, err := artifacts.DownloadToCache(ctx, g.homeDir, ref)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(ref.Filename)] = localPath
		files[ref.ArtifactID] = localPath
	}
	return files, nil
}

func (g *Gate) executeJianyingDraft(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	draftsDir := cfg.Jianying.DraftsDir
	if draftsDir == "" {
		draftsDir, _ = adapters.DetectJianyingDraftsDir()
	}
	if draftsDir == "" {
		draftsDir = filepath.Join(g.homeDir, "jianying-drafts")
	}
	var args jianying.DraftArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	tr := g.popTransfers(rec.AttemptID)
	g.emitProgressPct(rec.JobID, rec.AttemptID, 20, "正在拉取跨设备媒体素材…")
	mediaFiles, err := g.downloadInputArtifacts(ctx, tr.inputs)
	if err != nil {
		receipt.ErrorReason = protocol.ReasonArtifactError
		receipt.ErrorMessage = err.Error()
		return
	}
	zipOut := ""
	if len(tr.uploads) > 0 {
		zipOut = filepath.Join(g.homeDir, "artifact-cache", rec.AttemptID+".zip")
		defer func() { _ = os.Remove(zipOut) }()
	}
	g.emitProgressPct(rec.JobID, rec.AttemptID, 60, "正在生成剪映短剧草稿工程…")
	res, err := jianying.BuildDraft(draftsDir, args, mediaFiles, zipOut)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	if len(tr.uploads) > 0 && zipOut != "" {
		g.emitProgressPct(rec.JobID, rec.AttemptID, 85, "正在回传剪映草稿压缩包…")
		uploaded, uerr := artifacts.UploadFile(ctx, tr.uploads[0], zipOut, "application/zip")
		if uerr != nil {
			receipt.ErrorReason = protocol.ReasonArtifactError
			receipt.ErrorMessage = uerr.Error()
			return
		}
		receipt.Artifacts = append(receipt.Artifacts, uploaded)
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeRAGSearch(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args rag.SearchArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	g.emitProgressPct(rec.JobID, rec.AttemptID, 40, "正在检索本机短剧知识库…")
	res, err := rag.Search(ctx, cfg.RAG, args)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectNoneProven
}

func (g *Gate) executeRAGIngest(rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args rag.IngestArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	res, err := rag.Ingest(cfg.RAG, args)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeComfyUI(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args comfyui.RunArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	tr := g.popTransfers(rec.AttemptID)
	dlDir := filepath.Join(g.homeDir, "artifact-cache", rec.AttemptID+"-comfy")
	defer func() { _ = os.RemoveAll(dlDir) }()
	res, err := comfyui.RunWorkflow(ctx, cfg.ComfyUI.BaseURL, args, dlDir, func(pct int, msg string) {
		g.emitProgressPct(rec.JobID, rec.AttemptID, pct, msg)
	})
	if err != nil {
		if ctx.Err() != nil {
			receipt.Outcome = protocol.PhaseCancelled
			receipt.CancelStatus = protocol.CancelConfirmed
		}
		receipt.ErrorMessage = err.Error()
		return
	}
	if len(tr.uploads) > 0 && res.LocalPath != "" {
		uploaded, uerr := artifacts.UploadFile(ctx, tr.uploads[0], res.LocalPath, "")
		if uerr != nil {
			receipt.ErrorReason = protocol.ReasonArtifactError
			receipt.ErrorMessage = uerr.Error()
			return
		}
		receipt.Artifacts = append(receipt.Artifacts, uploaded)
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeMediaInspect(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	tr := g.popTransfers(rec.AttemptID)
	mediaFiles, err := g.downloadInputArtifacts(ctx, tr.inputs)
	if err != nil {
		receipt.ErrorReason = protocol.ReasonArtifactError
		receipt.ErrorMessage = err.Error()
		return
	}
	var targetPath, displayName string
	for _, ref := range tr.inputs {
		targetPath = mediaFiles[ref.ArtifactID]
		displayName = ref.Filename
		break
	}
	if targetPath == "" {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = "请通过 inputArtifactIds 指定要质检的媒体产物"
		return
	}
	rep, err := mediaqa.InspectFile(ctx, targetPath, displayName)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(rep)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectNoneProven
}

func (g *Gate) CancelLocal(attemptID string) {
	g.mu.Lock()
	cancelFn := g.running[attemptID]
	g.mu.Unlock()
	if cancelFn != nil {
		g.Log("warn", "job", "", attemptID, "", "已在本机触发紧急停止")
		cancelFn()
	}
}
