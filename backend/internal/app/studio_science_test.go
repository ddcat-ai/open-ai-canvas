package app

import (
	"strings"
	"testing"
)

func TestStudioScienceCommerce(t *testing.T) {
	catalog, err := new(Service).StudioCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []viralStudioChoices{{Style: scienceCommerceID}, {Skill: scienceCommerceID}, {Skill: scienceCommerceID, Style: scienceCommerceID}} {
		prompt, err := catalog.analysisContext(c)
		if err != nil || strings.Count(prompt, "科普带货导演 V2.2") != 1 {
			t.Fatalf("missing or duplicated rules %v %v", c, err)
		}
		for _, tc := range [][3]string{{"蜜蜂挂件", "玩具", "固定点"}, {"玩具小汽车", "数码", "玩法"}, {"纯棉衬衫", "服装", "剪裁"}, {"洗发水", "日用", "发丝"}, {"耳机", "数码", "声波"}, {"", "食品", "冲调"}, {"陶艺体验", "其他", "自主判别品类"}} {
			if !strings.Contains(scienceCommerceFocus(c, tc[0], tc[1]), tc[2]) {
				t.Errorf("incorrect focus %v", tc)
			}
		}
	}
	if scienceCommerceFocus(viralStudioChoices{Style: "natural-1"}, "洗发水", "个护") != "" {
		t.Fatal("affected unrelated styles")
	}
}
