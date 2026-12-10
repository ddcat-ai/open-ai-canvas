package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func freeQualityPlan() model.EcommercePlan {
	plan := model.EcommercePlan{}
	roles := []string{"hook", "scene", "detail", "benefit", "scene", "detail", "scene", "decision", "closing"}
	layouts := []string{"editorial", "full-scene", "detail-window", "steps", "split", "side-caption", "editorial", "information", "quiet-close"}
	for i, role := range roles {
		subject, view := "product", "whole"
		if role == "scene" {
			subject, view = "pet", "supporting"
		}
		if role == "detail" {
			view = "detail"
		}
		plan.Images = append(plan.Images, model.EcommercePlanTask{ID: fmt.Sprintf("image-%d", i+1), Copy: fmt.Sprintf("独立标题%d", i), ProductView: view, FreeDetailShot: &model.EcommerceFreeDetailShot{Role: role, Camera: []string{"front", "eye-level", "macro"}[i%3], Layout: layouts[i], Subject: subject, Interaction: "宠物在地毯上轻触独立玩具，真实尺度", Evidence: "参考图可见粉色腹部、绿色鼻纹与四肢比例"}})
	}
	return plan
}

func TestFreeDetailCopySlotsKeepCompleteCopyAndEvidenceBoundary(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Language: "zh-CN", Claims: "可水洗"}
	metadata := map[string]any{"ecommerceFreeDetailCopySlots": true, "ecommerceRecognitionSuggestions": map[string]string{"claims": "可水洗"}}
	page := model.EcommercePlanTask{ImageType: "detail", FreeDetailShot: &model.EcommerceFreeDetailShot{CopySlots: []model.EcommerceFreeCopySlot{
		{ID: "title", Role: "headline", Text: "一起玩耍", Position: "顶部左侧标题"},
		{ID: "icon-1", Role: "label", Text: "可水洗", Position: "底部第一枚图标"},
	}}}
	if applyFreeDetailCopySlots(draft, metadata, &page, 0) == nil {
		t.Fatal("unchanged automatic suggestion became verified copy")
	}
	delete(metadata, "ecommerceRecognitionSuggestions")
	if err := applyFreeDetailCopySlots(draft, metadata, &page, 0); err != nil {
		t.Fatal("merchant claim lost", err)
	}
	if page.Copy != "一起玩耍\n可水洗" {
		t.Fatal("icon label omitted from final copy", page.Copy)
	}
	page.FreeDetailShot.CopySlots[1].ID = "title"
	if applyFreeDetailCopySlots(draft, metadata, &page, 0) == nil {
		t.Fatal("duplicate text slot admitted")
	}
}

func TestFreeDetailCopySlotsRespectNoTextAndExistingTasks(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", NoText: true}
	page := model.EcommercePlanTask{ImageType: "detail", Copy: "旧任务文案"}
	if err := applyFreeDetailCopySlots(draft, map[string]any{}, &page, 0); err != nil || page.Copy != "旧任务文案" {
		t.Fatal("existing task contract changed", err)
	}
	metadata := map[string]any{"ecommerceFreeDetailCopySlots": true}
	if applyFreeDetailCopySlots(draft, metadata, &page, 0) == nil {
		t.Fatal("missing contract admitted")
	}
	page.FreeDetailShot = &model.EcommerceFreeDetailShot{CopySlots: []model.EcommerceFreeCopySlot{}}
	if err := applyFreeDetailCopySlots(draft, metadata, &page, 0); err != nil || page.Copy != "" {
		t.Fatal("no-text contract lost", err)
	}
	page.FreeDetailShot.CopySlots = []model.EcommerceFreeCopySlot{{ID: "title", Role: "headline", Text: "意外文案", Position: "顶部左侧标题"}}
	if applyFreeDetailCopySlots(draft, metadata, &page, 0) == nil {
		t.Fatal("no-text setting ignored")
	}
}

func TestFreeDetailScenePassesRequiredCopyAndInformationLayout(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Language: "中文"}
	page := model.EcommercePlanTask{ImageType: "detail", Copy: "好奇鼻尖，先闻为敬", InformationComponent: "右上留白，标题与导语分层", FreeDetailShot: &model.EcommerceFreeDetailShot{Role: "scene", Subject: "pet"}}
	page.DisplayAssignment = freeDetailShotPrompt(page)
	prompt := ecommerceExecutionImagePrompt(draft, model.EcommercePlan{}, page)
	for _, required := range []string{page.Copy, page.InformationComponent, "必须在成图中清晰排版", "逐部件保真"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("image request dropped %q", required)
		}
	}
	if strings.Count(prompt, "【本屏拍摄合同】") != 1 || !strings.Contains(prompt, "8%–92%") {
		t.Fatal("image request duplicated the contract or lost layout safety")
	}
	page.Copy = ""
	if prompt = ecommerceExecutionImagePrompt(draft, model.EcommercePlan{}, page); strings.Contains(prompt, "必须在成图中清晰排版") {
		t.Fatal("empty copy must not invent a text requirement")
	}
}

func TestFreeDetailQualityRejectsUnusableSets(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Category: "宠物玩具", Count: 9}
	if err := validateFreeDetailQuality(draft, freeQualityPlan()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*model.EcommercePlan){
		"repeated headline": func(p *model.EcommercePlan) { p.Images[2].Copy = p.Images[0].Copy },
		"missing ending":    func(p *model.EcommercePlan) { p.Images[8].FreeDetailShot.Role = "benefit" },
		"same actual composition": func(p *model.EcommercePlan) {
			p.Images[0].Composition, p.Images[1].Composition = "左图右文", "左图右文"
			p.Images[0].MainVisual, p.Images[1].MainVisual = "同一玩具", "同一玩具"
		},
		"missing evidence": func(p *model.EcommercePlan) { p.Images[2].FreeDetailShot.Evidence = "" },
		"wrong audience":   func(p *model.EcommercePlan) { p.Images[2].Copy = "哄娃神器" },
	} {
		t.Run(name, func(t *testing.T) {
			p := freeQualityPlan()
			mutate(&p)
			if validateFreeDetailQuality(draft, p) == nil {
				t.Fatal("unusable set accepted")
			}
		})
	}
	plan := freeQualityPlan()
	for i := range plan.Images {
		if plan.Images[i].FreeDetailShot.Role == "scene" {
			plan.Images[i].FreeDetailShot.Role = "benefit"
		}
	}
	draft.Instruction = "纯商品，不要场景"
	if err := validateFreeDetailQuality(draft, plan); err != nil {
		t.Fatal(err)
	}
}

func TestFreeDetailQualityReportsAllRepairNeeds(t *testing.T) {
	p := freeQualityPlan()
	p.Images[1].FreeDetailShot.Role = "invalid"
	p.Images[4].FreeDetailShot.Evidence = ""
	p.Images[8].FreeDetailShot.Interaction = "定格展示"
	err := validateFreeDetailQuality(EcommerceDraft{Category: "宠物玩具", Count: 9}, p)
	if err == nil || !strings.Contains(err.Error(), "合法枚举值") || !strings.Contains(err.Error(), "interaction/evidence") {
		t.Fatalf("repair must report invalid roles and missing evidence together: %v", err)
	}
}

func TestFreeDetailNoveltyComparesStructureNotLabels(t *testing.T) {
	previous, current := freeQualityPlan(), freeQualityPlan()
	for i := range current.Images {
		previous.Images[i].Composition = fmt.Sprintf("第%d屏：暖米色背景，商品居右，标题居左", i+1)
		previous.Images[i].MainVisual = "窗边的绒球玩具"
		current.Images[i].Composition = previous.Images[i].Composition
		current.Images[i].MainVisual = previous.Images[i].MainVisual
		current.Images[i].Theme = "新标题"
		current.Images[i].Copy = "换了标题"
	}
	if validateFreeDetailNovelty(current, []model.EcommercePlan{previous}) == nil {
		t.Fatal("renamed duplicate accepted")
	}
	for i := 0; i < 5; i++ {
		current.Images[i].FreeDetailShot.Camera = "overhead"
	}
	if validateFreeDetailNovelty(current, []model.EcommercePlan{previous}) == nil {
		t.Fatal("changed camera labels accepted with identical actual composition")
	}
	for i := 0; i < 5; i++ {
		current.Images[i].Composition = fmt.Sprintf("第%d屏：俯拍桌面动作，照片横跨上方，文字置于下方留白", i+1)
	}
	if err := validateFreeDetailNovelty(current, []model.EcommercePlan{previous}); err != nil {
		t.Fatal(err)
	}
}

func TestFreeDetailHistoryIncludesActualVisualDesign(t *testing.T) {
	previous := model.EcommercePlan{VisualStrategy: "暖米白背景、粗黑体标题、柔和侧光", Images: []model.EcommercePlanTask{{Composition: "商品右置占七成，左侧标题", MainVisual: "绒球玩具置于地毯", InformationComponent: "左侧大字标题，下方短句"}}}
	history := freeDetailHistoryPrompt([]model.EcommercePlan{previous})
	for _, value := range []string{previous.VisualStrategy, previous.Images[0].Composition, previous.Images[0].MainVisual, previous.Images[0].InformationComponent} {
		if !strings.Contains(history, value) {
			t.Fatalf("history omitted actual visual evidence %q", value)
		}
	}
}

func TestFreeDetailV2WaitsBeforeStreamingImageAdmission(t *testing.T) {
	// No repository is available: admission must stop before reading deltas,
	// saving a partial plan, creating image tasks, or reserving credits.
	svc := &Service{}
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Count: 9}
	input, _ := json.Marshal(canvasGenerationInput{Metadata: map[string]any{"ecommerceFreeDetailQualityVersion": 2}})
	stored := model.EcommercePlan{}
	if err := svc.advanceStreamedEcommerceImages(&model.EcommerceProject{}, draft, &stored, &model.Task{InputJSON: string(input)}); err != nil {
		t.Fatal(err)
	}
	if len(stored.Images) != 0 {
		t.Fatal("submitted an image before set validation")
	}
}

func TestFreeDetailInvalidRepairDoesNotLoopOrReplaceResult(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var calls atomic.Int32
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Count: 1, AutoPackage: &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "3:4"}}}}
	page := ecommerceWorkbenchTestPage("image-1", "detail", "", "", "可见设计")
	page.ProductView = "whole"
	page.PerformanceAngle = "可见设计｜商品可见轮廓"
	page.InformationComponent = "标题导语｜左上留白放标题并保留清晰可阅读的文字层级"
	plan := model.EcommercePlan{ProductSummary: "可见商品", VisualStrategy: "柔和自然光", ConfirmedFacts: []string{}, UncertainFacts: []string{}, QualityChecks: []string{}, Images: []model.EcommercePlanTask{page}}
	raw, _ := json.Marshal(plan)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(raw)}}}})
	}))
	defer server.Close()
	input := canvasGenerationInput{Config: providerConfig{BaseURL: server.URL, APIKey: "test", Model: "director", InterfaceType: "chat-completion"}, Metadata: map[string]any{"ecommerceAgentAdapter": "workbench-v1", "stage": "planning", "ecommerceDraft": draft, "ecommerceFreeDetailQualityVersion": 2}}
	result := map[string]any{"text": string(raw)}
	err := (&Service{}).validateEcommerceWorkbenchText(context.Background(), "owner", input, result)
	if err == nil || calls.Load() != 1 || result["text"] != string(raw) {
		t.Fatalf("invalid repair was accepted or retried: calls=%d error=%v", calls.Load(), err)
	}
	// An older planning-contract error must also receive exactly one repair,
	// rather than failing before the new shot contract is reached.
	plan.Images[0].InformationComponent = "标题导语"
	raw, _ = json.Marshal(plan)
	result["text"] = string(raw)
	calls.Store(0)
	err = (&Service{}).validateEcommerceWorkbenchText(context.Background(), "owner", input, result)
	if err == nil || calls.Load() != 1 || result["text"] != string(raw) {
		t.Fatalf("legacy field error did not get one bounded repair: calls=%d error=%v", calls.Load(), err)
	}
}

func TestFreeDetailRecognitionSuggestionsAndHistoryAreOwnerScoped(t *testing.T) {
	svc, db, _ := executionFixture(t)
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", ProductName: "宠物玩具", StylePrompt: "自动紫色台座", Count: 1, References: []EcommerceReference{{ResourceID: "product", Role: "primary"}}, AutoPackage: &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "3:4", Title: "自动首图", Description: "自动构图"}}}}
	draft.Materials, draft.Packaging = "识别猜测材质", "商家修改后的包装"
	in, _ := json.Marshal(map[string]any{"config": map[string]any{"count": 1, "videoGenerateAudio": true}, "metadata": map[string]any{"stage": "package-recognition", "ecommerceDraft": draft}})
	rec, _ := json.Marshal(ecommercePackageRecognition{Product: ecommercePackageProduct{Style: draft.StylePrompt, Materials: draft.Materials, Packaging: "系统猜测赠品"}, Outline: []ecommercePackageOutline{{Title: "自动首图", Description: "自动构图"}}})
	out, _ := json.Marshal(map[string]any{"text": string(rec)})
	task := model.Task{ID: "recognition", UserID: "other", Type: "canvas_text", Status: model.TaskStatusSucceeded, InputJSON: string(in), ResultJSON: string(out)}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.freeDetailPlanningDraft("user", draft)
	if err != nil || got.StylePrompt != draft.StylePrompt {
		t.Fatal("used another owner's recognition", err)
	}
	if err := db.Model(&task).Update("user_id", "user").Error; err != nil {
		t.Fatal(err)
	}
	got, err = svc.freeDetailPlanningDraft("user", draft)
	if err != nil || got.StylePrompt != "" || got.AutoPackage.Slots[0].Title != "" || draft.AutoPackage.Slots[0].Title == "" {
		t.Fatal("suggestions not unlocked or original mutated", err)
	}
	if got.recognitionSuggestions["materials"] != draft.Materials || got.recognitionSuggestions["packaging"] != "" || got.Packaging != draft.Packaging {
		t.Fatal("recognition provenance lost or merchant facts downgraded")
	}
	draft.StylePrompt = "商家指定黑金"
	draft.AutoPackage.Slots[0].Description = "商家指定左侧构图"
	got, err = svc.freeDetailPlanningDraft("user", draft)
	if err != nil || got.StylePrompt != draft.StylePrompt || got.AutoPackage.Slots[0].Description != draft.AutoPackage.Slots[0].Description {
		t.Fatal("merchant edits lost", err)
	}
	rawDraft, _ := json.Marshal(draft)
	for i := 0; i < 3; i++ {
		p := freeQualityPlan()
		p.DesignDirection = fmt.Sprintf("旧商品设计%d", i)
		rawPlan, _ := json.Marshal(p)
		project := model.EcommerceProject{ID: fmt.Sprintf("past-%d", i), UserID: "user", DraftJSON: string(rawDraft), PlanJSON: string(rawPlan), CreatedAt: time.Now()}
		if err := db.Create(&project).Error; err != nil {
			t.Fatal(err)
		}
	}
	metadata := map[string]any{}
	text, err := svc.freeDetailQualityContext("user", "new", draft, metadata)
	if err != nil || !strings.Contains(text, "最近方案") {
		t.Fatal(err)
	}
	if metadata["ecommerceFreeDetailDirection"] != nil || metadata["ecommerceFreeDetailProductDriven"] != true {
		t.Fatal("server imposed a template instead of product-driven planning")
	}
}

func TestFreeDetailAllowsProductSpecificPageDistribution(t *testing.T) {
	for _, category := range []string{"五金配件", "食品", "家居", "宠物饮水器"} {
		plan := freeQualityPlan()
		for i := range plan.Images {
			page := &plan.Images[i]
			if i > 0 && i < len(plan.Images)-1 {
				page.FreeDetailShot.Role = "detail"
			}
			page.FreeDetailShot.Camera, page.FreeDetailShot.Layout = "front", "editorial"
			page.FreeDetailShot.Subject = "product"
			page.Composition = fmt.Sprintf("第%d个已确认的选购问题", i)
			page.MainVisual = fmt.Sprintf("商品参考图中的第%d处真实细节", i)
		}
		if err := validateFreeDetailQuality(EcommerceDraft{Category: category, Count: 9}, plan); err != nil {
			t.Fatal(category, err)
		}
	}
}
