package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type BridgeDeviceView struct {
	ID                 string                     `json:"id"`
	Name               string                     `json:"name"`
	Roles              []string                   `json:"roles,omitempty"`
	Tags               []string                   `json:"tags,omitempty"`
	Description        string                     `json:"description,omitempty"`
	MaxConcurrency     int                        `json:"maxConcurrency"`
	Platform           string                     `json:"platform"`
	Arch               string                     `json:"arch"`
	ClientVersion      string                     `json:"clientVersion"`
	ProtocolVersion    string                     `json:"protocolVersion"`
	KeyThumbprint      string                     `json:"keyThumbprint"`
	Status             string                     `json:"status"`
	ConnectionState    string                     `json:"connectionState"`
	Paused             bool                       `json:"paused"`
	CapabilityRevision int64                      `json:"capabilityRevision"`
	GrantRevision      int64                      `json:"grantRevision"`
	LastSeenAt         *time.Time                 `json:"lastSeenAt,omitempty"`
	RevokedAt          *time.Time                 `json:"revokedAt,omitempty"`
	RevokeReason       string                     `json:"revokeReason,omitempty"`
	Capabilities       *bridge.CapabilitySnapshot `json:"capabilities,omitempty"`
	CreatedAt          time.Time                  `json:"createdAt"`
	UpdatedAt          time.Time                  `json:"updatedAt"`
}

type BridgeDeviceUpdateRequest struct {
	Name           *string   `json:"name,omitempty"`
	Paused         *bool     `json:"paused,omitempty"`
	Roles          *[]string `json:"roles,omitempty"`
	Tags           *[]string `json:"tags,omitempty"`
	Description    *string   `json:"description,omitempty"`
	MaxConcurrency *int      `json:"maxConcurrency,omitempty"`
}

type BridgeJobCreateRequest struct {
	OperationID      string          `json:"operationId"`
	DeviceID         string          `json:"deviceId"`
	ProjectID        string          `json:"projectId,omitempty"`
	CanvasID         string          `json:"canvasId,omitempty"`
	AgentRunID       string          `json:"agentRunId,omitempty"`
	Command          string          `json:"command"`
	TimeoutSec       int             `json:"timeoutSec,omitempty"`
	Summary          string          `json:"summary,omitempty"`
	Arguments        json.RawMessage `json:"arguments"`
	InputArtifactIDs []string        `json:"inputArtifactIds,omitempty"`
	OutputFilename   string          `json:"outputFilename,omitempty"`
	PublicOrigin     string          `json:"-"`
}

type BridgeJobView struct {
	model.BridgeJob
	DeviceName      string               `json:"deviceName,omitempty"`
	Arguments       json.RawMessage      `json:"arguments,omitempty"`
	Result          json.RawMessage      `json:"result,omitempty"`
	InputArtifacts  []bridge.ArtifactRef `json:"inputArtifacts,omitempty"`
	OutputArtifacts []bridge.ArtifactRef `json:"outputArtifacts,omitempty"`
}

type BridgeReconcileRequest struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

func (s *Service) ListBridgeDevices(userID string) ([]BridgeDeviceView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	rows, err := s.repo.BridgeDevicesForUser(userID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]BridgeDeviceView, 0, len(rows))
	for i := range rows {
		out = append(out, s.buildBridgeDeviceView(&rows[i], now))
	}
	return out, nil
}

func (s *Service) GetBridgeDevice(userID, deviceID string) (*BridgeDeviceView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	dev, err := s.repo.BridgeDeviceForUser(userID, deviceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	view := s.buildBridgeDeviceView(dev, time.Now().UTC())
	return &view, nil
}

func (s *Service) buildBridgeDeviceView(dev *model.BridgeDevice, now time.Time) BridgeDeviceView {
	var roles, tags []string
	if dev.RolesJSON != "" {
		_ = json.Unmarshal([]byte(dev.RolesJSON), &roles)
	}
	if dev.TagsJSON != "" {
		_ = json.Unmarshal([]byte(dev.TagsJSON), &tags)
	}
	maxConc := dev.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 2
	}
	view := BridgeDeviceView{
		ID:                 dev.ID,
		Name:               dev.Name,
		Roles:              roles,
		Tags:               tags,
		Description:        dev.Description,
		MaxConcurrency:     maxConc,
		Platform:           dev.Platform,
		Arch:               dev.Arch,
		ClientVersion:      dev.ClientVersion,
		ProtocolVersion:    dev.ProtocolVersion,
		KeyThumbprint:      dev.KeyThumbprint,
		Status:             dev.Status,
		ConnectionState:    bridge.DeriveConnectionState(dev.Status, dev.LastSeenAt, s.bridgeHub().IsConnected(dev.ID), now),
		Paused:             dev.Paused,
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
		LastSeenAt:         dev.LastSeenAt,
		RevokedAt:          dev.RevokedAt,
		RevokeReason:       dev.RevokeReason,
		CreatedAt:          dev.CreatedAt,
		UpdatedAt:          dev.UpdatedAt,
	}
	if snap, err := s.repo.LatestBridgeCapabilitySnapshot(dev.UserID, dev.ID); err == nil {
		var parsed bridge.CapabilitySnapshot
		if json.Unmarshal([]byte(snap.SnapshotJSON), &parsed) == nil {
			view.Capabilities = &parsed
		}
	}
	return view
}

func (s *Service) UpdateBridgeDevice(userID, deviceID string, name *string, paused *bool) (*BridgeDeviceView, error) {
	return s.UpdateBridgeDeviceProfile(userID, deviceID, BridgeDeviceUpdateRequest{Name: name, Paused: paused})
}

func (s *Service) UpdateBridgeDeviceProfile(userID, deviceID string, req BridgeDeviceUpdateRequest) (*BridgeDeviceView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	dev, err := s.repo.BridgeDeviceForUser(userID, deviceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("设备不存在")
	}
	if err != nil {
		return nil, err
	}
	if dev.Status != bridge.DeviceStatusActive {
		return nil, kernel.NewAppError(409, "已撤销设备不能修改")
	}
	fields := map[string]any{"updated_at": time.Now().UTC()}
	if req.Name != nil {
		trimmed := sanitizeBridgeText(*req.Name, 120, "")
		if trimmed == "" {
			return nil, kernel.BadAuthRequest("设备名称不能为空")
		}
		fields["name"] = trimmed
	}
	if req.Paused != nil {
		fields["paused"] = *req.Paused
	}
	if req.Roles != nil {
		raw, _ := json.Marshal(bridge.NormalizeDeviceRoles(*req.Roles))
		fields["roles_json"] = string(raw)
	}
	if req.Tags != nil {
		raw, _ := json.Marshal(bridge.NormalizeDeviceTags(*req.Tags))
		fields["tags_json"] = string(raw)
	}
	if req.Description != nil {
		fields["description"] = sanitizeBridgeText(*req.Description, 240, "")
	}
	if req.MaxConcurrency != nil {
		mc := *req.MaxConcurrency
		if mc < 1 {
			mc = 1
		}
		if mc > 16 {
			mc = 16
		}
		fields["max_concurrency"] = mc
	}
	if err := s.repo.UpdateBridgeDeviceFields(dev.ID, fields); err != nil {
		return nil, err
	}
	if req.MaxConcurrency != nil || (req.Paused != nil && !*req.Paused) {
		s.drainBridgeQueuedJobsForDevice(dev.ID)
	}
	return s.GetBridgeDevice(userID, dev.ID)
}

func (s *Service) RevokeBridgeDevice(userID, deviceID string) error {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return err
	}
	dev, err := s.repo.BridgeDeviceForUser(userID, deviceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kernel.NotFound("设备不存在")
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.repo.UpdateBridgeDeviceFields(dev.ID, map[string]any{
		"status":             bridge.DeviceStatusRevoked,
		"revoked_at":         now,
		"revoke_reason":      "user_revoked",
		"access_token_hash":  "",
		"refresh_token_hash": "",
		"connection_epoch":   dev.ConnectionEpoch + 1,
		"updated_at":         now,
	}); err != nil {
		return err
	}
	s.bridgeHub().Disconnect(dev.ID, "user_revoked")
	return nil
}

func (s *Service) CreateBridgeJob(userID string, req BridgeJobCreateRequest) (*BridgeJobView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	cmd := strings.TrimSpace(req.Command)
	if !bridge.IsAllowedCommand(cmd) {
		return nil, kernel.BadAuthRequest("不支持的本地执行命令类型")
	}
	args := req.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if !json.Valid(args) || len(args) > bridge.MaxJobPayloadBytes {
		return nil, kernel.BadAuthRequest("任务参数必须为合法 JSON 且不超过 48KB")
	}
	opID := strings.TrimSpace(req.OperationID)
	if opID == "" {
		opID = "op_" + newID()
	}
	if existing, err := s.repo.BridgeJobByOperation(userID, opID); err == nil {
		return s.buildBridgeJobView(existing), nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	dev, err := s.repo.BridgeDeviceForUser(userID, strings.TrimSpace(req.DeviceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("目标设备不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	if dev.Status != bridge.DeviceStatusActive {
		return nil, kernel.Forbidden("目标设备已撤销")
	}
	if dev.Paused {
		err := kernel.NewAppError(409, "目标设备已暂停接单")
		err.Reason = bridge.ReasonDevicePaused
		return nil, err
	}
	if !s.bridgeHub().IsConnected(dev.ID) {
		err := kernel.NewAppError(409, "目标设备当前离线，请确认客户端已启动并在线")
		err.Reason = bridge.ReasonDeviceOffline
		return nil, err
	}
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		timeout = 600
	}
	summary := sanitizeBridgeText(req.Summary, 240, summarizeBridgeCommand(cmd, args))
	callHash := bridge.ComputeCallHash(cmd, dev.CapabilityRevision, dev.GrantRevision, args)
	now := time.Now().UTC()
	jobID := "brj_" + newID()
	attemptID := "bra_" + newID()

	var inputRefs []bridge.ArtifactRef
	for _, artID := range req.InputArtifactIDs {
		if strings.TrimSpace(artID) == "" {
			continue
		}
		ref, err := s.BuildBridgeArtifactDownloadRef(userID, artID, dev.ID, req.PublicOrigin)
		if err != nil {
			return nil, err
		}
		inputRefs = append(inputRefs, ref)
	}
	var uploadTargets []bridge.ArtifactRef
	if outName := strings.TrimSpace(req.OutputFilename); outName != "" && strings.TrimSpace(req.PublicOrigin) != "" {
		_, upRef, err := s.CreateBridgeArtifactUploadIntent(userID, dev.ID, jobID, outName, "", req.PublicOrigin)
		if err != nil {
			return nil, err
		}
		uploadTargets = append(uploadTargets, upRef)
	}
	inArtJSON := ""
	if len(inputRefs) > 0 {
		if raw, err := json.Marshal(inputRefs); err == nil {
			inArtJSON = string(raw)
		}
	}

	offerPayload, err := json.Marshal(bridge.JobOfferPayload{
		JobID:              jobID,
		AttemptID:          attemptID,
		OperationID:        opID,
		AttemptGeneration:  1,
		Command:            cmd,
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
		CallHash:           callHash,
		TimeoutSec:         timeout,
		RecoveryClass:      bridge.CommandRecoveryClass(cmd),
		Arguments:          args,
		InputArtifacts:     inputRefs,
		UploadTargets:      uploadTargets,
	})
	if err != nil {
		return nil, err
	}
	maxConc := dev.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 2
	}
	activeCount, _ := s.repo.CountActiveBridgeJobsForDevice(dev.ID)
	phase := bridge.PhaseOffered
	var outbox *model.BridgeControlOutbox
	eventType := "job_offered"
	if activeCount >= int64(maxConc) {
		phase = bridge.PhaseQueued
		eventType = "job_queued"
	} else {
		outbox = &model.BridgeControlOutbox{
			ID:          newID(),
			DeviceID:    dev.ID,
			JobID:       jobID,
			AttemptID:   attemptID,
			MessageType: bridge.MsgJobOffer,
			PayloadJSON: string(offerPayload),
			CreatedAt:   now,
		}
	}
	job := &model.BridgeJob{
		ID:                 jobID,
		UserID:             userID,
		OperationID:        opID,
		DeviceID:           dev.ID,
		ProjectID:          strings.TrimSpace(req.ProjectID),
		CanvasID:           strings.TrimSpace(req.CanvasID),
		AgentRunID:         strings.TrimSpace(req.AgentRunID),
		Command:            cmd,
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
		RecoveryClass:      bridge.CommandRecoveryClass(cmd),
		PayloadJSON:        string(args),
		InputArtifactsJSON: inArtJSON,
		Summary:            summary,
		CallHash:           callHash,
		TimeoutSec:         timeout,
		ExecutionPhase:     phase,
		ReconcileState:     bridge.ReconcileObserved,
		CancelIntent:       bridge.CancelNotRequested,
		EffectState:        bridge.EffectNoneProven,
		ActiveAttemptID:    attemptID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	attempt := &model.BridgeJobAttempt{
		ID:                 attemptID,
		JobID:              jobID,
		UserID:             userID,
		DeviceID:           dev.ID,
		AttemptGeneration:  1,
		ConnectionEpoch:    s.bridgeHub().ConnectedEpoch(dev.ID),
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
		CallHash:           callHash,
		ExecutionPhase:     phase,
		ReconcileState:     bridge.ReconcileObserved,
		CancelIntent:       bridge.CancelNotRequested,
		EffectState:        bridge.EffectNoneProven,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.repo.CreateBridgeJobWithOutbox(job, attempt, outbox, eventType, map[string]any{
		"deviceId": dev.ID,
		"command":  cmd,
		"summary":  summary,
		"queued":   phase == bridge.PhaseQueued,
	}); err != nil {
		return nil, err
	}
	if outbox != nil {
		s.bridgeHub().NotifyOutbox(context.Background(), dev.ID)
	}
	view := s.buildBridgeJobView(job)
	view.DeviceName = dev.Name
	return view, nil
}

func (s *Service) drainBridgeQueuedJobsForDevice(deviceID string) {
	if !s.bridgeHub().IsConnected(deviceID) {
		return
	}
	dev, err := s.repo.BridgeDeviceByID(deviceID)
	if err != nil || dev.Status != bridge.DeviceStatusActive || dev.Paused {
		return
	}
	maxConc := dev.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 2
	}
	activeCount, err := s.repo.CountActiveBridgeJobsForDevice(deviceID)
	if err != nil || activeCount >= int64(maxConc) {
		return
	}
	slots := int(int64(maxConc) - activeCount)
	queued, err := s.repo.QueuedBridgeJobsForDevice(deviceID, slots)
	if err != nil || len(queued) == 0 {
		return
	}
	now := time.Now().UTC()
	dispatched := false
	for _, job := range queued {
		var inputRefs []bridge.ArtifactRef
		if job.InputArtifactsJSON != "" {
			_ = json.Unmarshal([]byte(job.InputArtifactsJSON), &inputRefs)
		}
		offerPayload, _ := json.Marshal(bridge.JobOfferPayload{
			JobID:              job.ID,
			AttemptID:          job.ActiveAttemptID,
			OperationID:        job.OperationID,
			AttemptGeneration:  1,
			Command:            job.Command,
			CapabilityRevision: job.CapabilityRevision,
			GrantRevision:      job.GrantRevision,
			CallHash:           job.CallHash,
			TimeoutSec:         job.TimeoutSec,
			RecoveryClass:      job.RecoveryClass,
			Arguments:          json.RawMessage(job.PayloadJSON),
			InputArtifacts:     inputRefs,
		})
		err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
			res := tx.Model(&model.BridgeJob{}).
				Where("id = ? AND execution_phase = ?", job.ID, bridge.PhaseQueued).
				Updates(map[string]any{"execution_phase": bridge.PhaseOffered, "updated_at": now})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			if err := tx.Model(&model.BridgeJobAttempt{}).
				Where("id = ?", job.ActiveAttemptID).
				Updates(map[string]any{"execution_phase": bridge.PhaseOffered, "updated_at": now}).Error; err != nil {
				return err
			}
			if err := tx.Create(&model.BridgeControlOutbox{
				ID:          newID(),
				DeviceID:    deviceID,
				JobID:       job.ID,
				AttemptID:   job.ActiveAttemptID,
				MessageType: bridge.MsgJobOffer,
				PayloadJSON: string(offerPayload),
				CreatedAt:   now,
			}).Error; err != nil {
				return err
			}
			return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, job.ActiveAttemptID, "job_dequeued_offered", map[string]any{"deviceId": deviceID}, now)
		})
		if err == nil {
			dispatched = true
		}
	}
	if dispatched {
		s.bridgeHub().NotifyOutbox(context.Background(), deviceID)
	}
}

func (s *Service) WaitBridgeJob(ctx context.Context, userID, jobID string, waitSec int) (*BridgeJobView, error) {
	if waitSec <= 0 {
		return s.GetBridgeJob(userID, jobID)
	}
	if waitSec > 45 {
		waitSec = 45
	}
	deadline := time.Now().Add(time.Duration(waitSec) * time.Second)
	for {
		view, err := s.GetBridgeJob(userID, jobID)
		if err != nil {
			return nil, err
		}
		if bridge.IsTerminalPhase(view.ExecutionPhase) || view.ExecutionPhase == bridge.PhaseAwaitingLocalElevation || time.Now().After(deadline) {
			return view, nil
		}
		select {
		case <-ctx.Done():
			return view, nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func summarizeBridgeCommand(cmd string, args json.RawMessage) string {
	switch cmd {
	case bridge.CmdProbeSystem:
		return "探测本机环境与已安装工具"
	case bridge.CmdMCPListTools:
		return "读取本地 MCP 工具列表"
	case bridge.CmdMCPCallTool:
		var m struct {
			ServerAlias string `json:"serverAlias"`
			ToolName    string `json:"toolName"`
		}
		_ = json.Unmarshal(args, &m)
		if m.ToolName != "" {
			return fmt.Sprintf("MCP: %s / %s", m.ServerAlias, m.ToolName)
		}
		return "调用本地 MCP 工具"
	case bridge.CmdShellExec:
		var m struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(args, &m)
		return sanitizeBridgeText("Shell: "+m.Command, 160, "执行受控 Shell 命令")
	case bridge.CmdShellPreset:
		var m struct {
			PresetID string `json:"presetId"`
		}
		_ = json.Unmarshal(args, &m)
		return sanitizeBridgeText("预设命令: "+m.PresetID, 160, "执行本机预设命令")
	case bridge.CmdJianyingCreateDraft:
		var m struct {
			DraftName string `json:"draftName"`
		}
		_ = json.Unmarshal(args, &m)
		return sanitizeBridgeText("剪映草稿: "+m.DraftName, 160, "生成剪映短剧草稿工程")
	case bridge.CmdRAGSearch:
		var m struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(args, &m)
		return sanitizeBridgeText("RAG 检索: "+m.Query, 160, "检索本地知识库")
	case bridge.CmdRAGIngest:
		var m struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(args, &m)
		return sanitizeBridgeText("RAG 入库: "+m.Title, 160, "写入本地知识库")
	case bridge.CmdComfyUIRun:
		return "运行本地 ComfyUI 工作流"
	case bridge.CmdMediaInspect:
		return "媒体文件质检分析 (ffprobe)"
	default:
		return cmd
	}
}

func (s *Service) ListBridgeJobs(userID, deviceID string, limit int) ([]BridgeJobView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	rows, err := s.repo.BridgeJobsForUser(userID, deviceID, limit)
	if err != nil {
		return nil, err
	}
	devs, _ := s.repo.BridgeDevicesForUser(userID)
	names := make(map[string]string, len(devs))
	for _, d := range devs {
		names[d.ID] = d.Name
	}
	out := make([]BridgeJobView, 0, len(rows))
	for i := range rows {
		view := s.buildBridgeJobView(&rows[i])
		view.DeviceName = names[rows[i].DeviceID]
		out = append(out, *view)
	}
	return out, nil
}

func (s *Service) GetBridgeJob(userID, jobID string) (*BridgeJobView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	job, err := s.repo.BridgeJobForUser(userID, jobID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("任务不存在")
	}
	if err != nil {
		return nil, err
	}
	view := s.buildBridgeJobView(job)
	if dev, err := s.repo.BridgeDeviceForUser(userID, job.DeviceID); err == nil {
		view.DeviceName = dev.Name
	}
	return view, nil
}

func (s *Service) BridgeJobEvents(userID, jobID string, after int64) ([]model.BridgeJobEvent, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if _, err := s.repo.BridgeJobForUser(userID, jobID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("任务不存在")
		}
		return nil, err
	}
	return s.repo.BridgeJobEventsAfter(userID, jobID, after, 100)
}

func (s *Service) CancelBridgeJob(userID, jobID, reason string) (*BridgeJobView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var notifyDevice string
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND user_id = ?", jobID, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.NotFound("任务不存在")
			}
			return err
		}
		if bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		fields := map[string]any{
			"cancel_intent": bridge.CancelRequested,
			"updated_at":    now,
		}
		if job.ExecutionPhase == bridge.PhaseQueued || job.ExecutionPhase == bridge.PhaseOffered || job.ExecutionPhase == bridge.PhaseAwaitingLocalElevation || job.ExecutionPhase == bridge.PhasePrepared {
			fields["execution_phase"] = bridge.PhaseCancelled
			fields["cancel_intent"] = bridge.CancelConfirmed
			fields["completed_at"] = now
		}
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(fields).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", job.ActiveAttemptID).Updates(map[string]any{
			"cancel_intent": fields["cancel_intent"],
			"updated_at":    now,
		}).Error; err != nil {
			return err
		}
		payload, _ := json.Marshal(bridge.JobCancelPayload{
			JobID:     job.ID,
			AttemptID: job.ActiveAttemptID,
			Reason:    sanitizeBridgeText(reason, 120, "user_cancelled"),
		})
		if err := tx.Create(&model.BridgeControlOutbox{
			ID:          newID(),
			DeviceID:    job.DeviceID,
			JobID:       job.ID,
			AttemptID:   job.ActiveAttemptID,
			MessageType: bridge.MsgJobCancel,
			PayloadJSON: string(payload),
			CreatedAt:   now,
		}).Error; err != nil {
			return err
		}
		notifyDevice = job.DeviceID
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, job.ActiveAttemptID, "cancel_requested", map[string]any{
			"reason": sanitizeBridgeText(reason, 120, "user_cancelled"),
		}, now)
	})
	if err != nil {
		return nil, err
	}
	if notifyDevice != "" {
		s.bridgeHub().NotifyOutbox(context.Background(), notifyDevice)
	}
	return s.GetBridgeJob(userID, jobID)
}

func (s *Service) ReconcileBridgeJob(userID, jobID string, req BridgeReconcileRequest) (*BridgeJobView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	outcome := strings.TrimSpace(req.Outcome)
	if outcome != bridge.PhaseSucceeded && outcome != bridge.PhaseFailed && outcome != bridge.PhaseCancelled {
		return nil, kernel.BadAuthRequest("核对结论必须为 succeeded、failed 或 cancelled")
	}
	note := sanitizeBridgeText(req.Note, 500, "")
	if note == "" {
		return nil, kernel.BadAuthRequest("请填写人工核对说明")
	}
	now := time.Now().UTC()
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND user_id = ?", jobID, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.NotFound("任务不存在")
			}
			return err
		}
		if job.ReconcileState != bridge.ReconcileOutcomeUnknown || bridge.IsTerminalPhase(job.ExecutionPhase) {
			return NewAppError(http.StatusConflict, "只有结果未知且未结束的任务才能人工核对")
		}
		res := tx.Model(&model.BridgeJob{}).Where("id = ? AND reconcile_state = ?", job.ID, bridge.ReconcileOutcomeUnknown).Updates(map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridge.ReconcileHumanReconciled,
			"completed_at":    now,
			"updated_at":      now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return NewAppError(http.StatusConflict, "任务核对状态已变化，请刷新后重试")
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", job.ActiveAttemptID).Updates(map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridge.ReconcileHumanReconciled,
			"reconciled_by":   userID,
			"reconcile_note":  note,
			"finished_at":     now,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, job.ActiveAttemptID, "human_reconciled", map[string]any{
			"outcome": outcome,
			"note":    note,
		}, now)
	})
	if err != nil {
		return nil, err
	}
	return s.GetBridgeJob(userID, jobID)
}

func (s *Service) buildBridgeJobView(job *model.BridgeJob) *BridgeJobView {
	view := &BridgeJobView{BridgeJob: *job}
	if json.Valid([]byte(job.PayloadJSON)) {
		view.Arguments = json.RawMessage(job.PayloadJSON)
	}
	if job.ResultJSON != "" && json.Valid([]byte(job.ResultJSON)) {
		view.Result = json.RawMessage(job.ResultJSON)
	}
	if job.InputArtifactsJSON != "" {
		_ = json.Unmarshal([]byte(job.InputArtifactsJSON), &view.InputArtifacts)
	}
	if job.OutputArtifactsJSON != "" {
		_ = json.Unmarshal([]byte(job.OutputArtifactsJSON), &view.OutputArtifacts)
	}
	return view
}

// HandleBridgeMessage processes one validated device-originated WSS control frame.
// Identity always comes from the authenticated BridgeSession, never from message payload fields.
func (s *Service) HandleBridgeMessage(sess *BridgeSession, env bridge.Envelope) error {
	if env.Protocol != bridge.ControlProtocolVersion {
		return errors.New("unsupported bridge control protocol")
	}
	now := time.Now().UTC()
	switch env.Type {
	case bridge.MsgDeviceHeartbeat:
		return s.repo.UpdateBridgeDeviceFields(sess.DeviceID, map[string]any{
			"last_seen_at": now,
			"updated_at":   now,
		})
	case bridge.MsgCapabilitiesSnapshot:
		var snap bridge.CapabilitySnapshot
		if err := json.Unmarshal(env.Payload, &snap); err != nil {
			return err
		}
		if err := bridge.ValidateCapabilitySnapshot(&snap); err != nil {
			return err
		}
		snap.ObservedAt = now
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		_, err = s.repo.SaveBridgeCapabilitySnapshot(&model.BridgeCapabilitySnapshot{
			ID:             newID(),
			DeviceID:       sess.DeviceID,
			UserID:         sess.UserID,
			GrantRevision:  snap.GrantRevision,
			ManifestDigest: snap.ManifestDigest,
			SnapshotJSON:   string(raw),
			ObservedAt:     now,
			CreatedAt:      now,
		})
		return err
	case bridge.MsgJobPrepared:
		var p bridge.JobPreparedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobPrepared(sess, p, now)
	case bridge.MsgJobElevationRequired:
		var p bridge.JobElevationRequiredPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobElevation(sess, p, now)
	case bridge.MsgJobRejected:
		var p bridge.JobRejectedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobRejected(sess, p, now)
	case bridge.MsgJobStarted:
		var p bridge.JobStartedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobStarted(sess, p, now)
	case bridge.MsgJobProgress:
		var p bridge.JobProgressPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobProgress(sess, p, now)
	case bridge.MsgJobReceipt:
		var p bridge.JobReceiptPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeJobReceipt(sess, p, now)
	case bridge.MsgReconcileSnapshot:
		var p bridge.ReconcileSnapshotPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleBridgeReconcileSnapshot(sess, p, now)
	default:
		return nil
	}
}

func (s *Service) handleBridgeJobPrepared(sess *BridgeSession, p bridge.JobPreparedPayload, now time.Time) error {
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		var attempt model.BridgeJobAttempt
		if err := tx.First(&attempt, "id = ? AND job_id = ? AND device_id = ?", p.AttemptID, job.ID, sess.DeviceID).Error; err != nil {
			return err
		}
		// 确认回写仅记录投递回执，失败可由后续消息或投递重试补写，不改变任务状态机。
		_ = tx.Model(&model.BridgeControlOutbox{}).
			Where("device_id = ? AND job_id = ? AND attempt_id = ? AND message_type = ?", sess.DeviceID, job.ID, attempt.ID, bridge.MsgJobOffer).
			Update("acknowledged_at", now).Error
		if job.CancelIntent == bridge.CancelRequested || bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if attempt.ExecutionPhase == bridge.PhaseStartAuthorized || attempt.ExecutionPhase == bridge.PhaseStarting || attempt.ExecutionPhase == bridge.PhaseRunning {
			return nil
		}
		if !bridge.CanTransitionPhase(attempt.ExecutionPhase, bridge.PhasePrepared) {
			return nil
		}
		permitID := "brp_" + newID()
		notAfter := now.Add(bridge.MaxStartPermitWindow)
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", attempt.ID).Updates(map[string]any{
			"prepared_nonce":      p.PreparedNonce,
			"boot_id":             p.BootID,
			"daemon_id":           p.DaemonID,
			"grant_revision":      p.GrantRevision,
			"start_permit_id":     permitID,
			"start_authorized_at": now,
			"start_not_after":     notAfter,
			"execution_phase":     bridge.PhaseStartAuthorized,
			"updated_at":          now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(map[string]any{
			"grant_revision":  p.GrantRevision,
			"execution_phase": bridge.PhaseStartAuthorized,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		permitJSON, _ := json.Marshal(bridge.JobStartPermitPayload{
			JobID:         job.ID,
			AttemptID:     attempt.ID,
			PermitID:      permitID,
			PreparedNonce: p.PreparedNonce,
			CallHash:      attempt.CallHash,
			GrantRevision: p.GrantRevision,
			StartNotAfter: notAfter,
			TimeoutSec:    job.TimeoutSec,
		})
		if err := tx.Create(&model.BridgeControlOutbox{
			ID:          newID(),
			DeviceID:    sess.DeviceID,
			JobID:       job.ID,
			AttemptID:   attempt.ID,
			MessageType: bridge.MsgJobStartPermit,
			PayloadJSON: string(permitJSON),
			ExpiresAt:   &notAfter,
			CreatedAt:   now,
		}).Error; err != nil {
			return err
		}
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, attempt.ID, "start_authorized", map[string]any{
			"permitId":      permitID,
			"grantRevision": p.GrantRevision,
			"startNotAfter": notAfter,
		}, now)
	})
	if err == nil {
		s.bridgeHub().NotifyOutbox(context.Background(), sess.DeviceID)
	}
	return err
}

func (s *Service) handleBridgeJobElevation(sess *BridgeSession, p bridge.JobElevationRequiredPayload, now time.Time) error {
	return s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		// 确认回写仅记录投递回执，失败可由后续消息或投递重试补写，不改变任务状态机。
		_ = tx.Model(&model.BridgeControlOutbox{}).
			Where("device_id = ? AND job_id = ? AND attempt_id = ? AND message_type = ?", sess.DeviceID, job.ID, p.AttemptID, bridge.MsgJobOffer).
			Update("acknowledged_at", now).Error
		if bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		ttl := bridge.ElevationWaitTimeout
		if p.ExpiresInSec > 0 && time.Duration(p.ExpiresInSec)*time.Second < ttl {
			ttl = time.Duration(p.ExpiresInSec) * time.Second
		}
		exp := now.Add(ttl)
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(map[string]any{
			"execution_phase":      bridge.PhaseAwaitingLocalElevation,
			"elevation_reason":     sanitizeBridgeText(p.Reason, 64, bridge.ReasonDeniedByLocalPolicy),
			"elevation_detail":     sanitizeBridgeText(p.Detail, 500, ""),
			"elevation_expires_at": exp,
			"updated_at":           now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", p.AttemptID).Updates(map[string]any{
			"execution_phase": bridge.PhaseAwaitingLocalElevation,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, p.AttemptID, "elevation_required", map[string]any{
			"reason":    p.Reason,
			"detail":    p.Detail,
			"expiresAt": exp,
		}, now)
	})
}

func (s *Service) handleBridgeJobRejected(sess *BridgeSession, p bridge.JobRejectedPayload, now time.Time) error {
	return s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		// 确认回写仅记录投递回执，失败可由后续消息或投递重试补写，不改变任务状态机。
		_ = tx.Model(&model.BridgeControlOutbox{}).
			Where("device_id = ? AND job_id = ? AND attempt_id = ?", sess.DeviceID, job.ID, p.AttemptID).
			Update("acknowledged_at", now).Error
		if bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(map[string]any{
			"execution_phase": bridge.PhaseRejected,
			"error_reason":    sanitizeBridgeText(p.Reason, 64, bridge.ReasonDeniedByLocalPolicy),
			"error_message":   sanitizeBridgeText(p.Detail, 500, "本机策略拒绝执行"),
			"completed_at":    now,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", p.AttemptID).Updates(map[string]any{
			"execution_phase": bridge.PhaseRejected,
			"finished_at":     now,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, p.AttemptID, "job_rejected", map[string]any{
			"reason": p.Reason,
			"detail": p.Detail,
		}, now)
	})
}

func (s *Service) handleBridgeJobStarted(sess *BridgeSession, p bridge.JobStartedPayload, now time.Time) error {
	return s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		// 确认回写仅记录投递回执，失败可由后续消息或投递重试补写，不改变任务状态机。
		_ = tx.Model(&model.BridgeControlOutbox{}).
			Where("device_id = ? AND job_id = ? AND attempt_id = ? AND message_type = ?", sess.DeviceID, job.ID, p.AttemptID, bridge.MsgJobStartPermit).
			Update("acknowledged_at", now).Error
		if bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(map[string]any{
			"execution_phase": bridge.PhaseRunning,
			"reconcile_state": bridge.ReconcileObserved,
			"effect_state":    bridge.EffectPossible,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", p.AttemptID).Updates(map[string]any{
			"execution_phase": bridge.PhaseRunning,
			"reconcile_state": bridge.ReconcileObserved,
			"effect_state":    bridge.EffectPossible,
			"external_ref":    sanitizeBridgeText(p.ExternalRef, 160, ""),
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, p.AttemptID, "job_started", map[string]any{
			"permitId": p.PermitID,
		}, now)
	})
}

func (s *Service) handleBridgeJobProgress(sess *BridgeSession, p bridge.JobProgressPayload, now time.Time) error {
	tail, truncated := bridge.TruncateUTF8Tail(p.OutputTail, bridge.MaxOutputTailBytes)
	pct := p.ProgressPct
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		if bridge.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		updates := map[string]any{
			"output_tail":      tail,
			"output_truncated": job.OutputTruncated || truncated || p.Truncated,
			"updated_at":       now,
		}
		if p.ProgressPct > 0 {
			updates["progress_pct"] = pct
		}
		if msg := sanitizeBridgeText(p.Message, 240, ""); msg != "" {
			updates["progress_message"] = msg
		} else if st := sanitizeBridgeText(p.Stage, 120, ""); st != "" {
			updates["progress_message"] = st
		}
		return tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(updates).Error
	})
}

func (s *Service) handleBridgeJobReceipt(sess *BridgeSession, p bridge.JobReceiptPayload, now time.Time) error {
	if p.ReceiptDigest == "" {
		p.ReceiptDigest = bridge.ComputeReceiptDigest(p)
	}
	tail, truncated := bridge.TruncateUTF8Tail(p.OutputTail, bridge.MaxOutputTailBytes)
	truncated = truncated || p.Truncated
	outcome := p.Outcome
	if outcome != bridge.PhaseSucceeded && outcome != bridge.PhaseFailed && outcome != bridge.PhaseCancelled && outcome != bridge.PhaseRejected {
		outcome = bridge.PhaseFailed
	}
	var ackPayload json.RawMessage
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ? AND device_id = ? AND user_id = ?", p.JobID, sess.DeviceID, sess.UserID).Error; err != nil {
			return err
		}
		var attempt model.BridgeJobAttempt
		if err := tx.First(&attempt, "id = ? AND job_id = ? AND device_id = ?", p.AttemptID, job.ID, sess.DeviceID).Error; err != nil {
			return err
		}
		if attempt.CallHash != p.CallHash && p.CallHash != "" {
			return errors.New("receipt callHash mismatch")
		}
		// Idempotent replay of identical immutable receipt.
		if attempt.ReceiptDigest != "" {
			if attempt.ReceiptDigest == p.ReceiptDigest {
				ackPayload, _ = json.Marshal(bridge.ReceiptCommittedPayload{JobID: job.ID, AttemptID: attempt.ID, ReceiptDigest: attempt.ReceiptDigest})
				return nil
			}
			// Divergent receipt is quarantined as a separate audit event instead of overwriting history.
			return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, attempt.ID, "receipt_conflict_quarantined", map[string]any{
				"existingDigest": attempt.ReceiptDigest,
				"incomingDigest": p.ReceiptDigest,
			}, now)
		}
		cancelStatus := p.CancelStatus
		if job.CancelIntent == bridge.CancelRequested && outcome == bridge.PhaseSucceeded {
			cancelStatus = bridge.CancelTooLate
		}
		if cancelStatus == "" {
			cancelStatus = job.CancelIntent
		}
		effectState := p.EffectState
		if effectState == "" {
			effectState = bridge.EffectPossible
		}
		resultJSON := ""
		if len(p.ResultJSON) > 0 && len(p.ResultJSON) <= bridge.MaxJobPayloadBytes && json.Valid(p.ResultJSON) {
			resultJSON = string(p.ResultJSON)
		}
		if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", attempt.ID).Updates(map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridge.ReconcileObserved,
			"cancel_intent":   cancelStatus,
			"effect_state":    effectState,
			"external_ref":    sanitizeBridgeText(p.ExternalRef, 160, attempt.ExternalRef),
			"receipt_digest":  p.ReceiptDigest,
			"finished_at":     now,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}
		outArtJSON := ""
		if len(p.Artifacts) > 0 {
			if raw, err := json.Marshal(p.Artifacts); err == nil {
				outArtJSON = string(raw)
			}
		}
		jobUpdates := map[string]any{
			"execution_phase":       outcome,
			"reconcile_state":       bridge.ReconcileObserved,
			"cancel_intent":         cancelStatus,
			"effect_state":          effectState,
			"output_tail":           tail,
			"output_truncated":      truncated,
			"output_artifacts_json": outArtJSON,
			"result_json":           resultJSON,
			"exit_code":             p.ExitCode,
			"error_reason":          sanitizeBridgeText(p.ErrorReason, 64, ""),
			"error_message":         sanitizeBridgeText(p.ErrorMessage, 500, ""),
			"completed_at":          now,
			"updated_at":            now,
		}
		if outcome == bridge.PhaseSucceeded {
			jobUpdates["progress_pct"] = 100
		}
		if err := tx.Model(&model.BridgeJob{}).Where("id = ?", job.ID).Updates(jobUpdates).Error; err != nil {
			return err
		}
		// 确认回写仅记录投递回执，失败可由后续消息或投递重试补写，不改变任务状态机。
		_ = tx.Model(&model.BridgeControlOutbox{}).
			Where("device_id = ? AND job_id = ? AND attempt_id = ?", sess.DeviceID, job.ID, attempt.ID).
			Update("acknowledged_at", now).Error
		ackPayload, _ = json.Marshal(bridge.ReceiptCommittedPayload{JobID: job.ID, AttemptID: attempt.ID, ReceiptDigest: p.ReceiptDigest})
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, attempt.ID, "receipt_committed", map[string]any{
			"outcome":       outcome,
			"cancelStatus":  cancelStatus,
			"effectState":   effectState,
			"exitCode":      p.ExitCode,
			"receiptDigest": p.ReceiptDigest,
			"untrustedData": true,
		}, now)
	})
	if err != nil {
		return err
	}
	if len(ackPayload) > 0 {
		s.bridgeHub().Send(sess.DeviceID, bridge.Envelope{
			Protocol:  bridge.ControlProtocolVersion,
			MessageID: newID(),
			Type:      bridge.MsgReceiptCommitted,
			Payload:   ackPayload,
			IssuedAt:  now,
		})
	}
	s.drainBridgeQueuedJobsForDevice(sess.DeviceID)
	return nil
}

func (s *Service) handleBridgeReconcileSnapshot(sess *BridgeSession, p bridge.ReconcileSnapshotPayload, now time.Time) error {
	deviceSide := make(map[string]bridge.ReconcileAttemptSummary, len(p.Attempts))
	for _, a := range p.Attempts {
		deviceSide[a.AttemptID] = a
	}
	active, err := s.repo.ActiveBridgeAttemptsForDevice(sess.DeviceID)
	if err != nil {
		return err
	}
	var joinErr error
	for _, attempt := range active {
		if _, seen := deviceSide[attempt.ID]; seen {
			continue
		}
		// Missing from device ledger after START_AUTHORIZED is NEVER proof it didn't execute.
		if attempt.ExecutionPhase == bridge.PhaseStartAuthorized || attempt.ExecutionPhase == bridge.PhaseStarting || attempt.ExecutionPhase == bridge.PhaseSubmitted || attempt.ExecutionPhase == bridge.PhaseRunning {
			err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
				if err := tx.Model(&model.BridgeJob{}).Where("id = ?", attempt.JobID).Updates(map[string]any{
					"reconcile_state": bridge.ReconcileOutcomeUnknown,
					"updated_at":      now,
				}).Error; err != nil {
					return err
				}
				if err := tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", attempt.ID).Updates(map[string]any{
					"reconcile_state": bridge.ReconcileOutcomeUnknown,
					"updated_at":      now,
				}).Error; err != nil {
					return err
				}
				return s.repo.AppendBridgeJobEventTx(tx, attempt.JobID, attempt.UserID, attempt.ID, "reconcile_missing_unknown", map[string]any{
					"message": "重连对账时设备账本缺少该已授权尝试记录，已标记为结果未知，请人工核对（不会自动重跑）",
				}, now)
			})
			if err != nil {
				joinErr = errors.Join(joinErr, err)
			}
		}
	}
	return joinErr
}
