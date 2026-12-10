package app

import (
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func washMerchandisingFixture() (EcommerceDraft, model.EcommercePlan) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Category: "洗护用品", ProductName: "迷迭香洗护", Count: 10}
	plan := model.EcommercePlan{}
	for i := 0; i < 10; i++ {
		plan.Images = append(plan.Images, model.EcommercePlanTask{ID: fmt.Sprint(i), Copy: fmt.Sprintf("日常洗护%d", i), ProductView: "whole", FreeDetailShot: &model.EcommerceFreeDetailShot{Subject: "product", HumanFraming: "none", BuyerQuestion: fmt.Sprintf("第%d个具体购买疑问怎样回答", i)}})
	}
	// Reproduce the actual failed composition: every screen has a bottle;
	// the sole human interaction is a close-up of hands pressing its pump.
	plan.Images[4].FreeDetailShot.Subject = "person"
	plan.Images[4].FreeDetailShot.HumanFraming = "hands"
	return draft, plan
}

func TestFreeDetailMerchandisingRejectsObservedBottleCatalogue(t *testing.T) {
	draft, plan := washMerchandisingFixture()
	err := validateFreeDetailMerchandising(draft, plan)
	if err == nil || !strings.Contains(err.Error(), "商品陈列过密") || !strings.Contains(err.Error(), "缺少真人代入") {
		t.Fatalf("observed product-only pages and hands counted as lifestyle: %v", err)
	}
	plan.Images[1].ProductView = "none"
	plan.Images[1].FreeDetailShot.Subject = "person"
	plan.Images[1].FreeDetailShot.HumanFraming = "half-body"
	plan.Images[2].ProductView, plan.Images[7].ProductView = "none", "none"
	plan.Images[7].FreeDetailShot.Subject, plan.Images[7].FreeDetailShot.HumanFraming = "person", "portrait"
	for _, i := range []int{3, 6, 8} {
		plan.Images[i].ProductView = "supporting"
	}
	if err = validateFreeDetailMerchandising(draft, plan); err != nil {
		t.Fatal(err)
	}
	plan.Images[2].FreeDetailShot.BuyerQuestion = "标签上的植物图案是否真实清晰"
	if err = validateFreeDetailMerchandising(draft, plan); err == nil || !strings.Contains(err.Error(), "包装印刷") {
		t.Fatalf("packaging evidence replaced a buying motive: %v", err)
	}
	plan.Images[2].FreeDetailShot.BuyerQuestion = "它能怎样融入自己的日常生活"
	plan.Images[6].Copy = "身份与包装\n清透水感背景呼应迷迭香取向"
	if err = validateFreeDetailMerchandising(draft, plan); err == nil || !strings.Contains(err.Error(), "内部设计") {
		t.Fatalf("production notes were admitted as sales copy: %v", err)
	}
}

func TestFreeDetailMerchandisingRespectsProductAndMerchantScope(t *testing.T) {
	for _, instruction := range []string{"没有必要每屏都包含产品", "不要每屏都展示商品", "不是每屏都要产品"} {
		if freeDetailEveryScreenProduct(instruction) {
			t.Fatalf("negated instruction became an all-product override: %s", instruction)
		}
	}
	for _, test := range []struct {
		name, category, instruction string
		people                      bool
	}{
		{"adult care", "洗护用品", "", true},
		{"pet care", "宠物洗护", "", false},
		{"furniture", "家居家具", "", false},
		{"no human", "洗护用品", "不要人物，每屏都展示商品", false},
		{"english", "skincare", "no people, product in every screen", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			draft, plan := washMerchandisingFixture()
			draft.Category, draft.ProductName, draft.Instruction = test.category, "商品", test.instruction
			if freeDetailNeedsPerson(draft) != test.people {
				t.Fatal("wrong category or user-constraint decision")
			}
			if test.instruction != "" && validateFreeDetailMerchandising(draft, plan) != nil {
				t.Fatal("merchant product-only requirement overridden")
			}
		})
	}
	draft, plan := washMerchandisingFixture()
	draft.Count, plan.Images = 1, plan.Images[:1]
	if err := validateFreeDetailMerchandising(draft, plan); err != nil {
		t.Fatal("single image forced into a multi-screen mix", err)
	}
}

func TestFreeDetailMerchandisingNoProductExecutionAndLegacyIsolation(t *testing.T) {
	draft, plan := washMerchandisingFixture()
	page := plan.Images[0]
	page.ProductView = "none"
	page.FreeDetailShot.Subject, page.FreeDetailShot.HumanFraming = "person", "half-body"
	prompt := freeDetailExecutionPrompt(draft, plan, page)
	for _, required := range []string{"商品不出镜", "真人是主视觉", "half-body", "文字背后干净"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("missing %q", required)
		}
	}
	for _, forbidden := range []string{"逐部件保真优先", "保留实物Logo与包装文字"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("product-free shot contradicted by %q", forbidden)
		}
	}
	page.FreeDetailShot.BuyerQuestion = ""
	if freeDetailMerchandisingExecution(page) != "" {
		t.Fatal("existing task received a new style instruction")
	}
}
