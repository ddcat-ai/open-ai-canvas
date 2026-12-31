package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/migrationguard"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"gorm.io/gorm"
)

func TestFamilyPlanNeedsLogicalBinding(t *testing.T) {
	cases := []struct {
		name string
		plan familyPlan
		want bool
	}{
		{name: "creating logical model", plan: familyPlan{creatingLogical: true}, want: true},
		{name: "canonical exists but logical model is unbound", plan: familyPlan{channelModel: model.ChannelModel{ID: "MODEL_1"}}, want: true},
		{name: "logical model points at another channel model", plan: familyPlan{channelModel: model.ChannelModel{ID: "MODEL_1"}, logicalModel: model.LogicalModel{SourceChannelModelID: "MODEL_OLD"}}, want: true},
		{name: "logical model already bound", plan: familyPlan{channelModel: model.ChannelModel{ID: "MODEL_1"}, logicalModel: model.LogicalModel{SourceChannelModelID: "MODEL_1"}}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.plan.needsLogicalBinding(); got != tc.want {
				t.Fatalf("needsLogicalBinding() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPlanAlreadyNormalizedRequiresLogicalBinding(t *testing.T) {
	bound := familyPlan{
		alreadySynced: true,
		channelModel:  model.ChannelModel{ID: "MODEL_1"},
		logicalModel:  model.LogicalModel{SourceChannelModelID: "MODEL_1"},
	}
	if !planAlreadyNormalized(bound) {
		t.Fatal("bound family plan should be skipped")
	}
	unbound := bound
	unbound.logicalModel.SourceChannelModelID = ""
	if planAlreadyNormalized(unbound) {
		t.Fatal("canonical family plan with unbound logical model must not be skipped")
	}
	legacy := bound
	legacy.legacyChannelModelIDs = []string{"MODEL_OLD"}
	if planAlreadyNormalized(legacy) {
		t.Fatal("family plan with legacy SKUs must not be skipped")
	}
}

func TestDecodeLegacyModelIDsRejectsInvalidJSON(t *testing.T) {
	if _, err := migrationguard.DecodeLegacyModelIDs(`{"broken":`); err == nil {
		t.Fatal("invalid legacy model IDs JSON must return an error")
	}
	if ids, err := migrationguard.DecodeLegacyModelIDs(""); err != nil || len(ids) != 0 {
		t.Fatalf("empty raw value: ids=%v err=%v", ids, err)
	}
	if ids, err := migrationguard.DecodeLegacyModelIDs(`["old-a","old-b"]`); err != nil || len(ids) != 2 || ids[0] != "old-a" {
		t.Fatalf("valid raw value: ids=%v err=%v", ids, err)
	}
}

func TestDecodeRetiredModelKeysRejectsInvalidJSON(t *testing.T) {
	if _, err := decodeRetiredModelKeys(`["old-model"`); err == nil {
		t.Fatal("invalid retired model list JSON must return an error")
	}
	if keys, err := decodeRetiredModelKeys(""); err != nil || len(keys) != 0 {
		t.Fatalf("empty raw value: keys=%v err=%v", keys, err)
	}
	keys, err := decodeRetiredModelKeys(`["models/old-model"]`)
	if err != nil || keys["old-model"] != "models/old-model" {
		t.Fatalf("valid raw value: keys=%v err=%v", keys, err)
	}
}

func priceTierMigrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "price-tiers.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// seedPriceTierFamily 构造一个“系统模型已存在但前台模型尚未绑定”的最小家族，
// 对应 go-ops-01-004 描述的半迁移状态。
func seedPriceTierFamily(t *testing.T, db *gorm.DB) (*model.User, familyPlan) {
	t.Helper()
	actor := &model.User{ID: "admin", Email: "admin@example.com", Role: model.UserRoleAdmin}
	if err := db.Create(actor).Error; err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{ID: "CHANNEL_1", Scope: model.ChannelScopeSystem, Enabled: true, Name: "test-channel"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceVolcengineArkVideo), "seedance-2-0"))
	if err != nil {
		t.Fatal(err)
	}
	channelModel := model.ChannelModel{
		ID: "MODEL_1", ChannelID: channel.ID, ModelKey: "seedance-2-0", ProviderModelKey: "seedance-2-0",
		DisplayName: "Seedance 2.0", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo,
		Enabled: true, PriceConfigured: true, BillingMode: "per_second", UnitPriceMicrocredits: 100,
		PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: string(config),
	}
	if err := db.Create(&channelModel).Error; err != nil {
		t.Fatal(err)
	}
	tier := model.ChannelModelPriceTier{
		ID: "PTIER_1", ChannelModelID: channelModel.ID, SelectorKey: `{"vquality":"720p"}`, SelectorJSON: `{"vquality":"720p"}`,
		Resolution: "720p", ProviderModelKey: "seedance-2-0", BillingMode: "per_second",
		UnitPriceMicrocredits: 100, PriceConfigured: true, Enabled: true, PriceVersion: 1,
	}
	if err := db.Create(&tier).Error; err != nil {
		t.Fatal(err)
	}
	channelModel.PriceTiers = []model.ChannelModelPriceTier{tier}
	logical := model.LogicalModel{
		ID: "LMODEL_1", Code: "seedance-2-0", Name: "Seedance 2.0", Capability: "video",
		Enabled: true, SortOrder: 1,
	}
	if err := db.Create(&logical).Error; err != nil {
		t.Fatal(err)
	}
	plan := familyPlan{
		logicalModel: logical, channelModel: channelModel, priceTiers: channelModel.PriceTiers,
		alreadySynced: true,
	}
	return actor, plan
}

func TestApplyPlansBindsLogicalModelAndRollsBackOnLegacyFailure(t *testing.T) {
	db := priceTierMigrationTestDB(t)
	actor, plan := seedPriceTierFamily(t, db)
	legacy := model.ChannelModel{
		ID: "MODEL_LEGACY", ChannelID: "CHANNEL_1", ModelKey: "seedance-2-0-720p", ProviderModelKey: "seedance-2-0",
		DisplayName: "Seedance 2.0 720p", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo,
		Enabled: true, PriceConfigured: true,
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	plan.legacyChannelModelIDs = []string{legacy.ID}
	if err := db.Create(&model.Task{
		ID: "task_active", UserID: actor.ID, Status: model.TaskStatusQueued, ChannelModelID: legacy.ID, LogicalModelID: plan.logicalModel.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := applyPlans(db, t.TempDir(), actor, []familyPlan{plan}); err == nil {
		t.Fatal("active task must block legacy SKU cleanup")
	}

	var bound model.LogicalModel
	if err := db.First(&bound, "id = ?", plan.logicalModel.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bound.SourceChannelModelID != "" {
		t.Fatalf("logical model binding was not rolled back: %q", bound.SourceChannelModelID)
	}
	var legacyCount int64
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", legacy.ID).Count(&legacyCount).Error; err != nil {
		t.Fatal(err)
	}
	if legacyCount != 1 {
		t.Fatalf("legacy channel model count = %d, want 1", legacyCount)
	}
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("target_id = ?", plan.logicalModel.ID).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("logical model save audit leaked after rollback: %d", auditCount)
	}

	// 去掉阻塞任务后重跑同一份 plan，应能完成绑定并清理旧 SKU。
	if err := db.Delete(&model.Task{}, "id = ?", "task_active").Error; err != nil {
		t.Fatal(err)
	}
	if err := applyPlans(db, t.TempDir(), actor, []familyPlan{plan}); err != nil {
		t.Fatalf("rerun after clearing active task: %v", err)
	}
	if err := db.First(&bound, "id = ?", plan.logicalModel.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bound.SourceChannelModelID != plan.channelModel.ID {
		t.Fatalf("logical model source = %q, want %q", bound.SourceChannelModelID, plan.channelModel.ID)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", legacy.ID).Count(&legacyCount).Error; err != nil {
		t.Fatal(err)
	}
	if legacyCount != 0 {
		t.Fatalf("legacy channel model still active after rerun: %d", legacyCount)
	}
}
