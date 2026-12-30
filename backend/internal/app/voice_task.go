package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const voiceTaskType = "voice_profile"

type VoiceCreateRequest struct {
	Selection    VoiceSelection `json:"selection"`
	TargetID     string         `json:"targetId"`
	SubmissionID string         `json:"submissionId"`
	MaxCharge    *int64         `json:"maxChargeMicrocredits"`
	Action       string         `json:"action"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	PreviewText  string         `json:"previewText"`
	ResourceID   string         `json:"resourceId,omitempty"`
	Consent      bool           `json:"consent,omitempty"`
}

func (s *Service) CreateVoiceTask(userID string, req VoiceCreateRequest) (string, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.PreviewText = strings.TrimSpace(req.PreviewText)
	if req.TargetID == "" || len(req.SubmissionID) < 16 || len(req.SubmissionID) > 100 || req.MaxCharge == nil || *req.MaxCharge < 0 || req.Name == "" || utf8.RuneCountInString(req.Name) > 160 {
		return "", BadAuthRequest("请提供音色名、目标模型、提交标识和确认价格")
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte("voice:"+userID+":"+req.SubmissionID)))[:32]
	raw, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if existing, err := s.repo.TaskForUser(userID, id); err == nil {
		if existing.Type != voiceTaskType || existing.SubmissionHash != hash {
			return "", BadAuthRequest("同一次提交不能更改音色请求")
		}
		return id, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if s.IsDraining() {
		return "", BadAuthRequest("服务正在维护，暂不接受音色任务")
	}
	target, err := s.resolveVoiceTarget(userID, req.Selection, req.TargetID)
	if err != nil {
		return "", err
	}
	op := target.meta.Voices.Operation(req.Action)
	if op == nil || req.PreviewText == "" || utf8.RuneCountInString(req.PreviewText) > op.PreviewLimit {
		return "", BadAuthRequest("音色操作不可用或试听文本长度不符合要求")
	}
	if req.Action == "clone" {
		if !req.Consent || req.ResourceID == "" || req.Description != "" {
			return "", BadAuthRequest("请上传有权克隆的声音并确认授权")
		}
		resource, err := s.repo.ResourceForUser(userID, req.ResourceID)
		if err != nil || resource.Status != model.ResourceStatusReady || resource.Kind != "audio" || resource.Size <= 0 || resource.Size > op.Sample.MaxBytes {
			return "", BadAuthRequest("音色样本不可用或超过大小限制")
		}
	} else if req.Description == "" || req.ResourceID != "" || req.Consent {
		return "", BadAuthRequest("音色设计需要声线描述，不能携带克隆样本")
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return "", err
	}
	if err := s.requireStoredFileCapacityForTask(userID, voiceTaskType, policy); err != nil {
		return "", err
	}
	config := map[string]any{}
	finalizeSystemChannelConfig(config, target.channel, target.item, &model.ChannelModelPriceTier{})
	input := map[string]any{"config": config, "voice": req}
	binding, err := s.captureTaskProtocolBinding(input, target.item)
	if err != nil {
		return "", err
	}
	if binding == "" {
		return "", InvalidModelSelection("音色操作需绑定已安装的协议发行版")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	task := model.Task{
		ID: id, UserID: userID, Type: voiceTaskType, Operation: "voice_" + req.Action, SubmissionHash: hash,
		Status: model.TaskStatusQueued, Stage: "等待创建音色", Prompt: req.Name,
		Model: target.item.ModelKey, Provider: target.meta.ID, ProtocolBindingJSON: binding, InputJSON: string(body),
	}
	rates, enabled, err := s.voiceRates(target.item.ID)
	if err != nil {
		return "", err
	}
	var order *model.BillingOrder
	if enabled {
		rate := rates.Design
		if req.Action == "clone" {
			rate = rates.Clone
		}
		if rate == nil || *rate < 0 || *rate > maxCreditBalanceMicrocredits {
			return "", BadAuthRequest("请管理员先配置此音色操作的积分价格")
		}
		if *rate > *req.MaxCharge {
			return "", BadAuthRequest("音色报价已更新，请重新确认")
		}
		if *rate > 0 {
			order = &model.BillingOrder{
				ID: newID(), UserID: userID, TaskID: id, IdempotencyKey: "voice:" + id,
				ChannelID: target.channel.ID, ChannelModelID: target.item.ID, Model: target.item.ModelKey,
				Capability: "audio", Scene: task.Operation, BillingMode: "fixed_request", Quantity: 1, MultiplierBasisPoints: 10000,
				UnitPriceMicrocredits: *rate, AmountMicrocredits: *rate, ReservedAmountMicrocredits: *rate,
				ChargeLimitSet: true, ChargeLimitMicrocredits: *req.MaxCharge, Status: model.BillingStatusReserved,
			}
			task.BillingOrderID = order.ID
		}
	}
	if err := s.createTaskWithinStorageQuota(&task, order, policy); err != nil {
		if existing, readErr := s.repo.TaskForUser(userID, id); readErr == nil && existing.Type == voiceTaskType && existing.SubmissionHash == hash {
			return id, nil
		}
		if errors.Is(err, repository.ErrInsufficientCredits) {
			return "", BadAuthRequest("积分不足，无法创建音色")
		}
		if errors.Is(err, repository.ErrActiveTaskLimit) {
			return "", BadAuthRequest("任务队列已满，请稍后再试")
		}
		return "", err
	}
	return id, nil
}

func (s *Service) voiceSample(ctx context.Context, userID, resourceID string, limits *protocol.VoiceSampleLimits) (protocol.MediaReference, error) {
	var sample protocol.MediaReference
	res, body, err := s.OpenResource(userID, resourceID)
	if err != nil {
		return sample, err
	}
	defer body.Close()
	if res.UserID != userID || res.Kind != "audio" || res.Size <= 0 || res.Size > limits.MaxBytes {
		return sample, errors.New("克隆样本不符合格式或大小要求")
	}
	info, err := s.probeStoredResourceMedia(ctx, res)
	if err != nil {
		return sample, fmt.Errorf("无法读取声音样本时长：%w", err)
	}
	if info.Width != 0 || info.Height != 0 || info.DurationMs < int64(limits.MinSeconds)*1000 || info.DurationMs > int64(limits.MaxSeconds)*1000 {
		return sample, fmt.Errorf("请上传 %d 至 %d 秒的纯音频", limits.MinSeconds, limits.MaxSeconds)
	}
	data, err := io.ReadAll(io.LimitReader(body, limits.MaxBytes+1))
	if err != nil {
		return sample, err
	}
	if int64(len(data)) != res.Size {
		return sample, errors.New("样本大小与资源记录不一致")
	}
	var ext, mime string
	switch {
	case audioSignatureMatches("audio/mpeg", data):
		ext, mime = "mp3", "audio/mpeg"
	case audioSignatureMatches("audio/wav", data):
		ext, mime = "wav", "audio/wav"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		ext, mime = "m4a", "audio/mp4"
	}
	if ext == "" || !slices.Contains(limits.Formats, ext) {
		return sample, errors.New("当前渠道不支持此样本格式")
	}
	return protocol.MediaReference{Kind: "audio", Name: "sample." + ext, MIMEType: mime, DataURL: dataURL(mime, data)}, nil
}

func (s *Service) processVoiceTask(ctx context.Context, task model.Task) (map[string]any, error) {
	var in struct {
		Config providerConfig     `json:"config"`
		Voice  VoiceCreateRequest `json:"voice"`
	}
	if err := json.Unmarshal([]byte(task.InputJSON), &in); err != nil {
		return nil, err
	}
	access, err := s.userGroupAccess(task.UserID)
	if err != nil {
		return nil, err
	}
	if err := access.requireChannel(in.Config.ChannelID); err != nil {
		return nil, err
	}
	cfg, err := s.resolveProviderConfig(in.Config, &task)
	if err != nil {
		return nil, err
	}
	adapter, ok := cfg.registry.Resolve(cfg.InterfaceType)
	if !ok || cfg.releaseWithdrawn || adapter.Metadata().Voices == nil {
		return nil, errors.New("音色协议已不可用")
	}
	binding, err := decodeTaskProtocolBinding(task.ProtocolBindingJSON)
	if err != nil {
		return nil, err
	}
	meta := adapter.Metadata()
	v := meta.Voices
	analytics, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	analytics.Protocol, analytics.Capability, analytics.VoiceCreation = apiCallProtocol(meta), "audio", v
	ctx = context.WithValue(ctx, providerAnalyticsKey{}, analytics)
	op := v.Operation(in.Voice.Action)
	if op == nil {
		return nil, errors.New("当前协议没有此音色操作")
	}
	req := protocol.VoiceRequest{Model: cfg.Model, PreviewText: in.Voice.PreviewText, Description: in.Voice.Description, AllocatedVoiceID: "vc" + task.ID}
	if in.Voice.Action == "clone" {
		req.Sample, err = s.voiceSample(ctx, task.UserID, in.Voice.ResourceID, op.Sample)
		if err != nil {
			return nil, err
		}
		if op.Upload != nil {
			spec, err := req.Build(op.Upload.ManifestOperation, meta.Auth)
			if err != nil {
				return nil, err
			}
			data, err := executeProtocolRequest(withProviderRequestKind(ctx, "upload"), cfg, spec)
			if err != nil {
				return nil, fmt.Errorf("上传音色样本失败：%w", err)
			}
			req.UploadID, err = v.ParseUpload(data)
			if err != nil {
				return nil, err
			}
		}
	}
	spec, err := req.Build(op.Create, meta.Auth)
	if err != nil {
		return nil, err
	}
	claimed, err := s.repo.BeginVoiceCreation(&model.VoiceProviderBinding{ProfileID: task.ID, ChannelID: cfg.ChannelID, Provider: meta.ID, ConnectionRef: binding.ConnectionRef, Source: in.Voice.Action})
	if err != nil {
		return nil, err
	}
	result := map[string]any{"voiceProfileId": task.ID}
	if !claimed {
		if _, err := s.repo.ManagedVoice(task.UserID, task.ID); err == nil {
			return result, nil
		}
		return nil, routeDispatchUncertainError{"音色创建已提交，请核对原请求，未再次提交"}
	}
	data, err := executeProtocolRequest(withProviderRequestKind(ctx, "create"), cfg, spec)
	if err != nil {
		var he providerHTTPError
		if errors.As(err, &he) && he.StatusCode >= 400 && he.StatusCode < 500 && he.StatusCode != 408 {
			return nil, errors.New("供应商拒绝创建音色，请核对样本和账号权限")
		}
		return nil, routeDispatchUncertainError{"供应商音色创建结果不明确，请核对原请求"}
	}
	remote, preview, err := v.ParseCreated(op, req, data)
	if errors.Is(err, protocol.ErrVoiceRejected) {
		return nil, err
	}
	if err != nil {
		return nil, routeDispatchUncertainError{err.Error()}
	}
	now := time.Now()
	var deadline *time.Time
	if v.ActivationHours > 0 {
		expiry := now.Add(time.Duration(v.ActivationHours) * time.Hour)
		deadline = &expiry
	}
	profile := model.VoiceProfile{
		ID: task.ID, UserID: task.UserID, Provider: "managed", VoiceKey: "profile:" + task.ID,
		Name: in.Voice.Name, Status: "active", CompatibleModelsJSON: "[]", CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CompleteVoiceCreation(&profile, remote, deadline); err != nil {
		return nil, routeDispatchUncertainError{"上游音色已创建，本地登记失败，请核对原订单"}
	}
	if preview != "" {
		if err := s.saveVoicePreview(ctx, cfg, &profile, preview, op.Response.Encoding); err != nil {
			result["previewError"] = "音色已创建，试听保存失败：" + err.Error()
		}
	} else if op.Response.Preview != nil {
		result["previewError"] = "音色已创建，上游未返回试听样本"
	}
	return result, nil
}

func (s *Service) saveVoicePreview(ctx context.Context, cfg providerConfig, profile *model.VoiceProfile, preview, encoding string) error {
	var data []byte
	var err error
	var mime string
	switch encoding {
	case "url":
		data, mime, err = protocolMediaBytes(ctx, cfg, protocol.MediaReference{URL: preview})
	case "hex":
		data, err = hex.DecodeString(preview)
	case "base64":
		data, err = base64.StdEncoding.DecodeString(preview)
	default:
		return errors.New("未知试听编码")
	}
	if err != nil {
		return errors.New("无法下载或解码试听音频")
	}
	mime, err = validateGeneratedAudio(mime, data, "mp3")
	if err != nil {
		return err
	}
	ext := "mp3"
	if strings.Contains(mime, "wav") {
		ext = "wav"
	}
	res, err := s.UploadGeneratedResourceFile(profile.UserID, profile.Name+"."+ext, int64(len(data)), "audio", 0, 0, 0, bytes.NewReader(data), "voice:"+profile.ID)
	if err != nil {
		return err
	}
	return s.repo.SetVoicePreview(profile.UserID, profile.ID, res.ID)
}
