package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func TestViralFormatValidationAndGoals(t *testing.T) {
	params := &VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "script", Scene: "同城到店", Format: "store-visit", Count: 1}}
	if err := validateViralPlanOptions(params); err != nil {
		t.Fatalf("valid format rejected: %v", err)
	}
	params.Viral.Format = "not-a-format"
	if err := validateViralPlanOptions(params); err == nil {
		t.Fatal("unknown format accepted")
	}
	if goal := viralSceneGoal("剧情短片") + viralFormatGoal("twist"); !strings.Contains(goal, "剧情优先") || !strings.Contains(goal, "反转剧情") {
		t.Fatalf("drama goal = %q", goal)
	}
	if goal := viralSceneGoal("品牌广告"); !strings.Contains(goal, "不出现促销话术") {
		t.Fatalf("brand goal = %q", goal)
	}
	if viralFormatGoal("") != "" || viralFormatLabel("") != "自由创作" {
		t.Fatal("free creation should add no format goal")
	}
}

func TestViralAnglesAndRhythmFollowFormatAndScene(t *testing.T) {
	seen := map[string]string{}
	for id, format := range viraldirector.Formats {
		if format.Evidence == "" || !strings.Contains(viraldirector.SelectFormat("", "", format.Scene, id).Instructions, format.Label) {
			t.Fatalf("%s must provide distinct recognition and planning guidance", id)
		}
		angles := viralAnglesFor(id)
		if len(angles) != 3 {
			t.Fatalf("%s angles = %d", id, len(angles))
		}
		for _, angle := range angles {
			if strings.TrimSpace(angle) == "" {
				t.Fatalf("%s has an empty angle", id)
			}
			if other, ok := seen[angle]; ok {
				t.Fatalf("%s and %s share angle %q", id, other, angle)
			}
			seen[angle] = id
		}
		if viraldirector.StoryScene(format.Scene) != (format.Scene == "品牌广告" || format.Scene == "剧情短片" || format.Scene == "创意策划") {
			t.Fatalf("%s story scene mismatch", id)
		}
	}
	if free := viralAnglesFor(""); len(free) != len(viralScriptAngles) {
		t.Fatal("free creation should keep the generic angles")
	}
	if rule := viralRhythmRule("品牌广告"); !strings.Contains(rule, "情绪或悬念") || strings.Contains(rule, "商品在被使用") {
		t.Fatalf("brand rhythm = %q", rule)
	}
	if rule := viralRhythmRule("电商带货"); !strings.Contains(rule, "商品在被使用") {
		t.Fatalf("commerce rhythm = %q", rule)
	}
	if rule := viralStructureRule("剧情短片"); strings.Contains(rule, "转化收尾") || !strings.Contains(rule, "余韵") {
		t.Fatalf("drama structure = %q", rule)
	}
	if rule := viralStructureRule("同城到店"); !strings.Contains(rule, "转化收尾") {
		t.Fatalf("store structure = %q", rule)
	}
}

func TestViralDirectKeepsCategoryWithoutStudioContract(t *testing.T) {
	options := &ViralPlanOptions{Mode: "direct", Stage: "recognize", Format: "twist", Scene: "电商带货", Count: 3, DeepThinking: true, TextOverlays: true, Subtitles: true}
	params := VideoReplicationParameters{Viral: options, GenerateAudio: true}
	if err := validateViralPlanOptions(&params); err != nil {
		t.Fatal(err)
	}
	if options.Count != 1 || options.DeepThinking || options.TextOverlays || options.Subtitles || options.Scene != "剧情短片" || options.AutoMatch == nil || !*options.AutoMatch {
		t.Fatalf("direct mode must use lightweight script options: %+v", options)
	}
	if prompt := viralDirectSystem(options); !strings.Contains(prompt, "反转") || strings.Contains(prompt, "黄金三秒") {
		t.Fatalf("direct mode lost its category or inherited the studio contract: %s", prompt)
	}
	batch := ViralScriptBatch{
		ID: "batch", Inputs: &ViralScriptInputs{SegmentSeconds: []int{4, 4}},
		Scripts: []ViralScript{{ID: "script", Shots: []ViralScriptShot{
			{Start: 0, End: 4, Visual: "@图片1 误会", Performance: "停顿，抬眼"},
			{Start: 4, End: 8, Visual: "@图片1 真相", Voiceover: "你再看。"},
		}}},
	}
	got := viralDirectInput(params, batch)
	if got.ScriptID != "script" || len(got.Segments) != 2 || strings.Contains(got.Segments[0].Prompt, "真相") ||
		!strings.Contains(got.Segments[0].Prompt, "停顿，抬眼") || !strings.Contains(got.Segments[1].Prompt, "0–4 秒") {
		t.Fatalf("unexpected direct video submission: %+v", got)
	}
}

func TestViralPlatformPrefersSelectionAndLeavesAmbiguousBriefUnspecified(t *testing.T) {
	for _, tc := range []struct{ platform, supplement, want string }{
		{"tiktok", "想同步小红书", "tiktok"},
		{"", "给 B站做一期悬念短剧", "bilibili"},
		{"", "考虑抖音和小红书", ""},
	} {
		if got := viralTargetPlatform(&ViralPlanOptions{Platform: tc.platform, Supplement: tc.supplement}); got != tc.want {
			t.Errorf("target platform for %q = %q, want %q", tc.supplement, got, tc.want)
		}
	}
}

func TestViralDraftSyncPreservesDirectSubmissionStage(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	userID := "user"
	project := &model.VideoReplicationProject{
		ID: newID(), UserID: userID, Status: model.VideoReplicationStatusAnalyzed,
		Stage: viralDirectSubmitting, Progress: 100,
		ParametersJSON: `{"viral":{"stage":"recognize","mode":"direct"}}`, StoryboardJSON: `{"shots":[]}`,
	}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	if err := svc.syncVideoReplication(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.repo.VideoReplicationProject(userID, project.ID)
	if err != nil || saved.Stage != viralDirectSubmitting {
		t.Fatalf("polling changed the direct dispatch state: %+v, %v", saved, err)
	}
}

func TestViralPreviewPublishesOnlyCompletedOutputFields(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	lease := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing, AnalysisLeaseUntil: &lease}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	report := svc.viralTextReporter(context.Background(), project.UserID, project.ID, lease, "visual")
	report(`{"reasoning":"内部草稿","shots":[{"visual":"柜台`)
	saved, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || saved.AnalysisPreview != "" {
		t.Fatalf("incomplete field leaked: %+v, %v", saved, err)
	}
	report(`前的玻璃杯","voiceover":"不要提前发布"}]}`)
	saved, err = svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || saved.AnalysisPreview != "柜台前的玻璃杯" {
		t.Fatalf("preview did not preserve the public visual field: %+v, %v", saved, err)
	}
}

func TestViralDirectPlanningUsesSelectedFormatAndStreamsPublicOutput(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	plan, _, _ := viralChunkFixture(15)
	plan.Overview, plan.Alignment = []string{"冷调自然光"}, []string{"原片 0–2 秒的低机位推进用于新片首镜"}
	for i, role := range viraldirector.Structure("twist") {
		plan.Narrative[i].Role, plan.Narrative[i].Shot = role, i+1
		plan.Shots[i].Start, plan.Shots[i].End = []float64{0, 1.5, 2.5}[i], []float64{1.5, 2.5, 4}[i]
		plan.Shots[i].Visual = []string{"@图片1 主角误以为店员拿走了茶", "@图片1 店员将杯子转向取餐台", "@图片1 主角发现自己的取餐号并接过茶"}[i]
		plan.Shots[i].Camera, plan.Shots[i].Transition = "低机位缓慢推进", "沿杯口动作匹配切入下一镜"
		plan.Shots[i].Performance, plan.Shots[i].Evidence = "看向杯子，再确认店员动作", "@图片1 杯身可见外观"
	}
	reviews := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system, prompt, stream, _ := viralChunkRequest(t, r)
		if strings.Contains(system, "独立脚本质检员") {
			reviews++
			viralChunkRespond(w, map[string]any{"pass": true, "issues": []any{}}, stream)
			return
		}
		body := system + prompt
		for _, text := range []string{"反转剧情", "误读的行动", "AI 智能匹配", "参考视频拆解", "冷调自然光", "开头快切，末尾停留", "低机位缓慢推进", "剪辑节奏落实到镜头时长与 transition", "新片对应的时间段和拍法"} {
			if !strings.Contains(string(body), text) {
				t.Errorf("planning request missing %q", text)
			}
		}
		for _, text := range []string{"【投放平台】"} {
			if strings.Contains(string(body), text) {
				t.Errorf("direct request inherited studio-only instruction %q", text)
			}
		}
		if !stream || !strings.Contains(prompt, "narrative") || !strings.Contains(prompt, "hookBy3s") {
			t.Error("typed direct mode bypassed full planning")
		}
		viralChunkRespond(w, plan, stream)
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "direct-text", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "test"}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "direct-text")
	profile.Text.References.MaxImages = 2
	config := mustEncodeModelCapabilityConfig(t, profile)
	planner := model.ChannelModel{ID: "direct-text-row", ChannelID: channel.ID, ModelKey: "direct-text", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: config}
	setting := model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"direct-text-row","channelId":"direct-text","modelKey":"direct-text"}}`}
	for _, row := range []any{&channel, &planner, &setting} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	lease := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing, AnalysisLeaseUntil: &lease}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	auto := true
	options := &ViralPlanOptions{Mode: "direct", Format: "twist", Scene: "剧情短片", AutoMatch: &auto, Platform: "tiktok"}
	analysis := &VideoReplicationAnalysis{
		Summary: VideoReplicationSummary{Style: "冷调自然光", EditingPace: "开头快切，末尾停留"},
		Viral: &ViralPlanAnalysis{
			Insight:   ViralInsight{Name: "茶饮", Category: "饮品"},
			Reference: &ViralReferenceScript{Shots: []VideoReplicationSourceShot{{StartMs: 0, EndMs: 2000, Camera: "低机位缓慢推进"}}},
		},
	}
	var stages []string
	batch, err := svc.planViralScripts(context.Background(), project.UserID, project, VideoReplicationParameters{Viral: options, TargetSeconds: 4}, nil, analysis, func(stage string, _ int) {
		stages = append(stages, stage)
	})
	if err != nil || len(batch.Scripts) != 1 || batch.Inputs.Format != "twist" || batch.Inputs.DirectorVersion == "" || reviews != 1 {
		t.Fatalf("typed direct planning lost structure or review: %+v, %v", batch, err)
	}
	if len(batch.Scripts[0].Alignment) != 1 {
		t.Fatalf("script dropped the reference shot mapping: %+v", batch.Scripts[0])
	}
	generation := viralDirectInput(VideoReplicationParameters{Viral: options}, *batch)
	for _, text := range []string{"冷调自然光", "低机位缓慢推进", "转场衔接：沿杯口动作匹配切入下一镜"} {
		if !strings.Contains(generation.Segments[0].Prompt, text) {
			t.Errorf("video generation prompt missing %q: %s", text, generation.Segments[0].Prompt)
		}
	}
	saved, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || !strings.Contains(saved.AnalysisPreview, "主角误以为") || !strings.Contains(strings.Join(stages, " "), "正在按类型检索相关知识") {
		t.Fatalf("missing stored progress: stages=%v preview=%+v err=%v", stages, saved, err)
	}
}
