package skills

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CommerceSkillOption deliberately omits instructions, files and management fields.
type CommerceSkillOption struct {
	SkillID     string `json:"skillId"`
	SkillName   string `json:"skillName"`
	VersionID   string `json:"versionId"`
	ContentHash string `json:"contentHash"`
}

// CommerceSkillSnapshot is only consumed inside the server's commerce planner.
// It is not a general skill-content API or an administrator impersonation.
type CommerceSkillSnapshot struct {
	CommerceSkillOption
	service  *Service
	snapshot *skillPackageSnapshot
}

func (s *Service) commerceSkill(userID, id string) (*model.Skill, error) {
	if _, err := s.IsAdministrator(userID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, kernel.BadAuthRequest("技能 ID 不能为空")
	}
	skill, err := s.repo.Skill(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.Forbidden("技能不可用于当前账号策划")
	}
	if err != nil {
		return nil, err
	}
	if skill.Status != skillStatusEnabled || (skill.IsPrivate && skill.OwnerID != userID) {
		return nil, kernel.Forbidden("技能不可用于当前账号策划")
	}
	if skill.OwnerID != userID {
		state, err := s.repo.UserSkillState(userID, id)
		if err != nil {
			return nil, err
		}
		if state == nil || !state.Added {
			return nil, kernel.Forbidden("只能使用当前账号已安装的技能")
		}
	}
	return skill, nil
}

func commerceSkillOption(skill *model.Skill) CommerceSkillOption {
	return CommerceSkillOption{SkillID: skill.ID, SkillName: skill.Name, VersionID: skill.CurrentVersionID, ContentHash: skill.ContentHash}
}

func (s *Service) CommerceSkillOptions(userID string) ([]CommerceSkillOption, error) {
	if _, err := s.IsAdministrator(userID); err != nil {
		return nil, err
	}
	result := []CommerceSkillOption{}
	for offset := 0; ; offset += 100 {
		items, _, err := s.repo.Skills(repository.SkillListFilter{UserID: userID, Scope: "mine", Limit: 100, Offset: offset})
		if err != nil {
			return nil, err
		}
		for i := range items {
			result = append(result, commerceSkillOption(&items[i]))
		}
		if len(items) < 100 {
			return result, nil
		}
	}
}

func (s *Service) ResolveCommerceSkill(userID, id string) (*CommerceSkillSnapshot, error) {
	skill, err := s.commerceSkill(userID, id)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.skillPackageSnapshot(skill)
	if err != nil {
		return nil, err
	}
	option := commerceSkillOption(skill)
	option.VersionID, option.ContentHash = snapshot.version.ID, snapshot.version.ContentHash
	return &CommerceSkillSnapshot{CommerceSkillOption: option, service: s, snapshot: snapshot}, nil
}

func (s *CommerceSkillSnapshot) Files() []SkillPackageFileItem {
	result := make([]SkillPackageFileItem, 0, len(s.snapshot.files))
	for _, file := range s.snapshot.files {
		result = append(result, skillFileItem(file))
	}
	return result
}

func (s *CommerceSkillSnapshot) ReadText(path string) (*SkillPackageFileContent, error) {
	return s.service.skillPackageFileContent(s.snapshot, path)
}

func (s *Service) ValidateCommerceSkill(userID string, expected *CommerceSkillSnapshot) error {
	current, err := s.ResolveCommerceSkill(userID, expected.SkillID)
	if err != nil {
		return err
	}
	if current.VersionID != expected.VersionID || current.ContentHash != expected.ContentHash {
		return &kernel.AppError{Status: 409, Code: 409, Message: "技能版本已变化，请重新策划"}
	}
	return nil
}
