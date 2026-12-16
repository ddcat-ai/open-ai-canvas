package app

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationPreflightIntervals(t *testing.T) {
	for _, tc := range []struct {
		duration, start, end int64
		seconds              int
	}{{15042, 0, 0, 15}, {15000, 0, 0, 15}, {17980, 2000, 17950, 15}, {42800, 0, 0, 42}} {
		assets := []model.VideoReplicationAsset{{ID: "ref", ResourceID: "video", Category: model.VideoReplicationAssetReferenceVideo, DurationMs: tc.duration, IsPrimary: true}, {ID: "image", Category: model.VideoReplicationAssetProductImage, ResourceID: "item"}}
		p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", ProductName: "商品", TrimStartMs: tc.start, TrimEndMs: tc.end, TargetSeconds: tc.seconds}
		effective := p
		effective.TrimEndMs = tc.start + int64(tc.seconds)*1000
		want := videoReplicationAnalysisDigest(assets, effective)
		if videoReplicationAnalysisDigest(assets, p) != want {
			t.Fatal("analysis diverged", tc)
		}
		changed := p
		changed.TrimStartMs += 1000
		changed.TrimEndMs = tc.duration
		if videoReplicationAnalysisDigest(assets, changed) == want {
			t.Fatal("stale trim", tc)
		}
		assets[1].ResourceID = "other"
		if videoReplicationAnalysisDigest(assets, p) == want {
			t.Fatal("stale product", tc)
		}
	}
}

func TestVideoReplicationPreflightResumeOnce(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", Model: "test", MaxReferenceVideos: 1, ReferenceMode: "reference", ShotSeconds: []int{10}, SegmentSeconds: 10, TargetSeconds: 10, MaxVideoTasks: 1, AutoEstimate: 3, MaxReferenceVideoSeconds: 15}
	svc, project, db := videoReplicationAcceptanceProject(t, p, 1)
	assets, err := svc.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved := videoReplicationSavedAnalysis(project)
	if saved == nil {
		t.Fatal("missing fixture")
	}
	saved.PlanDigest = videoReplicationPlanDigest(project, assets)
	raw, _ := json.Marshal(saved)
	project.AnalysisJSON = string(raw)
	project.Status, project.Error = model.VideoReplicationStatusFailed, replicationStaleMaterials
	if err := db.Save(project).Error; err != nil {
		t.Fatal(err)
	}
	p.SubmissionID = "retry"
	p.AutoScope = replicationAutoScope(project, p, assets)
	params, _ := json.Marshal(p)
	next, err := replicationPreflightRetry(project, assets, string(params))
	if err != nil {
		t.Fatal(err)
	}
	changed := p
	changed.Model = "another"
	changed.AutoScope = replicationAutoScope(project, changed, assets)
	modified, _ := json.Marshal(changed)
	if _, err := replicationPreflightRetry(project, assets, string(modified)); err == nil {
		t.Fatal("changed model accepted")
	}
	for i := 0; i < 2; i++ {
		ok, err := svc.repo.ResumeVideoReplicationPreflight(project, next, "")
		if err != nil || ok != (i == 0) {
			t.Fatal("claims", i, ok, err)
		}
	}
	var n int64
	if err := db.Model(&model.BillingOrder{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestVideoReplicationContinuityMaterialArtwork(t *testing.T) {
	a := &VideoReplicationAnalysis{Product: map[string]any{"controls": "正面圆孔"}, Materials: []VideoReplicationMaterialProfile{{Category: model.VideoReplicationAssetPackagingImage, Profile: map[string]any{"effectArtwork": "蓝色星空", "controls": "包装印刷字"}}}}
	profile := replicationFunctionProfile(a)
	if profile["controls"] != "正面圆孔" || profile["effectArtwork"] != "蓝色星空" || a.Product["effectArtwork"] != nil {
		t.Fatal(profile)
	}
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{ProductEffect: "projection", EndMs: 10000}}}
	s := VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1, Functions: []replicationFunction{{Cut: 1, Kind: "projection", Observed: "投射画面", Axis: "正前方", Origin: "嘴部", Area: "地面", Interaction: "踩踏", Result: "呈现蓝色星空"}}}}}
	if err := validateReplicationFunctions(v, []videoReplicationAutoSegment{{Index: 1, EndMs: 10000}}, &s, VideoReplicationParameters{ProductName: "彩虹小马"}, "", profile); err != nil || s.Segments[0].Functions[0].Result != "呈现蓝色星空" {
		t.Fatal(err, s)
	}
	if replicationSourceEffect(VideoReplicationSourceShot{ProductDisplay: "机身未发光，按下按钮后前端亮起强白光"}) != "light" {
		t.Fatal("missed activation")
	}
}
