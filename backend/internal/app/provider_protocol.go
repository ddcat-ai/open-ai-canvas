package app

// 声明式协议插件宿主与接口类型校验。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// runDeclarativeProtocolTask 是 JSON manifest 插件的宿主运行时。
// manifest 只能描述请求/响应映射；凭证、出站安全策略、轮询和结果下载必须由宿主统一掌握，
// 这样插件不能绕过服务端的鉴权、超时和 SSRF 防护边界。
func runDeclarativeProtocolTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	adapter, ok := declarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType)
	if !ok {
		return nil, fmt.Errorf("接口类型 %s 未安装声明式适配器", input.Config.InterfaceType)
	}
	if input.Mode == "audio" && (input.Config.AudioMode == "unified_edit" || input.Config.AudioMode != "tts" && len(input.ReferenceAudios) > 0) && len(input.ReferenceAudios) == 0 {
		return nil, errors.New("全能配音需要连接参考音频；请检查音频是否已连接，或切换为文本朗读")
	}
	return runProtocolAdapterTask(ctx, input, adapter)
}

func runProtocolAdapterTask(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter) (map[string]interface{}, error) {
	return runProtocolAdapterTaskWithPolicy(ctx, input, adapter, declarativeProtocolPollPolicy(input.Mode, adapter.Metadata().PollIntervalSeconds))
}

func declarativeProtocolPollPolicy(mode string, intervalSeconds int) videoPollPolicy {
	if mode == "video" {
		policy := defaultVideoPollPolicy()
		if intervalSeconds > 0 {
			policy.InitialDelay = time.Duration(intervalSeconds) * time.Second
			policy.PendingInterval = policy.InitialDelay
		}
		return policy
	}
	return videoPollPolicy{
		Interval:            2500 * time.Millisecond,
		MaxNotFoundMisses:   1,
		MaxDownloadTries:    3,
		TransientRetryLimit: asyncPollTransientRetries(),
		Sleep:               sleepContext,
	}
}

// asyncPollTransientRetriesEnv 是可选设置：非视频声明式异步任务（图片、音频）轮询遇到暂时性错误时，
// 允许连续重试的次数，退避从轮询间隔起倍增、封顶 4 倍。默认 0，保持现有 fail-fast 行为。
const asyncPollTransientRetriesEnv = "CANVAS_ASYNC_POLL_TRANSIENT_RETRIES"

func asyncPollTransientRetries() int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(asyncPollTransientRetriesEnv)))
	if err != nil || value <= 0 {
		return 0
	}
	return min(value, 10)
}

func runProtocolAdapterTaskWithPolicy(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, policy videoPollPolicy) (map[string]interface{}, error) {
	ctx = withProviderProtocol(ctx, adapter.Metadata())
	// create、poll、download 是同一个外部任务的三个阶段：任一阶段失败都向上返回真实错误，
	// 不把“已提交但结果未知”伪装成成功，也不把下载失败降级成空结果。
	request := protocolRequestFromInput(input)
	taskID := resumedProviderRequestID(ctx)
	detached := protocolDetachedPolling(adapter, input.Mode)
	var created protocol.CreateResult
	if taskID == "" {
		plan, err := prepareDramaReferencePlan(input, request, adapter.Metadata())
		if err != nil {
			return nil, err
		}
		// 幂等键只存在于宿主请求元数据中，声明式插件可以把它映射到 Header，
		// 但不能把宿主控制字段泄漏到供应商 JSON body。恢复已有 taskID 时不会进入 create 分支。
		key, _ := ctx.Value(providerSubmissionKeyContext{}).(string)
		if key == "" {
			key = uuid.NewString()
		}
		request.Extra["idempotencyKey"] = key
		if input.Mode == "video" {
			draftID := metadataString(input.Metadata, "videoDraftProviderTaskId")
			creatingDraft, _ := input.Metadata["videoDraft"].(bool)
			if creatingDraft || draftID != "" {
				draft, ok := adapter.Metadata().VideoDrafts[request.Model]
				if !ok {
					return nil, errors.New("当前上游型号未声明样片能力")
				}
				resolutions := draft.FinalResolutions
				if creatingDraft {
					resolutions = []string{draft.Resolution}
				}
				resolution := videoResolutionNameRequest(&VideoCapabilityConfig{Resolutions: resolutions}, request.Resolution)
				if resolution == "" {
					return nil, errors.New("所选分辨率不符合上游样片协议")
				}
				request.Resolution, request.Output.Resolution = resolution, resolution
				request.VideoDraft = &protocol.VideoDraftRequest{Create: creatingDraft, TaskID: draftID}
				if referenceOnly, _ := input.Metadata["videoDraftReferenceOnly"].(bool); referenceOnly || draftID != "" {
					request.Prompt = ""
				}
				if draftID != "" {
					request.Inputs, request.Images, request.Videos, request.Audios = nil, nil, nil, nil
					request.Duration, request.AspectRatio = 0, ""
					request.GenerateAudio, request.Watermark = false, false
					request.Output = protocol.OutputOptions{Resolution: resolution}
					delete(request.Extra, "videoSeconds")
				}
			}
		}
		seedanceOptions := request.ProviderOptions[string(model.ChannelInterfaceVolcengineArkSeedance25)]
		if referenceOnly, _ := input.Metadata["seedanceReferenceOnlyDraft"].(bool); referenceOnly {
			draft, _ := seedanceOptions["draft"].(bool)
			if adapter.Metadata().ID != string(model.ChannelInterfaceVolcengineArkSeedance25) || !draft || len(request.Inputs) == 0 {
				return nil, errors.New("仅参考素材的样片任务必须使用 Seedance 2.5 样片模式并提供参考素材")
			}
			request.Prompt = ""
		}
		draftTaskID, _ := seedanceOptions["draft_task_id"].(string)
		if strings.TrimSpace(draftTaskID) != "" {
			source := metadataString(input.Metadata, "source")
			if source != "drama_production" && source != "canvas_video" {
				return nil, errors.New("Seedance Draft 升级缺少受支持的任务来源")
			}
			if source == "canvas_video" && adapter.Metadata().ID == string(model.ChannelInterfaceVolcengineArkSeedance25) {
				// 画布任务标题用于任务中心，Seedance 升级只接收样片任务 ID。
				request.Prompt = ""
			}
		}
		if err := uploadProtocolMedia(ctx, input, adapter, &request); err != nil {
			return nil, err
		}
		spec, err := adapter.BuildCreate(ctx, protocol.RequestContext{BaseURL: input.Config.BaseURL, Request: request})
		if err != nil {
			return nil, err
		}
		if err := plan.compile(request, &spec, input.VideoCapability); err != nil {
			return nil, err
		}
		if err := validateMediaTransportRequest(spec, input); err != nil {
			return nil, err
		}
		// 文本任务的创建与结果在同一次请求完成。宿主已知线格式（Chat Completions /
		// Responses / Messages）交给 executeProtocolCreateRequest：它负责流式 SSE 解析与
		// 增量推送，非流式走普通请求；否则下游 ParseCreate 会把 SSE 原始字节当 JSON 解析。
		if input.Mode == "text" {
			return finishDeclarativeTextCreate(ctx, input, adapter, request, spec, policy)
		}
		var retryAfter time.Duration
		createCtx := withProviderRetryAfter(ctx, &retryAfter)
		created, err = submitProtocolMediaTask(createCtx, input, adapter, request, spec)
		if err != nil {
			return nil, err
		}
		taskID = created.TaskID
		if created.Status == protocol.StatusFailed || created.Status == protocol.StatusCancelled {
			return nil, protocolTaskFailure(ctx, created.Status, created.Message, taskID)
		}
		stage := created.Stage
		if created.Status == protocol.StatusSucceeded {
			// 已完成但还没有媒体：能按任务 ID 回查时转入轮询，在宽限期内等媒体地址。
			canPoll := taskID != "" && strings.TrimSpace(adapter.Metadata().Poll) != ""
			if protocolResultReady(input.Mode, created.Result, adapter) || !canPoll {
				result, err := finishProtocolAdapterResult(createCtx, input, adapter, request, taskID, created.Result, policy)
				if !canPoll || !errors.Is(err, errProtocolResultNotReady) {
					return result, err
				}
			}
			stage = firstNonEmpty(stage, protocolLateResultStage)
		}
		if taskID == "" {
			return nil, errors.New("声明式协议创建请求没有返回任务 ID")
		}
		if detached {
			if err := recordProtocolProviderTask(ctx, taskID); err != nil {
				// 上游已收单但本地没记住任务 ID：不能退回调度，否则恢复时无法找到原任务。
				return nil, fmt.Errorf("上游已接收任务，但保存任务 ID 失败：%w", err)
			}
			return nil, detachedProtocolPending(taskID, stage, created.QueueAhead, retryAfter)
		}
		policy.InitialDelay = max(policy.InitialDelay, retryAfter)
	} else if detached {
		// 恢复分离式任务：立即回查一次，未完成就再次退回调度，不在 worker 内等待。
		policy.InitialDelay = 0
	}

	var lateResult protocolLateResultWait
	return runVideoPollLoop(ctx, taskID, policy, func(ctx context.Context) (videoPollOutcome, error) {
		var retryAfter time.Duration
		ctx = withProviderRetryAfter(ctx, &retryAfter)
		state, err := pollProtocolTask(ctx, input.Config, adapter, request, taskID)
		if err != nil {
			return videoPollOutcome{}, err
		}
		switch state.Status {
		case protocol.StatusSucceeded:
			// 分离式任务也留在本 worker 内等：退回调度后每次回查都会重新计时，宽限期永远用不完。
			if !protocolResultReady(input.Mode, state.Result, adapter) && lateResult.keepWaiting(time.Now()) {
				return videoPollOutcome{RetryAfter: retryAfter}, nil
			}
			result, err := finishProtocolAdapterResult(ctx, input, adapter, request, taskID, state.Result, policy)
			if errors.Is(err, errProtocolResultNotReady) && lateResult.keepWaiting(time.Now()) {
				return videoPollOutcome{RetryAfter: retryAfter}, nil
			}
			return videoPollOutcome{Done: err == nil, Result: result}, err
		case protocol.StatusFailed, protocol.StatusCancelled:
			return videoPollOutcome{}, protocolTaskFailure(ctx, state.Status, state.Message, taskID)
		}
		if detached {
			return videoPollOutcome{}, detachedProtocolPending(taskID, state.Stage, state.QueueAhead, retryAfter)
		}
		return videoPollOutcome{RetryAfter: retryAfter}, nil
	})
}

func extractProviderTaskID(body []byte) (string, error) {
	var payload map[string]interface{}
	if json.Unmarshal(body, &payload) != nil {
		return "", nil
	}
	id, err := firstJSONString(payload, "id", "task_id", "taskId", "request_id", "name")
	if id != "" {
		return id, nil
	}
	if data, ok := payload["data"].(map[string]interface{}); ok {
		nested, nestedErr := firstJSONString(data, "id", "task_id", "taskId", "request_id")
		if nested != "" {
			return nested, nil
		}
		if nestedErr != nil {
			return "", nestedErr
		}
	}
	return "", err
}

// fetchProtocolTaskResult 按原任务 ID 查询一次；结果就绪后只下载和解包，由调用方决定如何入库。
func fetchProtocolTaskResult(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, taskID string) (map[string]interface{}, string, error) {
	ctx = withProviderProtocol(ctx, adapter.Metadata())
	request := protocolRequestFromInput(input)
	state, err := pollProtocolTask(ctx, input.Config, adapter, request, taskID)
	if err != nil {
		return nil, "", err
	}
	providerStatus := string(state.Status)
	switch state.Status {
	case protocol.StatusSucceeded:
		policy := declarativeProtocolPollPolicy(input.Mode, adapter.Metadata().PollIntervalSeconds)
		result, err := resolveProtocolAdapterResult(ctx, input, adapter, request, taskID, state.Result, policy)
		if err != nil {
			return nil, providerStatus, err
		}
		output, err := deliverProtocolResult(ctx, input.Config, input.Mode, taskID, result, policy, nil)
		return output, providerStatus, err
	case protocol.StatusFailed, protocol.StatusCancelled:
		return nil, providerStatus, protocolTaskFailure(ctx, state.Status, state.Message, taskID)
	case protocol.StatusPending, protocol.StatusProcessing:
		return nil, providerStatus, nil
	default:
		return nil, providerStatus, fmt.Errorf("声明式协议任务 %s 返回未知状态：%s", taskID, providerStatus)
	}
}

func pollProtocolTask(ctx context.Context, config providerConfig, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string) (protocol.PollResult, error) {
	poll := protocol.PollContext{BaseURL: config.BaseURL, Model: request.Model, Request: request, TaskID: taskID}
	spec, err := adapter.BuildPoll(ctx, poll)
	if err != nil {
		return protocol.PollResult{}, err
	}
	receipt := protocolHTTPReceipt{parse: func(body []byte) (protocol.CreateResult, error) {
		state, err := parseProtocolPoll(ctx, poll, body, adapter, config.videoResultParser)
		return protocol.CreateResult(state), err
	}}
	body, err := executeProtocolRequest(withProtocolHTTPReceipt(withProviderRequestKind(ctx, "poll"), &receipt), config, spec)
	if err != nil {
		return protocol.PollResult{}, err
	}
	state, err := receipt.decode(body)
	return protocol.PollResult(state), err
}

func validateGenerationInterface(mode string, interfaceType string) error {
	// Standalone callers (including legacy tests and migration tools) may not
	// have a Service/plugin runtime. Use the shipped declarative catalog first;
	// fall back to host builtins only when the package catalog is unavailable.
	registry := loadOfficialFallbackRegistry()
	if registry == nil {
		registry = protocol.Builtins()
	} else if _, ok := registry.Resolve(strings.TrimSpace(interfaceType)); !ok {
		// A deployment may ship only a subset of the optional plugin catalog.
		// Preserve the host-backed builtins for standalone validation instead of
		// reporting a false "not installed" error for those interfaces.
		if _, builtinOK := protocol.Builtins().Resolve(strings.TrimSpace(interfaceType)); builtinOK {
			registry = protocol.Builtins()
		}
	}
	return validateGenerationInterfaceWithRegistry(registry, mode, interfaceType)
}

func (s *Service) validateGenerationInterface(mode string, interfaceType string) error {
	return validateGenerationInterfaceWithRegistry(s.protocolRegistry(), mode, interfaceType)
}

func validateGenerationInterfaceWithRegistry(registry *protocol.Registry, mode string, interfaceType string) error {
	interfaceType = strings.TrimSpace(interfaceType)
	if interfaceType == "" {
		return nil
	}
	adapter, ok := registry.Resolve(interfaceType)
	if !ok {
		return fmt.Errorf("接口类型 %s 未安装", interfaceType)
	}
	metadata := adapter.Metadata()
	if !metadata.Enabled || metadata.UnavailableReason != "" {
		return fmt.Errorf("接口类型 %s 当前不可用：%s", interfaceType, metadata.UnavailableReason)
	}
	if mode != "" && !protocolCapabilityMatches(metadata, protocol.Capability(mode)) {
		return fmt.Errorf("接口类型 %s 不支持%s生成", interfaceType, mode)
	}
	return nil
}

func protocolCapabilityMatches(metadata protocol.Metadata, capability protocol.Capability) bool {
	for _, item := range metadata.Categories {
		if item == capability {
			return true
		}
	}
	return false
}

// finishDeclarativeTextCreate 执行声明式文本协议的创建请求并归一结果。
// 文本任务的创建与最终结果在同一次请求完成：流式走 SSE 解析（executeProtocolCreateRequest
// 内部处理），非流式走普通请求后按插件 response 映射解析。SSE 原始字节不能交给
// ParseCreate 当 JSON 解析（上游如 DeepSeek /anthropic 的 thinking 流只在宿主解析器里
// 才能还原出正文）。
func finishDeclarativeTextCreate(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, request protocol.GenerationRequest, spec protocol.RequestSpec, policy videoPollPolicy) (map[string]interface{}, error) {
	data, streamedResult, err := executeProtocolCreateRequest(ctx, input, spec)
	if err != nil {
		return nil, err
	}
	// 流式由宿主解析器直接给出文本结果；创建即完成，立即归一。
	if streamedResult != nil {
		return finishProtocolResult(ctx, input.Config, input.Mode, "", streamedResult, policy)
	}
	var created protocol.CreateResult
	if parser, ok := adapter.(protocol.RequestAwareCreateParser); ok {
		created, err = parser.ParseCreateWithRequest(ctx, request, data)
	} else {
		created, err = adapter.ParseCreate(ctx, data)
	}
	if err != nil {
		return nil, err
	}
	taskID := created.TaskID
	if taskID == "" {
		extracted, extractErr := extractProviderTaskID(data)
		if extractErr != nil {
			return nil, extractErr
		}
		taskID = extracted
	}
	if created.Status == protocol.StatusFailed || created.Status == protocol.StatusCancelled {
		return nil, protocolTaskFailure(ctx, created.Status, created.Message, taskID)
	}
	// 文本任务创建即完成：Succeeded、或状态未识别但已解析出正文，直接归一结果。
	if created.Status == protocol.StatusSucceeded || (created.Result != nil && strings.TrimSpace(created.Result.Text) != "") {
		return finishProtocolResult(ctx, input.Config, input.Mode, taskID, created.Result, policy)
	}
	if taskID == "" {
		return nil, errors.New("声明式协议创建请求没有返回任务 ID")
	}
	// 创建已接受但正文未就绪：转入轮询等待结果。
	return nil, detachedProtocolPending(taskID, created.Stage, created.QueueAhead, 0)
}
