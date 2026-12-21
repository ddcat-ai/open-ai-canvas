package app

import (
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

// RequireSkillAccess shares the skill domain's current database-backed user authorization.
func (s *Service) RequireSkillAccess(userID string) error {
	return s.skillDomain().RequireSkillAccess(userID)
}

// RequireSkillAdministrator is the management boundary for skill administration.
func (s *Service) RequireSkillAdministrator(userID string) error {
	return s.skillDomain().RequireAdministrator(userID)
}

// CloudAgentSkillCapabilities never derives skill access from client flags or cached roles.
func (s *Service) CloudAgentSkillCapabilities(userID string) (bool, []string, error) {
	if err := s.RequireSkillAccess(userID); err != nil {
		return false, nil, err
	}
	isAdmin, err := s.skillDomain().IsAdministrator(userID)
	if err != nil {
		return false, nil, err
	}
	return true, cloudAgentSupportedToolNamesForRole(isAdmin), nil
}

func cloudAgentSupportedToolNamesForRole(isAdmin bool) []string {
	names := CloudAgentSupportedToolNames()
	if isAdmin {
		return names
	}
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		policy, known := agenttool.Get(name)
		if known && policy.RequiresWorkspaceAdmin {
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered
}

func cloudAgentIsSkillTool(name string) bool {
	name = strings.TrimSpace(strings.TrimPrefix(name, "functions."))
	return strings.HasPrefix(name, "skill_") || name == "skills_load"
}

func cloudAgentRequireSkillToolAccess(repo *repository.Repository, userID, name string, services ...*Service) error {
	if !cloudAgentIsSkillTool(name) {
		return nil
	}
	if repo == nil {
		if service := cloudAgentToolService(services); service != nil {
			repo = service.repo
		}
	}
	if repo == nil {
		return kernel.Forbidden("无法确认技能使用权限")
	}
	return skills.New(repo, "", nil).RequireSkillAccess(userID)
}

func (s *Service) cloudAgentDecodeForExecution(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
	state, err := cloudAgentDecodeForExecution(run)
	if err != nil {
		return state, err
	}
	if err := s.RequireSkillAccess(run.UserID); err != nil {
		return state, err
	}
	if err := s.refreshCloudAgentRoleAuthorization(run.UserID, &state); err != nil {
		return state, err
	}
	return state, nil
}

func (s *Service) refreshCloudAgentRoleAuthorization(userID string, state *cloudAgentRuntime) error {
	if state == nil || !state.Request.WorkspaceAdmin {
		return nil
	}
	isAdmin, err := s.skillDomain().IsAdministrator(userID)
	if err != nil {
		return err
	}
	if isAdmin {
		return nil
	}
	state.Request.WorkspaceAdmin = false
	state.Canonical.Tools = cloudAgentToolsWithoutWorkspaceAdmin(state.Canonical.Tools)
	return nil
}

func cloudAgentToolsWithoutWorkspaceAdmin(tools []map[string]interface{}) []map[string]interface{} {
	filtered := make([]map[string]interface{}, 0, len(tools))
	for _, tool := range tools {
		function, _ := tool["function"].(map[string]interface{})
		policy, known := agenttool.Get(stringValue(function["name"]))
		if known && policy.RequiresWorkspaceAdmin {
			continue
		}
		filtered = append(filtered, tool)
	}
	return filtered
}
