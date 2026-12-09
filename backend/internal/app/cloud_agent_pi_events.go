package app

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Canvas Event Handlers - 事件处理器

// handleMessageStart 处理消息开始事件
func (s *Service) handleMessageStart(userID, runID string, data map[string]any) (any, error) {
	// 记录消息开始
	slog.Debug("agent message_start", "run", runID)

	// 更新运行状态
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}

	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}

	// 标记正在生成响应
	state.IsGenerating = true

	if err := s.saveCloudAgentRuntimeState(userID, runID, &state); err != nil {
		return nil, err
	}

	return map[string]any{"ok": true}, nil
}

// handleMessageDelta 处理消息增量事件
func (s *Service) handleMessageDelta(userID, runID string, data map[string]any) (any, error) {
	delta, _ := data["delta"].(string)
	messageID, _ := data["messageId"].(string)
	slog.Debug("agent message_delta", "run", runID, "message_id", messageID, "len", len(delta))

	if kind, payload, ok := agentTimelineEvent("message_delta", data); ok {
		if err := s.broadcastAgentEvent(userID, runID, kind, payload); err != nil {
			slog.Warn("agent timeline event broadcast failed", "run", runID, "kind", kind, "error", err)
		}
	}

	return map[string]any{"ok": true}, nil
}

// handleMessageEnd 处理消息结束事件（关键修复点）
func (s *Service) handleMessageEnd(userID, runID string, data map[string]any) (any, error) {
	slog.Debug("agent message_end", "run", runID, "role", data["role"])

	// 检查消息角色，防止将用户消息误认为助手消息
	role, _ := data["role"].(string)
	if role == "user" {
		// 这是用户消息结束，不是助手响应，直接返回
		slog.Debug("agent message_end ignored", "run", runID, "role", "user")
		return map[string]any{"ok": true, "ignored": true, "reason": "user message"}, nil
	}

	// 只处理助手消息结束
	if role != "assistant" {
		slog.Debug("agent message_end ignored", "run", runID, "role", role)
		return map[string]any{"ok": true, "ignored": true, "reason": fmt.Sprintf("non-assistant role: %s", role)}, nil
	}

	// 更新运行状态
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}

	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}

	// 标记生成完成
	state.IsGenerating = false

	// 计数真实的助手响应
	state.PiAssistantResponses++

	slog.Debug("agent assistant response completed", "run", runID, "count", state.PiAssistantResponses)

	if err := s.saveCloudAgentRuntimeState(userID, runID, &state); err != nil {
		return nil, err
	}

	// 收尾事件把整段回复落成 assistant_message：前端用它把流式气泡定稿（streaming=false），
	// 续跑上下文与长期记忆回溯也只认这个事件（cloud_agent_continuation / memory_recall）。
	if kind, payload, ok := agentTimelineEvent("message_end", data); ok {
		if err := s.broadcastAgentEvent(userID, runID, kind, payload); err != nil {
			slog.Warn("agent timeline event broadcast failed", "run", runID, "kind", kind, "error", err)
		}
	}

	return map[string]any{"ok": true, "assistantResponses": state.PiAssistantResponses}, nil
}

// agentTimelineEvent 把运行时契约事件（contract.EventKind）翻译成前端时间线事件。
//
// 前端只渲染 assistant_delta / assistant_message（web/src/lib/canvas/cloud-agent-events.ts），
// 运行时词汇（message_delta / message_end）原样广播出去前端不认，回复等于没送达——
// 翻译只在这里做一处，两个 handler 共用。
//
// 返回 (事件类型, 载荷, 是否要发)。空正文、非助手角色、缺 messageId 的收尾事件都不发：
// 发出去只会开一个空气泡，或按 eventId 新开一条与流式气泡重复的气泡。
func agentTimelineEvent(kind string, data map[string]any) (string, map[string]any, bool) {
	switch kind {
	case "message_delta":
		delta, _ := data["delta"].(string)
		if delta == "" {
			return "", nil, false
		}
		messageID, _ := data["messageId"].(string)
		return "assistant_delta", map[string]any{"text": delta, "messageId": messageID}, true
	case "message_end":
		if role, _ := data["role"].(string); role != "assistant" {
			return "", nil, false
		}
		text, messageID := agentMessageEndText(data)
		if text == "" || messageID == "" {
			return "", nil, false
		}
		return "assistant_message", map[string]any{"text": text, "messageId": messageID}, true
	}
	return "", nil, false
}

// agentMessageEndText 从 message_end 事件里取出助手回复正文与消息 ID。
// 形状照运行时契约：{messageId, message: {role, content: [{type, text}]}}。
// 形状不符（缺 message 或 content 不是数组）返回空正文，调用方据此不发事件。
func agentMessageEndText(data map[string]any) (string, string) {
	message, ok := data["message"].(map[string]any)
	if !ok {
		return "", ""
	}
	messageID, _ := data["messageId"].(string)
	content, ok := message["content"].([]any)
	if !ok {
		return "", messageID
	}
	var builder strings.Builder
	for _, item := range content {
		part, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if text, ok := part["text"].(string); ok {
			builder.WriteString(text)
		}
	}
	return builder.String(), messageID
}

// handleError 处理错误事件
func (s *Service) handleError(userID, runID string, data map[string]any) (any, error) {
	errorMsg, _ := data["error"].(string)
	slog.Warn("agent runtime error", "run", runID, "error", errorMsg)

	// 更新运行状态为失败
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return nil, err
	}

	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}

	state.IsGenerating = false
	state.LastError = errorMsg

	if err := s.saveCloudAgentRuntimeState(userID, runID, &state); err != nil {
		return nil, err
	}

	return map[string]any{"ok": true}, nil
}

// saveCloudAgentRuntimeState persists only the Pi control fields changed by an
// event handler, merging them into the latest revision before checkpointing.
func (s *Service) saveCloudAgentRuntimeState(userID, runID string, state *cloudAgentRuntime) error {
	if state == nil {
		return fmt.Errorf("missing Agent runtime state")
	}
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			fresh, err := cloudAgentDecode(current)
			if err != nil {
				return err
			}
			fresh.IsGenerating = state.IsGenerating
			fresh.LastError = state.LastError
			fresh.PiAssistantResponses = state.PiAssistantResponses
			return cloudAgentSave(current, &fresh)
		})
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return repository.ErrCreationConflict
}

func (s *Service) broadcastAgentEvent(userID, runID, kind string, payload map[string]any) error {
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			state, err := cloudAgentDecode(current)
			if err != nil {
				return err
			}
			state.event(runID, kind, payload)
			return cloudAgentSave(current, &state)
		})
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return repository.ErrCreationConflict
}
