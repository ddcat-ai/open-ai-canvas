package app

import (
	"encoding/json"
	"net/http"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type videoInputTestAdapter struct {
	protocol.Adapter
	metadata protocol.Metadata
}

func (a videoInputTestAdapter) Metadata() protocol.Metadata { return a.metadata }

func videoInputTestService(t *testing.T, id string, cap protocol.MediaInputCapability) (*Service, providerConfig) {
	t.Helper()
	registry := loadOfficialFallbackRegistry()
	base, ok := registry.Resolve("km-kemei-qwen-omni")
	if !ok {
		t.Fatal("Qwen fixture missing")
	}
	metadata := base.Metadata()
	metadata.ID = id
	metadata.InputMedia = map[string]protocol.MediaInputCapability{"video": cap}
	isolated, err := protocol.NewRegistry(videoInputTestAdapter{Adapter: base, metadata: metadata})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{pluginRuntime: &pluginRuntime{registry: isolated}}
	cfg := providerConfig{InterfaceType: id, Model: "test-video", CapabilityConfig: DefaultModelCapabilityConfigForModel(id, "test-video")}
	cfg.CapabilityConfig.Text.References.MaxVideos = 1
	return svc, cfg
}

func TestNativeVideoCapabilityAdmissionUsesDeclarationNotName(t *testing.T) {
	cap := protocol.MediaInputCapability{Transports: []string{"url", "data-uri"}, IncludesAudio: true, MaxEncodedBytes: 9_999_999}
	svc, cfg := videoInputTestService(t, "new-provider-without-code-change", cap)
	if _, err := svc.nativeVideoInputCapability(cfg, true); err != nil {
		t.Fatal(err)
	}
	cfg.CapabilityConfig.Text.References.MaxVideos = 0
	if _, err := svc.nativeVideoInputCapability(cfg, true); err == nil {
		t.Fatal("model video capability bypassed")
	}
	cfg.CapabilityConfig.Text.References.MaxVideos = 1
	svc, cfg = videoInputTestService(t, "chat-completion", protocol.MediaInputCapability{})
	if _, err := svc.nativeVideoInputCapability(cfg, true); err == nil {
		t.Fatal("known protocol name bypassed missing declaration")
	}
	svc, cfg = videoInputTestService(t, "no-audio-provider", protocol.MediaInputCapability{Transports: []string{"url"}})
	if _, err := svc.nativeVideoInputCapability(cfg, true); err == nil {
		t.Fatal("missing audio preservation accepted")
	}
	if _, err := svc.nativeVideoInputCapability(cfg, false); err != nil {
		t.Fatal(err)
	}
}

func TestNativeVideoLegacySettingArchivedAndReadOnly(t *testing.T) {
	svc, _, db := videoReplicationAcceptanceProject(t, VideoReplicationParameters{}, 1)
	raw := `{"protocols":["unknown-disabled-protocol"]}`
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: nativeVideoProtocolsSettingKey, ValueJSON: raw}); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "admin", Role: "admin", Status: "active"}
	result, err := svc.AdminNativeVideoProtocols(actor)
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != "capabilities" || !result.LegacySettingPresent || len(result.Protocols) < 6 {
		t.Fatalf("capability list incorrect: %+v", result)
	}
	found := false
	for _, p := range result.Protocols {
		if p.ID == "km-kemei-qwen-omni" {
			found = true
			if !p.Video.IncludesAudio || len(p.Video.Transports) != 2 {
				t.Fatalf("incorrect Qwen capability: %+v", p)
			}
		}
	}
	if !found {
		t.Fatal("legacy whitelist hid installed Qwen provider")
	}
	for _, call := range []func() (NativeVideoProtocolSetting, error){func() (NativeVideoProtocolSetting, error) {
		return svc.UpdateNativeVideoProtocols(actor, NativeVideoProtocolsRequest{Protocols: []string{"qwen"}})
	}, func() (NativeVideoProtocolSetting, error) { return svc.ResetNativeVideoProtocols(actor) }} {
		_, err := call()
		appErr, ok := err.(*AppError)
		if !ok || appErr.Status != http.StatusGone {
			t.Fatalf("old write must return410: %v", err)
		}
	}
	stored, err := svc.repo.SystemSetting(nativeVideoProtocolsSettingKey)
	if err != nil || stored.ValueJSON != raw {
		t.Fatal("legacy configuration was changed")
	}
	if _, err := svc.AdminNativeVideoProtocols(&model.User{Role: "user"}); err == nil {
		t.Fatal("ordinary user read admin capabilities")
	}
	var count int64
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", nativeVideoProtocolsSettingKey).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("legacy setting not archived")
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal(err)
	}
}

func TestNativeVideoInlineBudgetCountsBase64AndModelLimits(t *testing.T) {
	cap := protocol.MediaInputCapability{Transports: []string{"data-uri"}, IncludesAudio: true, MaxEncodedBytes: 9_999_999, MaxCount: 2}
	svc, cfg := videoInputTestService(t, "budget-fixture", cap)
	_, transport, budget, err := svc.videoReplicationInputBudget(ecommerceProviderConfig{TextProvider: &cfg}, 1)
	if err != nil || transport != "data-uri" || budget <= 0 {
		t.Fatalf("budget %d: %v", budget, err)
	}
	encoded := int64(len(videoDataURIPrefix)) + 4*((budget+2)/3)
	if encoded > cap.MaxEncodedBytes {
		t.Fatalf("Base64 exceeds limit: %d", encoded)
	}
	cfg.CapabilityConfig.Text.References.MaxVideoBytes = 1024
	_, _, budget, err = svc.videoReplicationInputBudget(ecommerceProviderConfig{TextProvider: &cfg}, 1)
	if err != nil || budget != 1024 {
		t.Fatalf("model limit ignored: %d %v", budget, err)
	}
	if _, _, _, err = svc.videoReplicationInputBudget(ecommerceProviderConfig{TextProvider: &cfg}, 2); err == nil {
		t.Fatal("model count bypassed")
	}
	cfg.mediaTransport.Video = "url"
	if _, _, _, err = svc.videoReplicationInputBudget(ecommerceProviderConfig{TextProvider: &cfg}, 1); err == nil {
		t.Fatal("unsupported explicit transport accepted")
	}
}
