// Package viraldirector selects versioned directing guidance, never product facts.
package viraldirector

import (
	"embed"
	"strings"
	"unicode"
)

const Version = "2026-11-22.1"

//go:embed skills/*.md skills/formats/*.md skills/styles/*.md
var knowledge embed.FS

type Selection struct {
	Version      string
	SkillIDs     []string
	Instructions string
}

// Select uses only the confirmed product identity and business scene. Claims,
// reference props and user instructions must not silently change the category.
func Select(name, category, scene string) Selection {
	return SelectFormat(name, category, scene, "")
}

// SelectCreationFormat leaves shared commerce cards out of an explicitly
// selected studio genre. Product routing and execution constraints are supplied
// separately by the workflow, so the chosen directing card stays authoritative.
func SelectCreationFormat(format string) Selection {
	if _, ok := Formats[format]; !ok {
		return Selection{}
	}
	id := "formats/" + format
	body, err := knowledge.ReadFile("skills/" + id + ".md")
	if err != nil {
		panic(err)
	}
	return Selection{Version: Version, SkillIDs: []string{id}, Instructions: string(body)}
}

// SelectFormat adds the directing card of a creation format (口播带货、到店实录、品牌故事…).
// Unknown formats are ignored so old clients keep the scene/category guidance.
func SelectFormat(name, category, scene, format string) Selection {
	// 品牌广告与剧情短片用情绪 / 悬念开场卡，不套带货的「三秒抛问题、商品一直在用」开场卡。
	hook := "hook-causality"
	if StoryScene(scene) {
		hook = "story-hook"
	}
	ids := []string{hook, "situated-performance", "lifelike-dialogue", "motivated-handoff", "physical-product-proof", "text-packaging", categoryProfile(name, category, scene)}
	if _, ok := Formats[format]; ok {
		ids = append(ids, "formats/"+format)
	}
	return readSelection(ids)
}

// ProductProof 只返回商品证据卡与品类卡。选定创作功能时导演卡独占叙事，
// 但带货与到店仍需要这两张卡约束商品怎么被拍清楚。
func ProductProof(name, category, scene string) Selection {
	return readSelection([]string{"physical-product-proof", categoryProfile(name, category, scene)})
}

// WebResearch adapts public case studies into original, shootable choices.
func WebResearch() Selection {
	return readSelection([]string{"web-research"})
}

func readSelection(ids []string) Selection {
	var sections []string
	for _, id := range ids {
		// IDs are compile-time constants; a missing embedded card is a build defect.
		body, err := knowledge.ReadFile("skills/" + id + ".md")
		if err != nil {
			panic(err)
		}
		sections = append(sections, strings.TrimSpace(string(body)))
	}
	return Selection{Version: Version, SkillIDs: ids, Instructions: strings.Join(sections, "\n\n")}
}

func categoryProfile(name, category, scene string) string {
	identity := strings.ToLower(category + " " + name)
	profile := "general"
	switch {
	case matches(identity, "饮料", "饮品", "食品", "零食", "餐饮", "咖啡", "茶饮", "果汁", "饮用水", "气泡水", "食材", "beverage", "food", "drink", "coffee", "snack"):
		profile = "food"
	case matches(identity, "美妆", "护肤", "香水", "彩妆", "口红", "洗护", "个护", "cosmetics", "skincare", "perfume", "beauty"):
		profile = "beauty"
	case matches(identity, "服装", "服饰", "鞋", "珠宝", "首饰", "箱包", "手表", "apparel", "fashion", "jewelry", "clothing"):
		profile = "fashion"
	case matches(identity, "数码", "电子", "家电", "电器", "耳机", "键盘", "鼠标", "手机", "充电", "电脑", "外设", "音箱", "相机", "智能", "运动", "健身", "户外", "electronics", "digital", "gadget", "sports", "fitness"):
		profile = "tech"
	case scene == "上门服务" || scene == "教育培训" || scene == "同城到店":
		profile = "service"
	}
	return profile
}

// FormatInstructions returns the focused, editable directing card for one creation format.
// It is used by the ecommerce script knowledge base so administrators can replace a single
// format without duplicating the shared realism and product-proof skills.
func FormatInstructions(format string) string {
	if _, ok := Formats[format]; !ok {
		return ""
	}
	body, err := knowledge.ReadFile("skills/formats/" + format + ".md")
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(body))
}

func matches(identity string, terms ...string) bool {
	words := strings.FieldsFunc(identity, func(r rune) bool { return !unicode.IsLetter(r) })
	for _, term := range terms {
		if strings.IndexFunc(term, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
			if strings.Contains(identity, term) {
				return true
			}
			continue
		}
		for _, word := range words {
			if word == term {
				return true
			}
		}
	}
	return false
}
