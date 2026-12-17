package app

import (
	"testing"

	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// TestAgentLauncherAvailable 断言挂件投影的各档：默认执行体没有被显式停用就可用（含未配置），
// 停用了则看还有没有别的、已接入生产路径且能跑的执行体。
func TestAgentLauncherAvailable(t *testing.T) {
	defaultKey := runtime.DefaultRuntime()
	var otherReady, pending string
	for _, descriptor := range runtime.ListRuntimeDescriptors() {
		if descriptor.Key == defaultKey {
			continue
		}
		if descriptor.Integration == runtime.RuntimeIntegrationReady && otherReady == "" {
			otherReady = descriptor.Key
		}
		if descriptor.Integration == runtime.RuntimeIntegrationPending && pending == "" {
			pending = descriptor.Key
		}
	}
	if otherReady == "" || pending == "" {
		t.Fatalf("候选清单里要有默认执行体之外的已接入执行体与候选执行体，否则下面的档位测不到（ready=%q pending=%q）", otherReady, pending)
	}
	bound := func(key string, enabled bool) model.AgentRuntimeConfig {
		return model.AgentRuntimeConfig{AgentKey: key, Enabled: enabled, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5"}
	}
	cases := []struct {
		name    string
		configs []model.AgentRuntimeConfig
		want    bool
	}{
		{name: "全新部署：没有任何配置行，走默认链路", configs: nil, want: true},
		{name: "默认执行体已启用并绑定", configs: []model.AgentRuntimeConfig{bound(defaultKey, true)}, want: true},
		{name: "默认执行体已启用但没绑渠道（不点名仍走默认链路）", configs: []model.AgentRuntimeConfig{{AgentKey: defaultKey, Enabled: true}}, want: true},
		{name: "只停用了非默认执行体", configs: []model.AgentRuntimeConfig{bound(otherReady, false)}, want: true},
		{name: "默认执行体被显式停用，别的执行体都没配", configs: []model.AgentRuntimeConfig{bound(defaultKey, false)}, want: false},
		{name: "默认执行体被显式停用，另一个启用了但没绑渠道", configs: []model.AgentRuntimeConfig{bound(defaultKey, false), {AgentKey: otherReady, Enabled: true}}, want: false},
		{name: "默认执行体被显式停用，另一个已启用且绑定齐备", configs: []model.AgentRuntimeConfig{bound(defaultKey, false), bound(otherReady, true)}, want: true},
		{name: "默认执行体被显式停用，只有未接入的候选被启用（不算能跑）", configs: []model.AgentRuntimeConfig{bound(defaultKey, false), bound(pending, true)}, want: false},
		{name: "默认执行体被显式停用，另一个也停用", configs: []model.AgentRuntimeConfig{bound(defaultKey, false), bound(otherReady, false)}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := agentLauncherAvailable(tc.configs); got != tc.want {
				t.Fatalf("agentLauncherAvailable(%+v) = %v, want %v", tc.configs, got, tc.want)
			}
		})
	}
}

// TestAgentLauncherAvailableService 断言服务层读口跟着落库配置走：全新部署可用，
// 管理员显式停用默认执行体（且没有别的能跑的执行体）后收起。
func TestAgentLauncherAvailableService(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	if !svc.AgentLauncherAvailable() {
		t.Fatal("全新部署（没有任何配置行）必须可用")
	}
	if svc.defaultAgentRuntimeDisabled() {
		t.Fatal("默认执行体没有配置行不算停用")
	}

	stored := model.AgentRuntimeConfig{AgentKey: runtime.DefaultRuntime(), Enabled: false}
	if err := db.Create(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if !svc.defaultAgentRuntimeDisabled() {
		t.Fatal("默认执行体的配置行 Enabled=false 必须算停用")
	}
	if svc.AgentLauncherAvailable() {
		t.Fatal("默认执行体被显式停用且没有别的能跑的执行体时，入口必须收起")
	}

	if err := db.Model(&stored).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if svc.defaultAgentRuntimeDisabled() {
		t.Fatal("重新启用后不算停用")
	}
	if !svc.AgentLauncherAvailable() {
		t.Fatal("重新启用默认执行体后入口必须恢复")
	}
}
