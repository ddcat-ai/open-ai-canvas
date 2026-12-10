package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationExecutionRecoveryAndApproval(t *testing.T) {
	svc, db := newVideoReplicationTestService(t)
	project := model.VideoReplicationProject{ID: "recover", UserID: "owner", Status: model.VideoReplicationStatusAnalyzed, ParametersJSON: `{"auto":true}`, ExecutionJSON: "old", CreatedAt: time.Now().AddDate(-1, 0, 0)}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	recoverable, err := svc.repo.ActiveVideoReplicationProjects(time.Now().Add(-time.Hour), 10)
	if err != nil || len(recoverable) != 1 {
		t.Fatalf("old creation with new analysis not recovered: %v %v", recoverable, err)
	}
	until := time.Now().UTC().Add(time.Minute)
	ok, err := svc.repo.ClaimVideoReplicationAuto("owner", "recover", "worker1", until)
	if !ok || err != nil {
		t.Fatalf("claim: %v %v", ok, err)
	}
	if claimed, err := svc.repo.ClaimVideoReplicationAuto("owner", "recover", "worker2", until); claimed || err != nil {
		t.Fatalf("second claim: %v %v", claimed, err)
	}
	if pending, err := svc.repo.ActiveVideoReplicationProjects(time.Now().Add(-time.Hour), 10); err != nil || len(pending) != 0 {
		t.Fatalf("claimed project in recovery batch: %v %v", pending, err)
	}
	if err := svc.repo.ReleaseVideoReplicationAuto("owner", "recover", "worker1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpdateVideoReplicationProject("owner", "recover", map[string]any{"paused": true}); err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.repo.ApproveVideoReplicationExecution(&project, project.ParametersJSON, "approved"); !ok || err != nil {
		t.Fatalf("approval: %v %v", ok, err)
	}
	if ok, err := svc.repo.ApproveVideoReplicationExecution(&project, project.ParametersJSON, "stale"); ok || err != nil {
		t.Fatalf("stale approval replaced active plan: %v %v", ok, err)
	}
}

func TestVideoReplicationMentionInputOrder(t *testing.T) {
	assets := []model.VideoReplicationAsset{{ID: "s", Category: model.VideoReplicationAssetReferenceVideo, IsPrimary: true}, {ID: "a", Category: model.VideoReplicationAssetVoiceAudio, ResourceID: "voice"}}
	refs := []map[string]string{{"assetId": "other"}, {"assetId": "p"}}
	mentions := []VideoReplicationMention{{AssetID: "p"}, {AssetID: "a"}, {AssetID: "s"}}
	bindings, err := videoReplicationInputBindings(mentions, assets, refs, []string{"voice"}, true, false)
	if err != nil || bindings["p"] != "@图片2" || bindings["s"] != "@视频1" || bindings["a"] != "@音频1" {
		t.Fatalf("bindings=%v err=%v", bindings, err)
	}
	if _, err := videoReplicationInputBindings(mentions, assets, refs, nil, true, false); err == nil {
		t.Fatal("missing mentioned voice accepted")
	}
}
