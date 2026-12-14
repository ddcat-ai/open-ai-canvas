package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestViralStudioPreviewOnlyVoiceStaysOutOfStoryboardReferences(t *testing.T) {
	raw := `[{"id":"preview","imageId":"image","audioId":"sample","audioPending":true,"audioPreviewOnly":true},{"id":"bound","audioId":"reference"}]`
	var selections []viralStudioAssetSelection
	if err := json.Unmarshal([]byte(raw), &selections); err != nil {
		t.Fatal(err)
	}
	story := &viralStudioStory{ID: "story", Assets: []viralStudioStoryAsset{
		{ID: "preview", Kind: "character", Name: "试听角色"},
		{ID: "bound", Kind: "character", Name: "绑定角色"},
	}}
	params := VideoReplicationParameters{Workspace: "script", Viral: &ViralPlanOptions{
		Mode: "studio", StudioFlow: true, Stage: "script", StudioStoryID: story.ID, StudioAssets: selections,
	}}
	assets := []model.VideoReplicationAsset{
		{ResourceID: "image", Category: model.VideoReplicationAssetViralReference},
		{ResourceID: "reference", Category: model.VideoReplicationAssetVoiceAudio},
	}
	if err := viralStudioMaterials(params, &ViralPlanAnalysis{StudioStory: story}, assets); err != nil {
		t.Fatal(err)
	}
	if len(params.Viral.Bindings) != 1 || params.Viral.Bindings[0].AudioResourceID != "reference" {
		t.Fatalf("unexpected voice bindings: %+v", params.Viral.Bindings)
	}
	snapshot := viralStudioAssetReferences(selections)
	if len(snapshot) != 2 || snapshot[0].AudioID != "reference" || snapshot[1].ImageID != "image" || snapshot[1].AudioID != "" {
		t.Fatalf("unexpected storyboard references: %+v", snapshot)
	}
	preview := selections[0]
	if !preview.AudioPreviewOnly || preview.AudioID != "sample" {
		t.Fatalf("the draft must retain the preview resource: %+v", preview)
	}
}

func TestNormalizeViralStudioStoryPreservesRichVoicePromptAndCleansLine(t *testing.T) {
	longPrompt := "26岁都市职场年轻女性，音色清亮偏软带焦急紧迫感，压低声音急促恳求，语速偏快带短促吸气，重读核心词十秒，尾音紧收不拖沓，情绪真实自然饱满。" +
		"26岁都市职场年轻女性，音色清亮偏软带焦急紧迫感，压低声音急促恳求，语速偏快带短促吸气，重读核心词十秒，尾音紧收不拖沓，情绪真实自然饱满。"
	story := viralStudioStory{
		Title:   "地铁静音反转",
		Opening: "0–3秒：林晓在嘈杂地铁里急促恳求客户别挂电话。",
		Plot:    "完整剧情",
		Assets: []viralStudioStoryAsset{
			{
				Kind:        "character",
				Name:        "林晓",
				Description: "26岁职场女性",
				Prompt:      "角色正面设定图",
				VoiceText:   "「别挂，给我十秒。」",
				VoicePrompt: longPrompt,
				VoiceGender: "女声",
			},
			{
				Kind:        "character",
				Name:        "陈澈",
				Description: "29岁男同事",
				Prompt:      "角色正面设定图",
				VoiceText:   "“这就慌了？”",
				VoicePrompt: "29岁年轻男声，偏亮带嘲讽锋芒",
				VoiceGender: "Male",
			},
		},
	}
	if !normalizeViralStudioStory(&story, true) {
		t.Fatal("expected valid story")
	}
	if story.Assets[0].VoiceText != "别挂，给我十秒。" || story.Assets[0].VoiceGender != "female" {
		t.Fatalf("unexpected normalized voice line/gender: %+v", story.Assets[0])
	}
	if len([]rune(story.Assets[0].VoicePrompt)) != len([]rune(longPrompt)) {
		t.Fatalf("rich voice prompt was unexpectedly truncated: got %d runes", len([]rune(story.Assets[0].VoicePrompt)))
	}
	if story.Assets[1].VoiceText != "这就慌了？" || story.Assets[1].VoiceGender != "male" {
		t.Fatalf("unexpected male normalization: %+v", story.Assets[1])
	}
}

func TestViralProductAnalysisSignatureSeparatesStudioChoices(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	base := VideoReplicationParameters{
		Workspace:     "script",
		TargetSeconds: 30,
		Viral:         &ViralPlanOptions{Mode: "studio", StudioFlow: true, Supplement: "帮我卖这把雨伞"},
	}
	noChoice := svc.viralProductAnalysisSignature(base, nil, "vision-model")
	templateA := base
	templateA.Viral = &ViralPlanOptions{Mode: "studio", StudioFlow: true, Supplement: "帮我卖这把雨伞", StudioChoices: viralStudioChoices{Template: "story"}}
	sigA := svc.viralProductAnalysisSignature(templateA, nil, "vision-model")
	templateB := base
	templateB.Viral = &ViralPlanOptions{Mode: "studio", StudioFlow: true, Supplement: "帮我卖这把雨伞", StudioChoices: viralStudioChoices{Template: "mini", Style: "natural-2"}}
	sigB := svc.viralProductAnalysisSignature(templateB, nil, "vision-model")
	if noChoice == sigA || sigA == sigB {
		t.Fatalf("studio choices did not differentiate recognition cache key: none=%s A=%s B=%s", noChoice, sigA, sigB)
	}
	nonStudio := VideoReplicationParameters{
		Workspace:     "script",
		TargetSeconds: 30,
		Viral:         &ViralPlanOptions{Mode: "studio", StudioFlow: false, Supplement: "帮我卖这把雨伞"},
	}
	if svc.viralProductAnalysisSignature(nonStudio, nil, "vision-model") != noChoice {
		t.Fatal("empty studio choices unexpectedly changed existing cache key")
	}
}

func TestNormalizeViralStudioStoryCleansTimingPlanAndRespectsDelayedProductEntrance(t *testing.T) {
	story := viralStudioStory{
		Title:   "雨夜听风破阵",
		Opening: "0–3秒：雨夜演武棚四面鼓声震碎灯影，女侠孤身立于阵中，暂不展示商品。",
		Plot:    "0–3秒起势，3–12秒冲突升级，12–16秒亮出耳机破局，结尾收束。",
		TimingPlan: &viralStudioTimingPlan{
			TrendInsights:      "近期抖音抽象武侠反差短剧偏好前 3 秒强冲突停滑。",
			Golden3sStrategy:   "0–3秒先用鼓阵压迫和快切反差抓人，严禁提前露出 @图片1。",
			ProductEntryWindow: "12–16秒（鼓阵压迫顶点破局节点）",
			ProductEntryReason: "45秒剧情片先完成悬念铺垫再露品，完播与转化更平衡。",
		},
	}
	if !normalizeViralStudioStory(&story, true) {
		t.Fatal("expected valid story with timing plan")
	}
	if story.TimingPlan == nil || story.TimingPlan.ProductEntryWindow != "12–16秒（鼓阵压迫顶点破局节点）" {
		t.Fatalf("timing plan not preserved: %+v", story.TimingPlan)
	}
	if strings.Contains(story.TimingPlan.Golden3sStrategy, "@图片1") || strings.Contains(story.TimingPlan.Golden3sStrategy, "@") {
		t.Fatalf("timing plan leaked reference token: %q", story.TimingPlan.Golden3sStrategy)
	}

	emptyPlan := viralStudioStory{Title: "测试", Opening: "开场", Plot: "剧情", TimingPlan: &viralStudioTimingPlan{}}
	if !normalizeViralStudioStory(&emptyPlan, false) || emptyPlan.TimingPlan != nil {
		t.Fatalf("empty timing plan should collapse to nil: %+v", emptyPlan.TimingPlan)
	}

	studioOpts := &ViralPlanOptions{Mode: "studio", StudioFlow: true, Scene: "电商带货", Format: ""}
	clarityRule := viralProductClarityRule(studioOpts)
	if strings.Contains(clarityRule, "前 3 秒内由画面或台词交代") || !strings.Contains(clarityRule, "严禁把商品强行塞进 0–3 秒") {
		t.Fatalf("studio clarity rule still forces 0-3s product reveal: %s", clarityRule)
	}
	clarityReview := viralProductClarityReview(studioOpts)
	if !strings.Contains(clarityReview, "不得因 0–3 秒未出现商品而否决") {
		t.Fatalf("studio clarity review missing delayed-reveal protection: %s", clarityReview)
	}

	svc, _, _, _ := creationTestService(t)
	hint := svc.viralStudioSearchStyleHint(VideoReplicationParameters{
		Workspace: "script",
		Viral:     &ViralPlanOptions{Mode: "studio", StudioFlow: true, Supplement: "私有用户文案", StudioChoices: viralStudioChoices{Template: "retro-wuxia"}},
	})
	if hint != "邵氏武侠片" || strings.Contains(hint, "私有") {
		t.Fatalf("unexpected studio search style hint: %q", hint)
	}
}

func TestViralProductEntryPaceAndStoryRevisionValidation(t *testing.T) {
	p := VideoReplicationParameters{Workspace: "script", TargetSeconds: 45, Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, Stage: "story", ProductEntryPace: "auto", StoryRevision: "前3秒再抽象一点"}}
	if err := validateViralStudioOptions(p); err != nil {
		t.Fatalf("valid pace rejected: %v", err)
	}
	if p.Viral.ProductEntryPace != "" {
		t.Fatalf("auto pace should normalize to empty, got %q", p.Viral.ProductEntryPace)
	}
	badPace := VideoReplicationParameters{Workspace: "script", Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, Stage: "story", ProductEntryPace: "unknown"}}
	if err := validateViralStudioOptions(badPace); err == nil {
		t.Fatal("invalid pace accepted")
	}
	tooLong := VideoReplicationParameters{Workspace: "script", Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, Stage: "story", StoryRevision: strings.Repeat("字", 401)}}
	if err := validateViralStudioOptions(tooLong); err == nil {
		t.Fatal("overlong story revision accepted")
	}
	for _, tc := range []struct {
		pace string
		secs int
		want string
	}{
		{"early", 15, "2–5 秒"},
		{"mid", 45, "6–15 秒"},
		{"late", 45, "第 15 秒之后"},
	} {
		if got := viralProductEntryPaceInstruction(tc.pace, tc.secs); !strings.Contains(got, tc.want) {
			t.Fatalf("pace instruction for %s/%ds missing %q: %s", tc.pace, tc.secs, tc.want, got)
		}
	}
	story := &viralStudioStory{ID: "s1", Seconds: 45, ProductEntryPace: "mid"}
	matchParams := VideoReplicationParameters{TargetSeconds: 45, Viral: &ViralPlanOptions{StudioStoryID: "s1", ProductEntryPace: "mid"}}
	if !viralStudioStoryMatches(story, matchParams) {
		t.Fatal("matching pace did not match story")
	}
	matchParams.Viral.ProductEntryPace = "late"
	if viralStudioStoryMatches(story, matchParams) {
		t.Fatal("changed pace unexpectedly matched old story")
	}
}
