package app

import (
	"context"
	"strings"
	"testing"

	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

func newAgentRuntimeTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + newID() + "?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.AgentRuntimeConfig{}, &model.ModelChannel{}, &model.ChannelModel{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db), dataDir: t.TempDir()}, db
}

// TestAgentRuntimeConfigListShowsEveryCandidate 断言清单列出全部可选执行 Agent
// （内置执行体 + 适配 CLI，含尚未接入的候选），接入状态由字段表达。
func TestAgentRuntimeConfigListShowsEveryCandidate(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "CHANNEL_000001", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "CM_1", ChannelID: channel.ID, ModelKey: "glm-5", DisplayName: "GLM 5", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	list, err := svc.AdminAgentRuntimes(admin)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]AgentRuntimeView{}
	for _, view := range list.Runtimes {
		byKey[view.Key] = view
	}
	for _, key := range []string{"dramagon", "dsh", "codex", "claude-code"} {
		if _, ok := byKey[key]; !ok {
			t.Fatalf("清单缺少执行 Agent %q", key)
		}
	}
	if byKey["dramagon"].Type != "builtin" || byKey["dramagon"].Integration != "ready" {
		t.Fatalf("dramagon 的类型/接入状态不对：%+v", byKey["dramagon"])
	}
	for _, key := range []string{"dsh", "codex", "claude-code"} {
		if byKey[key].Type != "cli" {
			t.Fatalf("%s.Type = %q, want cli", key, byKey[key].Type)
		}
	}
	if byKey["codex"].Integration != "pending" || byKey["claude-code"].Integration != "pending" {
		t.Fatalf("未接入候选的接入状态字段不对：codex=%q claude-code=%q", byKey["codex"].Integration, byKey["claude-code"].Integration)
	}
	if byKey["dsh"].Integration != "ready" {
		t.Fatalf("dsh.Integration = %q, want ready", byKey["dsh"].Integration)
	}
	// 未配置的执行 Agent 如实报「未配置」，不得当成「已停用」，也不得造默认配置。
	for key, view := range byKey {
		if view.Configured {
			t.Fatalf("%s 不该有配置行", key)
		}
		if view.Status != AgentRuntimeStatusModelUnconfigured {
			t.Fatalf("%s.Status = %q, want %q", key, view.Status, AgentRuntimeStatusModelUnconfigured)
		}
		if !strings.Contains(view.Reason, "尚未配置") {
			t.Fatalf("%s 的原因不可读：%q", key, view.Reason)
		}
		if view.AllowedModelKeys == nil {
			t.Fatalf("%s 的允许模型范围必须是数组（空数组），不能是 null", key)
		}
	}
}

// TestAgentRuntimeConfigUpdateValidatesAndPersists 断言配置写入的校验与落库：
// 渠道不存在 / 模型不属于该渠道 / 默认模型不在允许集合内都要给可读原因。
func TestAgentRuntimeConfigUpdateValidatesAndPersists(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "CHANNEL_000001", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "CM_1", ChannelID: channel.ID, ModelKey: "glm-5", DisplayName: "GLM 5", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "CM_2", ChannelID: channel.ID, ModelKey: "kimi-k2", DisplayName: "Kimi K2", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.UpdateAgentRuntimeConfig(&model.User{ID: "user", Role: model.UserRoleUser}, "dramagon", AgentRuntimeConfigRequest{}); err == nil {
		t.Fatal("非管理员不得改执行 Agent 配置")
	}
	if _, err := svc.UpdateAgentRuntimeConfig(admin, "not-a-runtime", AgentRuntimeConfigRequest{}); err == nil {
		t.Fatal("未知执行 Agent 必须报错")
	} else if !strings.Contains(err.Error(), "未知的执行 Agent") {
		t.Fatalf("未知执行 Agent 的原因不可读：%v", err)
	}

	if _, err := svc.UpdateAgentRuntimeConfig(admin, "dramagon", AgentRuntimeConfigRequest{ChannelID: stringPtr("CHANNEL_404")}); err == nil {
		t.Fatal("渠道不存在必须报错")
	} else if !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("渠道不存在的原因不可读：%v", err)
	}

	if _, err := svc.UpdateAgentRuntimeConfig(admin, "dramagon", AgentRuntimeConfigRequest{
		ChannelID:       stringPtr(channel.ID),
		DefaultModelKey: stringPtr("gpt-5"),
	}); err == nil {
		t.Fatal("模型不属于渠道必须报错")
	} else if !strings.Contains(err.Error(), "不属于渠道") {
		t.Fatalf("模型不属于渠道的原因不可读：%v", err)
	}

	if _, err := svc.UpdateAgentRuntimeConfig(admin, "dramagon", AgentRuntimeConfigRequest{
		ChannelID:        stringPtr(channel.ID),
		DefaultModelKey:  stringPtr("glm-5"),
		AllowedModelKeys: &[]string{"kimi-k2"},
	}); err == nil {
		t.Fatal("默认模型不在允许集合内必须报错")
	} else if !strings.Contains(err.Error(), "不在允许模型范围内") {
		t.Fatalf("默认模型不在允许集合内的原因不可读：%v", err)
	}

	view, err := svc.UpdateAgentRuntimeConfig(admin, "dramagon", AgentRuntimeConfigRequest{
		Enabled:          boolPtr(true),
		ChannelID:        stringPtr(channel.ID),
		DefaultModelKey:  stringPtr("glm-5"),
		AllowedModelKeys: &[]string{"glm-5", "kimi-k2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != AgentRuntimeStatusAvailable {
		t.Fatalf("配置齐备的 dramagon 状态 = %q（原因 %q），want available", view.Status, view.Reason)
	}
	if view.ChannelName != "主渠道" {
		t.Fatalf("ChannelName = %q, want 主渠道", view.ChannelName)
	}
	if len(view.AllowedModelKeys) != 2 {
		t.Fatalf("允许模型范围 = %v, want 两项", view.AllowedModelKeys)
	}
	stored, err := svc.repo.AgentRuntimeConfig("dramagon")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Enabled || stored.ChannelID != channel.ID || stored.DefaultModelKey != "glm-5" {
		t.Fatalf("配置没有落库：%+v", stored)
	}
	if stored.UpdatedBy != admin.ID {
		t.Fatalf("UpdatedBy = %q, want %q", stored.UpdatedBy, admin.ID)
	}
}

// TestAgentRuntimeConfigStatusFollowsCLIProbe 断言 CLI 型执行 Agent 的状态跟着真实
// 探测结果走（命令缺失 / 版本不满足 / 可用），不把探测失败说成可用。
func TestAgentRuntimeConfigStatusFollowsCLIProbe(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "CHANNEL_000001", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "CM_1", ChannelID: channel.ID, ModelKey: "glm-5", DisplayName: "GLM 5", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	descriptor, ok := runtime.RuntimeDescriptorByKey("dsh")
	if !ok {
		t.Fatal("候选清单缺少 dsh")
	}
	probe := runtime.ProbeRuntimeCLI(context.Background(), descriptor, runtime.ProbeOptions{})

	view, err := svc.UpdateAgentRuntimeConfig(admin, "dsh", AgentRuntimeConfigRequest{
		Enabled:         boolPtr(true),
		ChannelID:       stringPtr(channel.ID),
		DefaultModelKey: stringPtr("glm-5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	switch probe.Status {
	case runtime.CLIAvailabilityAvailable:
		if view.Status != AgentRuntimeStatusAvailable {
			t.Fatalf("CLI 就绪时状态 = %q（原因 %q），want available", view.Status, view.Reason)
		}
	case runtime.CLIAvailabilityMissing:
		if view.Status != AgentRuntimeStatusCLIMissing {
			t.Fatalf("CLI 缺失时状态 = %q（原因 %q），want cli_missing", view.Status, view.Reason)
		}
		if !strings.Contains(view.Reason, "未安装") {
			t.Fatalf("CLI 缺失的原因不可读：%q", view.Reason)
		}
	default:
		if view.Status != AgentRuntimeStatusVersionUnsupported {
			t.Fatalf("版本不满足时状态 = %q（原因 %q），want version_unsupported", view.Status, view.Reason)
		}
	}
}

// TestAgentRuntimeConfigNotIntegratedCandidateStaysVisible 断言尚未接入的候选仍在
// 清单里可配，且接入状态如实表达「未接入」。
func TestAgentRuntimeConfigNotIntegratedCandidateStaysVisible(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "CHANNEL_000001", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "CM_1", ChannelID: channel.ID, ModelKey: "glm-5", DisplayName: "GLM 5", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	view, err := svc.UpdateAgentRuntimeConfig(admin, "codex", AgentRuntimeConfigRequest{
		Enabled:         boolPtr(true),
		ChannelID:       stringPtr(channel.ID),
		DefaultModelKey: stringPtr("glm-5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Integration != "pending" {
		t.Fatalf("codex.Integration = %q, want pending", view.Integration)
	}
	if !strings.Contains(view.Reason, "尚未接入") {
		t.Fatalf("未接入候选的原因不可读：%q", view.Reason)
	}
	list, err := svc.AdminAgentRuntimes(admin)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list.Runtimes {
		if item.Key == "codex" {
			found = true
			if !item.Configured {
				t.Fatal("codex 的配置没有落库")
			}
		}
	}
	if !found {
		t.Fatal("清单里没有 codex")
	}
}
