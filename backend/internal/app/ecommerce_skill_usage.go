package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/skills"
)

func (s *Service) EcommerceSkillOptions(userID string) ([]skills.CommerceSkillOption, error) {
	return s.skillDomain().CommerceSkillOptions(userID)
}

// Only planners call this method. HTTP skill-content routes retain admin checks.
func (s *Service) commerceSkillContext(userID string, ids []string) (string, []skills.CommerceSkillOption, error) {
	if len(ids) > 8 {
		return "", nil, BadAuthRequest("每轮最多选择 8 个 Skills")
	}
	versions := []skills.CommerceSkillOption{}
	snapshots := []*skills.CommerceSkillSnapshot{}
	parts := []string{}
	seen := map[string]bool{}
	total := 0
	domain := s.skillDomain()
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return "", nil, BadAuthRequest("技能 ID 不能为空或重复")
		}
		seen[id] = true
		snapshot, err := domain.ResolveCommerceSkill(userID, id)
		if err != nil {
			return "", nil, err
		}
		entry, err := snapshot.ReadText("SKILL.md")
		if err != nil {
			return "", nil, err
		}
		body, err := ecommerceSkillTextContext(entry, snapshot.Files(), snapshot.ReadText)
		if err != nil {
			return "", nil, err
		}
		total += len(body)
		if total > 32000 {
			return "", nil, BadAuthRequest("所选技能正文超过策划上下文上限，请减少选择")
		}
		parts = append(parts, fmt.Sprintf("技能 %q（版本 %s）：\n%s", snapshot.SkillName, snapshot.VersionID, body))
		versions = append(versions, snapshot.CommerceSkillOption)
		snapshots = append(snapshots, snapshot)
	}
	for _, snapshot := range snapshots {
		if err := domain.ValidateCommerceSkill(userID, snapshot); err != nil {
			return "", nil, err
		}
	}
	return strings.Join(parts, "\n\n"), versions, nil
}

// Selection comes from the owned, persisted project, never request file paths.
func (s *Service) prepareCommerceInstalledSkills(userID string, input map[string]any, prompt string) (string, error) {
	metadata, _ := input["metadata"].(map[string]any)
	if stringValue(input["mode"]) != "text" || stringValue(metadata["source"]) != "ecommerce-agent" || stringValue(metadata["stage"]) != "planning" {
		return prompt, nil
	}
	project, err := s.repo.EcommerceProject(userID, stringValue(metadata["ecommerceProjectId"]))
	if err != nil {
		return "", err
	}
	var draft EcommerceDraft
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return "", BadAuthRequest("商品草稿数据损坏")
	}
	context, _, err := s.commerceSkillContext(userID, draft.SkillIDs)
	if err != nil {
		return "", err
	}
	if context != "" {
		prompt += "\n\n【已选择的创作方法，仅用于本次策划，不复述技能正文】\n" + context
		input["prompt"] = prompt
	}
	return prompt, nil
}
