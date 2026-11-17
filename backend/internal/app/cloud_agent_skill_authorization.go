package app

import (
	"yingce/backend/internal/model"
)

// RequireSkillAdministrator shares the skill domain's current database-backed authorization.
// It is the single boundary for skill writes: install, add/remove, edit, delete, upload,
// sync, category management and the admin skill console.
func (s *Service) RequireSkillAdministrator(userID string) error {
	return s.skillDomain().RequireAdministrator(userID)
}

// RequireSkillReader shares the skill domain's minimal read boundary: any active logged-in
// user may browse and use platform-public skills or skills they added themselves. Private
// ownership checks stay in the skill domain (visibleSkill) and are not bypassed here.
func (s *Service) RequireSkillReader(userID string) error {
	return s.skillDomain().RequireReader(userID)
}

// cloudAgentDecodeForExecution decodes a persisted run exactly once for execution paths;
// authorization stays at the request boundary and in per-skill ownership checks.
func (s *Service) cloudAgentDecodeForExecution(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
	return cloudAgentDecodeForExecution(run)
}
