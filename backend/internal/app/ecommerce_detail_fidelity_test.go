package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
)

func jpegWithExifOrientation(t *testing.T, img image.Image, orientation uint16) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	b := raw.Bytes()
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatal("invalid jpeg header")
	}
	// Build minimal little-endian EXIF APP1 segment with IFD0 tag 0x0112 (Orientation).
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1)) // 1 entry
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1)) // count
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0)) // pad value
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(b[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(b[2:])
	return out.Bytes()
}

func TestExifOrientationParsingAndUprightNormalization(t *testing.T) {
	// Landscape 12x6 image: red top-left corner, blue bottom-right corner.
	src := image.NewRGBA(image.Rect(0, 0, 12, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 12; x++ {
			src.Set(x, y, color.RGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			src.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	rotated := jpegWithExifOrientation(t, src, 6) // 90 deg CW -> portrait 6x12, red moves to top-right
	if got := exifOrientation(rotated); got != 6 {
		t.Fatalf("exifOrientation = %d, want 6", got)
	}
	cfg, _, err := decodeImageConfigWithEXIF(rotated)
	if err != nil || cfg.Width != 6 || cfg.Height != 12 {
		t.Fatalf("decodeImageConfigWithEXIF = %dx%d err=%v, want 6x12", cfg.Width, cfg.Height, err)
	}
	upright, _, err := decodeImageWithEXIF(rotated)
	if err != nil || upright.Bounds().Dx() != 6 || upright.Bounds().Dy() != 12 {
		t.Fatalf("decodeImageWithEXIF bounds=%v err=%v", upright.Bounds(), err)
	}
	// Top-right pixel of upright portrait should be red (high R, low G/B).
	r, g, b, _ := upright.At(5, 0).RGBA()
	if r>>8 < 180 || g>>8 > 80 || b>>8 > 80 {
		t.Fatalf("rotated top-right pixel not red: r=%d g=%d b=%d", r>>8, g>>8, b>>8)
	}
	normBytes, _, nw, nh, changed := normalizeImageBytesEXIF(rotated, "image/jpeg")
	if !changed || nw != 6 || nh != 12 || exifOrientation(normBytes) != 1 {
		t.Fatalf("normalizeImageBytesEXIF failed: changed=%v %dx%d orient=%d", changed, nw, nh, exifOrientation(normBytes))
	}
	// Thumbnail and text-model compression must also output upright portrait dimensions.
	thumb, err := resizeResourceThumbnail(rotated)
	if err != nil || thumb.width != 6 || thumb.height != 12 || len(thumb.bytes) == 0 {
		t.Fatalf("resizeResourceThumbnail = %dx%d err=%v, want 6x12", thumb.width, thumb.height, err)
	}
	compressed := compressImageForTextModel(rotated, "image/jpeg", 10<<20)
	if !compressed.Compressed || compressed.Width != 6 || compressed.Height != 12 || exifOrientation(compressed.Data) != 1 {
		t.Fatalf("compressImageForTextModel did not upright EXIF image: %+v", compressed)
	}
}

func TestFreeDetailPromptFrontLoadsFidelityAndIsolatesInspiration(t *testing.T) {
	draft := EcommerceDraft{
		ImageType:          "detail",
		DetailCreationMode: "free",
		ReferenceMode:      "style",
		ProductName:        "便携磨砂水杯",
		Brand:              "MEIYE",
		GeometryLock:       "高宽比 2.1:1 圆柱磨砂瓶身，顶部单圆盖，无提手",
		PrintedTexts:       "MEIYE, 500ml, PURE DAILY",
		LockedDetails:      "瓶身正面居中丝印 MEIYE",
		Language:           "zh-CN",
		References:         []EcommerceReference{{ResourceID: "prod-1", Role: "primary"}, {ResourceID: "prod-2", Role: "detail"}},
		LayoutReferences:   []EcommerceReference{{ResourceID: "competitor-inspiration", Role: "style"}},
	}
	plan := model.EcommercePlan{
		ProductSummary: "便携磨砂水杯",
		VisualStrategy: "奶白配浅灰极简棚拍",
		Images: []model.EcommercePlanTask{
			{ID: "image-1", MainVisual: "首屏完整展示"},
			{
				ID: "image-2", ImageType: "detail", ProductView: "whole", Copy: "轻量随行",
				InformationComponent: "标题导语｜左上角留白放置标题并保持手机端清晰可读",
				Prompt:               "主体置于暖白台面", Composition: "右图左文", MainVisual: "水杯微侧展示",
				FreeDetailShot: &model.EcommerceFreeDetailShot{Role: "benefit", Camera: "front", Layout: "split", Subject: "product", Interaction: "静置台面", Evidence: "参考图可见圆柱轮廓与顶部单圆盖"},
			},
			{ID: "image-3", MainVisual: "局部工艺微距"},
			{ID: "image-4", MainVisual: "无关第四屏内容不应该出现"},
		},
	}
	refs := ecommerceExecutionReferencesForSlot(draft, &plan.Images[1], 1)
	if len(refs) != 2 || refs[0].ResourceID != "prod-1" || refs[1].ResourceID != "prod-2" {
		t.Fatalf("free detail leaked competitor inspiration into refs: %+v", refs)
	}
	prompt := ecommerceExecutionImagePromptForRefs(draft, plan, plan.Images[1], refs)
	if strings.Contains(prompt, "无关第四屏内容不应该出现") {
		t.Fatal("non-adjacent screen description polluted image prompt")
	}
	for _, want := range []string{"输入图 1 = @商品图1", "输入图 2 = @商品图2", "高宽比 2.1:1", "MEIYE, 500ml", "逐部件保真优先"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("free detail prompt missing %q", want)
		}
	}
	if strings.Index(prompt, "【输入图分工】") > strings.Index(prompt, "【连续长页衔接】") {
		t.Fatal("fidelity and input mapping were not front-loaded before continuity context")
	}
}

func TestReferenceDetailInputOrderAndProductTextsExtraction(t *testing.T) {
	draft := EcommerceDraft{
		ImageType:          "detail",
		DetailCreationMode: "reference",
		ReferenceMode:      "detail",
		ProductName:        "轻量保温杯",
		Brand:              "OPUS",
		Materials:          "316不锈钢",
		Specifications:     "500ml",
		PrintedTexts:       "OPUS, 500ml, SERIES-02",
		GeometryLock:       "直筒杯身，宽口平盖",
		LockedDetails:      "杯身下方印有 SERIES-02",
		References:         []EcommerceReference{{ResourceID: "prod-1", Role: "primary"}},
		LayoutReferences:   []EcommerceReference{{ResourceID: "layout-1", Role: "style"}, {ResourceID: "layout-2", Role: "style"}},
		AutoPackage:        &EcommerceAutoPackage{ReferenceAnalysisVersion: 1, ReferenceTaskID: "ref-task"},
	}
	page := model.EcommercePlanTask{
		ID:              "image-1",
		MainVisual:      "完整展示轻量保温杯",
		Composition:     "左上标题，右侧商品",
		SceneAdaptation: "暖木台面",
		ReferenceScreen: &model.EcommerceReferenceScreen{TextLayerVersion: 1, ResourceID: "scaffold-1", ProductView: "whole"},
	}
	refs := ecommerceExecutionReferencesForSlot(draft, &page, 0)
	if len(refs) != 2 || refs[0].ResourceID != "prod-1" || refs[1].ResourceID != "scaffold-1" {
		t.Fatalf("unexpected reference detail refs: %+v", refs)
	}
	prompt := ecommerceExecutionImagePromptForRefs(draft, model.EcommercePlan{ProductSummary: "直筒水杯"}, page, refs)
	for _, want := range []string{"输入图 1 = @商品图1", "输入图 2 = 当前屏空白版式底板", "316不锈钢", "500ml", "直筒杯身", "商品真实自然高宽比与结构保真优先"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("reference v1 prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, "@参考图2") {
		t.Fatal("prompt misindexed unattached layout references")
	}
	texts := ecommerceReferenceProductTexts(draft)
	joined := strings.Join(texts, "|")
	for _, want := range []string{"OPUS", "500ml", "SERIES-02"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("product texts whitelist missing %q: %v", want, texts)
		}
	}
}

func TestRegenerateEcommerceExecutionImagePreservesReferenceTextLayer(t *testing.T) {
	svc, db, req := executionFixture(t)
	saveEcommercePackageFixtureImage(t, svc, db, "regen-prod", "user")
	saveEcommercePackageFixtureImage(t, svc, db, "regen-layout", "user")

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	scaffoldBytes := buf.Bytes()
	layoutRuntime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(referenceLayoutResponse{Image: scaffoldBytes})
	}))
	defer layoutRuntime.Close()
	t.Setenv("CANVAS_REFERENCE_LAYOUT_URL", layoutRuntime.URL)

	top, bottom := 0, 4
	count := 1
	draft := req.Draft
	draft.ImageType, draft.DetailCreationMode, draft.ReferenceMode, draft.Count = "detail", "reference", "detail", 1
	draft.DetailScreenCount = &count
	draft.Brand, draft.PrintedTexts = "OPUS", "OPUS, 500ml"
	draft.References = []EcommerceReference{{ResourceID: "regen-prod", Role: "primary"}}
	draft.LayoutReferences = []EcommerceReference{{ResourceID: "regen-layout", Role: "style", Width: 4, Height: 4}}
	draft.AutoPackage = &EcommerceAutoPackage{ReferenceAnalysisVersion: 1, ReferenceTaskID: "analysis-1", Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "1:1"}}}
	draft.Execution = &model.EcommerceExecution{ID: "run-1", Status: "completed", Stage: "submitted", Model: "gpt-image-1", ChannelID: "channel", Parameters: map[string]any{"size": "1:1", "imageResolution": "1k", "count": 1}}
	plan := model.EcommercePlan{
		ProductSummary: "OPUS 水杯",
		Images: []model.EcommercePlanTask{{
			ID: "image-1", TaskID: "old-task", ImageType: "detail", Ratio: "1:1", Resolution: "1k", ImageModel: "gpt-image-1",
			Prompt: "原提示词", Copy: "精选好杯", MainVisual: "居中展示水杯", Composition: "居中",
			ReferenceScreen: &model.EcommerceReferenceScreen{
				SourceResourceID: "regen-layout", ScreenIndex: 1, Top: 0, Bottom: 1, TopPixel: &top, BottomPixel: &bottom,
				Width: 4, Height: 4, Content: "主视觉", Layout: "居中", Visual: "灰白背景", ProductView: "whole",
				TextLayerVersion: 1,
				TextRegions:      []model.EcommerceReferenceTextRegion{{ID: "t1", SourceText: "旧标题", Confidence: 0.99, Polygon: [][2]float64{{0, 0}, {3, 0}, {3, 2}, {0, 2}}}},
			},
			ReferenceCopy: []model.EcommerceReferenceCopy{{ID: "t1", Role: "copy", Text: "精选好杯"}},
		}},
	}
	draftJSON, _ := json.Marshal(draft)
	planJSON, _ := json.Marshal(plan)
	project := model.EcommerceProject{ID: "regen-proj", UserID: "user", Name: "水杯", Status: "completed", Revision: 1, DraftJSON: string(draftJSON), PlanJSON: string(planJSON)}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}

	updated, task, err := svc.RegenerateEcommerceExecutionImage("user", project.ID, EcommerceRegenerateImageRequest{
		ImageID:    "image-1",
		TaskID:     "old-task",
		Prompt:     "原提示词",
		Copy:       "新标题文案",
		Ratio:      "1:1",
		Resolution: "1k",
	})
	if err != nil {
		t.Fatalf("RegenerateEcommerceExecutionImage failed: %v", err)
	}
	if task == nil || task.ID == "old-task" {
		t.Fatalf("expected new task, got %+v", task)
	}
	decrypted, err := svc.decryptTaskInputJSON(task.InputJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(decrypted, `"referenceTextLayer"`) || !strings.Contains(decrypted, `"新标题文案"`) || !strings.Contains(decrypted, `"500ml"`) {
		t.Fatalf("regenerated task lost referenceTextLayer or productTexts: %s", decrypted)
	}
	var updatedPlan model.EcommercePlan
	if err := json.Unmarshal([]byte(updated.PlanJSON), &updatedPlan); err != nil || updatedPlan.Images[0].TaskID != task.ID {
		t.Fatalf("project plan was not updated with regenerated task: %v %+v", err, updatedPlan)
	}
}

func TestSingleViewShotAssignmentsAvoidExtremeAngles(t *testing.T) {
	shots := ecommerceagent.ShotAssignmentsWithViews(9, "detail", "水杯", 1)
	if len(shots) != 9 {
		t.Fatalf("got %d shots, want 9", len(shots))
	}
	for _, shot := range shots {
		for _, extreme := range []string{"75°", "80°", "85°", "70°", "65°", "60°"} {
			if strings.Contains(shot, extreme) {
				t.Fatalf("single-view shot forced extreme angle %s: %s", extreme, shot)
			}
		}
		if !strings.Contains(shot, "仅上传单张商品图") {
			t.Fatalf("missing single-view guard: %s", shot)
		}
	}
}

func TestFreeDetailTypographyBuyerShareAndRoboticChecklistGuard(t *testing.T) {
	headphone := EcommerceDraft{
		ImageType: "detail", DetailCreationMode: "free", Language: "zh-CN",
		Category: "头戴式耳机", ProductName: "浅蓝色头戴式耳机", Count: 10,
	}
	prompt := freeDetailMerchandisingPrompt(headphone)
	for _, want := range []string{"开头首屏", "全套高级字体", "买家分享", "layout=collage", "选购前，先看清这些"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("headphone merchandising prompt missing %q", want)
		}
	}

	industrial := EcommerceDraft{
		ImageType: "detail", DetailCreationMode: "free", Language: "zh-CN",
		Category: "工业设备", ProductName: "工业离心泵", Count: 8,
	}
	indPrompt := freeDetailMerchandisingPrompt(industrial)
	if !strings.Contains(indPrompt, "本品类不安排买家秀拼贴屏") {
		t.Fatalf("industrial prompt should avoid buyer share collage: %s", indPrompt)
	}

	plan := freeQualityPlan()
	plan.Images[5].FreeDetailShot.Layout = "collage"
	if err := validateFreeDetailQuality(EcommerceDraft{Category: "头戴式耳机", Count: 9}, plan); err != nil {
		t.Fatalf("collage layout should be accepted by free detail quality validator: %v", err)
	}

	execPrompt := freeDetailExecutionPromptForRefs(headphone, plan, model.EcommercePlanTask{
		ID: "image-6", ImageType: "detail", Copy: "买家分享\n通勤出街实拍",
		ProductView: "supporting",
		FreeDetailShot: &model.EcommerceFreeDetailShot{
			Role: "decision", Camera: "eye-level", Layout: "collage", Subject: "person",
			HumanFraming: "half-body", BuyerQuestion: "真实通勤佩戴颜值和搭配效果如何",
			Interaction: "多格自然佩戴实拍", Evidence: "商品图可见浅蓝耳罩与金属转轴",
		},
	}, nil)
	for _, want := range []string{"【高级字体与版式审美】", "【买家分享/达人实拍拼贴版式】"} {
		if !strings.Contains(execPrompt, want) {
			t.Fatalf("execution prompt missing %q", want)
		}
	}

	draft, merchPlan := washMerchandisingFixture()
	draft.Category, draft.ProductName = "头戴式耳机", "浅蓝色头戴式耳机"
	merchPlan.Images[1].ProductView = "none"
	merchPlan.Images[2].ProductView = "supporting"
	merchPlan.Images[3].ProductView = "supporting"
	merchPlan.Images[4].ProductView = "supporting"
	merchPlan.Images[5].ProductView = "supporting"
	merchPlan.Images[8].Copy = "选购前，先看清这些\n01 佩戴\n02 操作"
	if err := validateFreeDetailMerchandising(draft, merchPlan); err == nil || !strings.Contains(err.Error(), "生硬目录腔") {
		t.Fatalf("expected robotic checklist copy to be rejected, got: %v", err)
	}
}

func TestSampleBottomEdgeContinuityIgnoresForegroundObject(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 180, 100))
	bg := color.RGBA{R: 216, G: 228, B: 240, A: 255}
	fg := color.RGBA{R: 72, G: 84, B: 106, A: 255}
	for y := 0; y < 100; y++ {
		for x := 0; x < 180; x++ {
			c := bg
			if y >= 85 && x >= 60 && x < 120 {
				c = fg
			}
			img.SetRGBA(x, y, c)
		}
	}
	spec := sampleBottomEdgeContinuity(img)
	if strings.Contains(spec, "#48546A") {
		t.Fatalf("center foreground object poisoned background continuity: %s", spec)
	}
	if !strings.Contains(spec, "中部 #D8E4F0") {
		t.Fatalf("expected clean background #D8E4F0 in center continuity, got: %s", spec)
	}
}

func TestEcommerceDetailWebSearchPlatformsAndPromptBoundaries(t *testing.T) {
	draft := EcommerceDraft{
		WebSearch:          true,
		WebSearchPlatforms: []string{"douyin", "doudian", "xiaohongshu", "pdd"},
		Platform:           "taobao",
		Category:           "影音数码-头戴式耳机",
		ProductName:        "浅蓝色头戴式耳机",
	}
	platforms := ecommerceResearchPlatforms(draft)
	wantPlatforms := []string{"抖音", "抖店", "小红书", "拼多多"}
	if strings.Join(platforms, ",") != strings.Join(wantPlatforms, ",") {
		t.Fatalf("platforms = %v, want %v", platforms, wantPlatforms)
	}
	if kw := ecommerceWebSearchKeyword(draft); kw != "浅蓝色头戴式耳机" {
		t.Fatalf("keyword = %q", kw)
	}

	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "")
	s, _ := mockEcommerceAgentService(t)
	res := s.searchEcommerceDetailBenchmarks(context.Background(), draft)
	if res == nil || res.Status != "unavailable" {
		t.Fatalf("expected graceful unavailable status, got: %+v", res)
	}

	block := ecommerceWebResearchPrompt(&ecommerceWebResearch{
		Status:    "found",
		Keyword:   "头戴式耳机",
		Platforms: wantPlatforms,
		Sources:   []webSearchItem{{Title: "2026小红书爆款头戴耳机详情页拆解", Site: "xiaohongshu.com", Summary: "首屏大片加买家出街拼贴转化最高"}},
	})
	for _, want := range []string{"电商联网·多平台近期同款爆品调研", "抖音 / 抖店 / 小红书 / 拼多多", "绝不可直接虚构成当前商品的硬参数"} {
		if !strings.Contains(block, want) {
			t.Fatalf("web research prompt missing %q", want)
		}
	}
}

func TestWorkbenchValidationAcceptsBuyerShareCollageComponent(t *testing.T) {
	svc, _, _, _ := ecommerceCreationTestService(t)
	draft := EcommerceDraft{
		ImageType: "detail", DetailCreationMode: "free", Language: "zh-CN",
		Platform: "douyin", Category: "头戴式耳机", ProductName: "浅蓝色头戴式耳机", Count: 1,
		AutoPackage: &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "3:4"}}},
	}
	plan := model.EcommercePlan{
		ProductSummary:  "浅蓝色头戴式耳机",
		DesignDirection: "都市轻盈影音画报",
		VisualStrategy:  "浅雾蓝底配现代几何细中黑与冷石墨蓝字体",
		ConfirmedFacts:  []string{},
		UncertainFacts:  []string{},
		QualityChecks:   []string{"买家实拍拼贴屏"},
		Images: []model.EcommercePlanTask{{
			ID: "image-1", ImageType: "detail", Theme: "买家分享",
			Composition: "四格错落拍立得拼贴", MainVisual: "通勤出街与书桌佩戴实拍",
			PerformanceAngle:     "场景体验｜真实日常佩戴与搭配氛围",
			InformationComponent: "买家实拍拼贴｜顶部精致标题配四格错落微圆角生活实拍，留白充足",
			Copy:                 "买家分享\n通勤出街实拍",
			Prompt:               "现代画报四格实拍拼贴", ProductView: "supporting",
			FreeDetailShot: &model.EcommerceFreeDetailShot{
				Role: "hook", Camera: "eye-level", Layout: "collage", Subject: "person",
				HumanFraming: "half-body", BuyerQuestion: "不同日常场景佩戴是否自然好看",
				Interaction: "四位年轻人在通勤和咖啡馆自然佩戴", Evidence: "商品图可见浅蓝耳罩与金属转轴",
				CopySlots: []model.EcommerceFreeCopySlot{
					{ID: "h1", Role: "headline", Text: "买家分享", Position: "顶部居中主标题"},
					{ID: "b1", Role: "body", Text: "通勤出街实拍", Position: "标题下方副标"},
				},
			},
		}},
	}
	raw, _ := json.Marshal(plan)
	metadata := map[string]any{
		"ecommerceAgentAdapter":                   "workbench-v1",
		"ecommerceAutoPackage":                    true,
		"ecommerceDraft":                          draft,
		"ecommerceFreeDetailCopySlots":            true,
		"ecommerceFreeDetailQualityVersion":       2,
		"ecommerceFreeDetailMerchandisingVersion": 1,
	}
	if err := svc.validateEcommerceWorkbenchResult("user", canvasGenerationInput{Metadata: metadata}, map[string]any{"text": string(raw)}); err != nil {
		t.Fatalf("expected 买家实拍拼贴 informationComponent to pass validation, got: %v", err)
	}
}
