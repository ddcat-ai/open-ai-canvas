package handler

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/app"
	"yingce/backend/internal/platform"
)

// TestWidgetProjectionSourceOfTruth 断言投影与 feature flag 一一同源：
// 每个 WidgetKey 的值恰好等于派生它的 flag 字段，含 false 的档位，
// 证明投影不是“全 true 兜底”。
func TestWidgetProjectionSourceOfTruth(t *testing.T) {
	features := platform.FeatureAvailability{
		CreditsEnabled:            true,
		TaskCenterEnabled:         false,
		InspirationSourcesVisible: true,
		WelcomeEnabled:            false,
	}
	widgets := app.ProjectWidgets(features)

	want := map[app.WidgetKey]bool{
		app.WidgetCreditsBalance: true,
		app.WidgetTasksEntry:     false,
		app.WidgetInspirations:   true,
		app.WidgetAnnouncements:  false,
	}
	for key, expected := range want {
		if got := widgets[key]; got != expected {
			t.Fatalf("widgets[%s] = %v, want %v", key, got, expected)
		}
	}
}

// TestWidgetProjectionDefaults 断言默认档投影：
// 四个钦定挂件取默认 flag 值；未钦定的 key（如 teams）不存在，证明投影不夹带。
func TestWidgetProjectionDefaults(t *testing.T) {
	widgets := app.ProjectWidgets(platform.DefaultFeatureAvailability())

	if got := widgets[app.WidgetCreditsBalance]; !got {
		t.Fatalf("widgets[%s] = %v, want true", app.WidgetCreditsBalance, got)
	}
	if got := widgets[app.WidgetTasksEntry]; !got {
		t.Fatalf("widgets[%s] = %v, want true", app.WidgetTasksEntry, got)
	}
	if got := widgets[app.WidgetAnnouncements]; !got {
		t.Fatalf("widgets[%s] = %v, want true", app.WidgetAnnouncements, got)
	}
	if _, exists := widgets["teams"]; exists {
		t.Fatalf("widgets should not contain unlisted key %q, got %+v", "teams", widgets)
	}
}

// TestWidgetProjectionJSONShape 断言 JSON 序列化形状：
// 前端消费的是这四个 kebab-case 键，这是跨端契约。
func TestWidgetProjectionJSONShape(t *testing.T) {
	widgets := app.ProjectWidgets(platform.DefaultFeatureAvailability())
	encoded, err := json.Marshal(widgets)
	if err != nil {
		t.Fatalf("marshal widget availability: %v", err)
	}

	var decoded map[string]bool
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal widget availability: %v", err)
	}
	wantKeys := []string{"announcements", "credits-balance", "inspirations", "tasks-entry"}
	if len(decoded) != len(wantKeys) {
		t.Fatalf("json has %d keys (%+v), want exactly %d keys %v", len(decoded), decoded, len(wantKeys), wantKeys)
	}
	for _, key := range wantKeys {
		if _, exists := decoded[key]; !exists {
			t.Fatalf("json missing key %q, got %+v", key, decoded)
		}
	}
}

// TestWidgetProjectionWithAgentLauncher 断言 Agent 启动器走同一个投影通道下发：
// 值就是传入的可用性，且不改写 flag 派生的键；前端消费的是五个 kebab-case 键。
func TestWidgetProjectionWithAgentLauncher(t *testing.T) {
	flagged := platform.FeatureAvailability{
		CreditsEnabled:            true,
		TaskCenterEnabled:         false,
		InspirationSourcesVisible: true,
		WelcomeEnabled:            false,
	}
	for _, available := range []bool{true, false} {
		widgets := app.WithAgentLauncher(app.ProjectWidgets(flagged), available)
		if got := widgets[app.WidgetAgentLauncher]; got != available {
			t.Fatalf("widgets[%s] = %v, want %v", app.WidgetAgentLauncher, got, available)
		}
		if got := widgets[app.WidgetTasksEntry]; got {
			t.Fatalf("补上 Agent 启动器不该改写 flag 派生的键：widgets[%s] = %v", app.WidgetTasksEntry, got)
		}
		encoded, err := json.Marshal(widgets)
		if err != nil {
			t.Fatalf("marshal widget availability: %v", err)
		}
		var decoded map[string]bool
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("unmarshal widget availability: %v", err)
		}
		wantKeys := []string{"agent-launcher", "announcements", "credits-balance", "inspirations", "tasks-entry"}
		if len(decoded) != len(wantKeys) {
			t.Fatalf("json has %d keys (%+v), want exactly %d keys %v", len(decoded), decoded, len(wantKeys), wantKeys)
		}
		if decoded["agent-launcher"] != available {
			t.Fatalf("json[agent-launcher] = %v, want %v", decoded["agent-launcher"], available)
		}
	}
}

// TestWidgetProjectionUnknownKey 断言未知 key 查询返回 map 零值 false：
// 前端遇到未知 key 按隐藏处理，向后兼容（新增挂件后旧客户端不会误显示）。
func TestWidgetProjectionUnknownKey(t *testing.T) {
	widgets := app.ProjectWidgets(platform.DefaultFeatureAvailability())
	if widgets[app.WidgetKey("nonexistent")] {
		t.Fatalf("unknown widget key should default to false, got true")
	}
}
