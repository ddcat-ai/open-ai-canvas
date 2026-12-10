package viraldirector

import (
	"strings"
	"testing"
)

func TestSelectUsesVersionedProductAndSceneSkills(t *testing.T) {
	food := Select("柠檬饮料", "饮品", "电商带货")
	if food.Version != Version || len(food.SkillIDs) != 7 || !strings.Contains(strings.Join(food.SkillIDs, ","), "food") {
		t.Fatalf("food selection = %+v", food)
	}
	if !strings.Contains(food.Instructions, "黄金三秒：开场出现方式必须抓人") || !strings.Contains(food.Instructions, "真实入口、开封声") {
		t.Fatalf("food-specific directing guidance missing: %s", food.Instructions)
	}

	service := Select("课程", "教育培训", "教育培训")
	if !strings.Contains(strings.Join(service.SkillIDs, ","), "service") || strings.Contains(service.Instructions, "食品") {
		t.Fatalf("service selection = %+v", service)
	}
}

func TestSelectFormatAddsFormatCardAndLifelikeDialogue(t *testing.T) {
	visit := SelectFormat("火锅", "餐饮", "同城到店", "store-visit")
	ids := strings.Join(visit.SkillIDs, ",")
	if !strings.Contains(ids, "formats/store-visit") || !strings.Contains(ids, "lifelike-dialogue") {
		t.Fatalf("store visit selection = %+v", visit)
	}
	if !strings.Contains(visit.Instructions, "到店实录") || !strings.Contains(visit.Instructions, "眼神、对话与身体不能像念稿") {
		t.Fatalf("format guidance missing: %s", visit.Instructions)
	}
	for id := range Formats {
		if got := SelectFormat("x", "y", Formats[id].Scene, id); !strings.Contains(strings.Join(got.SkillIDs, ","), "formats/"+id) {
			t.Fatalf("format %s not selected", id)
		}
	}
	if unknown := SelectFormat("x", "y", "电商带货", "nope"); strings.Contains(strings.Join(unknown.SkillIDs, ","), "formats/") {
		t.Fatalf("unknown format selected: %+v", unknown)
	}
}

func TestStoryScenesUseStoryHook(t *testing.T) {
	for id, format := range Formats {
		ids := strings.Join(SelectFormat("x", "y", format.Scene, id).SkillIDs, ",")
		story := format.Scene == "品牌广告" || format.Scene == "剧情短片" || format.Scene == "创意策划"
		if story && (!strings.Contains(ids, "story-hook") || strings.Contains(ids, "hook-causality")) {
			t.Fatalf("%s should use story hook: %s", id, ids)
		}
		if !story && (!strings.Contains(ids, "hook-causality") || strings.Contains(ids, "story-hook")) {
			t.Fatalf("%s should use commerce hook: %s", id, ids)
		}
	}
}

func TestEveryFormatHasExecutableStructureRule(t *testing.T) {
	for id := range Formats {
		rule := StructureRule(id)
		if len([]rune(rule)) < 40 {
			t.Fatalf("format %s structure rule is too short: %q", id, rule)
		}
		if !strings.Contains(rule, "中段") {
			t.Fatalf("format %s structure rule missing middle proof stage: %s", id, rule)
		}
		if !strings.Contains(rule, "结尾") && !strings.Contains(rule, "末段") {
			t.Fatalf("format %s structure rule missing payoff stage: %s", id, rule)
		}
		openingMarkers := []string{"前三秒", "0–2秒", "0–3秒", "第一镜", "开场", "先"}
		opening := false
		for _, marker := range openingMarkers {
			if strings.Contains(rule, marker) {
				opening = true
				break
			}
		}
		if !opening {
			t.Fatalf("format %s structure rule missing opening stage: %s", id, rule)
		}
	}
}

func TestAncientAbsurdCommerceSkillIsEmbeddedWithApplicationOverrides(t *testing.T) {
	style, ok := FindDramaStyle("ancient-absurd-commerce")
	if !ok || style.Label != "古代无厘头卖货" {
		t.Fatal("ancient absurd commerce style not registered")
	}
	content := AncientCommerceKnowledge()
	for _, want := range []string{"核心喜剧公式", "大量同款或同类型商品", "成品视角", "身份保持"} {
		if !strings.Contains(content, want) {
			t.Errorf("ancient skill omitted %q", want)
		}
	}
	for _, want := range []string{"商品、时长、比例", "不默认改成30秒或16:9", "不额外提交第二个视频"} {
		if !strings.Contains(AncientCommerceApplicationOverrides(), want) {
			t.Errorf("application override omitted %q", want)
		}
	}
}
