package app

import (
	"fmt"
	"strings"
)

// Read only packaged text references. Skills provide creative methods, never executable tools.
func (s *Service) ecommerceSkillContext(userID, id string, entry *SkillPackageFileContent) (string, error) {
	listing, err := s.SkillPackageFiles(userID, id)
	if err != nil {
		return "", err
	}
	return ecommerceSkillTextContext(entry, listing, func(name string) (*SkillPackageFileContent, error) {
		return s.SkillPackageFile(userID, id, name)
	})
}

func ecommerceSkillTextContext(entry *SkillPackageFileContent, listing []SkillPackageFileItem, read func(string) (*SkillPackageFileContent, error)) (string, error) {
	if entry.Binary || strings.TrimSpace(entry.Content) == "" {
		return "", BadAuthRequest("技能缺少可读取的 SKILL.md")
	}
	queue := []string{"SKILL.md"}
	files := make(map[string]bool, len(listing))
	for _, file := range listing {
		files[file.Path] = true
	}
	seen := map[string]bool{"SKILL.md": true}
	parts := []string{}
	total := 0
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		file := entry
		if name != "SKILL.md" {
			var err error
			file, err = read(name)
			if err != nil {
				return "", BadAuthRequest("Skill 引用的文本无法读取：" + name + "，请检查技能包")
			}
		}
		if file.Binary {
			return "", BadAuthRequest("Skill 引用必须为文本：" + name)
		}
		body := strings.TrimSpace(file.Content)
		total += len(body)
		if total > 32000 {
			return "", BadAuthRequest("Skill 及引用正文超过策划上下文上限，请精简技能包")
		}
		parts = append(parts, fmt.Sprintf("文件 %s：\n%s", name, body))
		for _, ref := range skillTextReferences(name, body, files) {
			if seen[ref] {
				continue
			}
			if len(seen) >= 12 {
				return "", BadAuthRequest("Skill 引用超过 12 个文本文件，请精简策划方法")
			}
			seen[ref] = true
			queue = append(queue, ref)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}
