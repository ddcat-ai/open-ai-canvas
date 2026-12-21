import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentWelcome } from "@/components/canvas/canvas-agent-welcome";
import { AgentConversation } from "@/components/canvas/canvas-cloud-agent-panel-parts";
import { AgentChatComposer } from "@/components/canvas/canvas-cloud-agent-chat-ui";
import { agentPermissionVisual } from "@/components/canvas/canvas-cloud-agent-settings";
import { canvasThemes } from "@/lib/canvas-theme";
import { AgentStatusCard, parseAgentStatusCard } from "@/components/canvas/agent-page-trail";
import { DEFAULT_CANVAS_APPEARANCE, agentCopy } from "@/lib/canvas/agent-appearance";

const noop = () => {};

const conversationProps = { theme: canvasThemes.light, references: [], approval: null, approvalSubmitting: false, onApprovalReasonChange: noop, onApprove: noop, onReject: noop };

test("empty Agent conversation hides skill actions before the administrator session loads", () => {
    const html = renderToStaticMarkup(<AgentConversation {...conversationProps} messages={[]} busy={false} nodeCount={0} onChooseSkill={noop} onDraftPrompt={noop} />);
    expect(html).toContain("agent-welcome-orb");
    expect(html).toContain("让灵感，慢慢成形");
    expect(html.match(/type="button"/g)).toHaveLength(2);
    expect(html).not.toContain("选择技能，开始创作");
    expect(html.match(/disabled=""/g)).toHaveLength(1);
    expect(html).not.toContain("agent-conversation-starter");
    expect(html).not.toContain("agent-scene-capsules");
});

test("original welcome uses configured names and escapes them as text", () => {
    const html = renderToStaticMarkup(<AgentWelcome appearance={{ ...DEFAULT_CANVAS_APPEARANCE, agentName: "我的<工作室>" }} nodeCount={2} onChooseSkill={noop} onDraftPrompt={noop} />);
    expect(html).toContain("在这里，和我的&lt;工作室&gt;让灵感，慢慢成形");
    expect(html).toContain("2 个节点");
    expect(html).not.toContain('disabled=""');
});

test("drama conversations start with actions for the bound work", () => {
    const html = renderToStaticMarkup(<AgentConversation {...conversationProps} messages={[]} busy={false} dramaPageLabel="三年之约 · 作品总览" onChooseSkill={noop} onDraftPrompt={noop} />);
    expect(html).toContain("三年之约 · 作品总览");
    expect(html).toContain("查看进度与卡点");
    expect(html).toContain("调整制作参数");
    expect(html).not.toContain("一起梳理当前画布");
});

test("submission state is explicit instead of claiming the model is thinking", () => {
    const html = renderToStaticMarkup(<AgentConversation {...conversationProps} messages={[]} busy activity="submitting" />);
    expect(html).toContain("正在发送…");
    expect(html).not.toContain("正在思考");
    expect(html).not.toContain("实时处理中");
});

test("素材排查按步骤显示诊断与实际浏览器结果，保留用户发言与最终回答", () => {
    const html = renderToStaticMarkup(
        <AgentConversation
            {...conversationProps}
            busy={false}
            messages={[
                { id: "user", role: "user", text: "素材地址怎么设置？" },
                { id: "diagnosis", role: "tool", title: "workspace_read", text: "工具执行成功", detail: { eventType: "tool_completed", result: { summary: "请填写站点公网地址", reachability: "not_tested" } } },
                { id: "thought", role: "assistant", text: "objectStorageEnabled: false", reasoning: true },
                { id: "nav", role: "tool", title: "workspace_open", text: "工具执行成功", detail: { eventType: "tool_completed", result: { title: "存储设置", status: "requested" } } },
                { id: "control", role: "tool", title: "workspace_page_control", text: "工具执行成功", detail: { eventType: "tool_completed", result: { status: "requested" }, navigation: "页面已切换，已跳过操作" } },
                { id: "answer", role: "assistant", text: "你可以在存储设置里填写地址。" },
            ]}
        />,
    );
    expect(html.match(/class="agent-page-trail"/g)).toHaveLength(1);
    for (const label of ["素材地址怎么设置？", "素材访问排查", "请填写站点公网地址", "浏览器结果待确认", "已跳过操作", "你可以在存储设置里填写地址。"]) expect(html).toContain(label);
    for (const noise of ["objectStorageEnabled", "已完成", "思考过程", "data-agent-tool-card"]) expect(html).not.toContain(noise);
});

test("assistant template replacement treats names literally", () => {
    expect(agentCopy("{agentName} / {agentName}", "$&小鱼")).toBe("$&小鱼 / $&小鱼");
});

test("permission modes have distinct icons, not just distinct colors", () => {
    const icons = (["read_only", "request_approval", "auto"] as const).map((mode) => {
        const Icon = agentPermissionVisual(mode).icon;
        return renderToStaticMarkup(<Icon />);
    });
    expect(new Set(icons).size).toBe(3);
    expect(icons[0]).toContain("lucide-lock-keyhole");
    expect(icons[1]).toContain("lucide-shield-check");
    expect(icons[2]).toContain("lucide-circle-play");
});

test("compact send button preserves empty-draft and sending guards", () => {
    for (const [prompt, sending, disabled] of [
        ["", false, true],
        ["故事灵感", false, false],
        ["故事灵感", true, true],
    ] as const) {
        const html = renderToStaticMarkup(<AgentChatComposer prompt={prompt} sending={sending} placeholder="聊聊想法" theme={canvasThemes.dark} onPromptChange={noop} onSubmit={noop} />);
        const button = html.match(/<button\b[^>]*class="agent-composer-send [^"]*"[^>]*>/)?.[0];
        expect(button).toBeDefined();
        expect(button).toContain("h-7");
        expect(button?.includes('disabled=""')).toBe(disabled);
        expect(button).not.toContain("box-shadow:");
    }
});

test("状态回复整理成可读的确认卡片并隐藏内部字段", () => {
    const parsed = parseAgentStatusCard(`已确认的当前状态

第 2 集
0 段 · 0 镜
sourceFormat=script

作品进度
制作暂停 · 12%

制作参数
单集目标 90 秒

下一步：恢复制作`);
    expect(parsed?.sections).toHaveLength(3);
    expect(parsed?.sections[0]?.items).toContain("内容类型：剧本正文");
    expect(parsed?.after).toContain("下一步：恢复制作");
    const html = renderToStaticMarkup(<AgentStatusCard data={parsed!} />);
    for (const label of ["已确认的当前状态", "第 2 集", "作品进度", "制作参数", "内容类型：剧本正文"]) expect(html).toContain(label);
    expect(html).not.toContain("sourceFormat=script");
});
