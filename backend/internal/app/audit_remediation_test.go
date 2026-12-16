package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestAuditVideoReplicationAssetMutationInvalidatesPlanAndRejectsDuplicateReorder(t *testing.T) {
	params := VideoReplicationParameters{
		ReplaceMode:        "product",
		ChannelID:          "system",
		Model:              "video",
		ReferenceMode:      "reference",
		MaxReferenceImages: 4,
		ShotSeconds:        []int{10},
	}
	svc, project, db := videoReplicationAcceptanceProject(t, params, 1)
	if _, err := svc.ConfirmVideoReplicationPlan(project.UserID, project.ID, VideoReplicationPlanInput{
		Strategy:  VideoReplicationStrategySegmented,
		AudioMode: videoReplicationAudioMute,
	}); err != nil {
		t.Fatalf("ConfirmVideoReplicationPlan failed: %v", err)
	}
	confirmed, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || confirmed.PlanConfirmedAt == nil {
		t.Fatalf("plan not confirmed: err=%v confirmed=%v", err, confirmed)
	}

	// Add second product image directly so reorder has 2 assets.
	assetsBefore, err := svc.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var prodID string
	for _, a := range assetsBefore {
		if a.Category == model.VideoReplicationAssetProductImage {
			prodID = a.ID
			break
		}
	}
	second := model.VideoReplicationAsset{
		ID:         newID(),
		ProjectID:  project.ID,
		UserID:     project.UserID,
		Category:   model.VideoReplicationAssetProductImage,
		ResourceID: "res-product-2",
		SortOrder:  2,
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}

	// Duplicate IDs in reorder must be rejected.
	if _, err := svc.ReorderVideoReplicationAssets(project.UserID, project.ID, VideoReplicationReorderInput{
		Category: model.VideoReplicationAssetProductImage,
		IDs:      []string{prodID, prodID},
	}); err == nil {
		t.Fatal("duplicate asset IDs in reorder unexpectedly succeeded")
	}

	// Valid reorder must invalidate PlanConfirmedAt.
	if _, err := svc.ReorderVideoReplicationAssets(project.UserID, project.ID, VideoReplicationReorderInput{
		Category:  model.VideoReplicationAssetProductImage,
		IDs:       []string{second.ID, prodID},
		PrimaryID: second.ID,
	}); err != nil {
		t.Fatalf("valid reorder failed: %v", err)
	}
	afterReorder, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterReorder.PlanConfirmedAt != nil {
		t.Fatalf("PlanConfirmedAt remained %v after asset reorder, want nil", afterReorder.PlanConfirmedAt)
	}
}
