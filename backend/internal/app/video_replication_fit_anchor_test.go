package app

import (
	"fmt"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationModelFitReservesAnchorBeforeAnalysis(t *testing.T) {
	params := VideoReplicationParameters{ReferenceMode: "reference", MaxReferenceImages: 9, MaxReferenceTotal: 9, MaxReferenceVideos: 1, MaxReferenceAudios: 3, GenerateAudio: true, AudioMode: "replace"}
	assets := []model.VideoReplicationAsset{{ID: "main", ResourceID: "main", Category: model.VideoReplicationAssetProductImage, IsPrimary: true}, {ID: "pack", ResourceID: "pack", Category: model.VideoReplicationAssetPackagingImage}}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("detail-%d", i)
		assets = append(assets, model.VideoReplicationAsset{ID: id, ResourceID: id, Category: model.VideoReplicationAssetProductDetailImage})
	}
	if refs, err := videoReplicationPreparedReferences("product", params, assets, nil); err != nil || len(refs) != 7 {
		t.Fatalf("ordinary nine-input plan: %d %v", len(refs), err)
	}
	params.ReplaceMode = "precise-product"
	params.Regions = []VideoReplicationRegion{{X: 0.1, Y: 0.1, W: 0.5, H: 0.5}}
	if _, err := videoReplicationPreparedReferences("product", params, assets, nil); err == nil {
		t.Fatal("anchor capacity must be checked before analysis or quote")
	}
	if params.MaxReferenceImages != 9 {
		t.Fatal("preview changed persisted model capability")
	}
}
