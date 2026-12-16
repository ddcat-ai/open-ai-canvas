package app

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationPreflightHistory(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", Model: "test", MaxReferenceVideos: 1, ReferenceMode: "reference", ShotSeconds: []int{10}, SegmentSeconds: 10, TargetSeconds: 10, MaxVideoTasks: 1, AutoEstimate: 3, MaxReferenceVideoSeconds: 15, SubmissionID: "old"}
	s, proj, db := videoReplicationAcceptanceProject(t, p, 1)
	assets, err := s.repo.VideoReplicationAssets(proj.UserID, proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := videoReplicationSavedAnalysis(proj)
	a.PlanDigest = videoReplicationPlanDigest(proj, assets)
	b, _ := json.Marshal(a)
	proj.AnalysisJSON = string(b)
	proj.Status = model.VideoReplicationStatusFailed
	proj.Error = "分段规划失败：素材与原片的关系未能确认：第 1 段第 4 镜商品可见面与原片记录不符，请核对素材后重新分析。尚未提交视频生成"
	proj.StoryboardRevision = 2
	if err := db.Save(proj).Error; err != nil {
		t.Fatal(err)
	}
	raw := func(p VideoReplicationParameters) string {
		p.AutoScope = replicationAutoScope(proj, p, assets)
		v, _ := json.Marshal(p)
		return string(v)
	}
	if _, err := replicationPreflightRetry(proj, assets, raw(p)); err == nil {
		t.Fatal("duplicate submission")
	}
	p.SubmissionID = "next"
	changed := p
	changed.ProductName = "other"
	if _, err := replicationPreflightRetry(proj, assets, raw(changed)); err == nil {
		t.Fatal("different product")
	}
	next, err := replicationPreflightRetry(proj, assets, raw(p))
	if err != nil {
		t.Fatal(err)
	}
	oldID := videoReplicationStoryboard(proj).Shots[0].ID
	if videoReplicationStoryboard(next).Shots[0].ID == oldID {
		t.Fatal("stale shot")
	}
	reused := videoReplicationSavedAnalysis(next)
	key := replicationAutoGenerationKey(reused, p)
	if key == replicationAutoGenerationKey(a, p) || key != replicationAutoGenerationKey(reused, videoReplicationParameters(next)) || !reused.AnalyzedAt.Equal(a.AnalyzedAt) {
		t.Fatal("generation key")
	}
	claim := func(want bool) {
		t.Helper()
		ok, err := s.repo.ResumeVideoReplicationPreflight(proj, next, key)
		if err != nil || ok != want {
			t.Fatal(err, ok)
		}
	}
	claim(false)
	output := model.VideoReplicationOutput{ID: newID(), ProjectID: proj.ID, UserID: proj.UserID, Status: "quality_failed"}
	if err := db.Create(&output).Error; err != nil {
		t.Fatal(err)
	}
	run := model.VideoReplicationShotRun{ID: newID(), UserID: proj.UserID, ProjectID: proj.ID, Kind: "video", ShotID: oldID, Status: "running", IdempotencyKey: "old:" + oldID}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	claim(false)
	if err := db.Model(&run).Updates(map[string]any{"status": "succeeded", "idempotency_key": key + ":" + oldID}).Error; err != nil {
		t.Fatal(err)
	}
	claim(false)
	if err := db.Model(&run).Update("idempotency_key", "old:"+oldID).Error; err != nil {
		t.Fatal(err)
	}
	claim(true)
	claim(false)
	var n int64
	for _, item := range []struct {
		model any
		count int64
	}{{&model.BillingOrder{}, 0}, {&model.VideoReplicationShotRun{}, 1}, {&model.VideoReplicationOutput{}, 1}} {
		if err := db.Model(item.model).Count(&n).Error; err != nil || n != item.count {
			t.Fatal(n, err)
		}
	}
	quote := VideoReplicationExecution{VideoTasks: 1, VideoCredits: 3.01, matchesSubmission: true}
	if quote.canStart(videoReplicationParameters(next)) {
		t.Fatal("over budget")
	}
}

func TestVideoReplicationPreflightClearsBogusNoOverlaySubtitles(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", Model: "test", MaxReferenceVideos: 1, ReferenceMode: "reference", ShotSeconds: []int{10}, SegmentSeconds: 10, TargetSeconds: 10, MaxVideoTasks: 1, AutoEstimate: 3, MaxReferenceVideoSeconds: 15, SubmissionID: "old", Subtitles: false}
	s, proj, db := videoReplicationAcceptanceProject(t, p, 1)
	assets, err := s.repo.VideoReplicationAssets(proj.UserID, proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := videoReplicationSavedAnalysis(proj)
	a.Summary.Subtitles = "无叠加字幕；仅包装上的印刷标识LUMIMY／LADYBUG／CHANGEO等"
	a.PlanDigest = videoReplicationPlanDigest(proj, assets)
	rawA, _ := json.Marshal(a)
	board := videoReplicationStoryboard(proj)
	board.VoiceAdapted = true
	board.Subtitles = true
	board.SubtitlesAdapted = true
	board.Shots[0].Voiceover = "哇，彩虹小马！"
	board.Shots[0].Subtitle = "哇，彩虹小马！"
	rawB, _ := json.Marshal(board)
	proj.AnalysisJSON = string(rawA)
	proj.StoryboardJSON = string(rawB)
	proj.Status = model.VideoReplicationStatusFailed
	proj.Error = "分段规划失败：素材与原片的关系未能确认：第 1 段第 4 镜商品可见面与原片记录不符，请核对素材后重新分析。尚未提交视频生成"
	proj.StoryboardRevision = 2
	if err := db.Save(proj).Error; err != nil {
		t.Fatal(err)
	}
	p.SubmissionID = "next-no-sub"
	p.AutoScope = replicationAutoScope(proj, p, assets)
	rawP, _ := json.Marshal(p)
	next, err := replicationPreflightRetry(proj, assets, string(rawP))
	if err != nil {
		t.Fatal(err)
	}
	nextBoard := videoReplicationStoryboard(next)
	if nextBoard.Subtitles || nextBoard.SubtitlesAdapted {
		t.Fatalf("bogus no-overlay subtitles must be cleared on retry: %+v", nextBoard)
	}
	// Verify buildVideoReplicationTimeline will not burn hard subtitles now.
	runs := []model.VideoReplicationShotRun{{ID: "r1", ShotID: nextBoard.Shots[0].ID, Status: model.VideoReplicationRunSucceeded, OutputResourceID: "v1"}}
	tl, _, _ := buildVideoReplicationTimeline(*nextBoard, p, &VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented, AudioMode: videoReplicationAudioNative}, runs, func(string) int64 { return 10000 })
	if tl.BurnSubtitleStyle != "" {
		t.Fatalf("must not burn subtitles when source had none and params.Subtitles=false: %+v", tl)
	}
}
