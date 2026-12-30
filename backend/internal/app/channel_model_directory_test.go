package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestChannelModelDirectoryDefaultsAndCustomNames(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	channel := model.ModelChannel{ID: "directory-defaults", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Test", BaseURL: "https://example.invalid/v1", APIKey: "synthetic", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	enabled := true
	request := ChannelModelRequest{
		ModelKey: "product", ProviderModelKey: "upstream", Capability: "text", Protocol: string(model.ChannelInterfaceChatCompletion),
		CapabilityConfig: DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "upstream"),
		PriceTiers:       []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true, Enabled: &enabled}},
		Enabled:          &enabled,
	}
	saved, err := svc.SaveAdminChannelModel(admin, channel.ID, "", request)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Category != "未分类" || saved.DisplayName != "未分类" || saved.ChannelLabel != "渠道1" {
		t.Fatalf("default directory = %q, %q, %q", saved.Category, saved.DisplayName, saved.ChannelLabel)
	}
	saved.Category = ""
	public, err := svc.sanitizeChannelModel(saved)
	if err != nil || public.Category != "未分类" || public.ChannelLabel != "渠道1" {
		t.Fatalf("default directory = %q, %q, %v", public.Category, public.ChannelLabel, err)
	}
	request.ExpectedUpdatedAt, request.ExpectedPriceVersion = saved.UpdatedAt, saved.PriceVersion
	request.Category = strings.Repeat("字", 81)
	if _, err := svc.SaveAdminChannelModel(admin, channel.ID, saved.ID, request); err == nil {
		t.Fatal("accepted oversized category")
	}
	request.Category = strings.Repeat("字", 80)
	request.DisplayName = strings.Repeat("字", 161)
	if _, err := svc.SaveAdminChannelModel(admin, channel.ID, saved.ID, request); err == nil {
		t.Fatal("accepted oversized model name")
	}
	request.DisplayName, request.ChannelLabel = "product", "自定义渠道"
	saved, err = svc.SaveAdminChannelModel(admin, channel.ID, saved.ID, request)
	if err != nil || saved.Category != request.Category || saved.DisplayName != "product" || saved.ChannelLabel != "自定义渠道" {
		t.Fatalf("custom names = %#v, %v", saved, err)
	}
	request.DisplayName = "未分类"
	request.ProviderModelKey = strings.Repeat("a", 100)
	request.ChannelLabel = request.ProviderModelKey
	request.ExpectedUpdatedAt, request.ExpectedPriceVersion = saved.UpdatedAt, saved.PriceVersion
	if _, err := svc.SaveAdminChannelModel(admin, channel.ID, saved.ID, request); err == nil {
		t.Fatal("accepted oversized explicit label matching the upstream ID")
	}
	request.ChannelLabel = "  "
	saved, err = svc.SaveAdminChannelModel(admin, channel.ID, saved.ID, request)
	if err != nil || saved.ChannelLabel != "渠道1" {
		t.Fatalf("regenerate label: %v", err)
	}
	stored, err := svc.repo.ChannelModelByID(channel.ID, saved.ID)
	if err != nil || stored.ChannelLabel != "渠道1" {
		t.Fatalf("expected persisted generated label: %v", err)
	}
	if err := db.Model(stored).Update("channel_label", "").Error; err != nil {
		t.Fatal(err)
	}
	catalog, err := svc.ModelCatalog(testGroupAccess(svc), nil)
	if err != nil || len(catalog.Channels) != 1 || len(catalog.Channels[0].Models) != 1 || catalog.Channels[0].Models[0].ChannelLabel != channel.Name {
		t.Fatalf("catalog did not use the channel name: %v", err)
	}
}

func TestChannelModelDirectoryRejectsDuplicateEffectiveNames(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	for _, id := range []string{"first", "second"} {
		if err := db.Create(&model.ModelChannel{ID: id, Name: "标准", Scope: model.ChannelScopeSystem, Enabled: true}).Error; err != nil {
			t.Fatal(err)
		}
	}
	request := ChannelModelRequest{
		ModelKey: "key-a", Category: " GPT ", DisplayName: " GPT Test ", ChannelLabel: "  ",
		Capability: "text", Protocol: string(model.ChannelInterfaceChatCompletion), Enabled: batchBool(false),
		CapabilityConfig: DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "key-a"),
	}
	first, err := svc.SaveAdminChannelModel(admin, "first", "", request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminChannelModel(admin, "first", "", request); err == nil || !strings.Contains(err.Error(), "该渠道已存在模型") {
		t.Fatalf("same-channel key conflict: %v", err)
	}
	request.ModelKey, request.ProviderModelKey = "key-b", "upstream-b"
	request.ChannelLabel = " 渠道1 "
	if _, err := svc.SaveAdminChannelModel(admin, "second", "", request); err == nil || !strings.Contains(err.Error(), "修改渠道名") {
		t.Fatalf("duplicate generated label: %v", err)
	}
	request.ChannelLabel = request.ProviderModelKey
	second, err := svc.SaveAdminChannelModel(admin, "second", "", request)
	if err != nil || second.ChannelLabel != request.ProviderModelKey {
		t.Fatalf("explicit upstream-like label not retained: %v", err)
	}
	request.ExpectedUpdatedAt, request.ExpectedPriceVersion = second.UpdatedAt, second.PriceVersion
	request.ChannelLabel = "渠道1"
	if _, err := svc.SaveAdminChannelModel(admin, "second", second.ID, request); err == nil || !strings.Contains(err.Error(), "修改渠道名") {
		t.Fatalf("manual rename introduced a duplicate: %v", err)
	}
	request.ChannelLabel = ""
	second, err = svc.SaveAdminChannelModel(admin, "second", second.ID, request)
	if err != nil || second.ChannelLabel != "渠道2" {
		t.Fatalf("cross-channel allocation: %v", err)
	}
	request.Category = "gpt"
	request.ExpectedUpdatedAt, request.ExpectedPriceVersion = second.UpdatedAt, second.PriceVersion
	second, err = svc.SaveAdminChannelModel(admin, "second", second.ID, request)
	if err != nil || second.ChannelLabel != "渠道1" {
		t.Fatalf("different category did not restart numbering: %v", err)
	}
	if err := db.Delete(first).Error; err != nil {
		t.Fatal(err)
	}
	request.Category = "GPT"
	request.ExpectedUpdatedAt, request.ExpectedPriceVersion = second.UpdatedAt, second.PriceVersion
	if saved, err := svc.SaveAdminChannelModel(admin, "second", second.ID, request); err != nil || saved.ChannelLabel != "渠道1" {
		t.Fatalf("deleted model blocked reusing its directory entry: %v", err)
	}
}
