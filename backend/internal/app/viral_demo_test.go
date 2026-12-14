package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestViralDemoEvidenceAndGeneration(t *testing.T) {
	ref := &ViralReferenceScript{Shots: []VideoReplicationSourceShot{{StartMs: 1200, EndMs: 3400, ProductDisplay: "开口挂钩", Action: "挂入横杆", Voiceover: "不能带入的口播", KeyframeResourceID: "frame"}, {StartMs: 3400, EndMs: 4100}}}
	if s := viralDemoInput(ref); !strings.Contains(s, "挂入横杆") || strings.Contains(s, "不能带入的口播") || viralDemoInput(nil) != "" {
		t.Fatal(s)
	}
	steps := viralDemoSteps(ref, []viralDemoStep{{0, "错误"}, {1, "从豁口挂入横杆"}, {2, "无展示"}, {3, "越界"}})
	if len(steps) != 1 || !strings.Contains(steps[0], "1.20–3.40") || len(viralDemoSteps(nil, []viralDemoStep{{1, "错误"}})) != 0 {
		t.Fatal(steps)
	}
	a := VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "挂件", UsageSteps: append(steps, "【推测】自动锁定")}}, Summary: VideoReplicationSummary{CreativeBrief: creativeFixture()}, Videos: []VideoReplicationVideoAnalysis{{DurationMs: 8000, Shots: ref.Shots}}}
	svc := &Service{}
	for _, mode := range []string{"video", "frames", "none"} {
		p := VideoReplicationParameters{Viral: &ViralPlanOptions{ReferenceDelivery: mode, ReferenceFrameIDs: []string{"frame"}}}
		raw, _ := json.Marshal(p)
		assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetReferenceVideo, ResourceID: "video"}}
		if mode == "none" {
			assets = nil
			a.Viral.Insight.UsageSteps = nil
		}
		_, videos, b, err := svc.viralGenerationReferenceMedia(context.Background(), &model.VideoReplicationProject{ParametersJSON: string(raw)}, a, assets, &VideoCapabilityConfig{Operations: []string{"reference_to_video"}, References: VideoReferenceConfig{MaxVideos: 1}}, 2)
		if err != nil || (len(videos) > 0) != (mode == "video") || strings.Contains(b, "自动锁定") || !strings.Contains(b, "下垂") || strings.Contains(b, "从豁口挂入横杆") != (mode != "none") {
			t.Fatalf("%s %s %v", mode, b, err)
		}
	}
}
