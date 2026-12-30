package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestModelCategoryOrderIsIndependentOfLegacyDisplayNames(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	admin := &model.User{ID: "test-admin", Role: model.UserRoleAdmin}
	legacy := model.SystemSetting{Key: "model_group_order_v1", ValueJSON: `{"order":["旧模型名"]}`}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if order, err := service.publicModelGroupOrder(); err != nil || len(order) != 0 {
		t.Fatalf("legacy model names became categories: order=%v err=%v", order, err)
	}
	if _, err := service.SaveModelGroupOrder(admin, ModelGroupOrderRequest{Order: []string{strings.Repeat("字", 81)}}); err == nil {
		t.Fatal("accepted oversized category in directory order")
	}
	if _, err := service.SaveModelGroupOrder(admin, ModelGroupOrderRequest{Order: []string{"视频"}}); err != nil {
		t.Fatal(err)
	}
	if row, err := service.repo.SystemSettingOptional(legacy.Key); err != nil || row == nil || row.ValueJSON != legacy.ValueJSON {
		t.Fatalf("category save changed legacy order: row=%v err=%v", row, err)
	}
}

func TestModelGroupOrderCorruptedSettingIsReported(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	admin := &model.User{ID: "test-admin", Role: model.UserRoleAdmin}
	if err := db.Create(&model.SystemSetting{Key: ModelGroupOrderKey, ValueJSON: "{bad"}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := s.ModelGroupOrder(admin); err == nil {
		t.Fatal("admin read must report corrupted setting")
	}
	order, err := s.publicModelGroupOrder()
	if err != nil || len(order) != 0 {
		t.Fatalf("public read should degrade to empty order, got order=%v err=%v", order, err)
	}
	if _, err := s.SaveModelGroupOrder(admin, ModelGroupOrderRequest{Order: []string{"目录A"}}); err == nil {
		t.Fatal("save must not overwrite corrupted setting")
	}
	row, err := s.repo.SystemSettingOptional(ModelGroupOrderKey)
	if err != nil || row == nil || row.ValueJSON != "{bad" {
		t.Fatalf("corrupted setting was overwritten: %#v err=%v", row, err)
	}
}

func TestModelGroupOrderRoundTrip(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	admin := &model.User{ID: "test-admin", Role: model.UserRoleAdmin}
	saved, err := s.SaveModelGroupOrder(admin, ModelGroupOrderRequest{Order: []string{" 目录A ", "目录A", "目录B"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0] != "目录A" || saved[1] != "目录B" {
		t.Fatalf("saved order = %v", saved)
	}
	order, err := s.ModelGroupOrder(admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "目录A" || order[1] != "目录B" {
		t.Fatalf("read order = %v", order)
	}
	var audits int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ?", "model_group_order.update").Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audit events = %d, want 1", audits)
	}
}
