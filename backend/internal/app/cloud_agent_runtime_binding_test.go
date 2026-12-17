package app

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

// seedAgentRuntimeBindingChannel 建一个受管渠道，并挂上给定的启用模型。
func seedAgentRuntimeBindingChannel(t *testing.T, db *gorm.DB, channelID string, modelKeys ...string) {
	t.Helper()
	channel := model.ModelChannel{
		ID: channelID, UserID: "admin", Scope: model.ChannelScopeSystem, Enabled: true,
		Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	for index, key := range modelKeys {
		item := model.ChannelModel{
			ID: "CM_" + channelID + "_" + key, ChannelID: channelID, ModelKey: key,
			DisplayName: key, Enabled: true, SortOrder: index,
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// TestAgentRuntimeBindingUnconfiguredAgentKeepsBehavior 断言没有配置行的执行 Agent
// 完全不被绑定：渠道与模型逐字不变，既有 run 行为不因本票发生变化。
func TestAgentRuntimeBindingUnconfiguredAgentKeepsBehavior(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5", Model: "glm-5"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	if err := svc.applyAgentRuntimeBinding(&req); err != nil {
		t.Fatalf("未配置的执行 Agent 不该报错：%v", err)
	}
	if req.ChannelID != "CHANNEL_000001" || req.ChannelModelKey != "glm-5" || req.Model != "glm-5" {
		t.Fatalf("未配置的执行 Agent 不该被改写：%+v", req)
	}
	if req.RunConfig.Model != "" {
		t.Fatalf("未配置的执行 Agent 不该被写回任务级模型：%q", req.RunConfig.Model)
	}
}

// TestAgentRuntimeBindingUsesConfiguredDefaultModel 断言已配置的执行 Agent 在请求
// 没带模型时用配置里的默认模型与渠道。
func TestAgentRuntimeBindingUsesConfiguredDefaultModel(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5", "qwen-3")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		AllowedModelKeys: []string{},
	}).Error; err != nil {
		t.Fatal(err)
	}
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5", Model: "glm-5"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	if err := svc.applyAgentRuntimeBinding(&req); err != nil {
		t.Fatalf("绑定失败：%v", err)
	}
	if req.ChannelID != "CHANNEL_000001" || req.ChannelModelKey != "glm-5" || req.Model != "glm-5" {
		t.Fatalf("绑定后的渠道与模型不对：%+v", req)
	}
}

// TestAgentRuntimeBindingKeepsAllowedModelChoice 断言允许范围内的模型选择被尊重。
func TestAgentRuntimeBindingKeepsAllowedModelChoice(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5", "qwen-3")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		AllowedModelKeys: []string{"glm-5", "qwen-3"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "qwen-3", Model: "qwen-3"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	if err := svc.applyAgentRuntimeBinding(&req); err != nil {
		t.Fatalf("绑定失败：%v", err)
	}
	if req.ChannelModelKey != "qwen-3" || req.Model != "qwen-3" {
		t.Fatalf("允许范围内的模型选择被改写：%+v", req)
	}
}

// TestAgentRuntimeBindingRejectsModelOutOfScope 断言范围外的模型被拒绝并给出可读原因。
func TestAgentRuntimeBindingRejectsModelOutOfScope(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5", "qwen-3")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		AllowedModelKeys: []string{"glm-5"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "qwen-3", Model: "qwen-3"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	err := svc.applyAgentRuntimeBinding(&req)
	if err == nil {
		t.Fatal("范围外的模型必须被拒绝")
	}
	if !strings.Contains(err.Error(), "允许范围") {
		t.Fatalf("拒绝原因不可读：%v", err)
	}
}

// TestAgentRuntimeBindingConfiguredChannelWins 断言请求的主模型来自别的渠道时，
// 改用配置绑定的渠道与默认模型（配置是策略，不是报错）。
func TestAgentRuntimeBindingConfiguredChannelWins(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000002", "qwen-3")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
	}).Error; err != nil {
		t.Fatal(err)
	}
	req := CloudAgentRequest{ChannelID: "CHANNEL_000002", ChannelModelKey: "qwen-3", Model: "qwen-3"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	if err := svc.applyAgentRuntimeBinding(&req); err != nil {
		t.Fatalf("绑定失败：%v", err)
	}
	if req.ChannelID != "CHANNEL_000001" || req.ChannelModelKey != "glm-5" {
		t.Fatalf("配置的渠道与默认模型应生效：%+v", req)
	}
}

// TestAgentRuntimeBindingRejectsDisabledAndUnbound 断言停用与未绑渠道的执行 Agent
// 被拒绝，且原因可读（不退回到「前端随便传」）。
func TestAgentRuntimeBindingRejectsDisabledAndUnbound(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: false, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AgentRuntimeConfig{AgentKey: "dramagon", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	disabled := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5"}
	disabled.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	err := svc.applyAgentRuntimeBinding(&disabled)
	if err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("停用的执行 Agent 必须被拒绝且原因可读：%v", err)
	}
	unbound := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5"}
	unbound.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon"}
	err = svc.applyAgentRuntimeBinding(&unbound)
	if err == nil || !strings.Contains(err.Error(), "尚未绑定渠道与默认模型") {
		t.Fatalf("未绑定渠道的执行 Agent 必须被拒绝且原因可读：%v", err)
	}
}

// TestAgentRuntimeBindingRejectsLogicalModel 断言已绑定渠道的执行 Agent 不接受逻辑模型。
func TestAgentRuntimeBindingRejectsLogicalModel(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	if err := db.Create(&model.AgentRuntimeConfig{
		AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
	}).Error; err != nil {
		t.Fatal(err)
	}
	req := CloudAgentRequest{LogicalModelID: "logical-1"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}
	err := svc.applyAgentRuntimeBinding(&req)
	if err == nil || !strings.Contains(err.Error(), "逻辑模型") {
		t.Fatalf("逻辑模型必须被拒绝且原因可读：%v", err)
	}
}

// TestAgentRuntimeBindingUnnamedRunFollowsDefaultRuntime 断言不点名执行体的 run 跟着
// 默认执行体的启停走：没有配置行或仍启用时与今天一致；被显式停用则拒绝且原因点名它。
// 面板默认不点名执行体，只拦点名的那一半等于「停用默认执行体」不生效。
func TestAgentRuntimeBindingUnnamedRunFollowsDefaultRuntime(t *testing.T) {
	unnamed := func() CloudAgentRequest {
		req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5", Model: "glm-5"}
		req.RunConfig = &CloudAgentRunConfig{}
		return req
	}
	assertUntouched := func(t *testing.T, req CloudAgentRequest) {
		t.Helper()
		if req.ChannelID != "CHANNEL_000001" || req.ChannelModelKey != "glm-5" || req.Model != "glm-5" {
			t.Fatalf("不点名执行体的 run 不该被改写：%+v", req)
		}
	}

	t.Run("默认执行体没有配置行：放行", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		req := unnamed()
		if err := svc.applyAgentRuntimeBinding(&req); err != nil {
			t.Fatalf("默认执行体未配置时不点名的 run 不该报错：%v", err)
		}
		assertUntouched(t, req)
	})

	t.Run("默认执行体仍启用：放行", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: true,
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := unnamed()
		if err := svc.applyAgentRuntimeBinding(&req); err != nil {
			t.Fatalf("默认执行体启用时不点名的 run 不该报错：%v", err)
		}
		assertUntouched(t, req)
	})

	t.Run("默认执行体被显式停用：拒绝且原因点名它", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: false,
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := unnamed()
		err := svc.applyAgentRuntimeBinding(&req)
		if err == nil || !strings.Contains(err.Error(), "已被管理员停用") {
			t.Fatalf("默认执行体停用后不点名的 run 必须被拒绝且原因可读：%v", err)
		}
	})

	t.Run("只停用别的执行体：不点名默认执行体的 run 不受影响", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: "dsh", Enabled: false, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := unnamed()
		if err := svc.applyAgentRuntimeBinding(&req); err != nil {
			t.Fatalf("停用别的执行体不该拦住默认链路：%v", err)
		}
		assertUntouched(t, req)
	})
}

// TestAgentRuntimeBindingUnnamedRunFallsBackToUsableRuntime 断言自动回落：默认执行体被
// 显式停用但另有可用执行体时，不点名的 run 按候选清单的确定性顺序落到它身上，渠道与模型
// 由它的配置决定（与点名 run 同一条绑定路径）；回落目标绑不下的任务级模型被拒并给可读原因。
func TestAgentRuntimeBindingUnnamedRunFallsBackToUsableRuntime(t *testing.T) {
	t.Run("回落到唯一可用执行体，渠道与模型由它的配置决定", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5", "qwen-3")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: false,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: "dramagon", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := CloudAgentRequest{ChannelID: "CHANNEL_000002", ChannelModelKey: "qwen-3", Model: "qwen-3"}
		req.RunConfig = &CloudAgentRunConfig{}
		if err := svc.applyAgentRuntimeBinding(&req); err != nil {
			t.Fatalf("自动回落不该报错：%v", err)
		}
		if req.ChannelID != "CHANNEL_000001" || req.ChannelModelKey != "glm-5" || req.Model != "glm-5" {
			t.Fatalf("回落后的渠道与模型应完全由可用执行体的配置决定：%+v", req)
		}
	})

	t.Run("多个可用执行体时按候选清单顺序取第一个（内置在前）", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000002", "qwen-3")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: false,
		}).Error; err != nil {
			t.Fatal(err)
		}
		// dsh 按 key 升序排在 dramagon 前面吗？不——候选清单内置执行体在前、CLI 在后，
		// 所以内置的 dramagon 先于 CLI 的 dsh；这里故意先插入 dsh 的配置也不能改变顺序。
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: "dsh", Enabled: true, ChannelID: "CHANNEL_000002", DefaultModelKey: "qwen-3",
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: "dramagon", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := CloudAgentRequest{RunConfig: &CloudAgentRunConfig{}}
		if err := svc.applyAgentRuntimeBinding(&req); err != nil {
			t.Fatalf("自动回落不该报错：%v", err)
		}
		if req.ChannelID != "CHANNEL_000001" || req.Model != "glm-5" {
			t.Fatalf("回落应按候选清单顺序取内置的 dramagon：%+v", req)
		}
	})

	t.Run("回落目标的渠道装不下任务级模型时拒绝且原因可读", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000002", "qwen-3")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: false,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: "dramagon", Enabled: true, ChannelID: "CHANNEL_000001", DefaultModelKey: "glm-5",
		}).Error; err != nil {
			t.Fatal(err)
		}
		req := CloudAgentRequest{}
		req.RunConfig = &CloudAgentRunConfig{Model: "CHANNEL_000002::qwen-3"}
		err := svc.applyAgentRuntimeBinding(&req)
		if err == nil || !strings.Contains(err.Error(), "绑定的是渠道") {
			t.Fatalf("任务级模型不属于回落目标渠道必须被拒绝且原因可读：%v", err)
		}
	})

	t.Run("默认停用且另一执行体启用了但没绑定渠道：仍拒绝且不再有可用目标", func(t *testing.T) {
		svc, db := newAgentRuntimeTestService(t)
		seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
		if err := db.Create(&model.AgentRuntimeConfig{
			AgentKey: runtime.DefaultRuntime(), Enabled: false,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AgentRuntimeConfig{AgentKey: "dramagon", Enabled: true}).Error; err != nil {
			t.Fatal(err)
		}
		req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5"}
		req.RunConfig = &CloudAgentRunConfig{}
		err := svc.applyAgentRuntimeBinding(&req)
		if err == nil || !strings.Contains(err.Error(), "没有其他可用的执行体") {
			t.Fatalf("启用了但绑定不齐的执行体不算可用，必须拒绝且原因可读：%v", err)
		}
	})
}

// TestAgentRuntimeBindingNormalizesTaskModel 断言任务级模型的编码形态被归一成裸模型键：
// 运行时按裸模型键匹配模型标识，编码形态会直接被运行时的模型标识校验拒掉。
func TestAgentRuntimeBindingNormalizesTaskModel(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5", Model: "glm-5"}
	original := &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh", Model: "CHANNEL_000001::glm-5"}
	req.RunConfig = original
	if err := svc.applyAgentRuntimeBinding(&req); err != nil {
		t.Fatalf("绑定失败：%v", err)
	}
	if req.ChannelModelKey != "glm-5" || req.Model != "glm-5" {
		t.Fatalf("任务级模型没有落到请求的渠道模型键上：%+v", req)
	}
	if req.RunConfig.Model != "glm-5" {
		t.Fatalf("任务级模型未被归一成裸模型键：%q", req.RunConfig.Model)
	}
	if original.Model != "CHANNEL_000001::glm-5" {
		t.Fatalf("调用方持有的 RunConfig 不该被改写：%q", original.Model)
	}
}

// TestAgentRuntimeBindingRejectsCrossChannelTaskModel 断言任务级模型与本轮渠道不一致时
// 给可读原因（今天它会被运行时的模型标识校验拒掉，报错不可读）。
func TestAgentRuntimeBindingRejectsCrossChannelTaskModel(t *testing.T) {
	svc, db := newAgentRuntimeTestService(t)
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000001", "glm-5")
	seedAgentRuntimeBindingChannel(t, db, "CHANNEL_000002", "qwen-3")
	req := CloudAgentRequest{ChannelID: "CHANNEL_000001", ChannelModelKey: "glm-5", Model: "glm-5"}
	req.RunConfig = &CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh", Model: "CHANNEL_000002::qwen-3"}
	err := svc.applyAgentRuntimeBinding(&req)
	if err == nil || !strings.Contains(err.Error(), "渠道") {
		t.Fatalf("跨渠道的任务级模型必须被拒绝且原因可读：%v", err)
	}
}

// TestAgentRuntimeKeyForRun 断言执行 Agent 的解析顺序：adapter key 优先于 runtime，
// 且 adapter key 按候选清单的 AdapterKey 反查执行 Agent 的 key。
func TestAgentRuntimeKeyForRun(t *testing.T) {
	if key := agentRuntimeKeyForRun(nil); key != "" {
		t.Fatalf("没有任务级配置时不该解析出执行 Agent：%q", key)
	}
	if key := agentRuntimeKeyForRun(&CloudAgentRunConfig{Runtime: "dramagon"}); key != "dramagon" {
		t.Fatalf("内置执行体的 key = %q, want dramagon", key)
	}
	if key := agentRuntimeKeyForRun(&CloudAgentRunConfig{Runtime: "dramagon", Agent: "dsh"}); key != "dsh" {
		t.Fatalf("适配 CLI 的 key = %q, want dsh", key)
	}
	if key := agentRuntimeKeyForRun(&CloudAgentRunConfig{Agent: "unknown-adapter"}); key != "" {
		t.Fatalf("候选清单外的 adapter key 不该解析出执行 Agent：%q", key)
	}
}
