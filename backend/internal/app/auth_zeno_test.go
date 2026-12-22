package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
)

func TestZenoGroupForChannel(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		format  string
		want    string
	}{
		{"Zeno GPT", "https://api.zeno8ai.com/v1", "openai", "GPT"},
		{"Zeno Claude（特惠通道）", "https://api.zeno8ai.com", "claude", "claude-kiro"},
		{"Zeno Claude（满血通道）", "https://api.zeno8ai.com", "claude", "Claude"},
		{"Zeno Gemini", "https://api.zeno8ai.com/v1beta", "gemini", "Gemini"},
		{"Zeno Grok", "https://api.zeno8ai.com/v1", "openai", "Grok"},
		{"Zeno Image 生图", "https://api.zeno8ai.com/v1", "openai", "Image"},
		{"Zeno Video 视频", "https://api.zeno8ai.com/v1", "openai", "Video"},
		{"Other Provider", "https://api.openai.com/v1", "openai", ""},
	}
	for _, tc := range cases {
		ch := &model.ModelChannel{Name: tc.name, BaseURL: tc.baseURL, APIFormat: tc.format, Enabled: true}
		if got := zenoGroupForChannel(ch); got != tc.want {
			t.Fatalf("zenoGroupForChannel(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestZenoBindingEncryptsKeysAndSwapsProviderKeyAndBypassesBilling(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	if err := db.AutoMigrate(&model.UserZenoBinding{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "zeno-u1", Username: "zenouser", DisplayName: "Zeno User", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "normal-u2", Username: "normaluser", DisplayName: "Normal User", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{
		ID:        "CHANNEL_ZENO_IMG",
		Scope:     model.ChannelScopeSystem,
		Name:      "Zeno Image 生图",
		BaseURL:   "https://api.zeno8ai.com/v1",
		APIFormat: "openai",
		APIKey:    "sk-platform-shared-key",
		Enabled:   true,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	cm := model.ChannelModel{
		ID:                    "CMODEL_ZENO_IMG",
		ChannelID:             channel.ID,
		ModelKey:              "gpt-image-2",
		ProviderModelKey:      "gpt-image-2",
		DisplayName:           "GPT Image 2",
		Capability:            "image",
		Protocol:              model.ChannelInterfaceOpenAIImage,
		BillingMode:           "fixed_request",
		UnitPriceMicrocredits: 100_000,
		PriceConfigured:       true,
		Enabled:               true,
	}
	if err := svc.repo.SaveChannelModel(&cm); err != nil {
		t.Fatal(err)
	}

	userImageKey := "sk-user-personal-zeno-image-key-1234567890"
	err := svc.saveUserZenoBinding("zeno-u1", auth.ZenoOAuthUser{
		ID:       42,
		Email:    "u1@example.com",
		Username: "zenouser",
		Balance:  12.5,
		Status:   "active",
	}, map[string]string{
		"GPT":   "sk-user-gpt-key",
		"Image": userImageKey,
	})
	if err != nil {
		t.Fatalf("saveUserZenoBinding() error = %v", err)
	}

	// Verify encrypted at rest
	stored, err := svc.repo.UserZenoBinding("zeno-u1")
	if err != nil {
		t.Fatalf("UserZenoBinding() error = %v", err)
	}
	if strings.Contains(stored.EncryptedKeysJSON, userImageKey) {
		t.Fatal("EncryptedKeysJSON must not contain plaintext Zeno API key")
	}

	// Verify provider config key substitution for Zeno user vs normal user
	resolvedZeno, err := svc.resolveProviderConfigForUser("zeno-u1", providerConfig{ChannelID: channel.ID, Model: cm.ModelKey}, nil)
	if err != nil {
		t.Fatalf("resolveProviderConfigForUser(zeno-u1) error = %v", err)
	}
	if resolvedZeno.APIKey != userImageKey {
		t.Fatalf("zeno user APIKey = %q, want %q", resolvedZeno.APIKey, userImageKey)
	}

	resolvedNormal, err := svc.resolveProviderConfigForUser("normal-u2", providerConfig{ChannelID: channel.ID, Model: cm.ModelKey}, nil)
	if err != nil {
		t.Fatalf("resolveProviderConfigForUser(normal-u2) error = %v", err)
	}
	if resolvedNormal.APIKey != channel.APIKey {
		t.Fatalf("normal user APIKey = %q, want %q", resolvedNormal.APIKey, channel.APIKey)
	}

	// Verify 0-deduction bypass for Zeno user on Zeno channel
	input := map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": cm.ModelKey},
	}
	zenoOrder, err := svc.taskBillingOrder("zeno-u1", &model.Task{ID: "t1", UserID: "zeno-u1", Type: "canvas_image"}, input)
	if err != nil {
		t.Fatalf("taskBillingOrder(zeno-u1) error = %v", err)
	}
	if zenoOrder != nil {
		t.Fatalf("expected nil billing order for zeno user, got %+v", zenoOrder)
	}

	normalOrder, err := svc.taskBillingOrder("normal-u2", &model.Task{ID: "t2", UserID: "normal-u2", Type: "canvas_image"}, input)
	if err != nil {
		t.Fatalf("taskBillingOrder(normal-u2) error = %v", err)
	}
	if normalOrder == nil || normalOrder.AmountMicrocredits != 100_000 {
		t.Fatalf("expected 100000 microcredits order for normal user, got %+v", normalOrder)
	}
}
