package app

import (
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/model"
)

func TestFreeDetailScheduleEveryCategoryAndLength(t *testing.T) {
	for _, node := range ecommercecatalog.LevelTwo() {
		match := ecommercecatalog.Method(node)
		for n := 1; n <= 20; n++ {
			draft := EcommerceDraft{Category: node.ID, Count: n}
			text := detailCategorySchedule(draft, match)
			if !strings.Contains(text, node.Path) || strings.Count(text, "\n第") != n || !strings.Contains(text, ecommercecatalog.DetailFor(match).Topics) {
				t.Fatalf("bad plan %s/%d: %s", node.ID, n, text)
			}
		}
	}
}

func TestFreeDetailScheduleAdaptsAndHonorsMerchantEdits(t *testing.T) {
	for _, tc := range []struct{ cat, theme, avoid string }{
		{"fr-4-4", "挂放与叠放", "坐姿与座深"}, {"fr-22", "坐姿与座深", "开门动线"}, {"aa-6-11", "腕上比例", "鞋面鞋底"}, {"el-2-2-7-1", "佩戴贴合", "移动办公"}, {"me-9", "章节路径", "detail至少"}, {"so-4", "团队场景", "detail至少"}, {"se-2", "交付范围", "detail至少"},
	} {
		draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Category: tc.cat, Count: 10}
		prompt := freeDetailMerchandisingPrompt(draft)
		if !strings.Contains(prompt, tc.theme) || strings.Contains(prompt, tc.avoid) {
			t.Error(tc.cat, tc.theme, tc.avoid)
		}
		draft.AutoPackage = &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{}, {Title: "指定内容"}}}
		if text := detailCategoryOutline(draft); !strings.Contains(text, "第2屏：按本屏商家大纲") {
			t.Error(text)
		}
	}
	if !strings.Contains(detailCategoryOutline(EcommerceDraft{}), "先从商品图") {
		t.Error("unknown product forced into category")
	}
}

func TestFreeDetailCategoryEvidenceAndImageInput(t *testing.T) {
	draft := EcommerceDraft{Category: "fr-4-4", Count: 3, ImageType: "detail", DetailCreationMode: "free"}
	plan := model.EcommercePlan{}
	for i, visual := range []string{"浅木衣柜靠墙", "阳光穿过卧室", "浅木衣柜靠墙"} {
		plan.Images = append(plan.Images, model.EcommercePlanTask{ID: fmt.Sprint(i), MainVisual: visual, ProductView: "none", FreeDetailShot: &model.EcommerceFreeDetailShot{BuyerQuestion: "早晨如何快速选衣", Focus: fmt.Sprintf("清晨场景%d", i), Evidence: "商家提供的场景"}})
	}
	if err := validateDetailCategoryShots(draft, plan); err == nil || !strings.Contains(err.Error(), "主画面相同") {
		t.Fatal(err)
	}
	plan.Images[2].MainVisual = "取衣后的留白"
	if err := validateDetailCategoryShots(draft, plan); err != nil {
		t.Fatal(err)
	}
	p := freeDetailExecutionPrompt(draft, plan, plan.Images[1])
	for _, want := range []string{"衣柜", "清晨场景1", "早晨如何快速选衣", "商品不出镜"} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %s", want)
		}
	}
}
