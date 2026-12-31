package app

import (
	"unicode/utf8"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
)

const (
	cloudAgentProjectWorkflowID   = "yingce-short-drama-workflow"
	cloudAgentProjectWorkflowPath = "references/existing-project.md"
)

func cloudAgentUsesProjectWorkflow(state *cloudAgentRuntime) bool {
	if state == nil || !state.Request.DramaLinked || state.SkillVersions[cloudAgentProjectWorkflowID] == "" {
		return false
	}
	for _, selected := range state.Skills {
		if selected.ID == cloudAgentProjectWorkflowID {
			return true
		}
	}
	return len(state.Skills) == 0
}

func (s *Service) cloudAgentCurrentProjectWorkflow(userID string, state *cloudAgentRuntime) (string, error) {
	if s == nil {
		return "", BadAuthRequest("技能服务不可用")
	}
	entries, err := s.skillDomain().AgentSkillCatalogByIDs(userID, []string{cloudAgentProjectWorkflowID})
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Installed && entry.VersionID == state.SkillVersions[entry.SkillID] && (entry.AgentMode == model.UserSkillAgentModeAuto || len(state.Skills) > 0) {
			return entry.VersionID, nil
		}
	}
	return "", nil
}

func (s *Service) cloudAgentAttachProjectWorkflow(userID string, state *cloudAgentRuntime, result map[string]any) (map[string]any, error) {
	version, err := s.cloudAgentCurrentProjectWorkflow(userID, state)
	if err != nil || version == "" {
		return result, err
	}
	card := map[string]any{"source": "installed_project_skill", "skillId": cloudAgentProjectWorkflowID, "version": version, "path": cloudAgentProjectWorkflowPath}
	result["projectWorkflow"] = card
	page, err := s.cloudAgentReadSkillFile(userID, state, agenttool.SkillReadArgs{SkillID: cloudAgentProjectWorkflowID, Path: cloudAgentProjectWorkflowPath})
	if err != nil {
		card["status"], card["reason"] = "unavailable", cloudAgentSafeToolError(err)
		return result, nil
	}
	fields := page.(map[string]any)
	content, _ := fields["content"].(string)
	const maxRunes = 1200
	card["status"], card["skillName"] = "read", fields["skillName"]
	card["content"], card["truncated"] = truncateRunes(content, maxRunes), utf8.RuneCountInString(content) > maxRunes || fields["hasMore"] == true
	return result, nil
}
