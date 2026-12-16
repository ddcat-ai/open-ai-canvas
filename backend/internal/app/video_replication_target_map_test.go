package app

import (
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationCrossCategoryTimeline(t *testing.T) {
	p := VideoReplicationParameters{ReplaceMode: "product", SubjectHint: "彩虹小马", PromptMaxChars: 8000}
	old := "0-3.3s：举起包装；3.3-6.4s：拆盒。6.4-9.5s：" + strings.Repeat("按压按钮激活，", 50) + "9.5-15s：踩踏地面投影"
	shot := VideoReplicationShot{ID: "a", Prompt: "拆盒，拿出独角兽，转动展示，触摸把玩", ProductSource: old, Adaptation: "原片「" + videoReplicationClipRunes(old, 280), ProductPresence: "hero"}
	b := VideoReplicationStoryboard{SourceLook: "红色半球瓢虫玩具", NewSubject: "奶白色彩虹鬃毛独角兽摆件", NewProductHint: "彩虹小马", Shots: []VideoReplicationShot{shot}}
	refs := []map[string]string{{"category": "product_image"}}
	prompt := videoReplicationProductCoverage("product", p, b, "a", refs) + videoReplicationEditPrompt("product", p, shot, b, "", refs)
	for _, s := range []string{"按压按钮激活", "彩虹小马", "踩踏地面投影", "环境效果随旧品移除"} {
		if strings.Contains(prompt, s) {
			t.Fatalf("old direction remained: %s", prompt)
		}
	}
	for _, s := range []string{"瓢虫玩具", "独角兽", "0-3.3s", "3.3-6.4s", "6.4-9.5s", "9.5-15s", "保留演示并按新品重绘（投影）", "保留作用区域与互动"} {
		if !strings.Contains(prompt, s) {
			t.Fatalf("missing %s: %s", s, prompt)
		}
	}
	action := videoReplicationStructureAdaptation(VideoReplicationStructureSegment{Source: old, Action: "转动展示独角兽"})
	if replicationTargetAction(action) != "转动展示独角兽" {
		t.Fatal(action)
	}
	p.SubjectHint = "左侧白色瓶子"
	b.NewProductHint = p.SubjectHint
	if resolvedProductTarget(p, b).SubjectHint == "" {
		t.Fatal("discarded source position")
	}
}

func TestVideoReplicationCompleteStructureMap(t *testing.T) {
	good := VideoReplicationStructureSegment{Index: 1, Presence: "hand", Source: "手中物品"}
	absent := VideoReplicationStructureSegment{Index: 2, Presence: "none"}
	b := VideoReplicationStructure{SourceLook: "旧物", NewSubject: "新品", Segments: []VideoReplicationStructureSegment{good, absent}}
	if err := validateReplicationProductMap(b, 2); err != nil {
		t.Fatal(err)
	}
	for _, segs := range [][]VideoReplicationStructureSegment{{good}, {good, good}, {{Index: 1, Presence: "hand"}, absent}, {{Index: 1, Presence: "none"}, absent}} {
		b.Segments = segs
		if validateReplicationProductMap(b, 2) == nil {
			t.Fatalf("invalid map accepted: %v", segs)
		}
	}
}

func TestVideoReplicationReplacementAvoidsOldMarketingScript(t *testing.T) {
	p := &model.VideoReplicationProject{VideoType: "product", AnalysisJSON: `{"marketing":"单键激活演示→地面投影","product":{"deliveryTone":"语气轻快、充满惊喜感：“哇，快来看看这只小独角兽！”"}}`}
	tone, copy := videoReplicationDeliveryNote(p)
	if tone != "轻快、充满惊喜感" || copy != "" {
		t.Fatal(tone, copy)
	}
}

func TestVideoReplicationReplacementRepeatsReferenceForEachSegment(t *testing.T) {
	p := videoReplicationPlanProject(t, VideoReplicationParameters{LogicalModelID: "lm", ReferenceMode: "first_frame", ReplaceMode: "model", ShotSeconds: []int{5}}, 2, "music")
	plan, err := buildVideoReplicationPlan(p, VideoReplicationPlanInput{Strategy: "segmented", AudioMode: "mute"})
	if err != nil || plan.Continuity != "shared_references" {
		t.Fatal(err, plan)
	}
}
