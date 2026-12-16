package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestEcommerceFreeDetailExecutionWithoutReference(t *testing.T) {
	svc, db, req := executionFixture(t)
	text := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "text-test")
	text.Text.References.MaxImages = 2
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "cm").Update("capability_config_json", mustEncodeModelCapabilityConfig(t, text)).Error; err != nil {
		t.Fatal(err)
	}
	saveEcommercePackageFixtureImage(t, svc, db, "free-product", "user")
	req.Draft.ImageType, req.Draft.DetailCreationMode, req.Draft.ReferenceMode = "detail", "free", "product"
	req.Draft.Count = 2
	req.Draft.Instruction = "墨绿配米白，第二屏只讲使用场景，不出现包装"
	req.Draft.References = []EcommerceReference{{ResourceID: "free-product", Role: "primary"}}
	req.Draft.LayoutReferences = nil
	req.Draft.AutoPackage = &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "1:1"}, {Kind: "detail", Ratio: "1:1"}}}
	req.ReferenceImages = nil
	metadata := map[string]any{"ecommerceDraft": req.Draft}
	prompt, err := svc.prepareEcommercePackageRecognition("user", map[string]any{}, metadata)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"已审核知识检索结果", req.Draft.Instruction, "outline.description", "主色", "bottomJoin"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("recognition omitted %q", want)
		}
	}
	project, err := svc.StartEcommerceExecution("user", req)
	if err != nil {
		t.Fatal(err)
	}
	project = executionAdvance(t, svc, project.ID)
	planner, err := svc.repo.TaskForUser("user", executionDraft(t, project).PlanningTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var input canvasGenerationInput
	if err := json.Unmarshal([]byte(planner.InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	if len(input.ReferenceImages) != 1 || !strings.Contains(planner.Prompt, freeDetailQualityMethod) || !strings.Contains(planner.Prompt, req.Draft.Instruction) {
		t.Fatal("planning lost product, instructions or free-detail contract")
	}
	if input.TextOptions.MaxOutputTokens != 6600 || strings.Contains(planner.Prompt, "【已保存对话") || !strings.Contains(planner.Prompt, "【简洁、完整的执行稿】") {
		t.Fatal("free detail lost its bounded standalone planning contract")
	}
	const seam = "左中右均为米白 #eee8dc，左侧墨绿曲面在 x=0.22 处垂直延续，细砂纹与柔光保持一致"
	plan := model.EcommercePlan{DesignDirection: "以便携风扇的通勤使用与可见网罩设计回答选购问题", ProductSummary: "便携风扇", VisualStrategy: "商品墨绿配米白", ConfirmedFacts: []string{}, UncertainFacts: []string{}, QualityChecks: []string{}}
	for i, title := range []string{"网罩细节", "自然清风"} {
		page := ecommerceWorkbenchTestPage("image-"+[]string{"1", "2"}[i], "detail", "", "", title)
		page.Goal, page.Fidelity = "", ""
		page.PerformanceAngle = "可见设计｜以真实可见外观组织本屏内容"
		page.InformationComponent = "标题导语｜左上留白放标题并保留清晰可阅读的文字层级"
		page.ProductView = []string{"detail", "none"}[i]
		page.FreeDetailShot = &model.EcommerceFreeDetailShot{Role: []string{"hook", "closing"}[i], Camera: []string{"macro", "eye-level"}[i], Layout: []string{"detail-window", "quiet-close"}[i], Subject: "product", Interaction: "静置于真实桌面，不添加手部", Evidence: "商品参考图可见网罩与绿色外壳"}
		page.FreeDetailShot.CopySlots = []model.EcommerceFreeCopySlot{{ID: "title", Role: "headline", Text: title, Position: "左上留白标题区"}}
		page.FreeDetailShot.BuyerQuestion = []string{"怎样判断可见网罩设计", "如何融入日常通勤生活"}[i]
		page.FreeDetailShot.HumanFraming = "none"
		page.FreeDetailShot.Focus = title
		page.MainVisual = []string{"扇叶外侧的墨绿网罩局部", "通勤者在站台感受夏日微风"}[i]
		page.FreeDetailShot.ProductState = []string{"固定", "无"}[i]
		plan.Images = append(plan.Images, page)
	}
	result := map[string]any{}
	check := func() error {
		raw, _ := json.Marshal(plan)
		result["text"] = string(raw)
		return svc.validateEcommerceWorkbenchResult("user", input, result)
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), "衔接") {
		t.Fatalf("missing seam accepted: %v", err)
	}
	plan.Images[0].BottomJoin = seam
	if err := check(); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result)
	if err := db.Model(&model.Task{}).Where("id = ?", planner.ID).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	for range 3 {
		project = executionAdvance(t, svc, project.ID)
		if state := executionDraft(t, project).Execution; state.Error != "" {
			t.Fatal(state.Error)
		}
	}
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plan.Images[0].Prompt, "【本轮已选Skills图片执行约束") || strings.Contains(plan.Images[0].Prompt, "【留白与防裁切·最终排版约束】") {
		t.Fatal("compact free detail still appended the planner catalogue")
	}
	firstTask, secondTask := plan.Images[0].TaskID, plan.Images[1].TaskID
	if firstTask == "" || secondTask == "" || firstTask == secondTask {
		t.Fatal("next segment must be submitted before the first returns")
	}
	for range 2 {
		project = executionAdvance(t, svc, project.ID)
	}
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil || plan.Images[1].TaskID != secondTask {
		t.Fatal("polling replaced the second task")
	}
	if err := db.Model(&model.Task{}).Where("id = ?", firstTask).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	project, err = svc.RetryEcommerceExecution("user", project.ID, firstTask)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil || plan.Images[0].TaskID == firstTask || plan.Images[1].TaskID != secondTask || !executionDraft(t, project).Execution.Active() {
		t.Fatal("retry should only replace failed task")
	}
	firstTask = plan.Images[0].TaskID
	saveEcommercePackageFixtureImage(t, svc, db, "generated-first", "user")
	if err := db.Model(&model.Task{}).Where("id = ?", firstTask).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": `{"images":[{"url":"resource:generated-first"}]}`}).Error; err != nil {
		t.Fatal(err)
	}
	project = executionAdvance(t, svc, project.ID)
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil || plan.Images[1].TaskID != secondTask {
		t.Fatal("completion replaced a downstream task")
	}
	for i, page := range plan.Images {
		task, err := svc.repo.TaskForUser("user", page.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		var imageInput canvasGenerationInput
		if err := json.Unmarshal([]byte(task.InputJSON), &imageInput); err != nil {
			t.Fatal(err)
		}
		if i == 0 && (len(imageInput.ReferenceImages) != 1 || !strings.Contains(task.Prompt, seam) || page.ReferenceScreen != nil) {
			t.Fatalf("screen %d lost subject or shared edge", i+1)
		}
		if i == 0 && (!strings.Contains(task.Prompt, "【本屏唯一焦点】网罩细节") || !strings.Contains(task.Prompt, "本屏实际呈现状态：固定")) {
			t.Fatal("focus or state lost between planner, persisted plan and retried image task")
		}
		if i == 1 && (len(imageInput.ReferenceImages) != 0 || !strings.Contains(task.Prompt, seam) || page.ReferenceScreen != nil) {
			t.Fatalf("screen 2 (productView=none) should not receive raw image strip or product packshot: refs=%+v", imageInput.ReferenceImages)
		}
		if i == 1 && (!strings.Contains(task.Prompt, "本屏商品不出镜") || strings.Contains(task.Prompt, ecommerceProductAnchor)) {
			t.Fatal("information screen was forced to show product")
		}
		if i == 1 && (strings.Contains(task.Prompt, "实际接续参考") || !strings.Contains(task.Prompt, "【上边缘衔接】"+seam)) {
			t.Fatal("parallel segment must use planned edge")
		}
	}
}

func TestEcommerceFreeDetailOptionalInspirationAndValidation(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", DetailCreationMode: "free", ReferenceMode: "style", Count: 1, Platform: "taobao", Language: "zh-CN", AutoPackage: &EcommerceAutoPackage{Slots: []ecommercePackageSlot{{Kind: "detail", Ratio: "3:4"}}}, LayoutReferences: []EcommerceReference{{ResourceID: "inspiration", Role: "style"}}}
	if err := validateEcommercePackageSettings(draft); err != nil {
		t.Fatal(err)
	}
	if ecommerceUsesVisualReference(draft) || ecommercePackageLayoutNumber(draft, 0) != 0 || ecommerceDraftKnowledgeRequest(draft).ReferenceMode != "product" {
		t.Fatal("inspiration changed free creation into reference replication")
	}
	if len(ecommerceExecutionReferences(draft, nil)) != 0 {
		t.Fatal("free creation leaked inspiration/competitor photo into image generation")
	}
	draft.References = []EcommerceReference{{ResourceID: "own-product", Role: "primary"}}
	gotRefs := ecommerceExecutionReferences(draft, nil)
	if len(gotRefs) != 1 || gotRefs[0].ResourceID != "own-product" {
		t.Fatalf("free creation should send only product photos to image generator, got %+v", gotRefs)
	}
	if err := (&Service{}).validateEcommerceReferencePlan("user", draft, &model.EcommercePlan{}); err != nil {
		t.Fatalf("optional inspiration required a replication summary: %v", err)
	}
	if err := validateEcommerceFreeDetailPage(draft, model.EcommercePlanTask{}, 0); err == nil {
		t.Fatal("missing productView accepted")
	}
	auto := 0
	draft.DetailScreenCount = &auto
	if err := validateEcommercePackageSettings(draft); err == nil {
		t.Fatal("free creation accepted reference auto-slicing")
	}
}
