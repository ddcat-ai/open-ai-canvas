import { agentCanvasActions, agentCanvasActionLabel } from "@/lib/canvas/agent-canvas-actions";
import { Button } from "antd";
import { Fragment, memo, useCallback, useEffect, useId, useMemo, useRef, useState, type CSSProperties, type ReactNode, type SyntheticEvent } from "react";

import { motion, useReducedMotion } from "motion/react";
import { Check, CheckCircle2, ChevronDown, ChevronUp, CircleAlert, CircleDot, Copy, CornerUpLeft, HelpCircle, ListChecks, LoaderCircle, RotateCcw, Undo2, XCircle, Blocks, FoldVertical, Info } from "lucide-react";
import { agentCopyText } from "@/lib/canvas/agent-composer-attachments";
import type { CloudAgentInterjectionState } from "@/services/cloud-agent-conversations";

import { canvasThemes } from "@/lib/canvas-theme";
import { AIMessageMarkdown } from "@/components/ai/ai-message-markdown";
import { AgentMemoryUpdateCard, AgentSkillSuggestionCard } from "./canvas-cloud-agent-memory-cards";
import { AgentReplyOptionCards } from "./canvas-agent-reply-options";
import { extractAgentReplyOptions, type AgentReplyOptions } from "@/lib/canvas/agent-reply-options";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import type { Components } from "streamdown";
import {
    agentPageReceiptTools,
    agentToolCategory,
    agentToolCategoryLabel,
    agentToolErrorClassLabel,
    agentToolName,
    agentToolRetryLabel,
    agentToolStatus,
    friendlyAgentToolSummary,
    humanizeAgentText,
    isAgentCanvasReadTool,
    type AgentToolCategory,
} from "@/lib/canvas/agent-tool-presentation";
import { AgentChevronGlyph, AgentThinkGlyph, agentActivityGlyph } from "./agent-activity-icons";
import { agentOperationCategory, agentOperationFailed, agentOperationSegmentLabel } from "@/lib/canvas/agent-operation-feed";
import { agentToolRetry, type AgentToolRetryAttempt } from "@/lib/canvas/agent-tool-retry";
import { AgentPageTrail, AgentStatusCard, parseAgentStatusCard } from "./agent-page-trail";
import { agentErrorContent } from "@/lib/canvas/agent-error-presentation";
import { agentCanvasUndoKey, agentCanvasUndoTarget, type AgentCanvasUndoState, type AgentCanvasUndoTarget } from "@/lib/canvas/agent-canvas-undo";
import type { CloudAgentMediaBatchProgress } from "@/lib/canvas/cloud-agent-media-batch";
import { AgentImagePreview } from "./canvas-cloud-agent-composer";

// 输入区已拆到 canvas-cloud-agent-composer.tsx；附件类型与引用转换在 canvas-cloud-agent-attachments.ts。
// 这里保留再导出，既有 import 路径保持可用。
import { agentAttachmentReferences, type CloudAgentChatAttachment } from "./canvas-cloud-agent-attachments";
export { agentAttachmentReferences, type CloudAgentChatAttachment } from "./canvas-cloud-agent-attachments";
export { AGENT_SCENE_DEFS, AgentChatComposer, AgentImagePreview, AgentSceneCapsules, type AgentSceneBucket } from "./canvas-cloud-agent-composer";

type CloudAgentOperationImpact = {
    operationCount: number;
    affectedNodeCount: number;
    destructiveCount: number;
    generationCount: number;
    items: string[];
    warning?: string;
};
export type CloudAgentPlanItem = { id: string; title: string; status: "pending" | "doing" | "done"; verified?: boolean };
export type CloudAgentFormOption = { id?: string; label: string; detail?: string; recommended?: boolean };
export type CloudAgentFormField = {
    id: string;
    title: string;
    type: "single_select" | "multi_select" | "segmented" | "text" | "textarea" | "model_picker";
    options?: CloudAgentFormOption[];
    defaultValue?: string | string[];
    required?: boolean;
    allowCustom?: boolean;
    placeholder?: string;
    /** 问卷分组名：同组字段放在一个小标题下。 */
    section?: string;
};
export type CloudAgentUserQuestion = {
    question: string;
    options: Array<{ label: string; detail?: string }>;
    fields?: CloudAgentFormField[];
    kind?: "choice" | "form";
    questionId?: string;
    allowFreeform?: boolean;
    round?: number;
    maxRounds?: number;
    /** 提交后在画布上生成「决策确认单」节点（长流程开工前的问卷）。 */
    recordDecision?: boolean;
};
/** 问卷答案整理成的决策确认单：标题与 Markdown 正文。 */
export type CloudAgentDecisionRecord = { title: string; markdown: string };
export type CloudAgentFormAnswer = {
    type: "form_answer";
    questionId?: string;
    answers: Record<string, string | string[]>;
    displayAnswers?: Record<string, string | string[]>;
    fieldTitles?: Record<string, string>;
    skippedFields?: string[];
    useRecommendedDefaults?: boolean;
    additionalNotes?: string;
    /** 已写入画布的决策确认单节点 ID，Agent 后续以它为准。 */
    decisionNodeId?: string;
};
export type CloudAgentChatMessage = {
    id: string;
    role: "user" | "assistant" | "system" | "tool" | "error";
    title?: string;
    text: string;
    errorSeverity?: "warning" | "error";
    streaming?: boolean;
    reasoning?: boolean;
    /**
     * 本轮最终答复（服务端收尾闸门的结论）。false 表示这是过程正文——模型边做边说的那一段，
     * 不是结论：运行还在继续，或者这次收尾被闸门拦下了。缺省按 true 处理（老后端没有这个字段）。
     * 界面不再为它单独出角标（用户口径），但标记仍如实保存。
     */
    final?: boolean;
    planItems?: CloudAgentPlanItem[];
    /** 运行已进入终态，但计划项仍未全部完成；用于历史恢复时停止显示 loading。 */
    planTerminal?: boolean;
    /** 批量生成进度（media_batch_progress 合并结果），由输入区上方的批次进度条渲染。 */
    mediaBatch?: CloudAgentMediaBatchProgress;
    question?: CloudAgentUserQuestion;
    formAnswer?: CloudAgentFormAnswer;
    /** 上下文压缩状态；数值只展示 Pi SDK 实际提供的估计值。 */
    compaction?: { status: "pending" | "completed" | "failed" | "aborted"; compactionId?: string; tokensBefore?: number; estimatedTokensAfter?: number; reason?: string; errorMessage?: string };
    meta?: string;
    detail?: unknown;
    attachments?: CloudAgentChatAttachment[];
    canvasReferenceNodeId?: string;
    interjection?: CloudAgentInterjectionState;
    /** Agent 修改了长期记忆：applied 可撤销，pending 等用户在设置里确认。 */
    memoryUpdate?: CloudAgentMemoryUpdate;
    /** Agent 推荐安装的技能市场技能；安装与否由用户决定。 */
    skillSuggestion?: CloudAgentSkillSuggestion;
};

export type CloudAgentMemoryUpdate = {
    revisionId: string;
    status: "applied" | "pending";
    summary: string;
    changes: Array<{ kind: "add" | "replace" | "remove"; section: string; before?: string; after?: string }>;
};

export type CloudAgentSkillSuggestion = {
    reason: string;
    skills: Array<{ skillId: string; name: string; summary?: string; tag?: string }>;
};

/**
 * 助手正文的收尾语义（工作项 A）：final=false 是过程说明，true / 缺省是结论。
 * 缺省按"结论"处理是为了兼容升级前的后端事件——那时所有正文都按最终正文展示。
 */
export function agentAssistantFinality(payload: Record<string, unknown>): boolean {
    return payload.final !== false;
}

/**
 * 服务端控制消息（例如运行时的收尾闸门 `completion_blocked`）在时间线里的表示：
 * 它是服务端说明，不是用户发言，所以走 system 行——绝不能渲染成真人 user 气泡。
 */
export function agentControlMessage(id: string, text: string, meta?: string): CloudAgentChatMessage {
    return { id, role: "system", text, meta };
}

const AGENT_FORM_FIELD_LABELS: Record<string, string> = {
    genre: "题材",
    aspectRatio: "画幅",
    style: "画风",
    visualStyle: "画风",
    comedyStyle: "喜剧风格",
    projectType: "项目类型",
    model: "模型",
    notes: "补充说明",
};

const AGENT_FORM_VALUE_LABELS: Record<string, string> = {
    costume_time_travel: "古装穿越",
    absurd: "荒诞",
};

function formAnswerRecord(value: unknown): Record<string, string | string[]> | undefined {
    if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
    const entries: Record<string, string | string[]> = {};
    for (const [key, item] of Object.entries(value)) {
        if (typeof item === "string" && item.trim()) entries[key] = item;
        if (Array.isArray(item)) {
            const values = item.filter((entry): entry is string => typeof entry === "string" && Boolean(entry.trim()));
            if (values.length) entries[key] = values;
        }
    }
    return Object.keys(entries).length ? entries : undefined;
}

export function parseCloudAgentFormAnswer(value: string): CloudAgentFormAnswer | undefined {
    try {
        const parsed: unknown = JSON.parse(value);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) || (parsed as { type?: unknown }).type !== "form_answer") return undefined;
        const record = parsed as Record<string, unknown>;
        if (!record.answers || typeof record.answers !== "object" || Array.isArray(record.answers)) return undefined;
        const answers = formAnswerRecord(record.answers) || {};
        return {
            type: "form_answer",
            questionId: typeof record.questionId === "string" ? record.questionId : undefined,
            answers,
            displayAnswers: formAnswerRecord(record.displayAnswers),
            fieldTitles:
                record.fieldTitles && typeof record.fieldTitles === "object" && !Array.isArray(record.fieldTitles)
                    ? Object.fromEntries(Object.entries(record.fieldTitles).filter((entry): entry is [string, string] => typeof entry[1] === "string"))
                    : undefined,
            skippedFields: Array.isArray(record.skippedFields) ? record.skippedFields.filter((item): item is string => typeof item === "string") : [],
            useRecommendedDefaults: record.useRecommendedDefaults === true,
            additionalNotes: typeof record.additionalNotes === "string" ? record.additionalNotes : undefined,
        };
    } catch {
        return undefined;
    }
}

function agentFormFieldLabel(key: string, fieldTitles?: Record<string, string>) {
    return fieldTitles?.[key] || AGENT_FORM_FIELD_LABELS[key] || key.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/_/g, " ");
}

function agentFormValueLabel(value: string) {
    return AGENT_FORM_VALUE_LABELS[value] || value.replace(/_/g, " ");
}

function AgentFormAnswerCard({ answer, theme }: { answer: CloudAgentFormAnswer; theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    const values = answer.displayAnswers && Object.keys(answer.displayAnswers).length ? answer.displayAnswers : answer.answers;
    const entries = Object.entries(values).filter(([, value]) => (Array.isArray(value) ? value.length > 0 : value.trim()));
    return (
        <div className="agent-form-answer-card" style={{ color: theme.node.text }}>
            <div className="agent-form-answer-heading">已确认创作方向</div>
            {answer.useRecommendedDefaults ? <div className="agent-form-answer-note">已采用推荐方案</div> : null}
            {entries.length ? (
                <div className="agent-form-answer-list">
                    {entries.map(([key, value]) => (
                        <div className="agent-form-answer-row" key={key}>
                            <span className="agent-form-answer-label">{agentFormFieldLabel(key, answer.fieldTitles)}</span>
                            <span className="agent-form-answer-value">{answer.displayAnswers?.[key] || (Array.isArray(value) ? value.map(agentFormValueLabel).join("、") : agentFormValueLabel(value))}</span>
                        </div>
                    ))}
                    {answer.additionalNotes ? (
                        <div className="agent-form-answer-row">
                            <span className="agent-form-answer-label">补充说明</span>
                            <span className="agent-form-answer-value">{answer.additionalNotes}</span>
                        </div>
                    ) : null}
                </div>
            ) : answer.additionalNotes ? (
                <div className="agent-form-answer-row">
                    <span className="agent-form-answer-label">补充说明</span>
                    <span className="agent-form-answer-value">{answer.additionalNotes}</span>
                </div>
            ) : (
                <div className="agent-form-answer-note">已确认，按推荐方案继续</div>
            )}
        </div>
    );
}

/**
 * 类别的图标语言：清单用节点网格（读到存在与规模）、信息用文档、画面用眼睛（图片字节真的
 * 交给了模型）、创建用加号方块、写画布用笔尖；未登记的工具走中性的滑杆。
 */
function agentToolCategoryIcon(toolName: string, category: AgentToolCategory, retry = false) {
    return agentActivityGlyph(category, { canvasInventory: isAgentCanvasReadTool(toolName), retry });
}

export type CloudAgentQuickAction = { label: string; prompt: string };

/**
 * Compatibility helper for callers that still use the old quick-action name.
 * Numbered prose only becomes interactive when the shared parser confirms an
 * explicit choice prompt and a complete trailing option list.
 */
export function extractCloudAgentQuickActions(text: string): CloudAgentQuickAction[] {
    const parsed = extractAgentReplyOptions(text);
    return parsed?.options.map((option) => ({ label: option.text, prompt: option.text })) || [];
}

const WORKING_TEXT = "正在处理";
const AGENT_NODE_LINK_PREFIX = "#agent-node:";
const AGENT_NODE_TYPE_LABELS: Record<string, string> = {
    image: "图片节点",
    video: "视频节点",
    audio: "音频节点",
    text: "文本节点",
    script: "脚本节点",
    drawing: "绘图节点",
    config: "工作流节点",
    frame: "画框节点",
    markdown: "Markdown 节点",
    svg: "SVG 节点",
    html: "HTML 节点",
    panorama: "全景节点",
    compare: "对比节点",
    chart: "图表节点",
    colorgrade: "调色节点",
    "media-conversion": "转码节点",
    "batch-table": "批量表节点",
};
const AGENT_NODE_TYPE_PREFIXES = Object.keys(AGENT_NODE_TYPE_LABELS).sort((left, right) => right.length - left.length);
const BUILTIN_AGENT_NODE_ID_PATTERN = "(?:image|video|audio|text|script|drawing|config|frame|markdown|svg|html|panorama|compare|chart|colorgrade|media-conversion|batch-table)-[A-Za-z0-9][A-Za-z0-9_-]*";

function escapeAgentNodePattern(value: string) {
    return value.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
}

function agentNodeTypeLabel(nodeId: string, reference?: CanvasResourceReference) {
    // 角色卡底层是 text 节点，sourceType 会是 text；按资源 kind 先识别，避免报成"文本节点"。
    if (reference?.kind === "character") return "角色卡";
    const sourceType = String(reference?.sourceType || "");
    if (sourceType && AGENT_NODE_TYPE_LABELS[sourceType]) return AGENT_NODE_TYPE_LABELS[sourceType];
    const prefix = AGENT_NODE_TYPE_PREFIXES.find((candidate) => nodeId.startsWith(`${candidate}-`));
    return (prefix && AGENT_NODE_TYPE_LABELS[prefix]) || (reference?.kind ? `${reference.kind} 节点` : "画布节点");
}

function agentNodeLinkLabel(nodeId: string, reference?: CanvasResourceReference) {
    const kindLabel = agentNodeTypeLabel(nodeId, reference);
    const title = (reference?.title || reference?.label || "").replace(/\s+/gu, " ").trim();
    return title ? `${kindLabel} · ${title}` : kindLabel;
}

function escapeAgentMarkdownLinkText(value: string) {
    return value.replace(/[\\[\]]/gu, "\\$&");
}

function createAgentNodeLink(nodeId: string, reference?: CanvasResourceReference) {
    return `[${escapeAgentMarkdownLinkText(agentNodeLinkLabel(nodeId, reference))}](${AGENT_NODE_LINK_PREFIX}${encodeURIComponent(nodeId)})`;
}

/**
 * Replace internal canvas node IDs in assistant Markdown with semantic links.
 * Fenced code is left untouched, while the historical "新节点 ID" wording is
 * shortened so the assistant exposes a node card instead of an implementation ID.
 */
export function rewriteAgentNodeLinks(text: string, references: CanvasResourceReference[] = []) {
    if (!text) return text;

    const referenceByNodeId = new Map(references.filter((reference) => reference.nodeId).map((reference) => [reference.nodeId, reference]));
    const exactNodeIds = [...referenceByNodeId.keys()].sort((left, right) => right.length - left.length).map(escapeAgentNodePattern);
    const nodeIdPattern = exactNodeIds.length ? `(?:${exactNodeIds.join("|")}|${BUILTIN_AGENT_NODE_ID_PATTERN})` : BUILTIN_AGENT_NODE_ID_PATTERN;
    const nodeTokenPattern = new RegExp(`(?<![A-Za-z0-9_-])(?:\\x60(${nodeIdPattern})\\x60|(${nodeIdPattern}))(?![A-Za-z0-9_-])`, "gu");
    const newNodePrefixPattern = /(新节点|节点|新建节点)\s*ID(?=\s*[：:])/gu;
    let inFence = false;

    return text
        .split(/(\r?\n)/u)
        .map((part) => {
            if (/^\r?\n$/u.test(part)) return part;
            const fence = /^\s{0,3}(`{3,}|~{3,})/u.test(part);
            if (fence) {
                inFence = !inFence;
                return part;
            }
            if (inFence) return part;

            const normalized = part.replace(newNodePrefixPattern, "$1");
            return normalized.replace(nodeTokenPattern, (match, backtickedId: string | undefined, plainId: string | undefined) => {
                const nodeId = backtickedId || plainId;
                return nodeId ? createAgentNodeLink(nodeId, referenceByNodeId.get(nodeId)) : match;
            });
        })
        .join("");
}

function agentNodeIdFromHref(href?: string) {
    if (!href?.startsWith(AGENT_NODE_LINK_PREFIX)) return null;
    try {
        const nodeId = decodeURIComponent(href.slice(AGENT_NODE_LINK_PREFIX.length));
        return nodeId || null;
    } catch {
        return null;
    }
}

function createAgentMessageMarkdownComponents(references: CanvasResourceReference[], onFocusNode?: (nodeId: string) => void): Components {
    const referenceByNodeId = new Map(references.filter((reference) => reference.nodeId).map((reference) => [reference.nodeId, reference]));
    return {
        a: ({ children, href, className, ...props }) => {
            const nodeId = agentNodeIdFromHref(href);
            if (!nodeId) {
                return (
                    <a {...props} href={href} className={`ai-message-markdown-link ${className || ""}`.trim()} target="_blank" rel="noreferrer">
                        {children}
                    </a>
                );
            }

            const reference = referenceByNodeId.get(nodeId);
            const title = reference?.title || reference?.label || "画布节点";
            const previewUrl = reference?.previewUrl;
            return (
                <a
                    {...props}
                    href={href}
                    className="agent-message-node-link"
                    data-agent-node-id={nodeId}
                    aria-label={`定位到画布中的${title}`}
                    title={`定位到画布中的${title}`}
                    onClick={(event) => {
                        event.preventDefault();
                        onFocusNode?.(nodeId);
                    }}
                >
                    {previewUrl ? (
                        <img className="agent-message-node-link-preview" src={previewUrl} alt="" loading="lazy" />
                    ) : (
                        <span className="agent-message-node-link-icon" aria-hidden="true">
                            <CircleDot className="size-3.5" />
                        </span>
                    )}
                    <span className="agent-message-node-link-copy">
                        <span className="agent-message-node-link-kind">{agentNodeTypeLabel(nodeId, reference)}</span>
                        <span className="agent-message-node-link-title">{reference?.title || reference?.label || children}</span>
                    </span>
                </a>
            );
        },
    };
}

// 面板输入、流式输出都会让对话列表重渲染；消息组件 memo 后，只有自己的消息或展示参数变了才重新解析 Markdown。
export const AgentChatMessage = memo(function AgentChatMessage({
    item,
    assistantName,
    theme,
    references = EMPTY_REFERENCES,
    isStreaming = false,
    retrying = false,
    onRejectTool,
    onApproveTool,
    onRetry,
    onFocusNode,
    onUndo,
    undoStates,
    onWithdrawInterjection,
    withdrawing = false,
    onRequeueInterjection,
    replyOptions,
    onReplyOption,
    replyOptionsDisabled = false,
    ecommerceMode = false,
}: {
    item: CloudAgentChatMessage;
    assistantName?: string;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    references?: CanvasResourceReference[];
    isStreaming?: boolean;
    retrying?: boolean;
    onRejectTool?: (id: string) => void;
    onApproveTool?: (id: string) => void;
    onRetry?: () => void;
    onFocusNode?: (nodeId: string) => void;
    onUndo?: (target: AgentCanvasUndoTarget) => void;
    undoStates?: Record<string, AgentCanvasUndoState>;
    onWithdrawInterjection?: (messageId: string) => void;
    withdrawing?: boolean;
    /** 未送达的插话：作为下一轮发送，或放回队列后编辑。 */
    onRequeueInterjection?: (messageId: string, mode: "send" | "edit") => void;
    /** 只给最后一条、还没被回复的 Agent 消息：末尾编号选项改为可点击卡片。 */
    replyOptions?: AgentReplyOptions | null;
    onReplyOption?: (text: string) => void;
    replyOptionsDisabled?: boolean;
    /** 电商画布不展示服务端返回的技能推荐卡片。 */
    ecommerceMode?: boolean;
}) {
    const isUser = item.role === "user";
    const reducedMotion = useReducedMotion();
    const isSystem = item.role === "system";
    const formAnswer = item.formAnswer ?? (isUser ? parseCloudAgentFormAnswer(item.text) : undefined);
    const markdownComponents = useMemo(() => createAgentMessageMarkdownComponents(references, onFocusNode), [onFocusNode, references]);
    // SSE already batches text updates and yields during canvas gestures. A second
    // typewriter loop would repeatedly parse Markdown between those batches.
    const showReplyOptions = Boolean(replyOptions && onReplyOption && item.role === "assistant" && !isStreaming);
    const statusCard = useMemo(() => (item.role === "assistant" && !isStreaming ? parseAgentStatusCard(item.text) : null), [item.role, isStreaming, item.text]);
    const agentMarkdownText = useMemo(() => {
        if (showReplyOptions && replyOptions) return rewriteAgentNodeLinks(replyOptions.body, references);
        const assistantBody = humanizeAgentText(statusCard ? [statusCard.before, statusCard.after].filter(Boolean).join("\n\n") : item.text);
        return rewriteAgentNodeLinks(assistantBody, references);
    }, [showReplyOptions, replyOptions, statusCard, item.text, references]);
    const canvasReference = item.canvasReferenceNodeId ? references.find((reference) => reference.nodeId === item.canvasReferenceNodeId) : undefined;
    const userCanvasMarkdown = canvasReference ? item.text.replace("此图", createAgentNodeLink(canvasReference.nodeId, canvasReference)) : item.text;
    const errorTone = item.errorSeverity === "warning" ? "warning" : "error";
    const color = theme.node.text;
    if (item.reasoning) {
        return <AgentActivityFeed items={[item]} theme={theme} live={isStreaming} />;
    }
    if (item.compaction) {
        const compactionIcon =
            item.compaction.status === "pending" ? (
                <LoaderCircle className="size-3 animate-spin" />
            ) : item.compaction.status === "completed" ? (
                <FoldVertical className="size-3" />
            ) : item.compaction.status === "aborted" ? (
                <XCircle className="size-3" />
            ) : (
                <CircleAlert className="size-3" />
            );
        return (
            <div className="agent-status-message agent-status-message--compaction flex items-start gap-2 text-xs">
                <AgentTimelineMarker theme={theme} tone={item.compaction.status === "failed" ? "warning" : "muted"} icon={compactionIcon} />
                <div className="min-w-0 flex-1 py-0.5 leading-5" style={{ color: theme.node.muted }}>
                    {item.compaction.status === "pending" ? (
                        <>
                            <span className="font-medium">压缩中</span>
                            <span className="ml-2 opacity-75">上下文已超过服务端压缩阈值，已暂停本轮执行并压缩历史（保留用户提示摘要、操作记录、未完成任务、当前工作、设计决策、限制和偏好），压完会从压缩后的上下文继续。</span>
                        </>
                    ) : item.compaction.status === "completed" ? (
                        <span className="font-medium">{item.text}</span>
                    ) : (
                        <span className="font-medium">{item.text || item.compaction.errorMessage || (item.compaction.status === "aborted" ? "上下文压缩已取消" : "上下文压缩失败")}</span>
                    )}
                </div>
            </div>
        );
    }
    if (item.memoryUpdate) return <AgentMemoryUpdateCard update={item.memoryUpdate} theme={theme} />;
    if (item.skillSuggestion && !ecommerceMode) return <AgentSkillSuggestionCard suggestion={item.skillSuggestion} theme={theme} />;
    if (isSystem) {
        return (
            <div className="agent-status-message agent-status-message--system flex items-start gap-2 text-xs">
                <AgentTimelineMarker theme={theme} tone="muted" icon={<Info className="size-3" />} />
                <div className="min-w-0 flex-1 py-0.5 leading-5" style={{ color: theme.node.muted }}>
                    {item.text}
                    {item.meta ? <span className="ml-2 opacity-60">{item.meta}</span> : null}
                </div>
            </div>
        );
    }
    if (item.role === "tool") {
        if (objectField(item.detail, "status") === "pending") return <AgentPendingToolCard summary={item.text} detail={item.detail} theme={theme} onReject={() => onRejectTool?.(item.id)} onApprove={() => onApproveTool?.(item.id)} />;
        return (
            <div className="flex min-w-0 items-start">
                <AgentToolCard title={item.title || "工具调用"} text={item.text} detail={item.detail} theme={theme} references={references} onFocusNode={onFocusNode} onUndo={onUndo} undoStates={undoStates} />
            </div>
        );
    }
    if (item.role === "error") {
        const title = item.title || (errorTone === "warning" ? "Agent 正在重试" : "Agent 暂时无法继续");
        const { description, diagnosticId } = agentErrorContent(item.text, title);
        return (
            <motion.div className="agent-error-reveal" initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} transition={{ duration: reducedMotion ? 0 : 0.2, ease: "easeOut" }}>
                <div className={`agent-status-message agent-status-message--${errorTone} agent-error-message`}>
                    <span className="agent-error-icon" aria-hidden="true">
                        <CircleAlert className="size-3.5" />
                    </span>
                    <div className="min-w-0 flex-1">
                        <div className="agent-error-header" role="status">
                            <span className="agent-error-title">{title}</span>
                            {onRetry ? (
                                <Button
                                    type="text"
                                    size="small"
                                    className="agent-error-retry"
                                    icon={retrying ? <LoaderCircle className="size-3.5 animate-spin" /> : <RotateCcw className="size-3.5" />}
                                    disabled={retrying}
                                    onClick={onRetry}
                                    title="用同样的内容重新发起一轮（会重新计费）"
                                >
                                    {retrying ? "重试中" : "重试本轮"}
                                </Button>
                            ) : null}
                        </div>
                        {description ? <p className="agent-error-detail">{description}</p> : null}
                        {item.meta ? <p className="agent-error-meta">{item.meta}</p> : null}
                        {diagnosticId ? (
                            <details className="agent-error-diagnostics">
                                <summary>
                                    <ChevronDown className="size-3" aria-hidden="true" />
                                    诊断信息
                                </summary>
                                <div className="agent-error-diagnostics-body">
                                    <p>如反复出现，请将诊断号反馈给管理员。</p>
                                    <code>{diagnosticId}</code>
                                </div>
                            </details>
                        ) : null}
                    </div>
                </div>
            </motion.div>
        );
    }
    const copyable = !isStreaming && !formAnswer && Boolean(item.text.trim()) && (isUser || item.role === "assistant");
    const author = item.role === "assistant" ? assistantName : undefined;
    return (
        <div className={`agent-message-row flex items-start gap-3 ${isUser ? "justify-end" : "justify-start"}`} data-agent-role={item.role} data-agent-interjection={item.interjection || undefined} role={author ? "group" : undefined} aria-label={author}>
            <div className={`flex min-w-0 max-w-full flex-col ${isUser ? "items-end" : "flex-1 items-stretch"}`}>
                <div className={`agent-message-body min-w-0 text-sm leading-6 ${isUser ? "agent-message-user px-3 py-2 text-left" : "max-w-full text-left"}`} style={{ color }}>
                    {item.interjection ? (
                        <span className="mb-1 inline-flex flex-wrap items-center justify-end gap-2">
                            <span
                                className="inline-flex items-center rounded-full px-2 py-[1px] text-[var(--fs-label)] leading-4"
                                style={item.interjection === "undelivered" ? { background: `${theme.accent.danger}22`, color: theme.accent.danger } : { background: "rgba(255,255,255,0.16)", opacity: 0.72 }}
                            >
                                {agentInterjectionLabel(item.interjection)}
                            </span>
                            {item.interjection === "sent" && onWithdrawInterjection ? (
                                // 只撤回这句插话：不会停止本轮，也不会取消已提交的生成任务；原话回到排队队首。
                                <button
                                    type="button"
                                    className="agent-interjection-action"
                                    disabled={withdrawing}
                                    title="撤回到队列：这句不再送给本轮，回到排队队首；本轮继续运行，已提交的生成任务不受影响"
                                    aria-label="撤回这句插话"
                                    onClick={() => onWithdrawInterjection(item.id)}
                                >
                                    {withdrawing ? <LoaderCircle className="size-3 animate-spin" aria-hidden="true" /> : <CornerUpLeft className="size-3" aria-hidden="true" />}
                                    撤回到队列
                                </button>
                            ) : null}
                            {item.interjection === "undelivered" && onRequeueInterjection ? (
                                <>
                                    <button type="button" className="agent-interjection-action" title="把这句作为下一轮发送" aria-label="把这句未送达的插话作为下一轮发送" onClick={() => onRequeueInterjection(item.id, "send")}>
                                        作为下一轮发送
                                    </button>
                                    <button type="button" className="agent-interjection-action" title="放回队列并编辑" aria-label="编辑这句未送达的插话" onClick={() => onRequeueInterjection(item.id, "edit")}>
                                        编辑
                                    </button>
                                </>
                            ) : null}
                        </span>
                    ) : null}
                    {item.role === "assistant" ? (
                        <>
                            {statusCard ? <AgentStatusCard data={statusCard} /> : null}
                            {agentMarkdownText ? (
                                <AIMessageMarkdown className="agent-answer-prose" isStreaming={isStreaming} streamingAnimation="none" components={markdownComponents}>
                                    {agentMarkdownText}
                                </AIMessageMarkdown>
                            ) : null}
                            {showReplyOptions && replyOptions && onReplyOption ? <AgentReplyOptionCards options={replyOptions.options} disabled={replyOptionsDisabled} onSelect={(option) => onReplyOption(option.text)} /> : null}
                        </>
                    ) : isUser && canvasReference ? (
                        <AIMessageMarkdown className="text-left" components={markdownComponents}>
                            {userCanvasMarkdown}
                        </AIMessageMarkdown>
                    ) : formAnswer ? (
                        <AgentFormAnswerCard answer={formAnswer} theme={theme} />
                    ) : (
                        <AgentMessageText text={item.text} references={references} />
                    )}
                    {item.attachments?.length ? <AgentMessageAttachments attachments={item.attachments} /> : null}
                    {item.meta ? <div className="mt-1 text-[var(--fs-label)] opacity-45">{item.meta}</div> : null}
                </div>
                {copyable ? (
                    <div className="agent-message-footer">
                        {author ? (
                            <span className="agent-answer-signature" aria-hidden="true">
                                {author}
                            </span>
                        ) : null}
                        <AgentMessageCopyButton text={agentCopyText(item.text, references)} />
                    </div>
                ) : null}
            </div>
        </div>
    );
});
/** 写入剪贴板：优先用异步剪贴板接口；非 HTTPS 或权限被拒时退回隐藏文本框加 execCommand。 */
async function writeClipboardText(text: string) {
    if (navigator.clipboard?.writeText) {
        try {
            await navigator.clipboard.writeText(text);
            return true;
        } catch {
            // 继续尝试旧方法。
        }
    }
    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.cssText = "position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;pointer-events:none";
    document.body.append(area);
    area.select();
    try {
        return document.execCommand("copy");
    } catch {
        return false;
    } finally {
        area.remove();
    }
}
/** 消息下方的「复制」：悬停或键盘聚焦时出现，触屏常显；复制后按钮上显示「已复制」，不弹全局提示。 */
function AgentMessageCopyButton({ text }: { text: string }) {
    const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
    useEffect(() => {
        if (state === "idle") return;
        const timer = window.setTimeout(() => setState("idle"), 1600);
        return () => window.clearTimeout(timer);
    }, [state]);
    return (
        <div className="agent-message-actions">
            <button
                type="button"
                className="agent-message-action"
                aria-label="复制这条消息"
                onClick={(event) => {
                    const trigger = event.currentTarget;
                    void writeClipboardText(text).then((copied) => {
                        setState(copied ? "copied" : "failed");
                        // 旧方法会把焦点移到临时文本框，复制完放回按钮，键盘用户不丢位置。
                        if (document.activeElement !== trigger) trigger.focus({ preventScroll: true });
                    });
                }}
            >
                {state === "copied" ? <Check className="size-3" aria-hidden="true" /> : <Copy className="size-3" aria-hidden="true" />}
                <span aria-live="polite">{state === "copied" ? "已复制" : state === "failed" ? "复制失败" : "复制"}</span>
            </button>
        </div>
    );
}

const EMPTY_REFERENCES: CanvasResourceReference[] = [];

function agentInterjectionLabel(state: CloudAgentInterjectionState) {
    switch (state) {
        case "undelivered":
            return "插话未送达";
        case "withdrawn":
            return "插话已撤回";
        case "delivered":
            return "插话已送达";
        case "requeued":
            return "已转为下一轮";
        case "sending":
            return "插话 · 发送中";
        default:
            return "插话 · 等待送达";
    }
}

/** 操作段与推理段每次都由消息列表重新切出新数组；元素都没变就视为同一段，不重渲染。 */
function sameFeedProps<P extends { items: readonly CloudAgentChatMessage[] }>(previous: P, next: P) {
    const keys = Object.keys(next) as Array<keyof P>;
    if (keys.length !== Object.keys(previous).length) return false;
    return keys.every((key) => {
        if (key !== "items") return Object.is(previous[key], next[key]);
        return previous.items === next.items || (previous.items.length === next.items.length && previous.items.every((item, index) => item === next.items[index]));
    });
}

/** 最新一段推理的首个非空行，去掉 Markdown 标记，供收起态单行预览。 */
function agentReasoningPreview(items: readonly CloudAgentChatMessage[]) {
    for (let index = items.length - 1; index >= 0; index -= 1) {
        const line = items[index].text
            .split(/\r?\n/u)
            .map((value) => value.replace(/^[#>*\-\s]+|\*\*|`/gu, "").trim())
            .find(Boolean);
        if (line) return line.length > 160 ? `${line.slice(0, 160)}…` : line;
    }
    return "";
}

/**
 * 推理是辅助信息，不应与正文和工具输出争夺主视觉。一个事件流里的连续摘要
 * 合并成一个入口，默认收起；需要排查时再展开查看完整内容。
 */
export const AgentReasoningFeed = memo(function AgentReasoningFeed({ items, theme, live = true }: { items: CloudAgentChatMessage[]; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; live?: boolean }) {
    const streaming = live && items.some((item) => item.streaming);
    const text = items
        .map((item) => item.text.trim())
        .filter(Boolean)
        .join("\n\n");
    // 收起态用最新一段思考的首行做预览：一排"模型思考"空标题看不出每次在想什么。
    const preview = agentReasoningPreview(items);
    const countLabel = !streaming && items.length > 1 ? `${items.length} 段` : "";
    return (
        <details className={`agent-activity agent-reasoning${streaming ? " is-live" : ""}`} data-agent-tone="think" style={{ "--agent-reasoning-accent": theme.accent.primary } as CSSProperties}>
            <summary className="agent-activity-row">
                <span className="agent-activity-glyph" aria-hidden="true">
                    <AgentThinkGlyph />
                </span>
                <span className="agent-activity-title">{streaming ? "正在思考" : "思考过程"}</span>
                {preview ? <span className="agent-activity-detail agent-reasoning-preview">{preview}</span> : null}
                {countLabel ? <span className="agent-activity-meta">{countLabel}</span> : null}
                <AgentChevronGlyph className="agent-activity-chevron" />
            </summary>
            <div className="agent-activity-body agent-reasoning-content" data-canvas-wheel-scroll>
                <div className="agent-reasoning-text">{text || (streaming ? "正在整理思路…" : "暂无可展示的推理摘要")}</div>
            </div>
        </details>
    );
}, sameFeedProps);

function AgentMessageText({ text, references }: { text: string; references: CanvasResourceReference[] }) {
    const parts = splitAgentMessageMentions(text, references);
    return (
        <div className="whitespace-pre-wrap break-words text-left">
            {parts.map((part, index) =>
                part.reference ? (
                    <span key={`${part.token}-${index}`} className="agent-message-mention" title={part.reference.title || part.reference.label}>
                        <span aria-hidden="true" className="agent-message-mention-icon">
                            {part.reference.kind === "skill" ? <Blocks className="inline-block size-[1em] align-[-0.125em]" /> : "@"}
                        </span>
                        <span>{part.reference.label}</span>
                    </span>
                ) : (
                    <span key={`${part.text}-${index}`}>{part.text}</span>
                ),
            )}
        </div>
    );
}

type AgentMessageMentionPart = { text: string; token?: string; reference?: CanvasResourceReference };

function splitAgentMessageMentions(text: string, references: CanvasResourceReference[]): AgentMessageMentionPart[] {
    if (!text) return [];
    const byToken = new Map<string, CanvasResourceReference>();
    references.forEach((reference) => {
        byToken.set(canvasResourceMentionTokenForAgentMessage(reference), reference);
        if (reference.kind === "skill" && reference.skill?.skillName) byToken.set(`@${reference.skill.skillName}`, reference);
    });
    return text.split(/(@\[[^\]]+\])/gu).map((part) => {
        const reference = byToken.get(part);
        if (reference) return { text: "", token: part, reference };
        // Never expose an internal Skill ID in the chat bubble when an old
        // conversation references a removed/unloaded Skill.
        if (/^@\[skill:[^\]]+\]$/u.test(part)) return { text: "技能包" };
        return { text: part };
    });
}

function canvasResourceMentionTokenForAgentMessage(reference: CanvasResourceReference) {
    if (reference.mentionToken) return reference.mentionToken;
    if (reference.kind === "skill" && reference.skill?.skillId) return `@[skill:${reference.skill.skillId}]`;
    if (reference.assetId) return `@[asset:${reference.assetId}]`;
    return `@[node:${reference.nodeId}]`;
}

export function AgentPendingToolCard({ summary, detail, theme, onReject, onApprove }: { summary: string; detail?: unknown; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; onReject?: () => void; onApprove?: () => void }) {
    const impact = agentImpactFromDetail(detail);
    const friendlySummary = friendlyAgentToolSummary(agentToolName("", detail), summary, detail, true);
    return (
        <div className="agent-status-message flex items-start gap-2">
            <AgentTimelineMarker theme={theme} tone="approval" icon={<CircleAlert className="size-3.5" />} />
            <div className="agent-pending-tool min-w-0 flex-1 rounded-lg border py-2 pl-3 pr-3" style={{ borderColor: "rgba(249,115,22,.22)", background: "rgba(249,115,22,.05)", color: theme.node.text }}>
                <div className="flex items-start gap-3">
                    <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2 text-[var(--fs-ui)] font-semibold leading-5">
                            <span>需要你的确认</span>
                            <span className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[var(--fs-label)] font-medium" style={{ color: "#f97316", background: "rgba(249,115,22,.1)" }}>
                                等待确认
                            </span>
                        </div>
                        <div className="mt-1 text-xs leading-5" style={{ color: theme.node.text }}>
                            {friendlySummary}
                        </div>
                    </div>
                </div>
                {impact?.operationCount ? (
                    <div className="mt-3 pt-1">
                        <div className="grid grid-cols-4 gap-1">
                            <ImpactMetric label="操作" value={impact.operationCount} theme={theme} />
                            <ImpactMetric label="涉及节点" value={impact.affectedNodeCount} theme={theme} />
                            <ImpactMetric label="删除" value={impact.destructiveCount} attention={impact.destructiveCount > 0} theme={theme} />
                            <ImpactMetric label="生成" value={impact.generationCount} attention={impact.generationCount > 0} theme={theme} />
                        </div>
                        {impact.items.length ? (
                            <div className="mt-3 space-y-2">
                                {impact.items.map((item, index) => (
                                    <div key={`${item}-${index}`} className="flex gap-2 text-xs leading-5" style={{ color: theme.node.muted }}>
                                        <span className="mt-2 size-1 shrink-0 rounded-full bg-current" />
                                        <span>{item}</span>
                                    </div>
                                ))}
                            </div>
                        ) : null}
                        {impact.warning ? <div className="mt-3 rounded-md bg-amber-500/[.08] px-2 py-2 text-xs leading-5 text-amber-700 dark:text-amber-300">{impact.warning}</div> : null}
                    </div>
                ) : null}
                {onReject || onApprove ? (
                    <div className="mt-2 flex gap-2">
                        <Button danger size="small" className="!h-8 flex-1" icon={<XCircle className="size-3.5" />} onClick={() => onReject?.()}>
                            暂不执行
                        </Button>
                        <Button size="small" className="!h-8 flex-1" icon={<CheckCircle2 className="size-3.5" />} style={{ borderColor: "rgba(22,163,74,.42)", color: "#16a34a", background: "transparent" }} onClick={() => onApprove?.()}>
                            确认执行
                        </Button>
                    </div>
                ) : null}
            </div>
        </div>
    );
}

function ImpactMetric({ label, value, attention = false, theme }: { label: string; value: number; attention?: boolean; theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return (
        <div className="px-1 py-1">
            <div className="text-[var(--fs-tiny)]" style={{ color: theme.node.muted }}>
                {label}
            </div>
            <div className="mt-0.5 text-sm font-semibold tabular-nums" style={{ color: attention ? "#d97706" : theme.node.text }}>
                {value}
            </div>
        </div>
    );
}

function agentImpactFromDetail(detail: unknown) {
    const impact = objectField(detail, "impact");
    if (!impact || typeof impact !== "object") return null;
    const value = impact as Partial<CloudAgentOperationImpact>;
    return {
        operationCount: Number(value.operationCount) || 0,
        affectedNodeCount: Number(value.affectedNodeCount) || 0,
        destructiveCount: Number(value.destructiveCount) || 0,
        generationCount: Number(value.generationCount) || 0,
        items: Array.isArray(value.items) ? value.items.filter((item): item is string => typeof item === "string") : [],
        warning: typeof value.warning === "string" ? value.warning : "",
    } satisfies CloudAgentOperationImpact;
}

export function AgentToolCard({
    title,
    text,
    detail,
    theme,
    references = [],
    onFocusNode,
    onUndo,
    undoStates,
}: {
    title: string;
    text: string;
    detail?: unknown;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    references?: CanvasResourceReference[];
    onFocusNode?: (nodeId: string) => void;
    onUndo?: (target: AgentCanvasUndoTarget) => void;
    undoStates?: Record<string, AgentCanvasUndoState>;
}) {
    const state = toolCardState(title, text, detail);
    const toolName = agentToolName(title, detail);
    const category = agentToolCategory(toolName, detail);
    const categoryLabel = agentToolCategoryLabel(toolName, category);
    const summary = friendlyAgentToolSummary(toolName, text, detail);
    const actions = agentCanvasActions(toolName, detail, references);
    const undoTarget = agentCanvasUndoTarget(detail);
    const undoState: AgentCanvasUndoState | undefined = objectField(detail, "undoStatus") === "undone" ? { status: "done" } : undoTarget ? undoStates?.[agentCanvasUndoKey(undoTarget)] : undefined;
    const isNodeRead = toolName === "canvas_get_state" && category === "read";
    const [readExpanded, setReadExpanded] = useState(false);
    const visibleActions = actions.slice(0, isNodeRead && !readExpanded ? 1 : 8);
    const collapsedReadNodeCount = isNodeRead ? Math.max(0, actions.length - visibleActions.length) : 0;
    const isPlain = !actions.length && !state.isError;
    const conciseError = text.length > 180 ? `${text.slice(0, 180)}…` : text;
    const retry = agentToolRetry(detail);
    const categoryIcon = agentToolCategoryIcon(toolName, category, Boolean(retry));
    const attempts = objectField(detail, "retryAttempts");
    if (retry && Array.isArray(attempts)) {
        // 标签本身已含"已恢复 / 未完成"，这里只补尝试次数，避免重复拼接状态词。
        const label = agentToolRetryLabel(retry);
        const progress = `${retry.attempt}/${retry.maxAttempts} 次尝试${retry.status === "recovered" ? "" : "未通过"}`;
        return (
            <details data-agent-tool-retry className="agent-tool-retry min-w-0 flex-1" data-agent-tone={retry.status === "recovered" ? "other" : "warning"}>
                <summary className="agent-tool-step">
                    <span className="agent-tool-step-glyph" aria-hidden="true">
                        {categoryIcon}
                    </span>
                    <span className="agent-tool-summary">{`${label} · ${progress}`}</span>
                    <AgentChevronGlyph className="agent-activity-chevron" />
                </summary>
                <ol className="agent-tool-retry-list" aria-label="自动纠正详情">
                    {(attempts as AgentToolRetryAttempt[]).map((attempt, index) => (
                        <li key={attempt.id}>
                            <span className="agent-tool-retry-index">{index + 1}</span>
                            <span className="min-w-0 whitespace-pre-wrap break-words">{attempt.text}</span>
                        </li>
                    ))}
                </ol>
            </details>
        );
    }
    const tone = state.isError ? "error" : state.label === "未生效" ? "warning" : category;
    return (
        <div data-agent-tool-card data-agent-tone={tone} className={`agent-tool-row agent-tool-row--${category}${isPlain ? " agent-tool-row--plain" : ""}${state.isError ? " is-error" : ""}`}>
            <div className="agent-tool-step">
                <span className="agent-tool-step-glyph" aria-hidden="true">
                    {categoryIcon}
                </span>
                <span className="sr-only">{categoryLabel}：</span>
                <span className="agent-tool-summary">{summary}</span>
                {state.label !== "已完成" ? <span className="agent-tool-label">{state.label}</span> : null}
            </div>
            <div className="agent-tool-extra min-w-0 break-words">
                {actions.length ? (
                    <div className="agent-tool-action-list">
                        {visibleActions.map((action) => (
                            <button
                                key={`${action.action}-${action.nodeId}`}
                                type="button"
                                data-agent-node-id={action.nodeId}
                                disabled={!onFocusNode}
                                onClick={() => onFocusNode?.(action.nodeId)}
                                aria-label={`在画布中定位${action.title}`}
                                className="agent-tool-action-link"
                            >
                                {agentCanvasActionLabel(action)}
                            </button>
                        ))}
                        {isNodeRead && (collapsedReadNodeCount > 0 || readExpanded) ? (
                            <button type="button" className="agent-tool-more" aria-expanded={readExpanded} onClick={() => setReadExpanded((current) => !current)}>
                                {readExpanded ? `收起其余 ${Math.max(0, actions.length - 1)} 个节点` : `另有 ${collapsedReadNodeCount} 个节点只是清单（未查看画面），展开查看`}
                            </button>
                        ) : null}
                    </div>
                ) : null}
                {state.isError && text && text !== summary ? <span className="agent-tool-note whitespace-pre-wrap">{conciseError}</span> : null}
                {state.isError && text.length > 180 ? (
                    <details className="agent-tool-note">
                        <summary className="cursor-pointer">查看完整错误详情</summary>
                        <p className="whitespace-pre-wrap break-words">{text}</p>
                    </details>
                ) : null}
                {state.isError && objectField(objectField(detail, "result"), "taskId") ? <span className="agent-tool-note break-all">任务 ID：{String(objectField(objectField(detail, "result"), "taskId"))}</span> : null}
                {undoState?.status === "error" ? (
                    <span className="agent-tool-note text-[var(--status-error)]" role="alert">
                        撤销失败：{undoState.error || "请检查画布状态后重试"}
                    </span>
                ) : null}
                {undoState?.status === "done" ? (
                    <span className="agent-tool-note text-[var(--status-success)]" role="status">
                        此步骤已撤销
                    </span>
                ) : null}
                {undoTarget && onUndo && undoState?.status !== "done" ? (
                    <Button
                        type="text"
                        size="small"
                        className="agent-tool-undo mt-1 !h-7 !px-2"
                        aria-label="撤销本次画布写入"
                        icon={undoState?.status === "pending" ? <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none" /> : <Undo2 className="size-3.5" />}
                        loading={undoState?.status === "pending"}
                        disabled={undoState?.status === "pending"}
                        onClick={() => onUndo?.(undoTarget)}
                    >
                        {undoState?.status === "pending" ? "撤销中" : undoState?.status === "error" ? "重新撤销" : "撤销这一步"}
                    </Button>
                ) : null}
            </div>
            {state.label === "已完成" ? <span className="sr-only">已完成</span> : null}
        </div>
    );
}

export const AgentActivityFeed = memo(function AgentActivityFeed({
    items,
    theme,
    references = EMPTY_REFERENCES,
    onInspect,
    onFocusNode,
    onUndo,
    undoStates,
    live = false,
    ecommerceMode = false,
}: {
    items: CloudAgentChatMessage[];
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    references?: CanvasResourceReference[];
    onInspect?: () => void;
    onFocusNode?: (nodeId: string) => void;
    onUndo?: (target: AgentCanvasUndoTarget) => void;
    undoStates?: Record<string, AgentCanvasUndoState>;
    live?: boolean;
    /** 连续工具记录展开后的消息也必须遵守电商画布的技能推荐隔离。 */
    ecommerceMode?: boolean;
}) {
    const [expanded, setExpanded] = useState(false);
    const reducedMotion = useReducedMotion();
    const listId = useId();
    const latest = items[items.length - 1];
    if (!latest) return null;
    const operations = items.filter((item) => item.role === "tool");
    if (operations.length && operations.every((item) => agentPageReceiptTools.has(agentToolName(item.title || "", item.detail)))) return <AgentPageTrail items={operations} />;
    const thoughts = items.length - operations.length;
    const failures = operations.filter(agentOperationFailed).length;
    const thinking = latest.reasoning === true;
    const failed = !thinking && agentOperationFailed(latest);
    const active = live && (thinking ? latest.streaming === true : !failed);
    const category = agentOperationCategory(latest);
    const toolName = agentToolName(latest.title || "工具执行", latest.detail);
    const retry = agentToolRetry(latest.detail);
    const title = thinking ? (active ? "正在思考" : "思考过程") : retry ? "自动纠正" : agentToolCategoryLabel(toolName, category);
    const preview = thinking ? "" : agentOperationSegmentLabel(operations);
    const searchOnly = !thinking && operations.length > 0 && toolName === "web_search";
    const counts = [operations.length > 0 && (searchOnly ? `${active ? "已" : "完成 "}${operations.length} 次搜索` : `${operations.length} 步操作`), thoughts > 0 && `${thoughts} 段思考`].filter(Boolean).join(" · ");
    return (
        <div className={`agent-activity${expanded ? " is-open" : ""}${active ? " is-live" : ""}`} data-agent-category={thinking ? "think" : category} data-agent-tone={failed ? "error" : thinking ? "think" : category}>
            <button
                type="button"
                className="agent-activity-row agent-operation-toggle"
                aria-expanded={expanded}
                aria-controls={expanded ? listId : undefined}
                onClick={() => {
                    if (!expanded) onInspect?.();
                    setExpanded(!expanded);
                }}
            >
                <span className="agent-activity-glyph" aria-hidden="true">
                    {thinking ? <AgentThinkGlyph /> : agentToolCategoryIcon(toolName, category, Boolean(retry))}
                </span>
                <span className={thinking || retry || !preview ? "agent-activity-title" : "sr-only"}>{title}</span>
                {preview ? (
                    <span className="agent-activity-detail" title={preview}>
                        {preview}
                    </span>
                ) : null}
                <span className="agent-activity-meta">{counts}</span>
                {failures > 0 ? <span className="agent-activity-failures">{failures} 步未完成</span> : null}
                <AgentChevronGlyph className="agent-activity-chevron" />
            </button>
            {expanded ? (
                <motion.ol id={listId} className="agent-operation-list" aria-label="按时间排列的工作记录" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: reducedMotion ? 0 : 0.15 }}>
                    {items.map((item) => (
                        <li key={item.id}>
                            {item.reasoning ? (
                                <div className="agent-tool-step" data-agent-tone="think">
                                    <span className="agent-tool-step-glyph" aria-hidden="true">
                                        <AgentThinkGlyph />
                                    </span>
                                    <div className="min-w-0">
                                        <span className="agent-thought-label">思考摘要</span>
                                        <div className="agent-reasoning-text" data-canvas-wheel-scroll>
                                            {item.text.trim() || (active && item === latest ? "正在整理思路…" : "暂无可展示的摘要")}
                                        </div>
                                    </div>
                                </div>
                            ) : (
                                <AgentChatMessage item={item} theme={theme} references={references} onFocusNode={onFocusNode} onUndo={onUndo} undoStates={undoStates} ecommerceMode={ecommerceMode} />
                            )}
                        </li>
                    ))}
                </motion.ol>
            ) : null}
        </div>
    );
}, sameFeedProps);

export function AgentWorkingMessage({ theme, label = WORKING_TEXT }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes]; label?: string }) {
    return (
        <div role="status" aria-live="polite" className="agent-working-indicator" style={{ color: theme.node.muted }}>
            <span className="agent-working-signal" aria-hidden="true">
                <span />
            </span>
            <span>{label}</span>
        </div>
    );
}

export function AgentPlanBar({
    items,
    theme,
    minimized,
    onToggle,
    terminal: runEnded = false,
    waitingUser = false,
}: {
    items: CloudAgentPlanItem[];
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    minimized: boolean;
    onToggle: () => void;
    terminal?: boolean;
    /** 本轮停在 ask_user 等用户拍板：清单是暂停，不是停止。 */
    waitingUser?: boolean;
}) {
    const doneCount = items.filter((entry) => entry.status === "done").length;
    const allDone = doneCount === items.length;
    const terminal = runEnded && !waitingUser;
    return (
        <div className="agent-plan-bar mx-3 mb-2 overflow-hidden rounded-xl" style={{ color: theme.node.text }}>
            <button type="button" className="flex w-full items-center gap-2 px-3 py-2 text-left focus-visible:outline focus-visible:outline-2" aria-expanded={!minimized} onClick={onToggle}>
                <ListChecks className="size-3.5 shrink-0" style={{ color: allDone ? "#429477" : theme.node.muted }} />
                <span className="text-xs font-semibold">本轮待办</span>
                <span className="text-[var(--fs-label)] tabular-nums opacity-50">
                    {doneCount}/{items.length}
                </span>
                {waitingUser && !allDone ? <span className="shrink-0 text-[var(--fs-label)] opacity-55">等待你确认后继续</span> : null}
                {terminal && !allDone ? <span className="shrink-0 text-[var(--fs-label)] opacity-55">本轮已结束，未完成项已停止</span> : null}
                <span className="min-w-0 flex-1" />
                <span className="shrink-0 text-[var(--fs-label)] opacity-50">{minimized ? "展开" : "收起"}</span>
                {minimized ? <ChevronDown className="size-3.5 shrink-0 opacity-50" /> : <ChevronUp className="size-3.5 shrink-0 opacity-50" />}
            </button>
            {minimized ? null : (
                <ul className="thin-scrollbar max-h-40 space-y-1 overflow-y-auto px-3 pb-2">
                    {items.map((entry) => {
                        const done = entry.status === "done";
                        const doing = entry.status === "doing";
                        const Icon = done ? CheckCircle2 : terminal ? CircleAlert : doing ? LoaderCircle : CircleDot;
                        return (
                            <li key={entry.id} className="flex min-w-0 items-start gap-2 text-xs">
                                <Icon
                                    className={doing && !terminal && !waitingUser ? "mt-1 size-3 shrink-0 animate-spin" : "mt-1 size-3 shrink-0"}
                                    style={{ color: done ? "#429477" : terminal ? theme.node.muted : doing ? theme.accent.primary : theme.node.muted }}
                                />
                                <span className={done ? "min-w-0 break-words line-through opacity-50" : terminal ? "min-w-0 break-words opacity-55" : "min-w-0 break-words"}>{entry.title}</span>
                            </li>
                        );
                    })}
                </ul>
            )}
        </div>
    );
}

const EMPTY_QUESTION_FIELDS: CloudAgentFormField[] = [];

/** 把问卷答案整理成画布上的「决策确认单」Markdown：按分组列出每项选择，附补充说明。 */
export function agentDecisionRecord(question: CloudAgentUserQuestion, displayAnswers: Record<string, string | string[]>, additionalNotes?: string): CloudAgentDecisionRecord {
    const lines = ["# 决策确认单", "", `> ${question.question}`, ""];
    let section = "";
    for (const field of question.fields || []) {
        if (field.section && field.section !== section) {
            section = field.section;
            lines.push(`## ${section}`, "");
        }
        const answer = displayAnswers[field.id];
        const text = Array.isArray(answer) ? answer.join("、") : answer;
        lines.push(`- **${field.title}**：${text?.trim() ? text : "未填写（由 Agent 按推荐处理）"}`);
    }
    if (additionalNotes?.trim()) lines.push("", "## 补充说明", "", additionalNotes.trim());
    const title = question.question.length > 40 ? `${question.question.slice(0, 40)}…` : question.question;
    return { title: `决策确认单 · ${title}`, markdown: lines.join("\n") };
}

export function AgentQuestionBar({
    question,
    theme,
    onAnswer,
    onRecordDecision,
    disabled = false,
}: {
    question: CloudAgentUserQuestion;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    onAnswer: (answer: string) => void;
    /** 问卷要求留档时，把决策确认单写进画布；返回新节点 ID（写入失败返回空）。 */
    onRecordDecision?: (record: CloudAgentDecisionRecord) => string | null | undefined;
    disabled?: boolean;
}) {
    const fields = question.fields || EMPTY_QUESTION_FIELDS;
    // 同一分组的字段排在一起，按分组首次出现的顺序；没有分组的字段保持原位。
    const orderedFields = useMemo(() => {
        const sections: string[] = [];
        for (const field of fields) if (field.section && !sections.includes(field.section)) sections.push(field.section);
        if (!sections.length) return fields;
        return [...fields.filter((field) => !field.section), ...sections.flatMap((section) => fields.filter((field) => field.section === section))];
    }, [fields]);
    const isForm = question.kind === "form" || fields.length > 0;
    const fieldDefaultValue = (field: CloudAgentFormField): string | string[] => {
        if (field.defaultValue !== undefined) {
            if (field.type === "multi_select") return Array.isArray(field.defaultValue) ? field.defaultValue : [field.defaultValue];
            return Array.isArray(field.defaultValue) ? field.defaultValue[0] || "" : field.defaultValue;
        }
        const recommended = field.options?.filter((option) => option.recommended).map((option) => option.id || option.label) || [];
        if (field.type === "multi_select") return recommended;
        return recommended[0] || "";
    };
    const [values, setValues] = useState<Record<string, string | string[]>>(() => Object.fromEntries(fields.map((field) => [field.id, fieldDefaultValue(field)])));
    const [customFields, setCustomFields] = useState<Record<string, boolean>>({});
    const [additionalNotes, setAdditionalNotes] = useState("");
    const [validation, setValidation] = useState("");
    const fieldsScrollRef = useRef<HTMLDivElement>(null);
    const fieldsContentRef = useRef<HTMLDivElement>(null);
    const [scrollEdges, setScrollEdges] = useState({ above: false, below: false });
    const updateScrollEdges = useCallback(() => {
        const el = fieldsScrollRef.current;
        if (!el) return;
        const above = el.scrollTop > 1;
        const below = el.scrollTop + el.clientHeight < el.scrollHeight - 1;
        setScrollEdges((previous) => (previous.above === above && previous.below === below ? previous : { above, below }));
    }, []);
    useEffect(() => {
        const el = fieldsScrollRef.current;
        if (!el) return;
        el.scrollTop = 0;
        updateScrollEdges();
        if (typeof ResizeObserver === "undefined") return;
        const observer = new ResizeObserver(updateScrollEdges);
        observer.observe(el);
        if (fieldsContentRef.current) observer.observe(fieldsContentRef.current);
        return () => observer.disconnect();
    }, [question.questionId, isForm, updateScrollEdges]);

    useEffect(() => {
        setValues(Object.fromEntries(fields.map((field) => [field.id, fieldDefaultValue(field)])));
        setCustomFields({});
        setAdditionalNotes("");
        setValidation("");
    }, [question.questionId, fields]);

    const submitForm = (useDefaults = false) => {
        const answers = useDefaults ? Object.fromEntries(fields.map((field) => [field.id, fieldDefaultValue(field)])) : values;
        const missing = fields.find((field) => {
            const value = answers[field.id];
            const empty = Array.isArray(value) ? value.length === 0 : !String(value || "").trim();
            return field.required && (empty || value === "other");
        });
        if (missing) {
            setValidation(`请填写“${missing.title}”`);
            const field = Array.from(fieldsScrollRef.current?.querySelectorAll<HTMLElement>("[data-agent-field-id]") || []).find((element) => element.dataset.agentFieldId === missing.id);
            field?.scrollIntoView({ block: "nearest" });
            field?.querySelector<HTMLElement>("input, textarea, button")?.focus({ preventScroll: true });
            return;
        }
        setValidation("");
        const displayAnswers: Record<string, string | string[]> = {};
        for (const field of fields) {
            const rawValue = answers[field.id];
            if (Array.isArray(rawValue)) {
                const selected = rawValue.map((value) => String(value).trim()).filter(Boolean);
                if (selected.length) {
                    displayAnswers[field.id] = selected.map((value) => field.options?.find((item) => (item.id || item.label) === value)?.label || value);
                }
                continue;
            }
            const value = String(rawValue || "").trim();
            if (!value || value === "other") continue;
            const option = field.options?.find((item) => (item.id || item.label) === value);
            displayAnswers[field.id] = option?.label || value;
        }
        const fieldTitles = Object.fromEntries(fields.map((field) => [field.id, field.title]));
        const decisionNodeId = question.recordDecision && onRecordDecision ? onRecordDecision(agentDecisionRecord({ ...question, fields: orderedFields }, displayAnswers, additionalNotes)) || undefined : undefined;
        onAnswer(
            JSON.stringify({
                type: "form_answer",
                questionId: question.questionId,
                answers,
                displayAnswers,
                fieldTitles,
                skippedFields: fields.filter((field) => !String(answers[field.id] || "").trim()).map((field) => field.id),
                useRecommendedDefaults: useDefaults,
                additionalNotes: additionalNotes.trim() || undefined,
                decisionNodeId,
            }),
        );
    };

    const stop = (event: SyntheticEvent) => {
        event.stopPropagation();
    };
    const updateValue = (field: CloudAgentFormField, value: string) => {
        setValues((current) => {
            if (field.type !== "multi_select") return { ...current, [field.id]: value };
            const selected = Array.isArray(current[field.id]) ? (current[field.id] as string[]) : [];
            return { ...current, [field.id]: selected.includes(value) ? selected.filter((item) => item !== value) : [...selected, value] };
        });
        if (field.allowCustom && value === "other") setCustomFields((current) => ({ ...current, [field.id]: true }));
    };

    const scrollable = scrollEdges.above || scrollEdges.below;
    return (
        <div className="agent-question-bar mx-3 mb-2 rounded-xl" style={{ color: theme.node.text }} data-canvas-no-zoom data-canvas-wheel-scroll>
            <div className="flex items-start gap-2 px-3 pt-2">
                <HelpCircle className="mt-[1px] size-3.5 shrink-0" style={{ color: theme.accent.primary }} />
                <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-x-2 text-[var(--fs-label)] opacity-55">
                        <span>{question.round && question.maxRounds ? `确认 ${question.round}/${question.maxRounds}` : isForm ? "需求确认" : "需要确认"}</span>
                        {scrollable ? <span>{scrollEdges.below ? "下方还有更多选项" : "已到表单底部"}</span> : null}
                    </div>
                    <div className="text-xs font-semibold leading-5 wrap-anywhere">{question.question}</div>
                </div>
                {scrollable ? (
                    <div className="agent-question-scroll-controls" role="group" aria-label="表单滚动">
                        <button type="button" aria-label="向上查看表单" disabled={!scrollEdges.above} onClick={() => fieldsScrollRef.current?.scrollBy({ top: -Math.max(80, fieldsScrollRef.current.clientHeight * 0.8) })}>
                            <ChevronUp className="size-3.5" />
                        </button>
                        <button type="button" aria-label="向下查看更多选项" disabled={!scrollEdges.below} onClick={() => fieldsScrollRef.current?.scrollBy({ top: Math.max(80, fieldsScrollRef.current.clientHeight * 0.8) })}>
                            <ChevronDown className="size-3.5" />
                        </button>
                    </div>
                ) : null}
            </div>
            <div ref={fieldsScrollRef} className="agent-question-scroll" tabIndex={0} role="region" aria-label={isForm ? "需求确认表单内容" : "确认选项"} onScroll={updateScrollEdges} data-canvas-wheel-scroll>
                <div ref={fieldsContentRef}>
                    {isForm ? (
                        <>
                            <div className="px-3 pt-2 text-[var(--fs-label)] opacity-50">已填入推荐值，可按需修改；不重要的字段可以留空。</div>
                            <div className="agent-question-fields px-3 py-2">
                                {orderedFields.map((field, index) => {
                                    const options = field.options || [];
                                    const custom = customFields[field.id] || values[field.id] === "other";
                                    const sectionTitle = field.section && field.section !== orderedFields[index - 1]?.section ? field.section : "";
                                    return (
                                        <Fragment key={field.id}>
                                            {sectionTitle ? <div className="agent-question-section">{sectionTitle}</div> : null}
                                            <div className="agent-question-field" data-agent-field-id={field.id}>
                                                <label className="agent-question-field-label" htmlFor={`agent-field-${field.id}`}>
                                                    {field.title}
                                                    {field.required ? <span className="ml-0.5 opacity-70">*</span> : null}
                                                </label>
                                                <div className="min-w-0 flex-1">
                                                    {field.type === "textarea" ? (
                                                        <textarea
                                                            id={`agent-field-${field.id}`}
                                                            rows={2}
                                                            value={values[field.id] || ""}
                                                            placeholder={field.placeholder}
                                                            disabled={disabled}
                                                            className="agent-question-input agent-question-textarea"
                                                            onChange={(event) => updateValue(field, event.target.value)}
                                                            onMouseDown={stop}
                                                            onPointerDown={stop}
                                                        />
                                                    ) : field.type === "text" ? (
                                                        <input
                                                            id={`agent-field-${field.id}`}
                                                            value={values[field.id] || ""}
                                                            placeholder={field.placeholder}
                                                            disabled={disabled}
                                                            className="agent-question-input"
                                                            onChange={(event) => updateValue(field, event.target.value)}
                                                            onMouseDown={stop}
                                                            onPointerDown={stop}
                                                        />
                                                    ) : (
                                                        <div className="agent-question-options" role={field.type === "multi_select" ? "group" : "radiogroup"} aria-label={field.title}>
                                                            {options.map((option) => {
                                                                const optionId = option.id || option.label;
                                                                const selectedValues = values[field.id];
                                                                const selected = field.type === "multi_select" ? Array.isArray(selectedValues) && selectedValues.includes(optionId) : selectedValues === optionId;
                                                                return (
                                                                    <button
                                                                        key={optionId}
                                                                        type="button"
                                                                        disabled={disabled}
                                                                        aria-pressed={selected}
                                                                        className={`agent-question-chip${selected ? " is-selected" : ""}`}
                                                                        style={selected ? { background: theme.accent.primary, color: theme.accent.onPrimary } : { background: theme.toolbar.itemHover }}
                                                                        title={option.detail || option.label}
                                                                        onMouseDown={stop}
                                                                        onPointerDown={stop}
                                                                        onClick={(event) => {
                                                                            stop(event);
                                                                            updateValue(field, optionId);
                                                                        }}
                                                                    >
                                                                        {option.label}
                                                                    </button>
                                                                );
                                                            })}
                                                        </div>
                                                    )}
                                                    {field.allowCustom && (custom || field.type === "text") ? (
                                                        <input
                                                            value={custom && values[field.id] !== "other" ? values[field.id] || "" : ""}
                                                            placeholder={field.placeholder || "输入自定义内容"}
                                                            disabled={disabled}
                                                            className="agent-question-input mt-2"
                                                            onChange={(event) => updateValue(field, event.target.value)}
                                                            onMouseDown={stop}
                                                            onPointerDown={stop}
                                                        />
                                                    ) : null}
                                                </div>
                                            </div>
                                        </Fragment>
                                    );
                                })}
                            </div>
                            <div className="agent-question-field px-3 pb-2">
                                <label className="agent-question-field-label" htmlFor="agent-question-additional-notes">
                                    补充说明
                                </label>
                                <textarea
                                    id="agent-question-additional-notes"
                                    rows={2}
                                    value={additionalNotes}
                                    placeholder="还有需要特别说明的场景、人物、节奏或限制吗？"
                                    disabled={disabled}
                                    className="agent-question-input agent-question-textarea"
                                    onChange={(event) => setAdditionalNotes(event.target.value)}
                                    onMouseDown={stop}
                                    onPointerDown={stop}
                                />
                            </div>
                        </>
                    ) : (
                        <div className="agent-question-choices px-3 py-2">
                            <AgentReplyOptionCards
                                label={question.question}
                                disabled={disabled}
                                options={question.options.map((option, index) => ({ marker: String(index + 1), title: option.label, detail: option.detail, text: option.label }))}
                                onSelect={(option) => onAnswer(option.text)}
                            />
                        </div>
                    )}
                </div>
            </div>
            <div>
                {isForm && validation ? (
                    <div className="agent-question-validation px-3 pb-1 text-[var(--fs-label)]" role="alert">
                        {validation}
                    </div>
                ) : null}
                <div className="agent-question-actions px-3 pb-2">
                    {isForm ? (
                        <>
                            <button
                                type="button"
                                disabled={disabled}
                                className="agent-question-default"
                                onMouseDown={stop}
                                onPointerDown={stop}
                                onClick={(event) => {
                                    stop(event);
                                    submitForm(true);
                                }}
                            >
                                按推荐方案开始
                            </button>
                            <button
                                type="button"
                                disabled={disabled}
                                className="agent-question-submit"
                                style={{ background: theme.accent.primary, color: theme.accent.onPrimary }}
                                onMouseDown={stop}
                                onPointerDown={stop}
                                onClick={(event) => {
                                    stop(event);
                                    submitForm();
                                }}
                            >
                                确认并继续
                            </button>
                        </>
                    ) : (
                        <>
                            <span className="mr-auto text-[var(--fs-label)] opacity-50">{question.allowFreeform === false ? "请从上面选一项。" : "也可以在下方输入框里补充说明。"}</span>
                            <button
                                type="button"
                                disabled={disabled}
                                title="使用安全默认方案继续"
                                className="agent-question-default max-w-full rounded-md border-0 px-3 py-2 text-left text-xs font-medium transition focus-visible:outline focus-visible:outline-2 disabled:cursor-not-allowed disabled:opacity-50"
                                style={{ background: theme.accent.primary, color: theme.accent.onPrimary }}
                                onMouseDown={stop}
                                onPointerDown={stop}
                                onClick={(event) => {
                                    stop(event);
                                    onAnswer("直接开始");
                                }}
                            >
                                按默认方案开始
                            </button>
                        </>
                    )}
                </div>
            </div>
        </div>
    );
}

export function AgentPanelTabs<T extends string>({
    value,
    items,
    theme,
    right,
    onChange,
}: {
    value: T;
    items: { value: T; label: string; icon?: ReactNode; count?: number }[];
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    right?: ReactNode;
    onChange: (value: T) => void;
}) {
    return (
        <div className="shrink-0 px-3 pb-1">
            <div className="flex min-h-8 items-center justify-between gap-2 rounded-lg px-0.5 py-0.5" style={{ background: "transparent" }}>
                <nav className="grid min-w-0 flex-1 grid-flow-col auto-cols-fr items-center gap-0.5 text-[var(--fs-label)]" role="tablist" aria-label="Agent 面板">
                    {items.map((item) => (
                        <button
                            key={item.value}
                            type="button"
                            role="tab"
                            aria-selected={value === item.value}
                            className={`inline-flex h-7 min-w-0 items-center justify-center gap-1 rounded-md px-2 transition-colors ${value === item.value ? "font-medium" : "font-normal"}`}
                            style={{ background: value === item.value ? theme.node.fill : "transparent", color: value === item.value ? theme.node.text : theme.node.muted, boxShadow: value === item.value ? `0 2px 8px ${theme.spatial.shadow}` : "none" }}
                            onClick={() => onChange(item.value)}
                        >
                            <span className="shrink-0">{item.icon}</span>
                            <span className="min-w-0 truncate">{item.label}</span>
                            {item.count ? <span className="shrink-0 tabular-nums opacity-60">{item.count}</span> : null}
                        </button>
                    ))}
                </nav>
                {right ? <div className="flex shrink-0 items-center gap-1">{right}</div> : null}
            </div>
        </div>
    );
}

/**
 * 时间线标记：图标由调用方给（系统行给 Info、错误与审批给 CircleAlert…），不再有默认
 * 的模型品牌 glyph —— 那个圆环标志会被读成"这条是模型/OpenAI 出品"，与它实际表达的
 * "这是谁的一行"无关。
 */
function AgentTimelineMarker({ theme, tone, icon }: { theme: (typeof canvasThemes)[keyof typeof canvasThemes]; tone: "agent" | "muted" | "approval" | "warning" | "error"; icon: ReactNode }) {
    const color = tone === "error" ? "#ef4444" : tone === "warning" ? "#b45309" : tone === "approval" ? "#f97316" : tone === "agent" ? theme.accent.primary : theme.node.muted;
    return (
        <span className="agent-timeline-marker relative" aria-hidden="true">
            <span className="relative grid size-5 place-items-center rounded-full" style={{ background: tone === "agent" ? theme.accent.primarySoft : theme.node.fill, color }}>
                {icon}
            </span>
        </span>
    );
}

function AgentMessageAttachments({ attachments }: { attachments: CloudAgentChatAttachment[] }) {
    const [preview, setPreview] = useState<CloudAgentChatAttachment | null>(null);
    return (
        <>
            <div className="mt-2 grid grid-cols-3 gap-2">
                {attachments.map((item) => (
                    <button key={item.id} type="button" className="group relative overflow-hidden rounded-lg" onClick={() => setPreview(item)} onDoubleClick={() => setPreview(item)} aria-label={`查看图片 ${item.name}`}>
                        <img src={item.url} alt={item.name} className="aspect-square w-full object-cover transition-opacity duration-150 group-hover:opacity-90" />
                    </button>
                ))}
            </div>
            {preview ? <AgentImagePreview attachment={preview} onClose={() => setPreview(null)} /> : null}
        </>
    );
}

function toolCardState(title: string, text: string, detail?: unknown) {
    const status = agentToolStatus(title, text, detail);
    // 失败时优先显示稳定归类（"参数不符合契约"/"画布状态已变化"/"模型输出问题"…）：
    // 它比统一的"执行失败"更能说明下一步该做什么。
    const errorClassLabel = agentToolErrorClassLabel(detail);
    if (status === "completed") return { label: "已完成", color: "#16a34a", softBg: "rgba(22,163,74,.04)", icon: <CheckCircle2 className="size-4" />, isError: false };
    if (status === "failed") return { label: errorClassLabel ?? "执行失败", color: "#dc2626", softBg: "rgba(220,38,38,.04)", icon: <XCircle className="size-4" />, isError: true };
    if (status === "noop") return { label: "未生效", color: "#d97706", softBg: "rgba(217,119,6,.04)", icon: <CircleAlert className="size-4" />, isError: false };
    if (status === "rejected") return { label: errorClassLabel ?? "拒绝执行", color: "#dc2626", softBg: "rgba(220,38,38,.04)", icon: <XCircle className="size-4" />, isError: true };
    return { label: "处理中", color: "#64748b", softBg: "rgba(100,116,139,.04)", icon: <CircleDot className="size-4" />, isError: false };
}

function objectField(value: unknown, key: string) {
    return value && typeof value === "object" ? (value as Record<string, unknown>)[key] : undefined;
}
