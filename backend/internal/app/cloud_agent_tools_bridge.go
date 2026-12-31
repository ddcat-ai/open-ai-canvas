package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/bridge"
	"yingce/backend/internal/repository"
)

func cloudAgentBridgeWriteAdapter(_ *repository.Repository, _ string, _ string, _ cloudAgentCall, _ RuntimePolicySetting, _ ...cloudAgentMutationRecorder) (any, error) {
	return nil, BadAuthRequest("本地设备外部调用必须在检查点事务外执行")
}

func cloudAgentBridgeCallApproved(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && state.Request.PermissionMode != "read_only" && state.Approval != nil &&
		state.Approval.Decision == "approve" && state.Approval.Call.ID == call.ID &&
		cloudAgentToolCallsEquivalent(state.Approval.Call, call) && state.Approval.CallHash == cloudAgentApprovalCallHash(call)
}

func cloudAgentHandleBridgeListDevices(_ *repository.Repository, userID string, _ *cloudAgentRuntime, _ cloudAgentCall, services ...*Service) (any, error) {
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("本地连接服务不可用")
	}
	devices, err := svc.ListBridgeDevices(userID)
	if err != nil {
		return nil, err
	}
	compact := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		shellMode := bridge.ShellModeOff
		mcpCount := 0
		var gpuName string
		var gpuVRAM int64
		var adapters []string
		var jianyingOK bool
		if d.Capabilities != nil {
			shellMode = d.Capabilities.TrustProfile.Shell.Mode
			gpuName = d.Capabilities.Probe.GPUName
			gpuVRAM = d.Capabilities.Probe.GPUVRAMMB
			adapters = d.Capabilities.Probe.Adapters
			jianyingOK = d.Capabilities.Probe.JianyingDraftsDetected
			for _, srv := range d.Capabilities.MCPServers {
				for _, t := range srv.Tools {
					if t.Whitelisted {
						mcpCount++
					}
				}
			}
		}
		compact = append(compact, map[string]any{
			"id":                     d.ID,
			"name":                   d.Name,
			"roles":                  d.Roles,
			"tags":                   d.Tags,
			"maxConcurrency":         d.MaxConcurrency,
			"platform":               d.Platform,
			"arch":                   d.Arch,
			"status":                 d.Status,
			"connectionState":        d.ConnectionState,
			"paused":                 d.Paused,
			"gpuName":                gpuName,
			"gpuVramMb":              gpuVRAM,
			"jianyingDraftsDetected": jianyingOK,
			"adapters":               adapters,
			"shellMode":              shellMode,
			"whitelistedMCPTool":     mcpCount,
			"grantRevision":          d.GrantRevision,
			"capabilityRevision":     d.CapabilityRevision,
		})
	}
	return map[string]any{"devices": compact, "untrustedData": true}, nil
}

func cloudAgentHandleBridgeListCapabilities(_ *repository.Repository, userID string, _ *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args struct {
		DeviceID    string `json:"deviceId"`
		ServerAlias string `json:"serverAlias"`
		ToolName    string `json:"toolName"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("本地连接服务不可用")
	}
	dev, err := svc.GetBridgeDevice(userID, strings.TrimSpace(args.DeviceID))
	if err != nil {
		return nil, err
	}
	if dev.Capabilities == nil {
		return map[string]any{"deviceId": dev.ID, "capabilities": nil, "message": "设备尚未上报能力快照"}, nil
	}
	snap := dev.Capabilities
	// Progressive disclosure: device overview -> server tool names -> single tool schema.
	if args.ServerAlias == "" {
		servers := make([]map[string]any, 0, len(snap.MCPServers))
		for _, srv := range snap.MCPServers {
			servers = append(servers, map[string]any{
				"alias":     srv.Alias,
				"revision":  srv.Revision,
				"status":    srv.Status,
				"toolCount": len(srv.Tools),
			})
		}
		return map[string]any{
			"deviceId":           dev.ID,
			"deviceName":         dev.Name,
			"connectionState":    dev.ConnectionState,
			"capabilityRevision": dev.CapabilityRevision,
			"grantRevision":      dev.GrantRevision,
			"probe":              snap.Probe,
			"trustProfile":       snap.TrustProfile,
			"mcpServers":         servers,
			"untrustedData":      true,
		}, nil
	}
	for _, srv := range snap.MCPServers {
		if srv.Alias != args.ServerAlias {
			continue
		}
		if args.ToolName == "" {
			names := make([]map[string]any, 0, len(srv.Tools))
			for _, t := range srv.Tools {
				names = append(names, map[string]any{
					"name":         t.Name,
					"description":  t.Description,
					"whitelisted":  t.Whitelisted,
					"readOnlyHint": t.ReadOnlyHint,
				})
			}
			return map[string]any{"serverAlias": srv.Alias, "revision": srv.Revision, "tools": names, "untrustedData": true}, nil
		}
		for _, t := range srv.Tools {
			if t.Name == args.ToolName {
				return map[string]any{"serverAlias": srv.Alias, "revision": srv.Revision, "tool": t, "untrustedData": true}, nil
			}
		}
		return nil, NotFound("未找到指定 MCP 工具")
	}
	return nil, NotFound("未找到指定本地 MCP 服务")
}

func cloudAgentPreviewBridgeSubmitJob(repo *repository.Repository, userID, _ string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	var args struct {
		DeviceID   string          `json:"deviceId"`
		Command    string          `json:"command"`
		Arguments  json.RawMessage `json:"arguments"`
		TimeoutSec int             `json:"timeoutSec"`
		Summary    string          `json:"summary"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	if !bridge.IsAllowedCommand(args.Command) {
		return cloudAgentApprovalPreview{}, BadAuthRequest("不支持的本地执行命令")
	}
	dev, err := repo.BridgeDeviceForUser(userID, strings.TrimSpace(args.DeviceID))
	if err != nil {
		return cloudAgentApprovalPreview{}, NotFound("目标设备不存在或无权访问")
	}
	summary := sanitizeBridgeText(args.Summary, 240, summarizeBridgeCommand(args.Command, args.Arguments))
	timeout := args.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	details := []string{
		fmt.Sprintf("目标设备：%s (%s/%s)", dev.Name, dev.Platform, dev.Arch),
		fmt.Sprintf("命令类型：%s · 超时上限：%d 秒", args.Command, timeout),
		"授权说明：若在设备本地信任范围内，批准后直接执行；若越界将推送本机弹窗等待二次提权确认。",
		"安全边界：Shell / 第三方本地 MCP 以当前系统用户权限运行（非完全容器沙箱）。",
	}
	return cloudAgentApprovalPreview{
		Kind:        "bridge",
		Title:       "确认在本地电脑执行操作",
		Description: fmt.Sprintf("将向「%s」派发：%s", dev.Name, summary),
		Items:       []cloudAgentApprovalPreviewItem{{Operation: args.Command, Summary: summary, Details: details}},
	}, nil
}

func cloudAgentHandleBridgeSubmitJob(_ *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if !cloudAgentBridgeCallApproved(state, call) {
		return nil, Forbidden("本地设备操作必须先取得本次调用的明确审批")
	}
	var args BridgeJobCreateRequest
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	args.AgentRunID = state.RuntimeRunID
	args.CanvasID = state.Request.CanvasID
	args.OperationID = fmt.Sprintf("agent:%s:%s", state.RuntimeRunID, call.ID)
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("本地连接服务不可用")
	}
	job, err := svc.CreateBridgeJob(userID, args)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"job":  job,
		"note": "任务已派发至本机。可调用 bridge_get_job(jobId, waitSec=20) 等待完成或查看进度；若返回 awaiting_local_elevation，请提醒用户在电脑端桌面弹窗确认。",
	}, nil
}

func cloudAgentHandleBridgeGetJob(_ *repository.Repository, userID string, _ *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args struct {
		JobID   string `json:"jobId"`
		WaitSec int    `json:"waitSec"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("本地连接服务不可用")
	}
	var (
		job *BridgeJobView
		err error
	)
	if args.WaitSec > 0 {
		job, err = svc.WaitBridgeJob(context.Background(), userID, strings.TrimSpace(args.JobID), args.WaitSec)
	} else {
		job, err = svc.GetBridgeJob(userID, strings.TrimSpace(args.JobID))
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": job, "untrustedData": true}, nil
}

func cloudAgentPreviewBridgeCancelJob(repo *repository.Repository, userID, _ string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	var args struct {
		JobID  string `json:"jobId"`
		Reason string `json:"reason"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	job, err := repo.BridgeJobForUser(userID, strings.TrimSpace(args.JobID))
	if err != nil {
		return cloudAgentApprovalPreview{}, NotFound("本地任务不存在")
	}
	return cloudAgentApprovalPreview{
		Kind:        "bridge_cancel",
		Title:       "确认请求取消本地任务",
		Description: fmt.Sprintf("将向设备发送取消意图：%s", job.Summary),
		Items:       []cloudAgentApprovalPreviewItem{{Operation: "bridge_cancel", Summary: job.ID, Details: []string{"已启动的外部进程将尽力按进程组终止，已发生的副作用无法撤回"}}},
	}, nil
}

func cloudAgentHandleBridgeCancelJob(_ *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if !cloudAgentBridgeCallApproved(state, call) {
		return nil, Forbidden("取消本地任务需要明确确认")
	}
	var args struct {
		JobID  string `json:"jobId"`
		Reason string `json:"reason"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	svc := cloudAgentToolService(services)
	if svc == nil {
		return nil, BadAuthRequest("本地连接服务不可用")
	}
	return svc.CancelBridgeJob(userID, strings.TrimSpace(args.JobID), args.Reason)
}
