package app

import (
	"embed"
	"encoding/json"
	"regexp"
	"strings"
	"yingce/backend/internal/skills"
)

// Templates in the gallery and entries in the creative picker share a content ID.
type StudioCatalog struct {
	Creatives []StudioEntry `json:"creatives"`
	Skills    []StudioEntry `json:"skills"`
	Hooks     []StudioEntry `json:"hooks"`
	Styles    []StudioEntry `json:"styles"`
}

type StudioEntry struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Category    string   `json:"category"`
	Note        string   `json:"note"`
	Guidance    string   `json:"guidance"`
	Tags        []string `json:"tags,omitempty"`
	FeaturedFor []string `json:"featuredFor,omitempty"`
	CoverLayout string   `json:"coverLayout,omitempty"`
	Disabled    bool     `json:"disabled,omitempty"`
	Mode        string   `json:"mode,omitempty"`
	Seed        string   `json:"seed,omitempty"`
	Slots       []string `json:"slots,omitempty"`
}

//go:embed studio_catalog.json
var studioCatalogDefaults []byte

//go:embed studio_skills/*/SKILL.md
var studioSkillPackages embed.FS
var studioEntryID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}$`)

func (s *Service) StudioCatalog() (*StudioCatalog, error) {
	var catalog StudioCatalog
	if err := json.Unmarshal(studioCatalogDefaults, &catalog); err != nil {
		return nil, err
	}
	for n := range catalog.Skills {
		entry := &catalog.Skills[n]
		body, err := studioSkillPackages.ReadFile("studio_skills/" + entry.ID + "/SKILL.md")
		if err != nil {
			return nil, err
		}
		entry.Guidance, err = skills.SkillInstructions(body, entry.ID)
		if err != nil {
			return nil, err
		}
	}
	return &catalog, nil
}

func (catalog *StudioCatalog) analysisContext(p viralStudioChoices) (string, error) {
	var result []string
	for _, pick := range []struct {
		name, id string
		entries  []StudioEntry
	}{
		{"模板", p.Template, catalog.Creatives}, {"技能", p.Skill, catalog.Skills}, {"创意", p.Creative, catalog.Creatives}, {"Hook", p.Hook, catalog.Hooks}, {"风格", p.Style, catalog.Styles},
	} {
		if pick.id == "" {
			continue
		}
		found := false
		for _, e := range pick.entries {
			if e.ID != pick.id || e.Disabled {
				continue
			}
			result = append(result, pick.name+" ["+e.ID+"] "+e.Label+"\n"+e.Guidance)
			if pick.name == "技能" {
				result = append(result, "技能任务："+e.Seed+"\n技能默认输出："+e.Mode)
			}
			if pick.name == "风格" && e.ID == scienceCommerceID && p.Skill != e.ID {
				rules, err := catalog.analysisContext(viralStudioChoices{Skill: e.ID})
				if err != nil {
					return "", err
				}
				result = append(result, rules)
			}
			found = true
			break
		}
		if !found {
			return "", BadAuthRequest("所选" + pick.name + "已停用或删除，请重新选择")
		}
	}
	return strings.Join(result, "\n\n"), nil
}
