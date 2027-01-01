package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// syncPromotionHistory mirrors fixtures that write promotion_bindings directly:
// each binding gets one open history interval starting at its created_at, the
// same row BindPromotionCustomer writes in production.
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
		if err := db.Create(&model.PromotionBindingHistory{ID: newRepositoryID(), UserID: b.UserID, PartnerID: b.PartnerID, StartsAt: b.CreatedAt, Operator: b.ActorID, Reason: "test:fixture", CreatedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
}
