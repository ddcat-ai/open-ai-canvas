package app

import (
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestProtocolUpstreamCatalog(t *testing.T) {
	svc, _ := requestProtocolTestService(t)
	workbench, err := svc.AdminRequestProtocols(&model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	plugins := map[string]string{}
	for _, plugin := range svc.Plugins() {
		plugins[plugin.Manifest.ID] = plugin.Manifest.UpstreamKind
	}
	providers := map[string]string{}
	for _, provider := range svc.PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), "", true) {
		providers[provider.ID] = provider.UpstreamKind
	}
	rows := map[string]string{}
	for _, row := range workbench {
		rows[row.ProviderID] = row.UpstreamKind
	}
	for _, example := range []struct{ pluginID, providerID, want string }{
		{"volcengine-ark-seedream", "volcengine-ark-image", upstreamOfficial},
		{"kling-v4-official", "kling-v4-official", upstreamOfficial},
		{"kimi-chat", "kimi-chat", upstreamOfficial},
		{"async-audio", "async-audio", upstreamRelay},
		{"pika-via-fal", "pika-via-fal", upstreamRelay},
		{"dashscope-minimax-video", "dashscope-minimax-video", upstreamRelay},
	} {
		if plugins[example.pluginID] != example.want || providers[example.providerID] != example.want || rows[example.providerID] != example.want {
			t.Errorf("%s: plugin=%q catalog=%q workbench=%q, want %q", example.pluginID, plugins[example.pluginID], providers[example.providerID], rows[example.providerID], example.want)
		}
	}
	if kind, exists := plugins[PaymentPluginWeChatNative]; !exists || kind != "" {
		t.Errorf("payment plugin upstream = %q (exists=%t)", kind, exists)
	}
	for _, pair := range [][2]string{{"new-official-sounding-plugin", PluginOriginOfficial}, {"openai-images", PluginOriginUploaded}, {"openai-images", ""}} {
		if got := protocolUpstreamKind(pair[0], pair[1]); got != upstreamRelay {
			t.Errorf("uncurated plugin %q from %q: got %q", pair[0], pair[1], got)
		}
	}
}
