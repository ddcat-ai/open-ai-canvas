package app

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
)

func isPromptProtectedMediaTask(task model.Task) bool {
	return task.Type == "canvas_image" || strings.HasPrefix(task.Type, "image_") || isVideoTaskType(task.Type) || task.WorkbenchKind == model.WorkbenchKindImage || task.WorkbenchKind == model.WorkbenchKindVideo
}

func taskPromptIsHidden(task model.Task) bool {
	if task.PromptHidden {
		return true
	}
	var input struct {
		Metadata map[string]json.RawMessage `json:"metadata"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) != nil {
		return false
	}
	for _, key := range []string{"ecommerceProjectId", "videoReplicationProjectId", "videoReplicationRunId", "videoReplicationOutputId"} {
		var value string
		if json.Unmarshal(input.Metadata[key], &value) == nil && strings.TrimSpace(value) != "" {
			return true
		}
	}
	var source string
	_ = json.Unmarshal(input.Metadata["source"], &source)
	return source == "ecommerce-agent" || source == "ecommerce-video-agent"
}

func (s *Service) applyTaskPromptVisibility(task *model.Task) error {
	tasks := []model.Task{*task}
	if err := s.applyTasksPromptVisibility(task.UserID, tasks); err != nil {
		return err
	}
	task.PromptHidden = tasks[0].PromptHidden
	return nil
}

func (s *Service) applyTasksPromptVisibility(userID string, tasks []model.Task) error {
	var ids []string
	for i := range tasks {
		tasks[i].PromptHidden = taskPromptIsHidden(tasks[i])
		if !tasks[i].PromptHidden && tasks[i].ProjectID != "" {
			ids = append(ids, tasks[i].ProjectID)
		}
	}
	owned, err := s.repo.EcommerceProjectIDsForUser(userID, uniqueNonEmpty(ids))
	if err != nil {
		return err
	}
	for i := range tasks {
		if owned[tasks[i].ProjectID] {
			tasks[i].PromptHidden = true
		}
	}
	return nil
}

// Keep only routing identities and already-filtered workbench controls. Do not
// reuse this projection for persisted worker inputs or administrator diagnostics.
func protectedTaskInputJSON(raw string) string {
	var input map[string]any
	if json.Unmarshal([]byte(raw), &input) != nil {
		return ""
	}
	public := map[string]any{}
	for _, key := range []string{"mode", "workflowStepId", "domainProjectId", "assetVersionId", "resourceId", "mediaType", "role"} {
		if value, ok := input[key].(string); ok {
			public[key] = value
		}
	}
	metadata, _ := input["metadata"].(map[string]any)
	safe := map[string]any{}
	for _, key := range []string{"source", "ecommerceProjectId", "videoReplicationProjectId", "videoReplicationRunId", "videoReplicationOutputId", "videoEditOperation", "workbenchKind", "workbenchToolId", "workbenchPresetId", "nodeId", "conversationId", "messageId", "domainProjectId", "chapterId", "shotId", "shotRevisionId", "workflowStepId", "artifactType", "batchId"} {
		if value, ok := metadata[key].(string); ok && len(value) <= 160 {
			safe[key] = value
		}
	}
	if wb := publicWorkbenchInput(input); wb != nil {
		public["workbench"] = wb
		safe["workbench"] = wb
	}
	public["metadata"] = safe
	rawPublic, err := json.Marshal(public)
	if err != nil {
		return ""
	}
	return string(rawPublic)
}

func protectedTaskResultJSON(raw string) string {
	if raw == "" {
		return ""
	}
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return ""
	}
	stripTaskPromptFields(value)
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func stripTaskPromptFields(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			if strings.Contains(normalized, "prompt") || normalized == "instructions" || normalized == "messages" || normalized == "provideroptions" || normalized == "config" {
				delete(typed, key)
				continue
			}
			stripTaskPromptFields(item)
		}
	case []any:
		for _, item := range typed {
			stripTaskPromptFields(item)
		}
	}
}
