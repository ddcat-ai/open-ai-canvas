package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func creativeFixture() *ViralCreativeBrief {
	return &ViralCreativeBrief{Version: 1, Genre: "抗战谍战", Era: "1940年代华北", World: "写实年代故事", Medium: "animation-2d", VisualStyle: "低饱和手绘", ArtDirection: "砖墙、粗布衣、油灯", Characters: "联络员与掌柜互相试探", Preserve: []string{"保留时代与手绘媒介"}, Evidence: []ViralCreativeEvidence{{Video: 1, Start: 1, End: 3, Observation: "砖墙油灯与手绘线条", Confidence: "high"}}}
}

func TestViralCreativeRecognitionRequestsStudioConflictRecommendation(t *testing.T) {
	studio := viralCreativeRecognitionPrompt(&ViralPlanOptions{Mode: "studio"}, creativeFixture())
	if !strings.Contains(studio, `"suggestedConflictResolution"`) || !strings.Contains(studio, "1940年代华北") {
		t.Fatal("studio recognition must request a recommendation using the reference profile")
	}
	direct := viralCreativeRecognitionPrompt(&ViralPlanOptions{Mode: "direct"}, creativeFixture())
	if strings.Contains(direct, `"suggestedConflictResolution"`) {
		t.Fatal("direct mode must keep its existing conflict handling")
	}
}

func TestViralCreativeConflictRecommendationCache(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	params := VideoReplicationParameters{Viral: &ViralPlanOptions{Mode: "studio", Stage: "recognize"}}
	key := svc.viralProductAnalysisSignature(params, nil, "vision")
	brief := creativeFixture()
	brief.Conflicts = []string{"现代商品与年代设定冲突"}
	analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{CreativeBrief: brief}}
	svc.saveViralProductAnalysis("user", key, "vision", analysis)
	if _, _, ok := svc.viralProductAnalysisCache("user", params, nil, "vision"); ok {
		t.Fatal("recognition must refresh an old conflict result without a recommendation")
	}
	analysis.Viral.SuggestedConflictResolution = "保留年代段落，现代商品在当代片尾展示"
	svc.saveViralProductAnalysis("user", key, "vision", analysis)
	restored, _, ok := svc.viralProductAnalysisCache("user", params, nil, "vision")
	if !ok || restored.Viral.SuggestedConflictResolution != analysis.Viral.SuggestedConflictResolution {
		t.Fatalf("recognition recommendation was not restored: %+v", restored)
	}
	brief.Conflicts = nil
	analysis.Viral.SuggestedConflictResolution = ""
	svc.saveViralProductAnalysis("user", key, "vision", analysis)
	if _, _, ok := svc.viralProductAnalysisCache("user", params, nil, "vision"); !ok {
		t.Fatal("conflict-free recognition must remain reusable")
	}
}

func TestNormalizeViralCreativeBriefMediumAliases(t *testing.T) {
	for input, want := range map[string]string{
		"真人实拍":         "live-action",
		"写实":           "live-action",
		"二维动画":         "animation-2d",
		"3D animation": "animation-3d",
		"定格动画":         "stop-motion",
		"混合媒介":         "mixed",
		"未知":           "unknown",
	} {
		brief := &ViralCreativeBrief{Version: 1, Medium: input}
		normalizeViralCreativeBrief(brief)
		if brief.Medium != want {
			t.Fatalf("medium %q normalized to %q, want %q", input, brief.Medium, want)
		}
		if err := validateViralCreativeBrief(brief); err != nil {
			t.Fatalf("normalized medium %q rejected: %v", input, err)
		}
	}
}

func TestNormalizeViralCreativeBriefLeavesUnknownLabelsInvalid(t *testing.T) {
	brief := &ViralCreativeBrief{Version: 1, Medium: "watercolor"}
	normalizeViralCreativeBrief(brief)
	if brief.Medium != "watercolor" {
		t.Fatalf("unknown medium was rewritten to %q", brief.Medium)
	}
	if err := validateViralCreativeBrief(brief); err == nil {
		t.Fatal("unknown medium was accepted")
	}
}

func TestViralCreativeReferenceEvidenceAndConflict(t *testing.T) {
	brief := creativeFixture()
	videos := []VideoReplicationVideoAnalysis{{DurationMs: 8000}}
	if err := validateViralReferenceBrief(brief, videos); err != nil {
		t.Fatal(err)
	}
	brief.Evidence[0].End = 12
	if validateViralReferenceBrief(brief, videos) == nil {
		t.Fatal("fabricated timestamps accepted")
	}
	brief.Evidence[0].End = 3
	brief.Conflicts = []string{"写实年代与现代电子商品冲突"}
	if viralCreativeReady(brief, "") == nil {
		t.Fatal("unresolved conflict accepted")
	}
	if err := viralCreativeReady(brief, "商品只出现在当代拍摄现场"); err != nil {
		t.Fatal(err)
	}
	options := &ViralPlanOptions{Format: "drama-commerce", DramaStyle: "reference"}
	if validateViralDramaAssets(options, nil) == nil {
		t.Fatal("reference mode accepted absent video")
	}
	if err := validateViralDramaAssets(options, []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetReferenceVideo}}); err != nil {
		t.Fatal(err)
	}
}

func TestViralReferenceRecoversOnlyMissingProfileFromSameVideo(t *testing.T) {
	for _, tc := range []struct {
		name          string
		needsRecovery bool
		invalidTime   bool
	}{
		{name: "observed style without historical era"},
		{name: "recover missing profile", needsRecovery: true},
		{name: "reject ungrounded recovery", needsRecovery: true, invalidTime: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVideoReplicationCostFixture(t)
			cfg := f.cfg("vision-test")
			cfg.TextProvider.InterfaceType = "chat-completion"
			cfg.TextProvider.CapabilityConfig = &ModelCapabilityConfig{Text: &TextCapabilityConfig{References: TextReferenceConfig{MaxVideos: 1}}}
			const video = "https://media.example/reference.mp4"
			profile := creativeFixture()
			profile.Era = ""
			profile.Uncertainty = []string{"无可辨认的年代线索"}
			calls := 0
			f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.Contains(string(body), video) {
					t.Error("missing reference video")
				}
				if calls == 1 {
					summary := VideoReplicationSummary{Style: "冷色光"}
					if !tc.needsRecovery {
						summary.CreativeBrief = profile
					}
					videoReplicationVoiceBudgetReply(w, map[string]any{"summary": summary, "shots": []map[string]string{{"ref": "V1-S1", "action": "递出纸条"}}})
					return
				}
				if !strings.Contains(string(body), "仅输出") || !strings.Contains(string(body), "V1-S1") {
					t.Error("recovery did not request a grounded profile")
				}
				if tc.invalidTime {
					profile.Evidence[0].End = 10
				}
				videoReplicationVoiceBudgetReply(w, map[string]any{"creativeBrief": profile})
			})
			analysis := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{DurationMs: 6000, Shots: []VideoReplicationSourceShot{{Index: 0, EndMs: 6000}}}}}
			err := f.svc.understandVideoReplicationShots(context.Background(), cfg, "project", analysis, nil, nil, []string{video}, true)
			if (err != nil) != tc.invalidTime || (calls == 2) != tc.needsRecovery || calls < 1 || calls > 2 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			if !tc.invalidTime && (analysis.Summary.CreativeBrief == nil || len(analysis.Summary.CreativeBrief.Evidence) != 1 || analysis.Summary.Style != "冷色光" || analysis.Videos[0].Shots[0].Action != "递出纸条") {
				t.Fatal("verified evidence or original shot breakdown was lost")
			}
		})
	}
}

func TestViralCreativeMediumSurvivesEverySegmentAndRetrySnapshot(t *testing.T) {
	for _, medium := range []string{"animation-2d", "animation-3d", "stop-motion", "mixed", "live-action"} {
		t.Run(medium, func(t *testing.T) {
			brief := creativeFixture()
			brief.Medium = medium
			inputs := &ViralScriptInputs{Format: "drama-commerce", CreativeBrief: brief}
			params := VideoReplicationParameters{Model: "seedance-2.0", ViralSource: "draft", ViralReviewPlan: &ViralCreativeReviewPlan{Inputs: inputs}}
			raw, _ := json.Marshal(params)
			var restored VideoReplicationParameters
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			for _, chained := range []bool{false, true} {
				prompt := viralFinalPrompt("联络员递出纸条"+viralCreativeText(brief)+viralRealismInstructions(inputs, true), chained, 3, restored)
				if !strings.Contains(prompt, "抗战谍战") || !strings.Contains(prompt, "1940年代华北") || !strings.Contains(prompt, medium) {
					t.Fatal("direction lost")
				}
				if medium != "live-action" && strings.Contains(prompt, "皮肤保留真实纹理") {
					t.Fatal("animation forced to live action")
				}
			}
		})
	}
}

func TestViralCreativeReviewerSeesDirectionForEveryType(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	seen := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system, prompt, stream, _ := viralChunkRequest(t, r)
		for _, want := range []string{"抗战谍战", "1940年代华北", "animation-2d", "砖墙油灯", "悬念兑现", "冷色光", "V1 1–3 秒"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("review lost %s", want)
			}
		}
		if !strings.Contains(system, studioContinuityReview) || !strings.Contains(prompt, "selectedDirection") {
			t.Error("type missing continuity checks")
		}
		if !strings.Contains(system, "服化道") {
			t.Error("missing art-direction review")
		}
		seen++
		viralChunkRespond(w, map[string]any{"pass": true, "issues": []any{}}, stream)
	}))
	defer upstream.Close()
	cfg := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: "chat-completion", BaseURL: upstream.URL, Model: "review-test", APIKey: "test"}, TextTimeout: 30 * time.Second}
	formats := []string{""}
	for id := range viraldirector.Formats {
		formats = append(formats, id)
	}
	slices.Sort(formats)
	for _, id := range formats {
		options := &ViralPlanOptions{Mode: "direct", Format: id, Scene: viraldirector.Formats[id].Scene, CreativeBrief: creativeFixture()}
		script := ViralScript{Overview: []string{"悬念兑现"}, SceneLighting: []string{"冷色光"}, Alignment: []string{"V1 1–3 秒"}}
		if err := svc.reviewViralScript(context.Background(), cfg, "draft", options, ViralInsight{}, nil, script); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if seen != 22 {
		t.Fatalf("reviewed %d entry types", seen)
	}
}

func TestViralCreativeVideoAndFrameAdmission(t *testing.T) {
	svc := &Service{}
	params := VideoReplicationParameters{Viral: &ViralPlanOptions{ReferenceDelivery: "video"}}
	project := &model.VideoReplicationProject{UserID: "user"}
	update := func() { raw, _ := json.Marshal(params); project.ParametersJSON = string(raw) }
	update()
	assets := []model.VideoReplicationAsset{{ResourceID: "reference", Category: model.VideoReplicationAssetReferenceVideo, DurationMs: 8000}}
	analysis := VideoReplicationAnalysis{Summary: VideoReplicationSummary{CreativeBrief: creativeFixture()}, Videos: []VideoReplicationVideoAnalysis{{DurationMs: 8000, Shots: []VideoReplicationSourceShot{{KeyframeResourceID: "frame", StartMs: 1000, EndMs: 3000}}}}}
	profile := &VideoCapabilityConfig{Operations: []string{"reference_to_video"}, References: VideoReferenceConfig{MaxVideos: 1, MaxVideoDuration: 10}}
	_, videos, binding, err := svc.viralGenerationReferenceMedia(context.Background(), project, analysis, assets, profile, 2)
	if err != nil || len(videos) != 1 || !strings.Contains(binding, "@视频1") {
		t.Fatalf("video not admitted: %v", err)
	}
	refs := viralTaskReferences([]model.VideoReplicationAsset{{ResourceID: "product"}}, []model.VideoReplicationAsset{{ResourceID: "voice"}}, videos)
	if len(refs) != 3 || refs[2].Kind != "video" || refs[2].ResourceID != "reference" {
		t.Fatalf("lost video upstream: %+v", refs)
	}
	profile.References.MaxVideos = 0
	if _, _, _, err := svc.viralGenerationReferenceMedia(context.Background(), project, analysis, assets, profile, 2); err == nil {
		t.Fatal("silent text-only fallback")
	}
	params.Viral.ReferenceDelivery, params.Viral.ReferenceFrameIDs = "frames", []string{"outside-project"}
	update()
	if _, _, _, err := svc.viralGenerationReferenceMedia(context.Background(), project, analysis, assets, profile, 2); err == nil {
		t.Fatal("unowned frame accepted")
	}
	params.Viral.ReferenceFrameIDs = []string{"frame"}
	update()
	frames, videos, binding, err := svc.viralGenerationReferenceMedia(context.Background(), project, analysis, assets, profile, 2)
	if err != nil || len(frames) != 1 || len(videos) != 0 || !strings.Contains(binding, "@图片3") {
		t.Fatalf("frame numbering or explicit fallback wrong: %v", err)
	}
}

func TestViralCreativeOutputReviewRequiresGroundedCompleteVerdict(t *testing.T) {
	pass, fail := true, false
	valid := viralOutputReviewResponse{Pass: &pass, Coverage: viralOutputDimensions}
	if err := validateViralOutputReview(valid, 15); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []viralOutputReviewResponse{{}, {Pass: &pass, Coverage: []string{"medium"}}, {Pass: &fail, Coverage: viralOutputDimensions}, {Pass: &fail, Coverage: viralOutputDimensions, Issues: []ViralOutputDeviation{{Dimension: "medium", Start: 20, End: 22, Expected: "二维", Observed: "真人", Suggestion: "改为手绘"}}}} {
		if validateViralOutputReview(invalid, 15) == nil {
			t.Fatal("missing or invented review accepted")
		}
	}
}
