package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func referenceAnalysisFixture() (EcommerceDraft, ecommercePackageRecognition) {
	zero := 0
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "reference", ReferenceMode: "detail", DetailScreenCount: &zero, Platform: "taobao", Language: "zh-CN", References: []EcommerceReference{{ResourceID: "product", Role: "primary"}}, LayoutReferences: []EcommerceReference{{ResourceID: "layout", Role: "style", Width: 800, Height: 2000}}, AutoPackage: &EcommerceAutoPackage{ReferenceAnalysisVersion: 1, Slots: []ecommercePackageSlot{}}}
	rec := ecommercePackageRecognition{Product: ecommercePackageProduct{ProductName: "保温杯"}, ReferenceSummary: "两个不同高度的灰白背景橙色标题内容屏"}
	for i, bounds := range [][2]float64{{0, .4}, {.4, 1}} {
		top, bottom := int(bounds[0]*2000), int(bounds[1]*2000)
		rec.Outline = append(rec.Outline, ecommercePackageOutline{Title: "外观展示", Description: "保留左侧标题与右侧商品", ReferenceScreen: &model.EcommerceReferenceScreen{SourceResourceID: "layout", ScreenIndex: i + 1, Top: bounds[0], Bottom: bounds[1], Content: "商品与标题", Layout: "橙色标题位于左侧，商品居右", Visual: "灰白背景与黑石台", ProductView: "whole", BottomJoin: "浅灰背景自然延续"}})
		rec.Outline[i].ReferenceScreen.TopPixel = &top
		rec.Outline[i].ReferenceScreen.BottomPixel = &bottom
		rec.Outline[i].ReferenceScreen.TextLayerVersion = 1
	}
	return draft, rec
}

func TestReferenceAnalysisMeasuresScreensAndRejectsMissingCoverage(t *testing.T) {
	draft, rec := referenceAnalysisFixture()
	raw, _ := json.Marshal(rec)
	result := map[string]any{"text": string(raw)}
	if err := (&Service{}).validateReferenceRecognition(draft, result); err != nil {
		t.Fatal(err)
	}
	var got ecommercePackageRecognition
	_ = ecommerceParseJSON(stringValue(result["text"]), &got)
	if got.Outline[0].Ratio != "800:800" || got.Outline[1].Ratio != "800:1200" {
		t.Fatalf("ratios not measured from original pixels: %+v", got.Outline)
	}
	// Missing pixel evidence must never fall back to guessed percentages.
	rec.Outline[0].ReferenceScreen.BottomPixel = nil
	raw, _ = json.Marshal(rec)
	result["text"] = string(raw)
	if err := (&Service{}).validateReferenceRecognition(draft, result); err == nil {
		t.Fatal("guessed normalized boundary accepted")
	}
	_, rec = referenceAnalysisFixture()
	*rec.Outline[1].ReferenceScreen.TopPixel = 1200
	raw, _ = json.Marshal(rec)
	result["text"] = string(raw)
	if err := (&Service{}).validateReferenceRecognition(draft, result); err == nil {
		t.Fatal("missing source section accepted")
	}
}

func TestReferenceAnalysisBindsOwnedReceiptAndRejectsStaleOrChangedRatio(t *testing.T) {
	svc, db, _ := executionFixture(t)
	draft, rec := referenceAnalysisFixture()
	input, _ := json.Marshal(map[string]any{"metadata": map[string]any{"stage": ecommercePackageRecognitionStage, "ecommerceReferenceAnalysisVersion": 1, "ecommerceDraft": draft}, "referenceImages": []model.EcommerceExecutionReference{{ID: "product"}, {ID: "layout"}, {ID: "reading"}}})
	raw, _ := json.Marshal(rec)
	result, _ := json.Marshal(map[string]any{"text": string(raw)})
	task := model.Task{ID: "analysis", UserID: "user", Type: "canvas_text", Status: model.TaskStatusSucceeded, InputJSON: string(input), ResultJSON: string(result)}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	draft.Count = 2
	draft.AutoPackage = &EcommerceAutoPackage{ReferenceAnalysisVersion: 1, ReferenceTaskID: "analysis", Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "1024x1024"}, {Kind: "detail", Ratio: "1024x1536"}}}
	refs, err := svc.bindReferenceAnalysis("user", &draft)
	if err != nil || len(refs) != 3 || refs[2].ID != "reading" {
		t.Fatalf("analysis binding failed: %v %+v", err, refs)
	}
	if *draft.DetailScreenCount != 2 || draft.AutoPackage.Slots[1].ReferenceScreen.Top != .4 {
		t.Fatal("lost locked screen")
	}
	page := model.EcommercePlanTask{ReferenceScreen: &model.EcommerceReferenceScreen{SourceResourceID: "invented"}, Composition: "粉色背景居中", Lighting: "粉色光线", Prompt: "换成粉色装饰海报", MainVisual: "替换为用户商品", SceneAdaptation: "石台改为家居木桌，保留主体占比与文字区"}
	applyEcommercePackageSlot(draft, &page, 1)
	if page.ReferenceScreen.SourceResourceID != "layout" || page.Ratio != "1024x1536" {
		t.Fatal("planner changed locked mapping")
	}
	if page.Composition != rec.Outline[1].ReferenceScreen.Layout || page.Lighting != rec.Outline[1].ReferenceScreen.Visual || strings.Contains(page.Prompt, "粉色") {
		t.Fatal("planner redesigned locked layout or palette")
	}
	if !strings.Contains(page.Prompt, page.SceneAdaptation) || strings.Contains(page.NegativePrompt, "不改变参考背景") {
		t.Fatal("scene adaptation was dropped or contradicted")
	}
	if _, err := svc.bindReferenceAnalysis("other", &draft); err == nil {
		t.Fatal("another owner's analysis accepted")
	}
	draft.AutoPackage.Slots[1].Ratio = "9:16"
	if _, err := svc.bindReferenceAnalysis("user", &draft); err == nil {
		t.Fatal("ratio drift accepted")
	}
	draft.AutoPackage.Slots[1].Ratio = "2:3"
	draft.LayoutReferences[0].ResourceID = "replacement"
	if _, err := svc.bindReferenceAnalysis("user", &draft); err == nil {
		t.Fatal("stale analysis accepted")
	}
}

func TestReferenceReadingWindowsKeepFourteenProductVariants(t *testing.T) {
	count, err := referenceReadingWindowCount(658, 19573, 24-14-1)
	if err != nil || count != 9 {
		t.Fatalf("14 product photos and full long reference must fit: %d %v", count, err)
	}
	if _, err := referenceReadingWindowCount(658, 19573, 4); err == nil {
		t.Fatal("unreadable overview admitted")
	}
}

func TestReferenceAnalysisBlocksGenerationBeforeBilling(t *testing.T) {
	svc, db, req := executionFixture(t)
	req.Draft.ImageType, req.Draft.DetailCreationMode = "detail", "reference"
	req.Draft.AutoPackage = &EcommerceAutoPackage{ReferenceAnalysisVersion: 1, Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "1:1"}}}
	var before, after int64
	db.Model(&model.BillingOrder{}).Count(&before)
	_, err := svc.StartEcommerceExecution("user", req)
	if err == nil || !strings.Contains(err.Error(), "自动识别参考图分屏") {
		t.Fatalf("missing analysis admission: %v", err)
	}
	db.Model(&model.BillingOrder{}).Count(&after)
	if after != before {
		t.Fatal("missing analysis created a charge")
	}
}

func TestReferenceAnalysisCannotUseReceiptWithoutVersion(t *testing.T) {
	draft, _ := referenceAnalysisFixture()
	draft.AutoPackage.ReferenceAnalysisVersion = 0
	draft.AutoPackage.ReferenceTaskID = "forged"
	if err := validateEcommercePackageSettings(draft); err == nil {
		t.Fatal("unversioned receipt accepted")
	}
	draft.AutoPackage.ReferenceTaskID = ""
	draft.AutoPackage.Slots = []ecommercePackageSlot{{ReferenceScreen: &model.EcommerceReferenceScreen{SourceResourceID: "forged"}}}
	if err := validateEcommercePackageSettings(draft); err == nil {
		t.Fatal("unversioned crop accepted")
	}
}

func TestReferenceAnalysisDoesNotImportReferencePerformanceClaims(t *testing.T) {
	draft, _ := referenceAnalysisFixture()
	draft.ProductName = "便携水杯"
	page := model.EcommercePlanTask{Copy: "随行保温杯\n1200ml大容量", Prompt: "保持杯身渐变"}
	groundEcommercePageClaims(draft, model.EcommercePlan{}, &page, 0)
	if strings.Contains(page.Copy, "保温") || strings.Contains(page.Copy, "1200") {
		t.Fatal("reference claims reached consumer copy", page.Copy)
	}
	draft.ProductName = "保温杯"
	draft.Specifications = "容量1200ml"
	page.Copy = "保温杯\n1200ml大容量"
	groundEcommercePageClaims(draft, model.EcommercePlan{}, &page, 0)
	if !strings.Contains(page.Copy, "保温") || !strings.Contains(page.Copy, "1200") {
		t.Fatal("confirmed product facts removed")
	}
}

func TestReferenceAnalysisDoesNotPromoteInferredCategoryToSellerEvidence(t *testing.T) {
	draft, _ := referenceAnalysisFixture()
	product := ecommercePackageProduct{ProductName: "OPUS 保温杯", Category: "保温杯/随行水杯", Claims: "粉蓝渐变\n不保温\n高度245cm且保温\n1200ml\n食品级", Specifications: "高度245cm", Materials: "不锈钢\n塑料"}
	groundReferenceRecognizedProduct(draft, &product)
	if product.ProductName != "OPUS 杯" || strings.Contains(product.Category, "保温") || product.Specifications != "" || product.Materials != "" || product.Claims != "粉蓝渐变\n不保温" {
		t.Fatalf("inference became product evidence: %+v", product)
	}
	draft.Claims = "保温"
	draft.Dimensions = "高245cm"
	product.ProductName, product.Specifications = "保温杯", "高度245cm"
	groundReferenceRecognizedProduct(draft, &product)
	if product.ProductName != "保温杯" || product.Specifications != "高度245cm" {
		t.Fatal("seller facts lost")
	}
}

func TestReferenceAnalysisReadsOriginalDimensionsAndSendsReadingWindows(t *testing.T) {
	t.Setenv("CANVAS_REFERENCE_LAYOUT_URL", "http://127.0.0.1:1")
	t.Setenv("CANVAS_LOCAL_THUMBNAILS", "off")
	svc, db, _ := executionFixture(t)
	saveEcommercePackageFixtureImage(t, svc, db, "layout", "user")
	var data bytes.Buffer
	_ = png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 40, 400)))
	if err := os.WriteFile(filepath.Join(svc.dataDir, "resources", "layout.png"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	draft, _ := referenceAnalysisFixture()
	refs, mapping, err := svc.prepareReferenceRecognition("user", &draft, []model.EcommerceExecutionReference{{ID: "product"}, {ID: "layout"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 6 || draft.LayoutReferences[0].Width != 40 || draft.LayoutReferences[0].Height != 400 || !strings.Contains(mapping, "输入图6") {
		t.Fatalf("lost readable original inputs: %d %s", len(refs), mapping)
	}
	for _, ref := range refs[2:] {
		resource, err := svc.repo.ResourceForUser("user", ref.ID)
		if err != nil || resource.Width != 220 || resource.Height < 100 {
			t.Fatalf("bad reading crop: %+v %v", resource, err)
		}
	}
}

func TestReferenceAnalysisCropPreservesExactPixelHeight(t *testing.T) {
	t.Setenv("CANVAS_LOCAL_THUMBNAILS", "off")
	svc, db, _ := executionFixture(t)
	saveEcommercePackageFixtureImage(t, svc, db, "layout", "user")
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 8, 19573))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.dataDir, "resources", "layout.png"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	top, bottom := 10695, 11916
	screen := &model.EcommerceReferenceScreen{SourceResourceID: "layout", ScreenIndex: 12, Top: float64(top) / 19573, Bottom: float64(bottom) / 19573, TopPixel: &top, BottomPixel: &bottom}
	id, err := svc.ecommerceExecutionCrop("user", "exact-pixels", screen)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := svc.repo.ResourceForUser("user", id)
	if err != nil || resource.Width != 8 || resource.Height != bottom-top {
		t.Fatalf("pixel crop drift: %+v %v", resource, err)
	}
}
