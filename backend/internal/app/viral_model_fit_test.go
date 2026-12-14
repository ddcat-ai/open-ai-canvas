package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
	"yingce/backend/internal/model"
)

func TestViralAutoFitLongDialoguePreservesEveryWord(t *testing.T) {
	line := strings.Repeat("这个商品的使用方法很简单，先打开再按一下。", 8)
	line = "女主：@音频1 " + line
	original := ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: "产品操作", Voiceover: line}}}
	fitted, segments, err := viralAutoFitScript(original, &ViralScriptInputs{GenerateAudio: true}, []int{5, 10, 15}, 300)
	if err != nil {
		t.Fatal(err)
	}
	var spoken string
	for _, shot := range fitted.Shots {
		spoken += shot.Voiceover
		if !viralDialogueFits(shot.Voiceover, shot.End-shot.Start) {
			t.Fatal("speech exceeds shot duration")
		}
	}
	if spoken != line || fitted.ExtendedSeconds <= 15 || len(segments) < 2 {
		t.Fatalf("lost speech or failed to extend: %d %d", fitted.ExtendedSeconds, len(segments))
	}
	if !strings.Contains(fitted.Shots[1].Delivery, "女主") || !strings.Contains(fitted.Shots[1].Delivery, "@音频1") {
		t.Fatal("continuation lost speaker or voice")
	}
	if original.Shots[0].End != 15 || original.Shots[0].Voiceover != line {
		t.Fatal("modified parent script")
	}
	if err := validateViralExecutionDialogue(fitted, segments); err != nil {
		t.Fatal(err)
	}
	for _, segment := range segments {
		if !slices.Contains([]int{5, 10, 15}, segment.Seconds) {
			t.Fatal("unsupported duration")
		}
	}
}

func TestViralAutoFitEmptyScriptReturnsError(t *testing.T) {
	for _, allowed := range [][]int{nil, {15}} {
		if _, _, err := viralAutoFitScript(ViralScript{}, &ViralScriptInputs{}, allowed, 300); err == nil {
			t.Fatal("empty script accepted")
		}
	}
}

func TestViralFitDenseSingleShotPreservesDescriptionAndFacts(t *testing.T) {
	text := strings.Repeat("保持蓝色瓶身与原有商标，不添加任何功效。", 420)
	inputs := &ViralScriptInputs{Language: "中文", GenerateAudio: true}
	original := ViralScript{ProductClarity: &ViralProductClarity{Identity: "蓝色保温杯", Usage: "旋开杯盖", Proof: "只展示已有结构"}, Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: text, Voiceover: "这是蓝色保温杯。", Delivery: "自然"}}}
	profile := &VideoCapabilityConfig{}
	profile.References.PromptMaxChars = 8000
	params := VideoReplicationParameters{Model: "seedance-2", GenerateAudio: true}
	script, segments, err := viralAutoFitScript(original, inputs, []int{15}, 300)
	if err != nil {
		t.Fatal(err)
	}
	script, segments, err = viralFitExecutionPrompts(script, inputs, segments, params, profile, "lec-video", []int{15}, 300, nil, "", true, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) < 2 {
		t.Fatal("oversized single shot was not split")
	}
	var descriptions, spoken string
	for _, shot := range script.Shots {
		descriptions += shot.Visual
		spoken += shot.Voiceover
	}
	if !strings.Contains(descriptions, text) || spoken != original.Shots[0].Voiceover {
		t.Fatal("description or dialogue changed")
	}
	for _, segment := range segments {
		full := viralExecutionPrompt(script, inputs, segment, params, nil, "")
		if !viralPromptFits(full, segment.Start > 0, 2, params, profile, "lec-video") {
			t.Fatalf("full provider prompt too long: %d", utf8.RuneCountInString(full))
		}
		if !strings.Contains(full, "蓝色保温杯") {
			t.Fatal("product identity missing")
		}
	}
	if err := validateViralExecutionDialogue(script, segments); err != nil {
		t.Fatal(err)
	}
}

func TestViralFittedPromptGuardsDelayedProductEntrance(t *testing.T) {
	delayedToSeg2 := ViralScript{
		Overview:       []string{"复古武侠雨夜棚景"},
		ProductClarity: &ViralProductClarity{Identity: "镜头3亮相@图片1浅蓝耳机", Usage: "镜头3戴上耳机按侧键", Proof: "镜头4破阵"},
		Director: &ViralDirectorPlan{
			Tone:            "悬疑张力",
			Pacing:          "前15秒铺垫冲突，16秒亮出耳机",
			PropPolicy:      "严格按@图片1浅蓝耳机外形执行",
			OpeningStyle:    "纯冲突开场",
			HookFirstFrame:  "雨夜鼓阵围攻@图片2女侠",
			HookBy3s:        "鼓声震碎灯影，女侠孤立无援",
			HookProductLink: "第16秒亮出@图片1破局",
			HookPayoff:      "耳机破阵收尾",
			EditStyle:       "急推快切",
		},
		Shots: []ViralScriptShot{
			{Start: 0, End: 8, Visual: "全景演武棚 @图片5，鼓手围攻 @图片2 女侠", Camera: "俯拍", Performance: "眉头紧锁"},
			{Start: 8, End: 15, Visual: "近景 @图片2 被锣声逼退", Camera: "急推", Performance: "剑尖颤抖"},
			{Start: 15, End: 30, Visual: "特写 @图片2 从袖中亮出 @图片1 浅蓝耳机戴上", Camera: "特写", Performance: "眼神骤定"},
		},
	}
	seg1 := viralFittedScriptPrompt(delayedToSeg2, &ViralScriptInputs{StudioStoryID: "story-1"}, 0, 15)
	if strings.Contains(seg1, "@图片1") || strings.Contains(seg1, "商品事实：") || strings.Contains(seg1, "商品关联：") {
		t.Fatalf("segment 1 leaked delayed product into prompt: %s", seg1)
	}
	if !strings.Contains(seg1, "本段暂不出场商品") {
		t.Fatalf("segment 1 missing explicit no-product guard: %s", seg1)
	}
	if extra := viralMissingDirection(delayedToSeg2, seg1, 0, 15); strings.Contains(extra, "道具依据") || strings.Contains(extra, "@图片1") {
		t.Fatalf("viralMissingDirection re-injected product prop into no-product segment: %s", extra)
	}
	seg2 := viralFittedScriptPrompt(delayedToSeg2, &ViralScriptInputs{StudioStoryID: "story-1"}, 15, 30)
	if !strings.Contains(seg2, "商品事实：") || !strings.Contains(seg2, "道具：严格按@图片1浅蓝耳机外形执行") || strings.Contains(seg2, "本段暂不出场商品") {
		t.Fatalf("segment 2 lost product guidance when product actually enters: %s", seg2)
	}

	delayedWithinSeg1 := delayedToSeg2
	delayedWithinSeg1.Shots = []ViralScriptShot{
		{Start: 0, End: 8, Visual: "全景演武棚 @图片5，鼓手围攻 @图片2 女侠", Camera: "俯拍", Performance: "眉头紧锁"},
		{Start: 8, End: 15, Visual: "特写 @图片2 亮出 @图片1 浅蓝耳机戴上", Camera: "特写", Performance: "眼神骤定"},
	}
	midSeg1 := viralFittedScriptPrompt(delayedWithinSeg1, &ViralScriptInputs{StudioStoryID: "story-1"}, 0, 15)
	if !strings.Contains(midSeg1, "商品出场时序：前段未标注 @图片1 的镜头严禁提前出现或手持商品") || strings.Contains(midSeg1, "商品关联：") {
		t.Fatalf("mid-segment delayed product missing timing guard: %s", midSeg1)
	}
}

func TestViralPruneSegmentReferencesDropsUnusedProductAndRemaps(t *testing.T) {
	refs := []map[string]string{
		{"resourceId": "prod-1", "role": "reference"},
		{"resourceId": "hero-2", "role": "reference"},
		{"resourceId": "foe-3", "role": "reference"},
		{"resourceId": "mentor-4", "role": "reference"},
		{"resourceId": "scene-5", "role": "reference"},
	}
	prompt := "0-8秒：全景 @图片5，@图片2 与 @图片3 对峙。\n8-15秒：近景 @图片2 回头望向 @图片5。"
	remapped, kept := viralPruneSegmentReferences(prompt, refs)
	if len(kept) != 3 || kept[0]["resourceId"] != "hero-2" || kept[1]["resourceId"] != "foe-3" || kept[2]["resourceId"] != "scene-5" {
		t.Fatalf("unexpected pruned references: %+v", kept)
	}
	wantPrompt := "0-8秒：全景 @图片3，@图片1 与 @图片2 对峙。\n8-15秒：近景 @图片1 回头望向 @图片3。"
	if remapped != wantPrompt {
		t.Fatalf("unexpected remapped prompt:\ngot:  %s\nwant: %s", remapped, wantPrompt)
	}

	// Legacy prompt without @图片N keeps all references intact.
	legacy, keptLegacy := viralPruneSegmentReferences("纯文字画面描述，无引用编号", refs)
	if legacy != "纯文字画面描述，无引用编号" || len(keptLegacy) != len(refs) {
		t.Fatalf("legacy prompt was altered: %q len=%d", legacy, len(keptLegacy))
	}
}

func TestViralPrepareIsReadOnlyAndSubmissionUsesPreparedPlan(t *testing.T) {
	s, db, params, images := newViralBillingFixture(t, "fixed_request", []int{15})
	item, err := s.repo.ChannelModelByKey(params.ChannelID, params.Model)
	if err != nil {
		t.Fatal(err)
	}
	config, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	config.Video.Ratios, config.Video.DefaultRatio = []string{"16:9"}, "16:9"
	item.CapabilityConfigJSON = mustEncodeModelCapabilityConfig(t, config)
	if err = db.Save(item).Error; err != nil {
		t.Fatal(err)
	}
	params.TargetSeconds = 30
	params.Viral = &ViralPlanOptions{Stage: "script", Confirmed: true}
	draft, err := s.CreateVideoReplicationProject("user", VideoReplicationProjectInput{Parameters: &params})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddVideoReplicationAsset("user", draft.ID, VideoReplicationAssetInput{Category: images[0].Category, ResourceID: images[0].ResourceID}); err != nil {
		t.Fatal(err)
	}
	assets, err := s.repo.VideoReplicationAssets("user", draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	script := ViralScript{ID: "prepared-script", Title: "商品", Shots: []ViralScriptShot{{Start: 0, End: 15, Visual: "展示商品"}, {Start: 15, End: 30, Visual: "使用商品"}}}
	inputs := &ViralScriptInputs{ModelFamily: "seedance", MediaDigest: viralMediaDigest(assets, params)}
	raw, _ := json.Marshal(VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{ModelFamily: "seedance", Batches: []ViralScriptBatch{{ID: "batch", Seconds: 30, Scripts: []ViralScript{script}, Inputs: inputs}}}})
	if err = db.Model(&model.VideoReplicationProject{}).Where("id = ?", draft.ID).Update("analysis_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	before, _ := s.repo.VideoReplicationProject("user", draft.ID)
	input := ViralGenerateInput{AutoFit: true, ScriptID: script.ID, Model: params.Model, ChannelID: params.ChannelID, Ratio: params.Ratio, Resolution: params.Resolution, MaxReferenceImages: 3}
	input.Ratio, input.Resolution, input.MaxReferenceImages = "4:3", "1080P", 0
	input.ShotSeconds = []int{30}
	input.Segments = []ViralGenerateSegment{{Seconds: 30, Prompt: "旧模型的提示词"}}
	var resourcesBefore, projectsBefore int64
	db.Model(&model.Resource{}).Count(&resourcesBefore)
	db.Model(&model.VideoReplicationProject{}).Count(&projectsBefore)
	first, err := s.PrepareViralVideo("user", draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.MaxReferenceImages != 3 || first.Resolution != "480P" || first.Ratio == "4:3" || len(first.Segments) != 2 || first.Segments[0].Seconds != 15 {
		t.Fatalf("stale model parameters survived: %+v", first)
	}
	input.Segments = first.Segments
	second, err := s.PrepareViralVideo("user", draft.ID, input)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("prepare not stable: %+v %+v %v", first, second, err)
	}
	after, _ := s.repo.VideoReplicationProject("user", draft.ID)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("prepare mutated parent project")
	}
	var resourcesAfter, projectsAfter int64
	db.Model(&model.Resource{}).Count(&resourcesAfter)
	db.Model(&model.VideoReplicationProject{}).Count(&projectsAfter)
	if resourcesBefore != resourcesAfter || projectsBefore != projectsAfter {
		t.Fatal("prepare created a resource or project")
	}
	for _, row := range []any{&model.Task{}, &model.BillingOrder{}, &model.VideoReplicationShotRun{}} {
		var count int64
		db.Model(row).Count(&count)
		if count != 0 {
			t.Fatalf("prepare wrote %T count %d", row, count)
		}
	}
	input.AutoFit = false
	input.ShotSeconds = nil
	input.ReferenceLayout = first.ReferenceLayout
	input.Segments = append([]ViralGenerateSegment(nil), first.Segments...)
	input.Segments[0].Prompt += "\n用户明确要求：杯盖始终放在右侧；保留原商标。"
	manual, err := s.PrepareViralVideo("user", draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if manual.Segments[0].Prompt != input.Segments[0].Prompt {
		t.Fatal("manual instructions were rewritten")
	}
	input.IdempotencyKey = "prepared-submit"
	created, err := s.GenerateViralVideo("user", draft.ID, input, "")
	if err != nil {
		t.Fatal(err)
	}
	if created.Plan == nil || created.Plan.TargetSeconds != manual.ActualDuration || created.Plan.EstimatedCredits != manual.EstimatedCredits {
		t.Fatalf("submission differs from preparation: %+v %+v", created.Plan, manual)
	}
	stored, _ := s.repo.VideoReplicationProject("user", created.ID)
	var board VideoReplicationStoryboard
	if err = json.Unmarshal([]byte(stored.StoryboardJSON), &board); err != nil {
		t.Fatal(err)
	}
	if len(board.Shots) != len(manual.Segments) {
		t.Fatal("submitted segment count changed")
	}
	for i, shot := range board.Shots {
		if shot.DurationSec != manual.Segments[i].Seconds || !strings.Contains(shot.Prompt, manual.Segments[i].Prompt) {
			t.Fatal("submitted prompt or duration changed")
		}
		if strings.Count(shot.Prompt, "## 真人表演") != 1 {
			t.Fatal("system instructions duplicated")
		}
	}
}

func TestViralReferencePlanPacksOnlyKnownProductAnglesAndReservesAllMedia(t *testing.T) {
	images := make([]model.VideoReplicationAsset, 8)
	analysis := &ViralPlanAnalysis{}
	for i := range images {
		images[i] = model.VideoReplicationAsset{ID: fmt.Sprint(i), ResourceID: fmt.Sprint(i), Category: model.VideoReplicationAssetProductImage}
		analysis.Materials = append(analysis.Materials, ViralMaterialAnalysis{ResourceID: fmt.Sprint(i), Description: "【商品】同一保温杯的补充角度"})
	}
	analysis.Materials[1].Description = "【人物】店员"
	analysis.Materials[2].Description = "【商品】包装文字细节"
	plan, mapping, err := viralFitImageReferences(images, analysis, 9, 9, 2)
	if err != nil || len(plan) != 7 {
		t.Fatalf("plan=%v err=%v", plan, err)
	}
	if mapping[1] != "@图片1" || strings.Contains(mapping[2], "格") || strings.Contains(mapping[3], "格") {
		t.Fatalf("protected primary/person/packaging packed: %v", mapping)
	}
	if viralTailFrameFits(2, len(plan), 9, 2, 9) {
		t.Fatal("tail exceeds total nine")
	}
	if len(mapping) != len(images) {
		t.Fatal("lost original image")
	}
	for i := range analysis.Materials {
		analysis.Materials[i].Description = "【人物】独立角色"
	}
	if _, _, err = viralFitImageReferences(images, analysis, 9, 9, 2); err == nil {
		t.Fatal("unrelated people were silently discarded or packed")
	}
}

func TestViralPreflightWithoutTailDoesNotReserveExtraImage(t *testing.T) {
	s, db, params, images := newViralBillingFixture(t, "fixed_request", []int{15})
	item, err := s.repo.ChannelModelByKey("channel", "MiniMax-H3")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := DecodeModelCapabilityConfig(item.CapabilityConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	profile.Video.References.MaxImages = 1
	item.CapabilityConfigJSON = mustEncodeModelCapabilityConfig(t, profile)
	if err = db.Save(item).Error; err != nil {
		t.Fatal(err)
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "video")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(spec)
	for _, row := range []any{
		&model.LogicalModel{ID: "fit-logical", Code: "fit-logical", Name: "Fit", Capability: "video", Enabled: true, ActiveRevisionID: "fit-revision", PricePolicy: "channel", BillingMode: "fixed_request"},
		&model.LogicalModelRevision{ID: "fit-revision", LogicalModelID: "fit-logical", Version: 1, CapabilitySpecJSON: string(raw), DefaultOptionsJSON: "{}"},
		&model.LogicalModelRoute{ID: "fit-route", LogicalModelRevisionID: "fit-revision", ChannelModelID: item.ID, Enabled: true, Weight: 1},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	params.LogicalModelID, params.ChannelID, params.MaxReferenceImages = "fit-logical", "", 1
	shots := []VideoReplicationShot{{DurationSec: 15, Prompt: "展示商品"}, {DurationSec: 15, Prompt: "继续展示商品"}}
	if err = s.preflightViralVideo("user", params, shots, images, nil, "minimax"); err != nil {
		t.Fatalf("independent segments overcounted a tail: %v", err)
	}
}
