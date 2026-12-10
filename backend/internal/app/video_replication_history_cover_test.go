package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationHistoryCoverPrefersProductImage(t *testing.T) {
	svc, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.VideoReplicationProject{}, &model.VideoReplicationAsset{}, &model.VideoReplicationOutput{}); err != nil {
		t.Fatal(err)
	}
	assets := []model.VideoReplicationAsset{
		{ID: "a1", ProjectID: "p1", UserID: "owner", Category: "viral_reference_image", ResourceID: "ref", MimeType: "image/png", IsPrimary: true},
		{ID: "a2", ProjectID: "p1", UserID: "owner", Category: "product_image", ResourceID: "product-2", MimeType: "image/png", SortOrder: 1},
		{ID: "a3", ProjectID: "p1", UserID: "owner", Category: "product_image", ResourceID: "product-1", MimeType: "image/jpeg", IsPrimary: true},
		{ID: "a4", ProjectID: "p1", UserID: "owner", Category: "voice_audio", ResourceID: "voice", MimeType: "audio/mpeg"},
		{ID: "a5", ProjectID: "p1", UserID: "other", Category: "product_image", ResourceID: "foreign", MimeType: "image/png", IsPrimary: true},
	}
	if err := db.Create(&assets).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.repo.VideoReplicationCoverAssets("owner", []string{"p1"})
	if err != nil || len(got) != 3 || got[0].ResourceID != "product-1" {
		t.Fatalf("cover assets = %+v, err = %v", got, err)
	}
	outputs := []model.VideoReplicationOutput{
		{ID: "o1", ProjectID: "p2", UserID: "owner", IdempotencyKey: "k1", Status: "succeeded", ResourceID: "video-ok"},
		{ID: "o2", ProjectID: "p2", UserID: "owner", IdempotencyKey: "k2", Status: "failed", ResourceID: "video-bad"},
	}
	if err := db.Create(&outputs).Error; err != nil {
		t.Fatal(err)
	}
	videos, err := svc.repo.VideoReplicationCoverOutputs("owner", []string{"p2"})
	if err != nil || len(videos) != 1 || videos[0].ResourceID != "video-ok" {
		t.Fatalf("cover outputs = %+v, err = %v", videos, err)
	}
}
