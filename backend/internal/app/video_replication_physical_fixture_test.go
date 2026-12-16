package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

// Build the saved analysis a successful vision pass would have produced for
// these test assets. Keep speech and functional cuts from custom scenarios.
func refreshVideoReplicationPhysicalFixture(t *testing.T, svc *Service, project *model.VideoReplicationProject) {
	t.Helper()
	current, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := videoReplicationParameters(current)
	board := videoReplicationStoryboard(current)
	if !replicationPhysicalRequired(current.VideoType, p) || board == nil || len(board.Shots) == 0 {
		return
	}
	assets, err := svc.repo.VideoReplicationAssets(current.UserID, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	var a VideoReplicationAnalysis
	if current.AnalysisJSON != "" {
		if err := json.Unmarshal([]byte(current.AnalysisJSON), &a); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.Videos) == 0 {
		a.Videos = []VideoReplicationVideoAnalysis{{}}
	}
	v := &a.Videos[0]
	a.MediaDigest = videoReplicationAnalysisDigest(assets, p)
	a.Materials = nil
	evidence := map[string]string{
		model.VideoReplicationAssetProductImage:       "白色外壳",
		model.VideoReplicationAssetProductDetailImage: "边缘圆角",
		model.VideoReplicationAssetPackagingImage:     "蓝色彩盒",
		model.VideoReplicationAssetApparelImage:       "短袖衬衣",
		model.VideoReplicationAssetModelImage:         "深色短发",
		model.VideoReplicationAssetFaceImage:          "圆脸齐眉",
		model.VideoReplicationAssetBackgroundImage:    "白色墙面",
	}
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo && asset.IsPrimary {
			v.AssetID, v.Primary = asset.ID, true
		}
		if desc := evidence[asset.Category]; desc != "" {
			a.Materials = append(a.Materials, VideoReplicationMaterialProfile{AssetID: asset.ID, Category: asset.Category, Profile: map[string]any{"evidence": desc}})
		}
	}
	if a.Structure == nil {
		a.Structure = &VideoReplicationStructure{}
	}
	a.Structure.Skills = replicationSkillTrace(current.VideoType, p)
	if len(a.Structure.Segments) == 0 {
		a.Structure.Segments = make([]VideoReplicationStructureSegment, len(board.Shots))
	}
	if len(a.Structure.Segments) != len(board.Shots) {
		t.Fatal("test fixture has mismatched segments")
	}
	createCuts := len(v.Shots) == 0
	var end int64
	for i := range board.Shots {
		sh := &board.Shots[i]
		if sh.SourceEndMs == 0 {
			sh.SourceStartMs, sh.SourceEndMs = end, end+int64(sh.DurationSec)*1000
		}
		end = sh.SourceEndMs
		if createCuts {
			v.Shots = append(v.Shots, VideoReplicationSourceShot{StartMs: sh.SourceStartMs, EndMs: end})
		}
		s := &a.Structure.Segments[i]
		s.Index, s.Presence = i+1, "hero"
		s.Placements, s.Physical = nil, nil
		for _, c := range replicationCuts(*v, sh.SourceStartMs, end) {
			plan := physicalSamplePlan(c.Cut, "正面", "手掌托底", "盖合瓶口", "举起正立")
			count := 1
			if sh.ProductSource == toyProductSource {
				count = 3
				plan = physicalSamplePlan(c.Cut, "多向", "双手与桌面承托", "鸟喙位于头部前方", "左鸟朝右，右鸟朝左，前鸟朝前")
			}
			for _, fn := range s.Functions {
				if fn.Cut != c.Cut || fn.Exception != "" {
					continue
				}
				view := "正面"
				if fn.Kind == "projection" {
					view = "背面"
				}
				plan = physicalSamplePlan(c.Cut, view, "四脚落地", "口鼻位于头部前端", fn.Interaction)
				plan.Effect = fn.Kind
			}
			s.Physical = append(s.Physical, plan)
			for _, target := range videoReplicationTargets(current.VideoType) {
				n := 1
				if target == VideoReplicationTypeProduct {
					n = count
				}
				s.Placements = append(s.Placements, replicationPlacement{Cut: c.Cut, Target: target, State: "visible", Count: &n, At: "画面中部", Result: "原位替换"})
			}
		}
	}
	v.DurationMs = end
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	current.AnalysisJSON = string(raw)
	if err := checkReplicationPhysicalSubmission(current, p, board, assets); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	current.StoryboardJSON = string(raw)
	if err := svc.repo.UpdateVideoReplicationProject(current.UserID, current.ID, map[string]any{"analysis_json": current.AnalysisJSON, "storyboard_json": current.StoryboardJSON}); err != nil {
		t.Fatal(err)
	}
	project.AnalysisJSON, project.StoryboardJSON = current.AnalysisJSON, current.StoryboardJSON
}
