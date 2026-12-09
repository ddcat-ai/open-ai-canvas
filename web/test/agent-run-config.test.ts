import assert from "node:assert/strict";
import { describe, test } from "bun:test";
import { agentRuntimeRunConfig, type AgentRuntimeView } from "@/lib/agent-runtime";
import { agentRunConfigFields, applyAgentTeamEvent, buildAgentRunConfig, buildAgentTeam, EMPTY_AGENT_TEAM_STATE, type AgentRunConfig, type AgentTeamMember } from "@/services/api/agent";

/**
 * 票 01-09 T3（单概念修订）：任务级「执行 Agent」选择——产品面只有一个概念（REQ-08），
 * pi / dsh 是两个执行入口，runtime / adapter 的拆分是后端内部解析（D-16：共用同一份配置形状）。
 *
 * 票 02-05：执行 Agent 的选项来源只有一处——管理台清单（`GET /api/admin/agent-runtimes`）。
 * 前端不再自带白名单（`EXECUTION_AGENT_OPTIONS` / `executionAgentRunConfig` 已删除）：
 * 那份写死的映射把 DSH 映射成「同一个 runtime 换 adapter」，是死标签的源头。
 *
 * 约定（与后端 CloudAgentRunConfig 的 omitempty 语义一致）：
 * - 「自动」态**整字段不发**——请求体里不存在 `runConfig` 键，而不是发 `runConfig: {}`。
 * - 选中态只写映射出的键；模型覆盖独立于执行 Agent（REQ-08：模型是 Agent 的属性之一）。
 *
 * 反例说明（下面用例 1 和用例 4 的判据）：
 * - 若实现把自动态传成 `runConfig: {}`，用例 1 的 `assert.equal("runConfig" in body, false)` 失败。
 * - 若映射把 DSH 写成 runtime:"dramagon"（同一个 runtime 换 adapter），用例 4 的断言失败
 *   ——那等于「指定 DSH 却跑了内置执行体」。
 */

/** 面板发起请求时的最小请求体骨架：全部是既有字段，与 runConfig 无关。 */
function baseBody() {
    return {
        canvasId: "canvas-1",
        prompt: "把分镜排好",
        model: "text-model-a",
        permissionMode: "request_approval",
        pinnedSkillIds: ["skill-1"],
        focusNodeIds: ["node-1"],
        contextScope: ["canvas"],
        budget: { maxCredits: 200, maxGenerationTasks: 0, maxVideoSeconds: 0 },
    };
}

/** 管理台清单里的一行执行体（字段与后端 AgentRuntimeView 同形）。 */
function runtime(overrides: Partial<AgentRuntimeView> = {}): AgentRuntimeView {
    return {
        key: "dsh",
        displayName: "DSH",
        type: "cli",
        integration: "ready",
        adapterKey: "dsh",
        configured: true,
        enabled: true,
        channelId: "CHANNEL_000001",
        defaultModelKey: "glm-5",
        allowedModelKeys: ["glm-5"],
        status: "available",
        reason: "配置齐备，可以执行",
        ...overrides,
    };
}

/** 内置执行体：影策自研的桥环执行体。 */
const builtin = runtime({ key: "dramagon", displayName: "影策（内置）", type: "builtin", adapterKey: undefined, entry: "runtime.mjs" });

/** 管理台清单：内置执行体 + DSH 执行体 + 两个尚未生产化的候选。 */
function runtimes(): AgentRuntimeView[] {
    return [builtin, runtime({ key: "dsh" }), runtime({ key: "codex", adapterKey: "codex", integration: "pending", status: "not_integrated" }), runtime({ key: "claude-code", adapterKey: "claude-code", integration: "pending", status: "not_integrated" })];
}

/** 与面板 submit 里完全一致：既有 input + 条件展开 runConfig。 */
function buildBody(runConfig: AgentRunConfig | undefined, model?: string) {
    const withModel = model ? { runConfig: { ...runConfig, model } } : { runConfig };
    return { ...baseBody(), ...agentRunConfigFields(withModel.runConfig) };
}

describe("TestAgentRunConfig", () => {
    test("自动态不传 runConfig：请求体不含该键，且与既有请求体逐字节一致", () => {
        // 「自动」态的三种写法：未选、null、空串。
        for (const selection of [undefined, null, ""] as const) {
            const body = buildBody(buildAgentRunConfig(selection));
            assert.equal("runConfig" in body, false);
            assert.equal(JSON.stringify(body), JSON.stringify(baseBody()));
        }
        assert.equal(buildAgentRunConfig(undefined), undefined);
        assert.equal(buildAgentRunConfig(""), undefined);
    });

    test("两个执行体选项映射到不同 runtime：内置执行体与 DSH 执行体各自切到自己的执行形态", () => {
        const list = runtimes();
        const builtinConfig = agentRuntimeRunConfig(list, "dramagon");
        const dshConfig = agentRuntimeRunConfig(list, "dsh");
        assert.deepEqual(builtinConfig, { runtime: "dramagon" });
        // DSH 是服务端注册表里的第二个 runtime key：它有**自己的入口**，不是
        // 「同一个 runtime 换 adapter」——那正是死标签的形态。
        assert.deepEqual(dshConfig, { runtime: "dsh" });
        assert.notEqual(builtinConfig?.runtime, dshConfig?.runtime, "两个执行体必须映射到不同 runtime");
    });

    test("尚未生产化的候选仍走内置宿主 + adapter，清单里没有的执行体不映射", () => {
        const list = runtimes();
        assert.deepEqual(agentRuntimeRunConfig(list, "codex"), { runtime: "dramagon", agent: "codex" });
        // 反例：找不到就返回 undefined，不静默回退到别的执行体。
        assert.equal(agentRuntimeRunConfig(list, "nope"), undefined);
        // 未选执行 Agent（空串）= 不产生任何 runConfig 键：模型覆盖仍然独立生效。
        assert.equal(agentRuntimeRunConfig(list, ""), undefined);
    });

    test("不污染既有字段：加了 runConfig 后 prompt / canvasId / permissionMode 等值不变", () => {
        const before = baseBody();
        const auto = buildBody(undefined);
        const selected = buildBody(agentRuntimeRunConfig(runtimes(), "dsh"), "m1");
        assert.deepEqual(auto, before);
        const { runConfig: _ignored, ...selectedRest } = selected;
        assert.deepEqual(selectedRest, before);
        // 逐字段点名：这些既有字段在两种态下都必须与构造前一致。
        for (const key of ["canvasId", "prompt", "model", "permissionMode", "pinnedSkillIds", "focusNodeIds", "contextScope", "budget"] as const) {
            assert.deepEqual(auto[key], before[key]);
            assert.deepEqual(selected[key], before[key]);
        }
    });

    test("模型覆盖独立于执行 Agent", () => {
        const body = buildBody(agentRuntimeRunConfig(runtimes(), "dsh"), "m1");
        assert.deepEqual(body.runConfig, { runtime: "dsh", model: "m1" });
    });

    test("team 成员清单逐字段映射", () => {
        const team: AgentTeamMember[] = [
            { id: " manager ", role: "manager", adapter: " dsh ", model: " model-manager ", workspace: " wt-manager " },
            { id: "worker-a", role: "worker", adapter: "claude-code", model: "model-a" },
        ];
        // 逐字段映射：id / role / adapter / model / workspace，空白被裁掉，缺省 workspace 不出现。
        assert.deepEqual(buildAgentTeam(team), [
            { id: "manager", role: "manager", adapter: "dsh", model: "model-manager", workspace: "wt-manager" },
            { id: "worker-a", role: "worker", adapter: "claude-code", model: "model-a" },
        ]);
        const body = buildBody(buildAgentRunConfig({ team }));
        assert.deepEqual(body.runConfig?.team, [
            { id: "manager", role: "manager", adapter: "dsh", model: "model-manager", workspace: "wt-manager" },
            { id: "worker-a", role: "worker", adapter: "claude-code", model: "model-a" },
        ]);
        // 缺省态不发 team 键：既有「不选就不发 runConfig」的语义不被团队配置破坏。
        assert.equal("team" in (buildBody(undefined).runConfig ?? {}), false);
        assert.equal(buildAgentTeam([]), undefined);
        assert.equal(buildAgentTeam(undefined), undefined);
        assert.equal(buildAgentRunConfig({}), undefined);
    });

    test("团队事件折进团队状态：成员、角色、状态与任务板各自独立于对话消息", () => {
        let state = EMPTY_AGENT_TEAM_STATE;
        state = applyAgentTeamEvent(state, {
            type: "team_started",
            payload: {
                members: [
                    { id: "manager", role: "manager", adapter: "dsh", model: "m1" },
                    { id: "worker-a", role: "worker", adapter: "claude-code", model: "m2" },
                ],
            },
        });
        assert.equal(state.started, true);
        assert.equal(state.members.length, 2);
        assert.equal(state.members[0].role, "manager");

        state = applyAgentTeamEvent(state, { type: "team_member_started", payload: { memberId: "worker-a", role: "worker", taskId: "root-worker-a", runId: "run-1" } });
        assert.equal(state.members.find((member) => member.id === "worker-a")?.status, "running");

        state = applyAgentTeamEvent(state, { type: "team_message", payload: { memberId: "worker-a", messageId: "m-1" } });
        assert.equal(state.members.find((member) => member.id === "worker-a")?.messages, 1);

        state = applyAgentTeamEvent(state, { type: "team_completed", payload: { converged: true, board: [{ taskId: "root-worker-a", status: "done", assignee: "worker-a", result: "干完了" }] } });
        assert.equal(state.completed, true);
        assert.equal(state.converged, true);
        assert.equal(state.board.length, 1);
        assert.equal(state.board[0].result, "干完了");
    });
});
