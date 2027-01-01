package app

import (
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// syncPromotionHistory re-times the open history interval after a fixture
// changes promotion_bindings.created_at directly, matching what a fresh
// BindPromotionCustomer would have written.
func syncPromotionHistory(t *testing.T, db *gorm.DB) {
	t.Helper()
	var bindings []model.PromotionBinding
	if err := db.Find(&bindings).Error; err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if err := db.Where("user_id = ?", b.UserID).Delete(&model.PromotionBindingHistory{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.PromotionBindingHistory{ID: kernel.NewID(), UserID: b.UserID, PartnerID: b.PartnerID, StartsAt: b.CreatedAt, Operator: b.ActorID, Reason: "test:fixture", CreatedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
}
