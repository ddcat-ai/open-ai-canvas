package app

import (
	"crypto/sha256"
	"encoding/hex"
)

// Skills Configuration Builders

// buildSkillManifests 构建 Skills 清单（传递给 Pi）
func (s *Service) buildSkillManifests(skills []cloudAgentSkill) []map[string]any {
	if len(skills) == 0 {
		return []map[string]any{}
	}

	manifests := make([]map[string]any, 0, len(skills))
	for _, skill := range skills {
		manifest := map[string]any{
			"name":        skill.Name,
			"enabled":     true,
			"description": skill.Description,
			"version":     skill.Version,
			"hash":        skill.Hash,
			"instruction": skill.Instruction,
			"files":       skill.Files,
		}

		manifests = append(manifests, manifest)
	}

	return manifests
}

// buildCompactionStrategy 构建压缩策略
func (s *Service) buildCompactionStrategy(userID, canvasID string, budgets ...cloudAgentContextBudget) map[string]any {
	budget := defaultCloudAgentContextBudget()
	if len(budgets) > 0 {
		budget = budgets[0]
	}
	compactAt := budget.CompactAtTokens
	if compactAt <= 0 || compactAt >= budget.ContextWindowTokens {
		compactAt = budget.ContextWindowTokens * 80 / 100
	}
	keepRecentTokens := min(20_000, max(1_024, budget.ContextWindowTokens/6))
	keepRecentTokens = min(keepRecentTokens, max(512, compactAt/2))
	return map[string]any{
		"enabled":          true,
		"reserveTokens":    budget.ContextWindowTokens - compactAt,
		"keepRecentTokens": keepRecentTokens,
	}
}

// hashContentSHA256 使用 SHA256 计算内容哈希
func hashContentSHA256(content string) string {
	hash := sha256.Sum256([]byte(content))
	return hex.EncodeToString(hash[:])
}
