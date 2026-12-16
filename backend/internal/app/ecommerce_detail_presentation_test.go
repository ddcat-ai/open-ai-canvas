package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
)

func TestFreeDetailPresentationRejectsCameraOnlyChanges(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", ProductName: "吸管杯", Count: 10}
	var plan model.EcommercePlan
	for i, focus := range []string{"整体", "杯口", "内壁", "握持", "桌面", "注水", "杯底", "饮用", "选购", "收束"} {
		plan.Images = append(plan.Images, model.EcommercePlanTask{
			ID: fmt.Sprint(i), ProductView: "whole", Composition: fmt.Sprintf("不同构图%d", i),
			FreeDetailShot: &model.EcommerceFreeDetailShot{Focus: focus, ProductState: "半杯水插吸管", Layout: "editorial", Camera: []string{"front", "overhead"}[i%2]},
		})
	}
	draft.Instruction = "不要每屏都展示整件"
	check := func(want string) {
		t.Helper()
		err := validateFreeDetailPresentation(draft, plan)
		if !errors.Is(err, errFreeDetailQuality) || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected repair for %s, got %v", want, err)
		}
	}
	check("重复临时状态")
	check("whole最多3屏")
	draft.Instruction = "每屏保留原样，展示整件"
	if err := validateFreeDetailPresentation(draft, plan); err != nil {
		t.Fatal(err)
	}
	draft.Instruction = "每屏都展示商品"
	for i := range plan.Images {
		page := &plan.Images[i]
		page.ProductView = []string{"whole", "detail", "detail", "supporting", "supporting", "detail", "detail", "supporting", "detail", "whole"}[i]
		page.FreeDetailShot.ProductState = []string{"半杯水插吸管", "固定", "空杯", "手握", "静置桌面", "注水中", "固定", "饮用中", "固定", "固定"}[i]
	}
	check("layout至少3种")
	plan.Images[1].FreeDetailShot.Layout = "detail-window"
	plan.Images[3].FreeDetailShot.Layout = "full-scene"
	if err := validateFreeDetailPresentation(draft, plan); err != nil {
		t.Fatal(err)
	}
	page := plan.Images[2]
	prompt := freeDetailExecutionPrompt(draft, plan, page)
	for _, want := range []string{"本屏唯一焦点】内壁", "本屏实际呈现状态：空杯", "不补全整件", "功能部件与在售内容物不能删改"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q in image request", want)
		}
	}
	plan.Images[6].FreeDetailShot.Focus = "杯 口"
	check("焦点和状态相同")
	plan.Images[6].FreeDetailShot.ProductState = ""
	check("须填focus")
}

func TestFreeDetailChoosesStoryForActualProduct(t *testing.T) {
	for _, tc := range []struct{ product, want, avoid string }{
		{"随行吸管杯", "内壁", "机关"},
		{"六面忙碌盒玩具", "接触点", "吸管"},
		{"宠物玩具", "适用物种", "吸管"},
	} {
		draft := EcommerceDraft{ProductName: tc.product, Count: 10}
		prompt := freeDetailMerchandisingPrompt(draft)
		if !strings.Contains(prompt, tc.want) || strings.Contains(prompt, tc.avoid) {
			t.Errorf("wrong story for %s: %s", tc.product, prompt)
		}
	}
}

func TestEcommerceDetailDesignResearchReachesPlanner(t *testing.T) {
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "test")
	t.Setenv("VOLC_WEB_SEARCH_URL", "https://design-search.invalid/query")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var calls atomic.Int32
	http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "design-search.invalid" {
			return old.RoundTrip(r)
		}
		calls.Add(1)
		var req struct{ Query, TimeRange string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		if strings.Contains(req.Query, "私有") {
			t.Error("private instruction sent to search")
		}
		body := `{"Result":{"WebResults":[{"Title":"消费需求","Url":"https://shop.example/one"}]}}`
		if strings.Contains(req.Query, "产品说明书") || strings.Contains(req.Query, "同款 操作") {
			if req.TimeRange != "" {
				t.Error("manual time filter")
			}
			body = `{"Result":{"WebResults":[{"Title":"随行杯说明","Url":"https://manual.example/cup","Summary":"提环穿指携带"}]}}`
		}
		if strings.HasPrefix(req.Query, "site:") {
			host, _, _ := strings.Cut(strings.TrimPrefix(strings.Fields(req.Query)[0], "site:"), "/")
			host = strings.TrimPrefix(host, "www.")
			if req.TimeRange != "" || !strings.Contains(req.Query, "随行杯") {
				t.Errorf("wrong design query: %+v", req)
			}
			body = fmt.Sprintf(`{"Result":{"WebResults":[{"Title":"伪站","Url":"https://%[1]s.example/a"},{"Title":"搜索页","Url":"https://www.%[1]s/search/image"},{"Title":"案例","Url":"https://www.%[1]s/work/one","Summary":"跨栏构图"},{"Title":"重复","Url":"https://www.%[1]s/work/one?utm=x"}]}}`, host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	svc, _, _, _ := ecommerceCreationTestService(t)
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", Platform: "taobao", ProductName: "随行杯" + newID()[:8], Category: "水具-随行杯", Instruction: "私有要求", Count: 1, AutoPackage: &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "3:4"}}}}
	if got := svc.searchEcommerceDetailBenchmarks(context.Background(), draft); got != nil || calls.Load() != 0 {
		t.Fatal("disabled search made calls")
	}
	draft.WebSearch = true
	meta := map[string]any{}
	prompt, err := svc.prepareFreeDetailPackage("user", "new", draft, map[string]any{}, meta)
	if err != nil {
		t.Fatal(err)
	}
	research, ok := meta["ecommerceWebResearch"].(*ecommerceWebResearch)
	if !ok || research.DesignStatus != "found" || len(research.DesignSources) != 4 || len(research.Sources) != 1 || calls.Load() != 9 {
		t.Fatalf("wrong source mix after %d calls: %+v", calls.Load(), research)
	}
	for _, want := range []string{"huaban.com", "zcool.com.cn", "behance.net", "跨栏构图", "消费需求", "提环穿指携带", "本款功能策划", "productState", "国际品牌产品专题"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("planner missing %q", want)
		}
	}
	if strings.Contains(prompt, "伪站") || strings.Contains(prompt, "utm=x") {
		t.Fatal("invalid host or duplicate in planner")
	}
	onlyDesign := ecommerceWebResearchPrompt(&ecommerceWebResearch{Status: "found", DesignSources: research.DesignSources})
	if !strings.Contains(onlyDesign, "跨栏构图") || strings.Contains(onlyDesign, "爆品调研") {
		t.Fatal("portfolio described as hot product evidence")
	}
	svc.searchEcommerceDetailBenchmarks(context.Background(), draft)
	if calls.Load() != 9 {
		t.Fatal("unexpected cache miss")
	}
	draft.ImageType = "main"
	if got := svc.searchEcommerceDetailBenchmarks(context.Background(), draft); calls.Load() != 12 || len(got.DesignSources) != 0 {
		t.Fatal("detail cache or design searches leaked into main image planning")
	}
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "")
	draft.ImageType = "detail"
	if prompt := ecommerceWebResearchPrompt(svc.searchEcommerceDetailBenchmarks(context.Background(), draft)); !strings.Contains(prompt, "未取得可用") || strings.Contains(prompt, "跨栏构图") {
		t.Fatal("unavailable design research incorrectly presented as successful")
	}
}
func TestFreeDetailSingleImageFunctionResearch(t *testing.T) {
	svc, db, _ := executionFixture(t)
	d := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", WebSearch: true, References: []EcommerceReference{{ResourceID: "product", Role: "primary"}}}
	in, _ := json.Marshal(map[string]any{"metadata": map[string]any{"stage": "package-recognition", "ecommerceDraft": d}})
	p := ecommercePackageProduct{Brand: "示例", ProductName: "随行杯", PrintedTexts: "示例，XC-31", SearchModel: "XC-31", SearchParts: "翻盖 提环"}
	rec, _ := json.Marshal(ecommercePackageRecognition{Product: p})
	out, _ := json.Marshal(map[string]any{"text": string(rec)})
	task := model.Task{ID: "recognition", UserID: "user", Type: "canvas_text", Status: model.TaskStatusSucceeded, InputJSON: string(in), ResultJSON: string(out)}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.freeDetailPlanningDraft("user", d)
	if err != nil {
		t.Fatal(err)
	}
	r := newDetailFunctionResearch(got, "")
	if len(r.Queries) != 2 || !strings.Contains(r.Queries[1], "示例 XC-31 随行杯 翻盖 提环") {
		t.Fatalf("wrong query %+v", r)
	}
	wrong := webSearchItem{Title: "XC-31Pro 感温显示"}
	r.selectSources([]webSearchItem{wrong, {Title: "XC-31 使用说明", Summary: "翻盖露出饮口"}})
	prompt := ecommerceWebResearchPrompt(&ecommerceWebResearch{Status: "found", Functions: r})
	if r.ModelMentions != 1 || strings.Contains(prompt, "感温显示") || !strings.Contains(prompt, "翻盖露出饮口") {
		t.Fatal("wrong model evidence")
	}
	r = newDetailFunctionResearch(got, "")
	r.selectSources([]webSearchItem{wrong})
	if !strings.Contains(r.prompt(), "未取得可用同款") {
		t.Fatal("wrong model promoted")
	}
	p.PrintedTexts = "XC-31Plus"
	if recognizedFunctionIdentity(d, p).Model != "" {
		t.Fatal("partial model")
	}
	if newDetailFunctionResearch(EcommerceDraft{PrintedTexts: "型号：CD-50，私有信息"}, "杯子").Model != "CD-50" {
		t.Fatal("old recognition")
	}
	page := model.EcommercePlanTask{PerformanceAngle: "实际操作｜翻盖露出饮口", ProductView: "detail", ImageType: "detail"}
	image := freeDetailExecutionPromptForRefs(d, model.EcommercePlan{}, page, nil)
	if !strings.Contains(image, "翻盖露出饮口") || strings.Contains(image, "使用说明") {
		t.Fatal("image prompt missing function or leaked search")
	}
}
