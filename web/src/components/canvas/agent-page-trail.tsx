import { useId, useState } from "react";
import { ArrowRight, Check, CheckCircle2, ChevronDown, CircleAlert, Ellipsis, ListTree, Settings2 } from "lucide-react";
import { agentPageReceiptLines, agentToolName, humanizeAgentText } from "@/lib/canvas/agent-tool-presentation";
import type { AgentFeedRecord } from "@/lib/canvas/agent-operation-feed";

type PageControl = { label: string; type?: string; executable?: boolean };
type StatusSection = { title: string; items: string[] };

export type AgentStatusCardData = { title: string; sections: StatusSection[]; before: string; after: string };

type StepDetail = {
    eventType?: string;
    navigation?: string;
    arguments?: string;
    result?: { title?: string; status?: string; pages?: object; canvases?: unknown[]; entries?: unknown[]; controls?: PageControl[]; message?: string; cacheReplay?: boolean; reachability?: string; control?: { action?: string; label?: string } };
};

const titles: Record<string, string> = {
    workspace_read: "查询工作区",
    workspace_open: "打开页面",
    workspace_page_control: "操作当前页面",
    workspace_form_action: "操作表单",
    workspace_canvas_create: "创建个人画布",
    admin_channel_read: "查询模型渠道",
    admin_channel_update: "更新渠道配置",
    drama_model_list: "比较可用模型",
    drama_open_view: "打开制作页面",
    drama_settings_update: "更新制作参数",
    drama_shot_update: "修改分镜",
    drama_episode_create: "新增短剧集",
    drama_chapter_read: "读取章节目录",
    drama_chapter_update: "修改章节正文",
};

const statusSectionTitles = new Set(["作品进度", "制作参数"]);

function cleanStatusLine(value: string) {
    return value
        .trim()
        .replace(/^#{1,6}\s*/u, "")
        .replace(/^\*\*(.*?)\*\*$/u, "$1")
        .replace(/^[-*]\s+/u, "")
        .trim();
}

function isStatusSectionHeading(value: string) {
    return statusSectionTitles.has(value) || /^第\s*\d+\s*集(?:\s*[：:].*)?$/u.test(value);
}

export function parseAgentStatusCard(text: string): AgentStatusCardData | null {
    const lines = text.split(/\r?\n/u);
    const titleIndex = lines.findIndex((line) => cleanStatusLine(line) === "已确认的当前状态");
    if (titleIndex < 0) return null;
    const firstSectionIndex = lines.findIndex((line, index) => index > titleIndex && isStatusSectionHeading(cleanStatusLine(line)));
    if (firstSectionIndex < 0) return null;

    const sections: StatusSection[] = [];
    let cursor = firstSectionIndex;
    while (cursor < lines.length) {
        const sectionTitle = cleanStatusLine(lines[cursor]);
        if (!isStatusSectionHeading(sectionTitle)) break;
        cursor += 1;
        const items: string[] = [];
        let stopCard = false;
        while (cursor < lines.length) {
            const line = cleanStatusLine(lines[cursor]);
            if (isStatusSectionHeading(line)) break;
            if (!line) {
                const next = lines.slice(cursor + 1).find((candidate) => cleanStatusLine(candidate));
                if (next && !isStatusSectionHeading(cleanStatusLine(next))) {
                    stopCard = true;
                    break;
                }
                cursor += 1;
                continue;
            }
            items.push(humanizeAgentText(line));
            cursor += 1;
        }
        sections.push({ title: sectionTitle, items });
        if (stopCard) break;
    }
    if (!sections.length) return null;
    return {
        title: "已确认的当前状态",
        sections,
        before: lines.slice(0, titleIndex).join("\n").trim(),
        after: lines.slice(cursor).join("\n").trim(),
    };
}

function statusLineTone(value: string) {
    if (/失败|错误|待处理|暂停|未完成|未配置|未验证|排队中/u.test(value)) return "warning";
    if (/已就位|已完成|成功|已确认|已批准|已生成|已保存/u.test(value)) return "success";
    return "neutral";
}

export function AgentStatusCard({ data }: { data: AgentStatusCardData }) {
    return (
        <section className="agent-status-card" aria-label={data.title}>
            <div className="agent-status-card-heading">
                <span className="agent-status-card-icon" aria-hidden="true">
                    <CheckCircle2 />
                </span>
                <div>
                    <strong>{data.title}</strong>
                    <span>刚刚核对</span>
                </div>
                <span className="agent-status-card-badge">已确认</span>
            </div>
            <div className="agent-status-card-sections">
                {data.sections.map((section) => (
                    <div className="agent-status-card-section" key={section.title}>
                        <div className="agent-status-card-section-title">
                            <Settings2 aria-hidden="true" />
                            <strong>{section.title}</strong>
                        </div>
                        <div className="agent-status-card-items">
                            {section.items.map((item, index) => {
                                const parts = item.split(/\s*[·•]\s*/u).filter(Boolean);
                                return (
                                    <div className="agent-status-card-item" data-tone={statusLineTone(item)} key={`${item}-${index}`}>
                                        <span className="agent-status-card-dot" aria-hidden="true" />
                                        <span>{parts[0]}</span>
                                        {parts.slice(1).map((part) => (
                                            <span className="agent-status-card-chip" key={part}>
                                                {part}
                                            </span>
                                        ))}
                                    </div>
                                );
                            })}
                        </div>
                    </div>
                ))}
            </div>
        </section>
    );
}

function AgentPageControlSummary({ controls }: { controls: PageControl[] }) {
    const unique = [...new Map(controls.map((control) => [`${control.label}\u0000${control.executable}`, control])).values()];
    const direct = unique.filter((control) => control.executable);
    const needsUser = unique.filter((control) => !control.executable);
    const groups = [
        { title: "可以直接帮你操作", items: direct, tone: "ready" },
        { title: "需要你填写或确认", items: needsUser, tone: "attention" },
    ].filter((group) => group.items.length);
    return (
        <div className="agent-page-control-summary">
            <div className="agent-page-control-summary-heading">
                <strong>我看到了 {controls.length} 个可以操作的位置</strong>
                <span>已整理</span>
            </div>
            <div className="agent-page-control-groups">
                {groups.map((group) => (
                    <div className="agent-page-control-group" data-tone={group.tone} key={group.title}>
                        <div className="agent-page-control-group-title">
                            <span className="agent-page-control-group-dot" aria-hidden="true" />
                            <strong>{group.title}</strong>
                            <span>{group.items.length}</span>
                        </div>
                        <div className="agent-page-control-chips">
                            {group.items.slice(0, 6).map((control) => (
                                <span className="agent-page-control-chip" key={control.label}>
                                    {control.label}
                                </span>
                            ))}
                            {group.items.length > 6 ? <span className="agent-page-control-chip agent-page-control-chip--more">还有 {group.items.length - 6} 项</span> : null}
                        </div>
                    </div>
                ))}
            </div>
        </div>
    );
}

function pageStep(item: AgentFeedRecord) {
    const tool = agentToolName(item.title || "", item.detail);
    const detail = (item.detail || {}) as StepDetail;
    const result = detail.result || {};
    const failed = detail.eventType === "tool_failed";
    const request = result.status === "requested";
    let title = titles[tool] || "页面操作";
    if (result.reachability) title = "检查素材访问地址";
    if (result.pages) title = "查找可用页面";
    if (result.canvases) title = "查找我的画布";
    if (result.entries) title = "读取消费记录";
    if (result.controls) title = "查看页面操作位置";
    if (result.control?.action === "inspect") title = "查看页面操作位置";
    if (result.control?.action === "search") title = "筛选列表";
    if (result.control?.action === "locate" && result.control.label) title = `定位「${result.control.label}」`;
    if (result.title && ["workspace_open", "workspace_canvas_create", "admin_channel_update"].includes(tool)) title += ` · ${humanizeAgentText(result.title)}`;
    const lines = failed ? [humanizeAgentText(item.text || "操作失败")] : agentPageReceiptLines(tool, detail).filter((line) => line !== result.title || !title.endsWith(` · ${line}`));
    if (request && !detail.navigation) lines.push("已发出请求，浏览器结果待确认");
    const icon = failed ? CircleAlert : request ? ArrowRight : detail.eventType === "tool_completed" ? Check : Ellipsis;
    return { id: item.id, title, lines, failed, icon, storage: Boolean(result.reachability), controls: result.controls || [], dedupeKey: `${tool}:${stableJSON(detail.arguments, tool)}:${detail.navigation || ""}` };
}

function stableJSON(value: unknown, tool = "") {
    if (typeof value !== "string") return "";
    try {
        const parsed = JSON.parse(value) as unknown;
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
            const object = parsed as Record<string, unknown>;
            if (tool === "admin_channel_read") {
                object.search ??= "";
                object.page ??= 1;
            }
            if (tool === "workspace_read") {
                const section = object.section;
                if (section === "pages" || section === "storage") {
                    delete object.search;
                    delete object.page;
                    delete object.days;
                } else if (section === "canvases") {
                    object.search ??= "";
                    object.page ??= 1;
                    delete object.days;
                } else if (section === "consumption") {
                    object.days ??= 30;
                    delete object.search;
                    delete object.page;
                }
            }
        }
        const sort = (item: unknown): unknown => {
            if (Array.isArray(item)) return item.map(sort);
            if (!item || typeof item !== "object") return item;
            return Object.fromEntries(
                Object.entries(item as Record<string, unknown>)
                    .sort(([left], [right]) => left.localeCompare(right))
                    .map(([key, nested]) => [key, sort(nested)]),
            );
        };
        return JSON.stringify(sort(parsed));
    } catch {
        return value.trim();
    }
}

function collapseRepeatedSteps<T extends { dedupeKey: string; lines: string[]; title: string; failed: boolean }>(steps: T[]) {
    const collapsed: Array<T & { count: number }> = [];
    for (const step of steps) {
        const previous = collapsed[collapsed.length - 1];
        if (previous && previous.dedupeKey === step.dedupeKey && previous.title === step.title && previous.failed === step.failed) {
            previous.count += 1;
            continue;
        }
        collapsed.push({ ...step, count: 1 });
    }
    for (const step of collapsed) {
        if (step.count > 1) step.lines = [...step.lines, `相同请求已折叠 ${step.count} 次`];
    }
    return collapsed;
}

export function AgentPageTrail({ items }: { items: AgentFeedRecord[] }) {
    const [expanded, setExpanded] = useState(true);
    const listId = useId();
    const steps = collapseRepeatedSteps(items.map(pageStep));
    const title = steps.some((step) => step.storage) ? "素材访问排查" : "页面操作记录";
    const failures = steps.filter((step) => step.failed).length;
    return (
        <section className="agent-page-trail" aria-label={title}>
            <button type="button" className="agent-page-trail-heading" aria-expanded={expanded} aria-controls={listId} onClick={() => setExpanded((value) => !value)}>
                <ListTree aria-hidden="true" />
                <strong>{title}</strong>
                <span>
                    {steps.length} 步{failures ? ` · ${failures} 步未完成` : ""}
                </span>
                <ChevronDown aria-hidden="true" />
            </button>
            <ol id={listId} hidden={!expanded}>
                {steps.map((step) => (
                    <li key={step.id} data-failed={step.failed || undefined}>
                        <span className="agent-page-step-mark" aria-hidden="true">
                            <step.icon />
                        </span>
                        <div className="agent-page-step-content">
                            <strong>{step.title}</strong>
                            {step.controls.length ? <AgentPageControlSummary controls={step.controls} /> : null}
                            {step.lines.map((line, index) => (
                                <p key={index}>{line}</p>
                            ))}
                        </div>
                    </li>
                ))}
            </ol>
        </section>
    );
}
