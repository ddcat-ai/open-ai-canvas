package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentPageObservationTimeout = 20 * time.Second

type CloudAgentPageControl struct {
	Label      string `json:"label"`
	Type       string `json:"type"`
	Executable bool   `json:"executable"`
}

type CloudAgentPageObservationRequest struct {
	CallID   string                  `json:"callId"`
	Action   string                  `json:"action"`
	Message  string                  `json:"message"`
	Controls []CloudAgentPageControl `json:"controls,omitempty"`
}

type cloudAgentPageObservation struct {
	CallID      string    `json:"callId"`
	Tool        string    `json:"tool"`
	RequestedAt time.Time `json:"requestedAt,omitempty"`
}

type CloudAgentPendingPageObservation struct {
	CallID    string         `json:"callId"`
	Tool      string         `json:"tool"`
	Action    string         `json:"action"`
	Arguments string         `json:"arguments,omitempty"`
	Result    map[string]any `json:"result,omitempty"`
}

func cloudAgentPageObservationCall(state *cloudAgentRuntime, callID string) (cloudAgentCall, bool) {
	if state == nil || callID == "" {
		return cloudAgentCall{}, false
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") != "assistant" {
			continue
		}
		for _, rawCall := range canonicalAgentToolCalls(message["tool_calls"]) {
			encoded, err := json.Marshal(rawCall)
			if err != nil {
				continue
			}
			var call cloudAgentCall
			if json.Unmarshal(encoded, &call) == nil && call.ID == callID {
				return call, true
			}
		}
	}
	return cloudAgentCall{}, false
}

func cloudAgentPageObservationResult(state *cloudAgentRuntime, callID string) map[string]any {
	if state == nil || callID == "" {
		return nil
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") != "tool" || stringField(message, "tool_call_id") != callID {
			continue
		}
		var result map[string]any
		if json.Unmarshal([]byte(stringField(message, "content")), &result) == nil && result != nil {
			return result
		}
	}
	return nil
}

func cloudAgentPendingPageObservationView(state *cloudAgentRuntime) *CloudAgentPendingPageObservation {
	if state == nil || state.PendingPageObservation == nil {
		return nil
	}
	pending := state.PendingPageObservation
	view := &CloudAgentPendingPageObservation{CallID: pending.CallID, Tool: pending.Tool}
	if call, ok := cloudAgentPageObservationCall(state, pending.CallID); ok {
		view.Arguments = call.Function.Arguments
	}
	view.Action, _ = cloudAgentPageObservationAction(state, pending.CallID)
	view.Result = cloudAgentPageObservationResult(state, pending.CallID)
	return view
}

func cloudAgentPageObservationRequired(call cloudAgentCall, result any) bool {
	fields, ok := result.(map[string]any)
	if !ok || fields["cacheReplay"] == true {
		return false
	}
	if call.Function.Name == agenttool.WorkspaceCanvasCreate {
		_, hasDestination := fields["destination"]
		return hasDestination
	}
	if fields["status"] != "requested" {
		return false
	}
	if call.Function.Name == agenttool.WorkspaceOpen || call.Function.Name == agenttool.DramaOpenView || call.Function.Name == agenttool.DramaProjectCreate {
		_, hasDestination := fields["destination"]
		return hasDestination
	}
	return call.Function.Name == agenttool.WorkspaceControl || call.Function.Name == agenttool.WorkspaceFormAction
}

func cloudAgentPageObservationRecorded(state *cloudAgentRuntime, callID string) bool {
	if state == nil || callID == "" {
		return false
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") == "user" && stringField(message, "pageObservationCallId") == callID {
			return true
		}
	}
	return false
}

func cloudAgentPageObservationAction(state *cloudAgentRuntime, callID string) (string, bool) {
	if state == nil || callID == "" {
		return "", false
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") != "assistant" {
			continue
		}
		for _, rawCall := range canonicalAgentToolCalls(message["tool_calls"]) {
			encoded, err := json.Marshal(rawCall)
			if err != nil {
				continue
			}
			var call cloudAgentCall
			if json.Unmarshal(encoded, &call) != nil || call.ID != callID {
				continue
			}
			var args map[string]any
			if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
				return "", false
			}
			if call.Function.Name == agenttool.WorkspaceFormAction {
				return "form", true
			}
			if call.Function.Name == agenttool.WorkspaceOpen || call.Function.Name == agenttool.WorkspaceCanvasCreate || call.Function.Name == agenttool.DramaOpenView || call.Function.Name == agenttool.DramaProjectCreate {
				return "navigate", true
			}
			if call.Function.Name == agenttool.WorkspaceControl {
				action, _ := args["action"].(string)
				return action, action != ""
			}
		}
	}
	return "", false
}

func validateCloudAgentPageObservation(request CloudAgentPageObservationRequest, expectedAction string) error {
	request.CallID = strings.TrimSpace(request.CallID)
	request.Action = strings.TrimSpace(request.Action)
	request.Message = strings.TrimSpace(request.Message)
	if request.CallID == "" || utf8.RuneCountInString(request.CallID) > 160 || !utf8.ValidString(request.CallID) {
		return BadAuthRequest("页面回执标识无效")
	}
	if request.Action != expectedAction {
		return BadAuthRequest("页面回执动作与原始页面请求不一致")
	}
	if request.Message == "" || utf8.RuneCountInString(request.Message) > 4000 || !utf8.ValidString(request.Message) || strings.ContainsRune(request.Message, 0) {
		return BadAuthRequest("页面回执内容无效")
	}
	if len(request.Controls) > 100 {
		return BadAuthRequest("页面控件回执过多")
	}
	for _, control := range request.Controls {
		if strings.TrimSpace(control.Label) == "" || utf8.RuneCountInString(control.Label) > 200 || !utf8.ValidString(control.Label) {
			return BadAuthRequest("页面控件名称无效")
		}
		if utf8.RuneCountInString(control.Type) > 40 || !utf8.ValidString(control.Type) {
			return BadAuthRequest("页面控件类型无效")
		}
	}
	return nil
}

func pageObservationContent(request CloudAgentPageObservationRequest) string {
	body, _ := json.Marshal(map[string]any{
		"source":   "browser",
		"action":   request.Action,
		"message":  request.Message,
		"controls": request.Controls,
	})
	return "【页面回执】" + string(body)
}

func (s *Service) ObserveCloudAgentPage(userID, runID string, request CloudAgentPageObservationRequest) error {
	request.CallID = strings.TrimSpace(request.CallID)
	request.Action = strings.TrimSpace(request.Action)
	request.Message = strings.TrimSpace(request.Message)
	if _, _, err := s.cloudAgentTask(userID, runID); err != nil {
		return err
	}
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		state, err := cloudAgentDecode(run)
		if err != nil {
			return err
		}
		if cloudAgentPageObservationRecorded(&state, request.CallID) {
			return nil
		}
		if state.PendingPageObservation == nil || state.PendingPageObservation.CallID != request.CallID {
			return BadAuthRequest("当前运行没有等待这条页面回执")
		}
		expectedAction, ok := cloudAgentPageObservationAction(&state, request.CallID)
		if !ok {
			return BadAuthRequest("页面回执找不到对应的原始操作")
		}
		if err := validateCloudAgentPageObservation(request, expectedAction); err != nil {
			return err
		}
		observation := map[string]any{
			"status":  "observed",
			"control": map[string]any{"action": request.Action},
			"message": request.Message,
		}
		if len(request.Controls) > 0 {
			observation["controls"] = request.Controls
		}
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			current.Status = "running"
			state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{
				"role":                     "user",
				"content":                  pageObservationContent(request),
				cloudAgentContextSourceKey: "browser_page_observation",
				"pageObservationCallId":    request.CallID,
			})
			state.PendingPageObservation = nil
			state.event(runID, "page_observation", map[string]any{
				"toolName": callToolNameForPageObservation(&state, request.CallID),
				"callId":   request.CallID,
				"result":   observation,
				"text":     request.Message,
			})
			return cloudAgentSave(current, &state)
		})
		if errors.Is(err, repository.ErrCreationConflict) {
			continue
		}
		if err != nil {
			return err
		}
		if s.disablePiRuntime {
			s.wakeCloudAgentScheduler()
		} else {
			s.resumeCloudAgentPi(userID, runID)
		}
		return nil
	}
	return repository.ErrCreationConflict
}

func cloudAgentPageObservationExpired(run *model.CloudAgentExecution, state *cloudAgentRuntime, now time.Time) bool {
	if run == nil || state == nil || run.Status != "waiting_user" || state.PendingPageObservation == nil {
		return false
	}
	requestedAt := state.PendingPageObservation.RequestedAt
	if requestedAt.IsZero() {
		requestedAt = run.UpdatedAt
	}
	return !requestedAt.IsZero() && now.Sub(requestedAt) >= cloudAgentPageObservationTimeout
}

func (s *Service) expireCloudAgentPageObservation(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil || state.PendingPageObservation == nil {
		return nil
	}
	message := "页面操作超过等待时间，未收到浏览器回执，未确认操作完成"
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if current.Status != "waiting_user" {
			return nil
		}
		current.Status = "failed"
		current.FailureMessage = message
		state.PendingPageObservation = nil
		// 收尾路径同样过 policy：结论以事件写回，形态与完成 / 失败两处一致。
		s.cloudAgentRecordVerdict(run.ID, state, false, message)
		state.event(run.ID, "page_observation_timeout", map[string]any{"text": message, "reason": "browser_receipt_timeout"})
		return cloudAgentSave(current, state)
	})
}

func callToolNameForPageObservation(state *cloudAgentRuntime, callID string) string {
	if state == nil {
		return agenttool.WorkspaceControl
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") != "assistant" {
			continue
		}
		for _, rawCall := range canonicalAgentToolCalls(message["tool_calls"]) {
			encoded, err := json.Marshal(rawCall)
			if err != nil {
				continue
			}
			var call cloudAgentCall
			if json.Unmarshal(encoded, &call) == nil && call.ID == callID {
				return call.Function.Name
			}
		}
	}
	return agenttool.WorkspaceControl
}
