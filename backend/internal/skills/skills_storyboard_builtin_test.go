package skills

import (
	"strings"
	"testing"
)

const storyboardSkillID = "storyboard-assistant-51"

func TestStoryboardAssistantBuiltinBundle(t *testing.T) {
	packages, err := loadBuiltinSkillPackages(nil)
	if err != nil {
		t.Fatal(err)
	}
	var target *builtinSkillPackage
	for index := range packages {
		if packages[index].skill.ID == storyboardSkillID {
			target = &packages[index]
			break
		}
	}
	if target == nil {
		t.Fatal("分镜助手 5.1 built-in package was not loaded")
	}
	if target.skill.Tag != "drama" {
		t.Fatalf("tag = %q, want drama", target.skill.Tag)
	}
	if !strings.Contains(target.skill.Name, "分镜助手") {
		t.Fatalf("unexpected name %q", target.skill.Name)
	}
	if strings.TrimSpace(target.skill.Description) == "" {
		t.Fatal("description must not be empty")
	}

	for _, path := range []string{
		"SKILL.md",
		"cards/连续性检查表.md",
		"cards/镜头与节奏.md",
		"cards/禁忌与改写.md",
		"cards/示例-同场拆两段.md",
	} {
		if _, ok := target.archive.Files[path]; !ok {
			t.Errorf("built-in package is missing %s", path)
		}
	}

	body := string(target.archive.Files["SKILL.md"])
	for _, marker := range []string{
		"≤15 秒", "6–10 个镜头", "180 度对话轴线", "单只眼睛", "严禁场景空镜",
		"从[原绝对坐标]移动至[新绝对坐标]", "【分镜头 1】", "【视觉影调与光影设计",
		"音效（仅限环境/物理音", "质量门槛",
	} {
		if !strings.Contains(body, marker) {
			t.Errorf("SKILL.md lost required rule %q", marker)
		}
	}

	example := string(target.archive.Files["cards/示例-同场拆两段.md"])
	if strings.Count(example, "【视觉影调与光影设计：") != 2 {
		t.Error("worked example must keep two identical grading blocks for the copy rule")
	}
	if !strings.Contains(example, "从[林晚坐在长桌左侧第二把椅子") {
		t.Error("worked example must demonstrate the coordinate displacement format")
	}
}
