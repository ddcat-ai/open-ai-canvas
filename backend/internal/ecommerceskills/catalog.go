package ecommerceskills

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
)

//go:generate python3 refresh_seeds.py
//go:embed catalog.json packages/*/SKILL.md licenses/*.txt
var managedFiles embed.FS

type ManagedSkill struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Group        string   `json:"group"`
	Domain       string   `json:"domain"`
	Version      string   `json:"version"`
	SourceURL    string   `json:"sourceUrl"`
	SourceRef    string   `json:"sourceRef,omitempty"`
	SourceSubdir string   `json:"sourceSubdir,omitempty"`
	SourceCommit string   `json:"sourceCommit"`
	SourcePath   string   `json:"sourcePath"`
	SourceSHA256 string   `json:"sourceSha256"`
	License      string   `json:"license"`
	Origin       string   `json:"origin"`
	Types        []string `json:"types"`
	Categories   []string `json:"categories"`
	RootIDs      []string `json:"rootIds"`
	Platforms    []string `json:"platforms"`
	Modes        []string `json:"modes"`
	Terms        []string `json:"terms"`
	NeedsPeople  bool     `json:"needsPeople"`
	NeedsSpecs   bool     `json:"needsSpecs"`
	NeedsText    bool     `json:"needsText"`
	RequireTerms bool     `json:"requireTerms"`
	PureProduct  bool     `json:"pureProduct"`
	Priority     int      `json:"priority"`
	Method       string   `json:"method"`
	ImageRule    string   `json:"imageRule"`
	Review       string   `json:"review"`
	Input        string   `json:"input,omitempty"`
	Output       string   `json:"output,omitempty"`
	ContentHash  string   `json:"contentHash"`
	Instructions string   `json:"instructions"`
	sections     []string
	licenseHash  string
}

var managedOnce sync.Once
var managedCatalog []ManagedSkill

func ManagedCatalog() []ManagedSkill {
	managedOnce.Do(func() { managedCatalog = loadManagedCatalog() })
	return append([]ManagedSkill(nil), managedCatalog...)
}

func loadManagedCatalog() []ManagedSkill {
	raw, err := managedFiles.ReadFile("catalog.json")
	if err != nil {
		panic(err)
	}
	var manifest struct {
		Sources map[string]struct {
			Repo, Ref, Commit, LicenseSHA256 string
		}
		Skills []struct {
			ManagedSkill
			Source   string
			Sections []string
		}
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		panic(err)
	}
	for _, source := range manifest.Sources {
		license, err := managedFiles.ReadFile("licenses/" + strings.ReplaceAll(source.Repo, "/", "--") + ".txt")
		if err != nil || methodDigest(license) != source.LicenseSHA256 {
			panic("电商技能许可校验失败：" + source.Repo)
		}
	}
	result := make([]ManagedSkill, 0, len(manifest.Skills))
	for _, spec := range manifest.Skills {
		source := manifest.Sources[spec.Source]
		skill := spec.ManagedSkill
		skill.SourceURL, skill.SourceRef, skill.SourceSubdir = "https://github.com/"+source.Repo, source.Ref, path.Dir(skill.SourcePath)
		skill.License, skill.Origin, skill.sections, skill.licenseHash = "MIT", "github-curated", spec.Sections, source.LicenseSHA256
		for _, values := range []*[]string{&skill.Types, &skill.Terms, &skill.Categories, &skill.Platforms, &skill.Modes, &skill.RootIDs} {
			if *values == nil {
				*values = []string{}
			}
		}
		body, err := managedFiles.ReadFile("packages/" + skill.ID + "/SKILL.md")
		if err != nil {
			panic(err)
		}
		if methodDigest(body) != skill.SourceSHA256 {
			panic("电商技能离线快照校验失败：" + skill.ID)
		}
		skill, err = skill.WithSource(body, source.Commit)
		if err != nil {
			panic(err)
		}
		result = append(result, skill)
	}
	return result
}

type ManagedInput struct {
	Category, Text, ImageType, Platform, ReferenceMode, Style string
	RootID                                                    string
	ReferenceRoles                                            []string
	PeopleAllowed, NoText, HasSpecs                           bool
}

type ManagedInvocation struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	ContentHash string `json:"contentHash"`
	SourceURL   string `json:"sourceUrl"`
	Reason      string `json:"reason"`
	ImageRule   string `json:"imageRule"`
}

func includes(list []string, value string) bool {
	for _, entry := range list {
		if entry == value {
			return true
		}
	}
	return false
}

// SelectManaged loads only enabled, applicable methods. A setting changes new
// planning requests; an admitted task keeps its versioned execution snapshot.
func SelectManaged(input ManagedInput, enabled map[string]bool) ([]ManagedInvocation, string) {
	return SelectCatalog(input, enabled, ManagedCatalog())
}

func SelectCatalog(input ManagedInput, enabled map[string]bool, catalog []ManagedSkill) ([]ManagedInvocation, string) {
	type candidate struct {
		skill  ManagedSkill
		score  int
		reason string
	}
	var candidates []candidate
	text := strings.ToLower(input.Text + " " + input.Style)
	for _, skill := range catalog {
		if value, set := enabled[skill.ID]; set && !value {
			continue
		}
		if skill.NeedsPeople && !input.PeopleAllowed || skill.NeedsText && input.NoText || skill.NeedsSpecs && !input.HasSpecs {
			continue
		}
		if (input.ImageType == "white" || input.ImageType == "three-view") && !skill.PureProduct {
			continue
		}
		if len(skill.Types) > 0 && !includes(skill.Types, input.ImageType) {
			continue
		}
		if len(skill.Categories) > 0 && !includes(skill.Categories, input.Category) {
			continue
		}
		if len(skill.RootIDs) > 0 && !includes(skill.RootIDs, input.RootID) {
			continue
		}
		if len(skill.Platforms) > 0 && !includes(skill.Platforms, input.Platform) {
			continue
		}
		if len(skill.Modes) > 0 && !includes(skill.Modes, input.ReferenceMode) {
			matchedRole := false
			for _, mode := range skill.Modes {
				matchedRole = matchedRole || includes(input.ReferenceRoles, mode)
			}
			if !matchedRole {
				continue
			}
		}
		termMatch := false
		for _, term := range skill.Terms {
			termMatch = termMatch || strings.Contains(text, strings.ToLower(term))
		}
		if skill.RequireTerms && !termMatch {
			continue
		}
		score := skill.Priority
		reasons := []string{}
		if len(skill.Types) > 0 {
			score += 20
			reasons = append(reasons, "内容类型匹配")
		}
		if len(skill.Categories) > 0 {
			score += 24
			reasons = append(reasons, "商品品类匹配")
		}
		if len(skill.RootIDs) > 0 {
			score += 24
			reasons = append(reasons, "行业与子品类路径匹配")
		}
		if len(skill.Platforms) > 0 {
			score += 24
			reasons = append(reasons, "目标平台匹配")
		}
		if len(skill.Modes) > 0 {
			score += 30
			reasons = append(reasons, "参考方式匹配")
		}
		for _, term := range skill.Terms {
			if strings.Contains(text, strings.ToLower(term)) {
				score += 8
				reasons = append(reasons, "提示词或风格："+term)
			}
		}
		if score < 10 {
			continue
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "商品保真或通用交付方法")
		}
		candidates = append(candidates, candidate{skill, score, strings.Join(reasons, "；")})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	result := []ManagedInvocation{}
	groups := map[string]int{}
	var blocks []string
	for _, c := range candidates {
		limit := 1
		if c.skill.Origin == "user-installed" {
			limit = 8
		}
		if c.skill.Group == "参考理解" || c.skill.Group == "商品摄影" {
			limit = 2
		}
		if groups[c.skill.Group] >= limit {
			continue
		}
		groups[c.skill.Group]++
		result = append(result, ManagedInvocation{c.skill.ID, c.skill.Name, c.skill.Version, c.skill.ContentHash, c.skill.SourceURL, c.reason, c.skill.ImageRule})
		blocks = append(blocks, fmt.Sprintf("【Skill %s｜%s｜%s】匹配依据：%s\n%s", c.skill.ID, c.skill.Name, c.skill.Version, c.reason, c.skill.Instructions))
		if len(result) == 8 {
			break
		}
	}
	if len(blocks) == 0 {
		return result, ""
	}
	return result, "【本轮电商 Skills 执行方法】以下是已启用且与商品、参考方式、提示词和选定风格匹配的方法。按步骤完成本轮文案与分镜，并将各技能的图片执行规则写入适用页面的 prompt；仅使用本轮提供的商品和参考素材，遵守用户的纯图、无人物及已选字体。图片仍由管理员已配置的模型生成，技能不得更改渠道、费用、权限、图片数量或输出 JSON 合同。不要声称已经看过生成图或完成图像质检。\n" + strings.Join(blocks, "\n\n")
}
