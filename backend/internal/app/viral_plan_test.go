package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestViralPlanRecognitionAllowsImagesWithoutReferenceVideo(t *testing.T) {
	assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetProductImage, ResourceID: "image"}}
	if missing := videoReplicationRequirement("product", VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "recognize"}}, assets); missing != "" {
		t.Fatal(missing)
	}
	if missing := videoReplicationRequirement("product", VideoReplicationParameters{}, assets); missing == "" {
		t.Fatal("replacement still requires reference video")
	}
	if missing := videoReplicationRequirement("product", VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "recognize"}}, nil); missing == "" {
		t.Fatal("viral planning requires product image")
	}
}

func TestViralPlanningReferenceKeepsObservedStyleAndCamera(t *testing.T) {
	analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{}}
	if viralReferencePlanningInput(analysis) != nil {
		t.Fatal("planning must omit reference video observations when there is no video")
	}
	analysis.Summary = VideoReplicationSummary{Style: "秋日暖色", Rhythm: "由缓到快", EditingPace: "切换紧凑"}
	analysis.Viral.Reference = &ViralReferenceScript{SceneLighting: "窗边柔光", Shots: []VideoReplicationSourceShot{
		{StartMs: 1200, EndMs: 3700, ShotSize: "远景", Camera: "右移微推", Composition: "主体居左"},
	}}
	input := viralReferencePlanningInput(analysis)
	if input["视觉风格"] != "秋日暖色" || input["节奏"] != "由缓到快" || input["剪辑节奏"] != "切换紧凑" || input["光线"] != "窗边柔光" {
		t.Fatalf("reference summary missing: %v", input)
	}
	shots, ok := input["原片镜头（毫秒时间轴、景别、运镜、构图与动作）"].([]VideoReplicationSourceShot)
	if !ok || len(shots) != 1 || shots[0] != analysis.Viral.Reference.Shots[0] {
		t.Fatalf("reference shot metadata missing: %v", input)
	}
}

func TestViralVideoDirectionValidation(t *testing.T) {
	params := VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "script", ContentType: "种草类", FilmingMethod: "桌拍", VideoStyle: "高级感"}}
	if err := validateViralPlanOptions(&params); err != nil {
		t.Fatal(err)
	}
	params.Viral.VideoStyle = strings.Repeat("字", 41)
	if err := validateViralPlanOptions(&params); err == nil {
		t.Fatal("oversized direction must be rejected")
	}
}

func TestViralSubtitleFontValidationAndStyleMapping(t *testing.T) {
	for _, font := range []string{"", "auto", "sans", "serif"} {
		if !viralValidSubtitleFont(font) {
			t.Fatalf("font %q should be accepted", font)
		}
	}
	if viralValidSubtitleFont("../../system-font") {
		t.Fatal("arbitrary font names must be rejected")
	}
	for _, test := range []struct{ font, style, want string }{
		{"auto", "editorial", "Noto Serif CJK SC"},
		{"auto", "clean", "Noto Sans CJK SC"},
		{"serif", "bold", "Noto Serif CJK SC"},
	} {
		got, _ := viralCaptionFamilyName(test.font, test.style)
		if got != test.want {
			t.Fatalf("caption family for %s/%s = %q, want %q", test.font, test.style, got, test.want)
		}
	}
}

func TestViralCaptionPlanUsesSpokenTextAndDefaultStyle(t *testing.T) {
	inputs := &ViralScriptInputs{Subtitles: true, GenerateAudio: true}
	script := ViralScript{Shots: []ViralScriptShot{
		{Start: 0, End: 4, Voiceover: "【@音频1】先看瓶身。"},
		{Start: 4, End: 8, Voiceover: "【@音频2 店员】再看杯中气泡。"},
	}}
	plan := buildViralCaptionPlan(script, inputs)
	if plan == nil || plan.Style != "auto" || plan.Font != "auto" || len(plan.Cues) != 2 {
		t.Fatalf("caption defaults = %+v", plan)
	}
	if plan.Cues[0].Text != "先看瓶身" || plan.Cues[1].Text != "再看杯中气泡" {
		t.Fatalf("speaker routing must not enter captions: %+v", plan.Cues)
	}
	plain := videoReplicationSubtitleCues("先看瓶身。", 0, 4000)
	if plan.Cues[0].StartMs != plain[0].StartMs || plan.Cues[0].EndMs != plain[0].StartMs+plain[0].DurationMs {
		t.Fatalf("speaker routing changed caption timing: %+v", plan.Cues[0])
	}
	for _, disabled := range []ViralScriptInputs{
		{GenerateAudio: true},
		{Subtitles: true},
		{Subtitles: true, GenerateAudio: true, DisplayOnly: true},
	} {
		if got := buildViralCaptionPlan(script, &disabled); got != nil {
			t.Fatalf("disabled captions = %+v", got)
		}
	}
}

func TestViralCaptionComposeRetryReusesGeneratedVideo(t *testing.T) {
	for _, strategy := range []string{VideoReplicationStrategyNative, VideoReplicationStrategySegmented} {
		t.Run(strategy, func(t *testing.T) {
			s, db := newTimelineTaskTestService(t)
			if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true}`}); err != nil {
				t.Fatal(err)
			}
			seedResource(t, db, "caption-video", "caption-user", "video/mp4")
			captions := buildViralCaptionPlan(ViralScript{Shots: []ViralScriptShot{{Start: 0, End: 5, Voiceover: "看瓶身细节。"}}}, &ViralScriptInputs{Subtitles: true, GenerateAudio: true})
			board, _ := json.Marshal(VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "seg-1", DurationSec: 5, Prompt: "展示瓶身"}}, Subtitles: true, ViralCaptions: captions})
			params, _ := json.Marshal(VideoReplicationParameters{Subtitles: true, GenerateAudio: true, ViralSource: "draft"})
			now := time.Now()
			project := &model.VideoReplicationProject{ID: newID(), UserID: "caption-user", Status: model.VideoReplicationStatusFailed, Paused: true, StoryboardJSON: string(board), ParametersJSON: string(params), StoryboardRevision: 1, PlanConfirmedAt: &now}
			plan := VideoReplicationPlan{Strategy: strategy, AudioMode: videoReplicationAudioNative, TargetSeconds: 5, StoryboardRevision: 1, Digest: videoReplicationDigest(project)}
			planJSON, _ := json.Marshal(plan)
			project.PlanJSON = string(planJSON)
			if err := s.repo.CreateVideoReplicationProject(project); err != nil {
				t.Fatal(err)
			}
			shotID := "seg-1"
			if strategy == VideoReplicationStrategyNative {
				shotID = videoReplicationNativeShotID
			}
			if err := db.Create(&model.VideoReplicationShotRun{ID: newID(), ProjectID: project.ID, UserID: project.UserID, ShotID: shotID, Kind: "video", Status: model.VideoReplicationRunSucceeded, Selected: true, OutputResourceID: "caption-video"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.repo.CreateVideoReplicationOutput(&model.VideoReplicationOutput{ID: newID(), ProjectID: project.ID, UserID: project.UserID, IdempotencyKey: "previous-failed-caption", Status: "failed", Error: "temporary render failure"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ComposeVideoReplication(project.UserID, project.ID, VideoReplicationComposeInput{IdempotencyKey: "retry-captions-only"}); err != nil {
				t.Fatalf("caption composition retry rejected: %v", err)
			}
			var tasks []model.Task
			if err := db.Find(&tasks).Error; err != nil || len(tasks) != 1 {
				t.Fatalf("retry tasks=%+v err=%v", tasks, err)
			}
			if tasks[0].Type != model.TaskTypeTimelineRender || tasks[0].Provider != "local" || tasks[0].Model != "ffmpeg" {
				t.Fatalf("retry must only render saved video, got %+v", tasks[0])
			}
			var input timelineRenderInput
			if err := json.Unmarshal([]byte(tasks[0].InputJSON), &input); err != nil {
				t.Fatal(err)
			}
			if input.Timeline.BurnSubtitleStyle != "auto" || input.Timeline.Tracks[0].Muted {
				t.Fatalf("captions must burn while preserving generated speech: %+v", input.Timeline)
			}
		})
	}
}

func TestViralPlanParametersHaveSeparateDurationAndImageBounds(t *testing.T) {
	p := VideoReplicationParameters{TargetSeconds: 600, MaxReferenceImages: 30, Viral: &ViralPlanOptions{Stage: "script"}}
	if err := validateVideoReplicationParameters(&p); err != nil {
		t.Fatal(err)
	}
	// 复刻的参考图上限跟随后台给模型配的能力（如 Seedance 2.5 配 30 张），校验只挡异常数值。
	p.Viral = nil
	if err := validateVideoReplicationParameters(&p); err != nil {
		t.Fatalf("model-configured 30 images must be accepted: %v", err)
	}
	p.MaxReferenceImages = videoReplicationParamSanityMax + 1
	if err := validateVideoReplicationParameters(&p); err == nil {
		t.Fatal("absurd image counts must still be rejected")
	}
	p.MaxReferenceImages = 30
	p.Viral = &ViralPlanOptions{Stage: "script"}
	p.TargetSeconds = 3601
	if err := validateVideoReplicationParameters(&p); err == nil {
		t.Fatal("must reject unreasonable script duration")
	}
	p.TargetSeconds = 30
	p.Viral.Stage = "generate-video"
	if err := validateVideoReplicationParameters(&p); err == nil {
		t.Fatal("must reject unknown stage")
	}
	p.Viral.Stage = "recognize"
	p.Viral.Descriptions = map[string]string{"image": strings.Repeat("字", 1001)}
	if err := validateVideoReplicationParameters(&p); err == nil {
		t.Fatal("oversize descriptions must be rejected")
	}
	p.Viral.Descriptions = nil
	p.Viral.Count = 4
	if err := validateVideoReplicationParameters(&p); err == nil {
		t.Fatal("batch size must be bounded")
	}
}
func TestViralPlanAdminDurationIndependentOfReference(t *testing.T) {
	setting := VideoReplicationSetting{MaxViralSeconds: 45, MaxReferenceSeconds: 180}
	if viralPlanMaxSeconds(setting) != 45 || videoReplicationMaxReferenceSeconds(setting) != 180 {
		t.Fatal("independent limits lost")
	}
	if viralPlanMaxSeconds(VideoReplicationSetting{}) != 60 || videoReplicationMaxReferenceSeconds(VideoReplicationSetting{}) != 120 {
		t.Fatal("defaults changed")
	}
	if err := validateVideoReplicationDurationLimit(180000, 180); err != nil {
		t.Fatal(err)
	}
	if err := validateVideoReplicationDurationLimit(180100, 180); err == nil {
		t.Fatal("configured reference limit must be enforced")
	}
	if err := validateVideoReplicationDuration(180000); err == nil {
		t.Fatal("default reference duration changed")
	}
}
func TestViralScriptSaveKeepsLongPlanningText(t *testing.T) {
	notes := strings.Repeat("总", 3000)
	voice := strings.Repeat("口", 500)
	input := VideoReplicationStoryboard{Notes: notes, Shots: []VideoReplicationShot{{ID: "shot-1", DurationSec: 5, Title: "开场", Voiceover: voice, Speaker: "@主讲人音色（女声·温柔）·默认", Prompt: "@商品图1 特写"}}}
	original := input
	original.Shots = append([]VideoReplicationShot(nil), input.Shots...)
	normalized, err := normalizeVideoReplicationStoryboard(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	restoreViralScriptText(&normalized, original)
	if normalized.Notes != notes || normalized.Shots[0].Voiceover != voice || normalized.Shots[0].Speaker != original.Shots[0].Speaker {
		t.Fatal("viral script text truncated on save")
	}
}

func TestViralShotsNormalizeToContinuousSeconds(t *testing.T) {
	shots, err := normalizeViralShots([]ViralScriptShot{{Start: 3, End: 9, Visual: "b"}, {Start: 0, End: 3, Visual: "a"}, {Start: 9, End: 9, Visual: "c"}, {Start: 9, End: 11, Visual: " "}}, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(shots) != 3 || shots[0].Visual != "a" || shots[0].Start != 0 || shots[2].End != 15 {
		t.Fatalf("bad timeline %+v", shots)
	}
	for i := 1; i < len(shots); i++ {
		if shots[i].Start != shots[i-1].End || shots[i].End <= shots[i].Start {
			t.Fatalf("gap or empty shot %+v", shots)
		}
	}
	many := []ViralScriptShot{}
	for i := 0; i < 9; i++ {
		many = append(many, ViralScriptShot{Start: float64(i), End: float64(i + 1), Visual: "x", Voiceover: "y"})
	}
	shots, err = normalizeViralShots(many, 5)
	if err != nil || len(shots) != 9 || shots[8].End != 5 {
		t.Fatalf("merge failed %+v %v", shots, err)
	}
}

func TestViralTimelineMatchesRequestedSeconds(t *testing.T) {
	shots := []ViralScriptShot{{Start: 0, End: 4, Visual: "商品开场"}, {Start: 4, End: 43, Visual: "继续展示商品"}}
	if !viralTimelineMatches(shots, 43) || viralTimelineMatches(shots[:1], 43) {
		t.Fatal("expected the entire 43-second timeline")
	}
	shots[1].Start = 5
	if viralTimelineMatches(shots, 43) {
		t.Fatal("a gap cannot count as a complete timeline")
	}
	if !viralCanGenerateSeconds(43, []int{13, 14, 15}) || !viralCanGenerateSeconds(43, []int{5, 10, 15}) {
		t.Fatal("models may cover the target with extra footage trimmed during composition")
	}
}

func TestViralScriptCanUseNewModelWithOriginalMaterials(t *testing.T) {
	assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetProductImage, ResourceID: "product"}}
	original := VideoReplicationParameters{Model: "seedance", Ratio: "9:16", Resolution: "720p", SubjectHint: "饮料"}
	saved := &ViralScriptInputs{
		EcommerceAgentModelRef: EcommerceAgentModelRef{ModelKey: original.Model},
		Ratio:                  original.Ratio, Resolution: original.Resolution, SubjectHint: original.SubjectHint,
		MediaDigest: viralMediaDigest(assets, original), VoiceResourceIDs: []string{"voice"},
	}
	current := original
	current.Model, current.Ratio, current.Resolution = "kling-v3", "16:9", "1080p"
	if !viralScriptMaterialsMatch(saved, current, assets, []string{"voice"}) {
		t.Fatal("switching output specifications must allow reuse of the script")
	}
	if viralScriptMaterialsMatch(saved, current, assets, nil) {
		t.Fatal("a different voice selection must fail the material check")
	}
	current.SubjectHint = "咖啡"
	if viralScriptMaterialsMatch(saved, current, assets, []string{"voice"}) {
		t.Fatal("a different subject must fail the material check")
	}
}

func TestViralHistoryListsOnlyOwnedPlanningProjects(t *testing.T) {
	svc, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.VideoReplicationProject{}); err != nil {
		t.Fatal(err)
	}
	rows := []model.VideoReplicationProject{
		{ID: "planning", UserID: "owner", Status: model.VideoReplicationStatusAnalyzing, ParametersJSON: `{"viral":{"stage":"script"}}`},
		{ID: "video", UserID: "owner", ParametersJSON: `{"viralSource":"planning"}`},
		{ID: "other-planning", UserID: "other", ParametersJSON: `{"viral":{"stage":"script"}}`},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	projects, err := svc.repo.VideoReplicationProjects("owner", 30, true)
	if err != nil || len(projects) != 1 || projects[0].ID != "planning" || projects[0].Status != model.VideoReplicationStatusAnalyzing {
		t.Fatalf("viral history = %+v, err = %v", projects, err)
	}
}

func TestViralVoiceChatSendsQwenOmniInputAudio(t *testing.T) {
	svc, _ := mockEcommerceAgentService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		for _, required := range []string{"\"type\":\"input_audio\"", "\"data\":\"data:audio/mpeg;base64,YXVkaW8=\"", "\"format\":\"mp3\"", "\"modalities\":[\"text\"]", "\"stream\":true", "voice director", "listen"} {
			if !strings.Contains(body, required) || strings.Contains(body, "audio_url") || r.URL.Path != "/v1/chat/completions" {
				t.Errorf("unexpected Qwen audio request %s %s", r.URL.Path, body)
				http.Error(w, "Invalid value: audio_url", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"description\\\":\\\"自然轻快\\\"}\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer upstream.Close()
	cfg := ecommerceProviderConfig{TextTimeout: 5 * time.Second, TextProvider: &providerConfig{
		InterfaceType: "chat-completion", BaseURL: upstream.URL + "/v1", Model: "qwen3.8-omni-flash", APIKey: "fixture-key",
	}}
	var result map[string]any
	if err := svc.viralVoiceChatJSON(context.Background(), cfg, "voice director", "listen", "YXVkaW8=", &result); err != nil || result["description"] != "自然轻快" {
		t.Fatalf("voice profile=%v, err=%v", result, err)
	}
}

func TestViralVoiceChatSendsGeminiAudio(t *testing.T) {
	svc, _ := mockEcommerceAgentService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1beta/models/gemini-test:generateContent" || r.Header.Get("x-goog-api-key") != "fixture-key" ||
			!strings.Contains(string(body), `"inlineData":{"data":"YXVkaW8=","mimeType":"audio/mpeg"}`) {
			t.Errorf("expected Gemini audio payload, got %s %s", r.URL.Path, body)
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"description\":\"自然轻快\"}"}]}}]}`))
	}))
	defer upstream.Close()
	cfg := ecommerceProviderConfig{TextTimeout: 5 * time.Second, TextProvider: &providerConfig{
		InterfaceType: "gemini-generate-content", BaseURL: upstream.URL, Model: "gemini-test", APIKey: "fixture-key",
	}}
	var result map[string]any
	if err := svc.viralVoiceChatJSON(context.Background(), cfg, "voice director", "listen", "YXVkaW8=", &result); err != nil || result["description"] != "自然轻快" {
		t.Fatalf("voice profile=%v, err=%v", result, err)
	}
}

func TestViralModelPromptUsesKlingReferenceNames(t *testing.T) {
	if got := viralModelPrompt("@图片1 放在桌上，@音频1 说话", VideoReplicationParameters{Model: "kling-v3"}); got != "参考图1 放在桌上，参考音频1 说话" {
		t.Fatal(got)
	}
	if got := viralModelPrompt("@图片2 特写", VideoReplicationParameters{Model: "doubao-seedance-2-0"}); got != "@图片2 特写" {
		t.Fatal(got)
	}
}

func TestViralReferenceVisionUsesImagePayloadAndKeepsInputOrder(t *testing.T) {
	svc, _ := mockEcommerceAgentService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"data":"YWJj","mimeType":"image/jpeg"`) ||
			!strings.Contains(string(body), `"data":"ZGVm","mimeType":"image/jpeg"`) {
			t.Errorf("vision request did not include both actual image payloads: %s", body)
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"images\":[{\"index\":2,\"description\":\"木色柜台\"},{\"index\":1,\"description\":\"蓝色夹克\"}]}"}]}}]}`))
	}))
	defer upstream.Close()
	cfg := ecommerceProviderConfig{TextTimeout: 5 * time.Second, TextProvider: &providerConfig{
		InterfaceType: "gemini-generate-content", BaseURL: upstream.URL, Model: "gemini-test", APIKey: "fixture-key",
	}}
	got, err := svc.viralReferenceVision(context.Background(), cfg, "project", []string{"1. 人物", "2. 场景"}, []string{"data:image/jpeg;base64,YWJj", "data:image/jpeg;base64,ZGVm"})
	if err != nil || len(got) != 2 || got[0] != "蓝色夹克" || got[1] != "木色柜台" {
		t.Fatalf("observations = %q, error = %v", got, err)
	}
}

func TestViralVoiceSelectionHonorsDefaultBindingsAndDisplayOnly(t *testing.T) {
	assets := []model.VideoReplicationAsset{
		{ResourceID: "unused", Category: model.VideoReplicationAssetVoiceAudio},
		{ResourceID: "default", Category: model.VideoReplicationAssetVoiceAudio},
		{ResourceID: "character", Category: model.VideoReplicationAssetVoiceAudio},
	}
	options := &ViralPlanOptions{Bindings: []ViralVoiceBinding{
		{AudioResourceID: "unused"},
		{AudioResourceID: "default", Default: true},
		{AudioResourceID: "character", ImageResourceIDs: []string{"image"}},
	}}
	got := viralPlanningVoiceAssets(assets, options)
	if len(got) != 2 || got[0].ResourceID != "default" || got[1].ResourceID != "character" {
		t.Fatalf("wrong audio inputs: %+v", got)
	}
	options.DisplayOnly = true
	if len(viralPlanningVoiceAssets(assets, options)) != 0 || !strings.Contains(viralDeliveryInstructions(&ViralScriptInputs{DisplayOnly: true, Language: "英语"}), "禁止口播、对白、旁白") {
		t.Fatal("display-only must prevent speech at planning and dispatch")
	}
}

func TestViralGenerationSegmentsFollowModelDuration(t *testing.T) {
	allowed15 := viralAllowedSegmentSeconds(nil)
	allowed30 := viralVideoSeconds(&VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "range", Min: 5, Max: 30, Step: 1}})
	if got := viralGenerationSegments(43, allowed15); !slices.Equal(got, []int{15, 15, 13}) {
		t.Fatalf("15-second model got %v", got)
	}
	if got := viralGenerationSegments(43, allowed30); !slices.Equal(got, []int{30, 13}) {
		t.Fatalf("30-second model got %v", got)
	}
	if got := viralGenerationSegments(50, allowed30); !slices.Equal(got, []int{30, 20}) {
		t.Fatalf("continuous 5-30 second model must exactly cover 50 seconds, got %v", got)
	}
	if got := viralGenerationSegments(60, allowed30); !slices.Equal(got, []int{30, 30}) {
		t.Fatalf("continuous 5-30 second model must exactly cover 60 seconds, got %v", got)
	}
	shots := []ViralScriptShot{{Start: 0, End: 15}, {Start: 15, End: 30}, {Start: 30, End: 43}}
	if !viralTimelineMatchesSegmentCuts(shots, viralSegmentCuts([]int{30, 13})) ||
		viralTimelineMatchesSegmentCuts(shots, viralSegmentCuts([]int{20, 23})) {
		t.Fatal("planned segment cuts must match a shot boundary")
	}
}

func TestViralPlanningSendsSelectedSettingsToAgent(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var calls atomic.Int32
	const longerLine = "【@音频1】倒出来以后你还能看见杯口周围有很多很细的气泡"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "你是短视频对白编辑") {
			t.Error("the timing adjustment requested a dialogue rewrite")
			http.Error(w, "unexpected dialogue rewrite", http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body), "电商商品视觉分析师") {
			if strings.Count(string(body), "data:image/jpeg;base64,") != 2 || !strings.Contains(string(body), "图片1（商品图片）") || !strings.Contains(string(body), "图片2（分镜参考图）") || !strings.Contains(string(body), "【场景】") {
				t.Errorf("vision request did not include both images with the expected roles: %s", body)
			}
			result := `{"creativeBrief":{"version":1,"medium":"live-action","genre":"门店体验","era":"当代"},"materials":[{"index":1,"description":"瓶身标签"},{"index":2,"description":"人物穿蓝色夹克"}],"insight":{"name":"柠檬饮料","sellingPoints":["标签清晰"]}}`
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": result}}}})
			return
		}
		for _, want := range []string{"种草类", "桌拍", "干净明亮", "同城到店", "英语", "结尾展示柠檬图案", "保留杯身标签", "柠檬饮料", "自然轻快", "店员", "16:9", "1080p", "Seedance", "参考片中的快速推近", "蓝色夹克", "分镜参考图", "@图片2", "openingStyle", "textDesign", "开场镜头 overlay 必须是一句抓人的钩子标题", "禁止普通开场", "内容类型「智能匹配」时按参考视频的叙事结构", "场景动线", "没有参考视频时，按用户想介绍的商品", "@图片1、@图片2"} {
			if !strings.Contains(string(body), want) {
				t.Errorf("Agent request missing %q", want)
			}
		}
		script := `{"title":"柠檬饮料","hook":"瓶身气泡声切入","director":{"tone":"清爽克制","pacing":"先快后稳","hookFirstFrame":"瓶身已在倾倒","hookBy3s":"气泡声伴随液面上升","hookProductLink":"@图片1的瓶身标签清晰可见","hookPayoff":"随后展示倒入杯中","propPolicy":"只用杯子承接饮料","openingStyle":"气泡声先行，瓶身斜入画","editStyle":"动作匹配，节奏先快后稳"},"textDesign":{"font":"sans-light","primary":"#ffffff","accent":"#2f9e44","layout":"顶部标题","reason":"清爽绿色瓶身"},"shots":[{"start":0,"end":2,"overlay":"气泡还在吗？","overlayPosition":"top","evidence":"@图片1瓶身标签","visual":"@图片1瓶身倾倒","performance":"专注看向杯口，手腕控制倾倒","transition":"液面圆弧匹配切入杯中","delivery":"轻声说明，短停顿","voiceover":"倒出来气泡还在。","sound":"真实倒液声"},{"start":2,"end":4,"evidence":"杯中气泡","visual":"店员拿起杯子观察气泡","performance":"看见气泡后眉眼放松，轻转杯身","transition":"收在杯身标签","delivery":"平静收尾","voiceover":"看得到细气泡。","sound":"轻微杯声"}]}`
		if calls.Add(1) == 2 {
			script = strings.Replace(script, "店员拿起", "穿蓝色夹克的 @图片2 店员拿起", 1)
			script = strings.Replace(script, "看得到细气泡。", longerLine, 1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": script}}}})
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "plan-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "test"}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "planner")
	profile.Text.References.MaxImages = 2
	configured := model.ChannelModel{ID: "planner-row", ChannelID: channel.ID, ModelKey: "planner", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
	for _, record := range []any{&channel, &configured, &model.ChannelModel{ID: "plan-video", ChannelID: channel.ID, ModelKey: "seedance", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, Enabled: true, PriceConfigured: true}, &model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"},"planning":{"channelModelId":"planner-row","channelId":"plan-channel","modelKey":"planner"}}`}} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	options := &ViralPlanOptions{Scene: "同城到店", ContentType: "种草类", FilmingMethod: "桌拍", VideoStyle: "干净明亮", Language: "英文", Supplement: "结尾展示柠檬图案", Count: 1, TextOverlays: true,
		Descriptions: map[string]string{"product": "【人物+商品】店员手持饮料，保留杯身标签"}, Bindings: []ViralVoiceBinding{{AudioResourceID: "voice", Role: "店员", Default: true}}}
	params := VideoReplicationParameters{Viral: options, ChannelID: channel.ID, Model: "seedance", ModelLabel: "Seedance", Ratio: "16:9", Resolution: "1080p", TargetSeconds: 4, GenerateAudio: true, SubjectHint: "柠檬饮料"}
	assets := []model.VideoReplicationAsset{
		{ResourceID: "cast", Category: model.VideoReplicationAssetViralReference},
		{ResourceID: "product", Category: model.VideoReplicationAssetProductImage},
		{ResourceID: "voice", Category: model.VideoReplicationAssetVoiceAudio},
	}
	analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{
		ModelFamily: "seedance",
		Materials: []ViralMaterialAnalysis{
			{ResourceID: "product", Name: "图片1", Description: "原始画面描述"},
			{ResourceID: "cast", Name: "图片2", Description: "人物穿蓝色夹克"},
		}, VoiceProfiles: map[string]string{"voice": "自然轻快"},
		Reference: &ViralReferenceScript{Overview: "参考片中的快速推近"},
	}}
	draft := &model.VideoReplicationProject{ID: "draft"}
	t.Run("vision reads the stored images before planning", func(t *testing.T) {
		if _, err := renderFfmpegBinary(); err != nil {
			t.Skip("ffmpeg not installed")
		}
		storedAssets := slices.Clone(assets[:2])
		for i := range storedAssets {
			pixels := image.NewRGBA(image.Rect(0, 0, 4, 4))
			pixels.Set(1, 1, color.RGBA{B: uint8(30 + 80*i), A: 255})
			var data bytes.Buffer
			if err := png.Encode(&data, pixels); err != nil {
				t.Fatal(err)
			}
			resource, _, err := svc.storeResource("user", "image", "qa.png", "image/png", int64(data.Len()), 4, 4, 0, &data, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			storedAssets[i].ResourceID = resource.ID
		}
		recognized, _, err := svc.analyzeViralPlan(context.Background(), "user", draft, params, storedAssets, time.Time{}, func(string, int) {})
		if err != nil {
			t.Fatal(err)
		}
		materials := recognized.Viral.Materials
		if len(materials) != 2 || materials[0].ResourceID != storedAssets[1].ResourceID || materials[1].ResourceID != storedAssets[0].ResourceID || materials[1].Description != "人物穿蓝色夹克" {
			t.Fatalf("wrong recognition order or description: %+v", materials)
		}
		analysis.Viral.Materials[1].Description = materials[1].Description
	})
	got, err := svc.planViralScripts(context.Background(), "user", draft, params, assets, analysis, func(string, int) {})
	if err != nil || len(got.Scripts) != 1 || got.Inputs.Language != "英语" || len(got.Inputs.VoiceResourceIDs) != 1 || got.Inputs.VoiceResourceIDs[0] != "voice" {
		t.Fatalf("batch = %+v, error = %v", got, err)
	}
	if calls.Load() != 2 || !strings.Contains(got.Scripts[0].Shots[1].Visual, "@图片2") {
		t.Fatalf("script must retain the pre-planning image in the relevant shot: %+v", got.Scripts[0].Shots)
	}
	shots := got.Scripts[0].Shots
	if got.Scripts[0].ExtendedSeconds <= got.Seconds || shots[0].Voiceover != "倒出来气泡还在。" || shots[1].Voiceover != longerLine ||
		shots[1].Start != 2 || !viralDialogueFits(shots[1].Voiceover, shots[1].End-shots[1].Start) || shots[1].Transition != "收在杯身标签" {
		t.Fatalf("only the overflowing shot should get more time: %+v", shots)
	}
	if got.Inputs.DirectorVersion == "" || len(got.Inputs.DirectorSkillIDs) < 5 || !got.Inputs.GenerateAudio {
		t.Fatalf("batch must retain the applied directing contract: %+v", got.Inputs)
	}
	design, first := got.Scripts[0].TextDesign, got.Scripts[0].Shots[0]
	if !got.Inputs.TextOverlays || design == nil || design.Font != "sans-light" || design.Primary != "#FFFFFF" || first.Overlay != "气泡还在吗？" || got.Scripts[0].Director.OpeningStyle == "" {
		t.Fatalf("text design and opening must survive planning: inputs=%+v design=%+v shot=%+v", got.Inputs, design, first)
	}
}

func TestViralHistoryDeletesOnlyOwnedBatchAndPreservesAssets(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	draft := &model.VideoReplicationProject{
		ID: "draft", UserID: "user", Status: model.VideoReplicationStatusAnalyzed, ParametersJSON: `{"viral":{"stage":"script"}}`,
		AnalysisJSON: `{"viral":{"scriptReady":true,"batches":[{"id":"b1","index":1,"seconds":4,"scripts":[{"id":"s1"}]},{"id":"b2","index":2,"seconds":4,"scripts":[{"id":"s2"}]}]}}`,
	}
	if err := svc.repo.CreateVideoReplicationProject(draft); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "reference", UserID: "user", Kind: "image", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.CreateVideoReplicationAsset(&model.VideoReplicationAsset{ID: "asset", UserID: "user", ProjectID: "draft", ResourceID: "reference", Category: model.VideoReplicationAssetViralReference}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteViralScriptBatch("other", "draft", "b1"); err == nil {
		t.Fatal("cross-user batch deletion succeeded")
	}
	if _, err := svc.DeleteViralScriptBatch("user", "draft", "b1"); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.repo.VideoReplicationProject("user", "draft")
	if err != nil || strings.Contains(saved.AnalysisJSON, "b1") || !strings.Contains(saved.AnalysisJSON, "b2") {
		t.Fatalf("unexpected history after batch deletion: %+v, %v", saved, err)
	}
	if err := svc.DeleteVideoReplicationProject("user", "draft"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.repo.ResourceForUser("user", "reference"); err != nil {
		t.Fatal("deleting the draft should preserve its reference image:", err)
	}
}

func TestViralStageFeeFollowsAdminPriceAndCount(t *testing.T) {
	setting := VideoReplicationSetting{ViralRecognizeCredits: 9, ViralScriptCredits: 3}
	if amount, _ := viralStageFee(setting, &ViralPlanOptions{Stage: "recognize", Count: 3}); amount != 9*CreditScale {
		t.Fatalf("recognize fee %d", amount)
	}
	if amount, _ := viralStageFee(setting, &ViralPlanOptions{Stage: "script", Count: 3}); amount != 9*CreditScale {
		t.Fatalf("script fee %d", amount)
	}
	if amount, _ := viralStageFee(VideoReplicationSetting{}, &ViralPlanOptions{Stage: "script", Count: 2}); amount != 0 {
		t.Fatal("unset price must be free")
	}
	if validViralFee(-1) || validViralFee(10001) || !validViralFee(0.5) {
		t.Fatal("fee bounds")
	}
}

func TestViralStageFeeSkipsReusedRecognitionOnly(t *testing.T) {
	setting := VideoReplicationSetting{ViralRecognizeCredits: 9, ViralScriptCredits: 3}
	if amount, _ := viralStageFeeWithReuse(setting, &ViralPlanOptions{Stage: "recognize"}, true); amount != 0 {
		t.Fatalf("reused recognition fee = %d, want 0", amount)
	}
	if amount, _ := viralStageFeeWithReuse(setting, &ViralPlanOptions{Mode: "direct", Stage: "recognize"}, true); amount != 3*CreditScale {
		t.Fatalf("direct reused fee = %d, want script fee", amount)
	}
	if amount, _ := viralStageFeeWithReuse(setting, &ViralPlanOptions{Stage: "script", Count: 2}, true); amount != 6*CreditScale {
		t.Fatalf("script fee changed on reuse = %d", amount)
	}
}

func TestViralScriptAnglesRotateAcrossBatches(t *testing.T) {
	angles := []string{"a", "b", "c"}
	if got := viralScriptAngleFor(angles, 0, 0); got != "a" {
		t.Fatalf("first angle = %q", got)
	}
	if got := viralScriptAngleFor(angles, 2, 0); got != "c" {
		t.Fatalf("rotated angle = %q", got)
	}
	if got := viralScriptAngleFor(angles, 2, 1); got != "a" {
		t.Fatalf("wrapped angle = %q", got)
	}
	if got := viralScriptAngleFor(nil, 0, 0); got != "" {
		t.Fatalf("empty angles = %q", got)
	}
}

func TestViralScriptFingerprintIncludesShotContentAndLegacyHistory(t *testing.T) {
	base := ViralScript{Title: "夜间护肤", Hook: "洗完脸还紧绷", Shots: []ViralScriptShot{{Visual: "打开瓶盖", Camera: "近景", Voiceover: "轻轻涂开", Sound: "瓶盖声"}}}
	if viralScriptFingerprint(base) != viralScriptFingerprint(base) {
		t.Fatal("same script fingerprint changed")
	}
	changed := base
	changed.Shots = []ViralScriptShot{{Visual: "挤出乳液", Camera: "近景", Voiceover: "轻轻涂开", Sound: "瓶盖声"}}
	if viralScriptFingerprint(base) == viralScriptFingerprint(changed) {
		t.Fatal("shot content did not affect fingerprint")
	}
	seen := viralScriptFingerprintSet([]ViralScriptBatch{{Scripts: []ViralScript{{Title: base.Title, Hook: base.Hook, Shots: base.Shots}}}})
	if _, ok := seen[viralScriptFingerprint(base)]; !ok {
		t.Fatal("legacy script without stored fingerprint was not indexed")
	}
}

func TestViralVoiceCastIncludesBindings(t *testing.T) {
	assets := []model.VideoReplicationAsset{
		{Category: model.VideoReplicationAssetProductImage, ResourceID: "img1"},
		{Category: model.VideoReplicationAssetVoiceAudio, ResourceID: "a1"},
		{Category: model.VideoReplicationAssetVoiceAudio, ResourceID: "a2"},
	}
	materials := []ViralMaterialAnalysis{{ResourceID: "img1", Name: "图片1"}}
	cast := viralVoiceCast(assets, materials, []ViralVoiceBinding{
		{AudioResourceID: "a1", Role: "主播", ImageResourceIDs: []string{"img1", "gone"}},
		{AudioResourceID: "a2", Role: "旁白", Default: true},
	})
	if len(cast) != 2 || cast[0]["音色"] != "@音频1" || cast[0]["角色"] != "主播" || cast[1]["默认音色"] != true {
		t.Fatalf("cast = %#v", cast)
	}
	images, _ := cast[0]["出镜图片"].([]string)
	if len(images) != 1 || images[0] != "@图片1" {
		t.Fatalf("images = %#v", images)
	}
	if _, ok := cast[1]["出镜图片"]; ok {
		t.Fatal("unbound voice must not list images")
	}
}
