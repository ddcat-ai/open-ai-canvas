// 画布 Agent 事件流的归约：把后端推送的 AgentEvent 逐条合并进面板的消息列表。
//
// 事件可能重复（断线重连会重放最近一段）也可能乱序到达，因此所有写入都按事件 ID
// 或工具调用 ID 去重合并（appendUniqueMessage / upsertTextMessage / upsertMediaToolTrace），
// 而不是简单追加。这里只处理数据，不涉及渲染。

import { agentEventPayload, isAgentEvent, type AgentEvent, type AgentRun } from "@/services/api/agent";
import type { Dispatch, SetStateAction } from "react";
import type { CloudAgentChatMessage, CloudAgentPlanItem } from "@/components/canvas/canvas-cloud-agent-chat-ui";
import { AGENT_APPROVAL_SUPERSEDED_BY_NODE } from "@/lib/canvas/agent-media-approval";
import { agentToolRetry, mergeAgentToolRetry } from "@/lib/canvas/agent-tool-retry";
import { agentErrorPresentation } from "@/lib/canvas/agent-error-presentation";
import { mergeAgentMediaBatchProgress } from "@/lib/canvas/cloud-agent-media-batch";

const QUESTION_FIELD_TYPES = ["single_select", "multi_select", "segmented", "text", "textarea", "model_picker"] as const;
type QuestionFieldType = (typeof QUESTION_FIELD_TYPES)[number];

function isRecord(value: unknown): value is Record<string, unknown> {
    return value !== null && typeof value === "object" && !Array.isArray(value);
}

function scalarString(value: unknown): string | undefined {
    if (typeof value === "string") return value;
    if (typeof value === "number" || typeof value === "boolean") return String(value);
    return undefined;
}

function textFromPayload(payload: Record<string, unknown>): string {
    return scalarString(payload.text || payload.summary || payload.message) || "";
}

function parsePlanItems(value: unknown): CloudAgentPlanItem[] {
    if (!Array.isArray(value)) return [];
    const items: CloudAgentPlanItem[] = [];
    for (const raw of value) {
        if (!isRecord(raw) || typeof raw.id !== "string" || typeof raw.title !== "string") continue;
        const status: CloudAgentPlanItem["status"] = raw.status === "doing" ? "doing" : raw.status === "done" ? "done" : "pending";
        items.push({ id: raw.id, title: raw.title, status });
    }
    return items;
}

function parseQuestionOptions(value: unknown) {
    if (!Array.isArray(value)) return [];
    const options: Array<{ label: string; detail?: string; recommended?: boolean }> = [];
    for (const raw of value) {
        if (!isRecord(raw)) continue;
        const label = scalarString(raw.label)?.trim() || "";
        if (!label) continue;
        options.push({ label, detail: raw.detail === undefined ? undefined : scalarString(raw.detail), recommended: raw.recommended === true });
    }
    return options;
}

function parseQuestionFields(value: unknown) {
    if (!Array.isArray(value)) return [];
    const fields = [];
    for (const raw of value) {
        if (!isRecord(raw)) continue;
        const id = scalarString(raw.id)?.trim() || "";
        const title = scalarString(raw.title)?.trim() || scalarString(raw.label)?.trim() || "";
        if (!id || !title) continue;
        const rawType = scalarString(raw.type);
        const type: QuestionFieldType = QUESTION_FIELD_TYPES.includes(rawType as QuestionFieldType) ? (rawType as QuestionFieldType) : "single_select";
        const rawOptions = Array.isArray(raw.options) ? raw.options : undefined;
        const options = parseQuestionOptions(rawOptions).map((option, index) => {
            const rawOption = rawOptions?.[index];
            return {
                ...option,
                id: isRecord(rawOption) && rawOption.id !== undefined ? scalarString(rawOption.id) : undefined,
            };
        });
        const defaultValue = Array.isArray(raw.defaultValue) ? raw.defaultValue.map((item) => scalarString(item) || "") : scalarString(raw.defaultValue);
        fields.push({
            id,
            title,
            type,
            options: rawOptions ? options : undefined,
            defaultValue,
            required: raw.required === true,
            allowCustom: raw.allowCustom === true,
            placeholder: raw.placeholder === undefined ? undefined : scalarString(raw.placeholder),
            ...(typeof raw.section === "string" && raw.section.trim() ? { section: raw.section.trim() } : {}),
        });
    }
    return fields;
}

function parseMemoryChanges(value: unknown) {
    if (!Array.isArray(value)) return [];
    const changes: Array<{ kind: "add" | "replace" | "remove"; section: string; before?: string; after?: string }> = [];
    for (const raw of value) {
        if (!isRecord(raw)) continue;
        const kind = raw.kind === "replace" || raw.kind === "remove" ? raw.kind : "add";
        changes.push({
            kind,
            section: scalarString(raw.section) || "",
            before: raw.before === undefined ? undefined : scalarString(raw.before),
            after: raw.after === undefined ? undefined : scalarString(raw.after),
        });
    }
    return changes;
}

function parseSkillSuggestions(value: unknown) {
    if (!Array.isArray(value)) return [];
    const skills: Array<{ skillId: string; name: string; summary?: string; tag?: string }> = [];
    for (const raw of value) {
        if (!isRecord(raw)) continue;
        const skillId = scalarString(raw.skillId) || "";
        const name = scalarString(raw.name) || "";
        if (!skillId || !name) continue;
        skills.push({
            skillId,
            name,
            summary: raw.summary === undefined ? undefined : scalarString(raw.summary),
            tag: raw.tag === undefined ? undefined : scalarString(raw.tag),
        });
    }
    return skills;
}

/** 待用户处理的 Agent 审批（面板状态与事件归约共用）。 */
export type ApprovalState = { approvalId: string; detail: Record<string, unknown>; reason: string };

const CANVAS_MUTATION_TOOLS = new Set([
    "canvas_apply_ops",
    "canvas_arrange_nodes",
    "canvas_build_board",
    "canvas_create_storyboard",
    "canvas_edit_storyboard",
    "canvas_create_character",
    "canvas_edit_batch_table",
    "previs_scene_create",
    "previs_apply_patch",
]);

export function positiveNumber(value: string) {
    const number = Number(value);
    return Number.isFinite(number) && number > 0 ? number : undefined;
}

function compactionMessageID(event: AgentEvent, payload: Record<string, unknown>) {
    const compactionID = typeof payload.compactionId === "string" ? payload.compactionId.trim() : "";
    const eventKey = event.eventId || (Number.isFinite(event.seq) ? `seq-${event.seq}` : "event");
    return compactionID ? `compaction-${event.runId}-${compactionID}` : `compaction-${event.runId}-${eventKey}`;
}

function compactTokenLabel(value: unknown) {
    if (typeof value !== "number" || !Number.isFinite(value) || value < 0) return "";
    if (value >= 1_000_000) return `${Math.round(value / 100_000) / 10}M`;
    if (value >= 1_000) return `${Math.round(value / 100) / 10}K`;
    return Math.round(value).toLocaleString("zh-CN");
}

function compactionCompletedText(payload: Record<string, unknown>) {
    const before = compactTokenLabel(payload.tokensBefore);
    const after = compactTokenLabel(payload.estimatedTokensAfter);
    return before && after ? `上下文压缩完成（${before} → ${after} Token）` : "上下文压缩完成";
}

export function applyAgentEvent(
    event: AgentEvent,
    setMessages: Dispatch<SetStateAction<CloudAgentChatMessage[]>>,
    setRun: Dispatch<SetStateAction<AgentRun | null>>,
    setApproval: Dispatch<SetStateAction<ApprovalState | null>>,
    requestPreview?: (detail: Record<string, unknown>) => void,
) {
    const payload = agentEventPayload(event);
    const text = textFromPayload(payload);
    if (isAgentEvent(event, "run_status")) {
        const statusPayload = event.payload;
        const snapshotApproval = statusPayload.approval;
        const nextStatus = statusPayload.status;
        const terminal = nextStatus !== undefined && ["completed", "failed", "cancelled", "rejected"].includes(nextStatus);
        setRun((current) =>
            current
                ? {
                      ...current,
                      status: nextStatus || current.status,
                      updatedAt: event.createdAt,
                      revision: statusPayload.revision ?? 0,
                      cleanupPending: Boolean(statusPayload.cleanupPending),
                      failureMessage: statusPayload.failureMessage || "",
                      skills: statusPayload.skills,
                      spentCredits: statusPayload.spentCredits ?? 0,
                      step: statusPayload.step ?? 0,
                      approval: snapshotApproval,
                      pendingPageObservation: statusPayload.pendingPageObservation,
                  }
                : current,
        );
        if (terminal) {
            setMessages((current) => current.map((message) => (message.id === `plan-${event.runId}` && message.planItems?.length ? { ...message, planTerminal: true, streaming: false } : message)));
        }
        if (nextStatus === "failed") {
            setMessages((current) => upsertRunFailure(current, event, statusPayload.failureMessage || ""));
        }
        if (snapshotApproval && !snapshotApproval.decision && snapshotApproval.approvalId) {
            setApproval((current) => ({ approvalId: snapshotApproval.approvalId, detail: snapshotApproval, reason: current?.approvalId === snapshotApproval.approvalId ? current.reason : snapshotApproval.reason || "" }));
        } else {
            setApproval(null);
        }
        return;
    }
    if (isAgentEvent(event, "approval_decided")) {
        const decidedPayload = event.payload;
        setApproval(null);
        if (decidedPayload.decision === AGENT_APPROVAL_SUPERSEDED_BY_NODE) {
            setMessages((current) =>
                appendUniqueMessage(current, {
                    id: event.eventId,
                    role: "system",
                    text: text || "你已在画布节点上直接提交了生成，本次审批已自动关闭；Agent 不会重复提交或扣费。",
                }),
            );
            return;
        }
        if (decidedPayload.decision === "reject") {
            setMessages((current) =>
                appendUniqueMessage(current, {
                    id: event.eventId,
                    role: "system",
                    text: text || "已拒绝本次操作，未写入画布。你可以告诉 Agent 修改方向后重新申请。",
                }),
            );
        }
        if (decidedPayload.decision === "approve") {
            const preview = decidedPayload.preview;
            if (preview?.title && typeof preview.title === "string" && ["workspace_form", "workspace_canvas", "admin_channel", "drama_settings", "drama_shot"].includes(String(preview.kind || ""))) {
                setMessages((current) => appendUniqueMessage(current, { id: event.eventId, role: "system", text: `已同意${preview.title}` }));
            }
        }
        return;
    }
    if (isAgentEvent(event, "progress_summary")) {
        setMessages((current) => appendUniqueMessage(current, { id: event.eventId, role: "system", text: text || "Agent 正在整理执行计划" }));
        return;
    }
    if (isAgentEvent(event, "assistant_delta")) {
        setMessages((current) => upsertTextMessage(current, event.payload.messageId || "assistant", text, true));
        return;
    }
    if (isAgentEvent(event, "reasoning_delta") || isAgentEvent(event, "reasoning_message")) {
        const id = event.payload.messageId || `${event.runId}:reasoning`;
        setMessages((current) => upsertTextMessage(current, id, text, event.type === "reasoning_delta").map((item) => (item.id === id ? { ...item, reasoning: true } : item)));
        return;
    }
    if (isAgentEvent(event, "media_batch_progress")) {
        const batchId = typeof payload.batchId === "string" ? payload.batchId : "";
        if (!batchId) return;
        const id = `media-batch-${event.runId}-${batchId}`;
        setMessages((current) => {
            const index = current.findIndex((entry) => entry.id === id);
            const mediaBatch = mergeAgentMediaBatchProgress(index >= 0 ? current[index].mediaBatch : undefined, payload);
            if (!mediaBatch) return current;
            const message: CloudAgentChatMessage = { id, role: "tool", text: "", mediaBatch };
            if (index < 0) return [...current, message];
            const next = [...current];
            next[index] = message;
            return next;
        });
        return;
    }
    if (isAgentEvent(event, "plan_updated")) {
        if (!Array.isArray(event.payload.items)) return;
        const planItems = parsePlanItems(event.payload.items);
        const id = `plan-${event.runId}`;
        setMessages((current) => {
            const index = current.findIndex((entry) => entry.id === id);
            const message: CloudAgentChatMessage = { id, role: "tool", text: "", planItems };
            if (index < 0) return [...current, message];
            const next = [...current];
            next[index] = message;
            return next;
        });
        return;
    }
    if (isAgentEvent(event, "page_observation_requested")) {
        setMessages((current) => appendUniqueMessage(current, { id: event.eventId, role: "system", text: text || "等待浏览器页面回执" }));
        return;
    }
    if (isAgentEvent(event, "page_observation")) {
        const message: CloudAgentChatMessage = {
            id: event.eventId,
            role: "tool",
            title: typeof event.payload.toolName === "string" && event.payload.toolName ? event.payload.toolName : "workspace_page_control",
            text,
            detail: { ...event.payload, eventType: event.type },
        };
        setMessages((current) => appendUniqueMessage(current, message));
        return;
    }
    if (isAgentEvent(event, "page_observation_timeout")) {
        setMessages((current) => appendUniqueMessage(current, { id: event.eventId, role: "error", title: "页面操作未确认", text: text || "页面没有及时回传结果，操作是否完成无法确认" }));
        return;
    }
    if (isAgentEvent(event, "user_interjection")) {
        if (!text) return;
        const messageId = event.payload.messageId || event.eventId;
        // 本窗口发出的插话已有「发送中」气泡：服务端回显即表示已接收，改为等待送达，不再追加第二个。
        setMessages((current) =>
            current.some((item) => item.id === messageId)
                ? current.map((item) => (item.id === messageId && item.interjection === "sending" ? { ...item, interjection: "sent" as const } : item))
                : [...current, { id: messageId, role: "user", text, interjection: "sent" }],
        );
        return;
    }
    if (isAgentEvent(event, "user_interjection_dropped")) {
        const messageId = event.payload.messageId || event.eventId;
        const reason = event.payload.reason || "本轮已结束";
        // 原话不再写回输入框（会覆盖正在输入的草稿）：消息上提供「作为下一轮发送 / 编辑」。
        setMessages((current) => {
            const marked = current.map((item) => (item.id === messageId && item.interjection !== "requeued" ? { ...item, interjection: "undelivered" as const } : item));
            return appendUniqueMessage(marked, { id: `interjection-dropped-${messageId}`, role: "system", text: `${reason}，这条插话没有送到模型。可以在这条消息上选择「作为下一轮发送」。` });
        });
        return;
    }
    if (isAgentEvent(event, "user_interjection_delivered")) {
        // 送达后已进入模型上下文，撤回入口必须消失。
        const messageId = event.payload.messageId || "";
        setMessages((current) => current.map((item) => (item.id === messageId && (item.interjection === "sent" || item.interjection === "sending") ? { ...item, interjection: "delivered" as const } : item)));
        return;
    }
    if (isAgentEvent(event, "user_interjection_withdrawn")) {
        const messageId = event.payload.messageId || "";
        // 撤回的原话由发起撤回的那个窗口放回排队队首，这里只更新状态，不碰输入框。
        setMessages((current) => current.map((item) => (item.id === messageId ? { ...item, interjection: "withdrawn" as const } : item)));
        return;
    }
    if (isAgentEvent(event, "run_cancelled")) {
        setMessages((current) => appendUniqueMessage(current, { id: event.eventId, role: "system", text: text || "已停止本轮" }));
        return;
    }
    if (isAgentEvent(event, "context_compaction_requested")) {
        const id = compactionMessageID(event, payload);
        const compactionId = event.payload.compactionId;
        setMessages((current) =>
            appendUniqueMessage(current, {
                id,
                role: "system",
                text: "正在整理上下文",
                compaction: { status: "pending", compactionId, reason: event.payload.reason || "" },
            }),
        );
        return;
    }
    if (isAgentEvent(event, "context_compacted")) {
        const explicitId = event.payload.compactionId?.trim() ? `compaction-${event.runId}-${event.payload.compactionId}` : undefined;
        const fallbackId = compactionMessageID(event, payload);
        const tokensBefore = event.payload.tokensBefore;
        const estimatedTokensAfter = event.payload.estimatedTokensAfter;
        const compaction = { status: "completed" as const, compactionId: event.payload.compactionId, tokensBefore, estimatedTokensAfter, reason: event.payload.reason || "" };
        setMessages((current) => {
            const existing = explicitId
                ? current.findIndex((item) => item.id === explicitId)
                : ([...current]
                      .map((item, index) => ({ item, index }))
                      .reverse()
                      .find(({ item }) => item.compaction?.status === "pending")?.index ?? -1);
            const id = existing >= 0 ? current[existing]?.id || fallbackId : fallbackId;
            if (existing >= 0) {
                const next = [...current];
                next[existing] = { ...next[existing], text: compactionCompletedText(payload), compaction };
                return next;
            }
            return appendUniqueMessage(current, { id, role: "system", text: compactionCompletedText(payload), compaction });
        });
        return;
    }
    if (isAgentEvent(event, "context_compaction_failed")) {
        const explicitId = event.payload.compactionId?.trim() ? `compaction-${event.runId}-${event.payload.compactionId}` : undefined;
        const fallbackId = compactionMessageID(event, payload);
        const aborted = event.payload.cancelled === true || event.payload.aborted === true;
        const errorText = event.payload.errorMessage || event.payload.text || "上下文压缩失败";
        setMessages((current) => {
            const existing = explicitId
                ? current.findIndex((item) => item.id === explicitId)
                : ([...current]
                      .map((item, index) => ({ item, index }))
                      .reverse()
                      .find(({ item }) => item.compaction?.status === "pending")?.index ?? -1);
            const id = existing >= 0 ? current[existing]?.id || fallbackId : fallbackId;
            const compaction = { status: aborted ? ("aborted" as const) : ("failed" as const), compactionId: event.payload.compactionId, reason: event.payload.reason || "", errorMessage: errorText };
            if (existing >= 0) {
                const next = [...current];
                next[existing] = { ...next[existing], text: errorText, errorSeverity: "warning", compaction };
                return next;
            }
            return appendUniqueMessage(current, { id, role: "system", text: errorText, errorSeverity: "warning", compaction });
        });
        return;
    }
    if (isAgentEvent(event, "user_question")) {
        const questionPayload = event.payload;
        const options = parseQuestionOptions(questionPayload.options);
        const fields = parseQuestionFields(questionPayload.fields);
        const question = typeof questionPayload.question === "string" ? questionPayload.question.trim() : "";
        const isForm = fields.length > 0 || questionPayload.kind === "form";
        if (!question || (!isForm && options.length < 2)) return;
        const id = `question-${event.runId}:${event.seq ?? event.eventId}`;
        const questionId = scalarString(questionPayload.questionId) ?? id;
        const round = Number.isFinite(Number(questionPayload.round)) ? Number(questionPayload.round) : undefined;
        const maxRounds = Number.isFinite(Number(questionPayload.maxRounds)) ? Number(questionPayload.maxRounds) : undefined;
        setMessages((current) =>
            appendUniqueMessage(current, {
                id,
                role: "assistant",
                text: "",
                question: {
                    question,
                    options,
                    fields: isForm ? fields : undefined,
                    kind: isForm ? "form" : "choice",
                    questionId,
                    allowFreeform: questionPayload.allowFreeform !== false,
                    round,
                    maxRounds,
                    ...(isForm && questionPayload.recordDecision === true ? { recordDecision: true } : {}),
                },
            }),
        );
        return;
    }
    if (isAgentEvent(event, "assistant_message") || isAgentEvent(event, "assistant_snapshot")) {
        setMessages((current) => upsertTextMessage(current, event.payload.messageId || event.eventId, text, false));
        return;
    }
    if (isAgentEvent(event, "approval_requested")) {
        const approvalId = event.payload.approvalId || "";
        setApproval((current) => ({ approvalId, detail: event.payload, reason: current?.approvalId === approvalId ? current.reason : "" }));
        return;
    }
    if (isAgentEvent(event, "memory_updated")) {
        const revisionId = event.payload.revisionId || "";
        const changes = parseMemoryChanges(event.payload.changes);
        const memoryUpdate = { revisionId, status: event.payload.status === "pending_review" ? ("pending" as const) : ("applied" as const), summary: event.payload.summary || "", changes };
        setMessages((current) => appendUniqueMessage(current, { id: `memory-${revisionId || event.eventId}`, role: "system", text: text || "长期记忆已更新", memoryUpdate }));
        return;
    }
    if (isAgentEvent(event, "skill_install_suggested")) {
        const skills = parseSkillSuggestions(event.payload.skills);
        if (!skills.length) return;
        const reason = event.payload.reason || "";
        setMessages((current) => appendUniqueMessage(current, { id: `skill-suggestion-${event.runId}`, role: "system", text: reason || "Agent 推荐安装技能", skillSuggestion: { reason, skills } }));
        return;
    }
    // 这两个工具成功时已有专门的记忆卡片和安装卡片，不再重复渲染通用工具行；失败仍按工具行展示。
    if (isAgentEvent(event, "tool_completed") && (event.payload.toolName === "memory_update" || event.payload.toolName === "skill_recommend")) return;
    if (isAgentEvent(event, "tool_completed") && toolDetailRecord(event.payload.result).cacheReplay === true) return;
    if (isAgentEvent(event, "canvas_undone")) {
        const stepId = event.payload.stepId;
        setMessages((current) =>
            current.map((item) => {
                const detail = toolDetailRecord(item.detail);
                if (detail.runId !== event.runId || detail.callId !== stepId) return item;
                return { ...item, detail: { ...detail, undoStatus: "undone" } };
            }),
        );
        return;
    }
    if (isAgentEvent(event, "canvas_updated") && (Array.isArray(event.payload.actions) || event.payload.undo)) {
        const canvasPayload = event.payload;
        if (canvasPayload.operation === "generate_media_submit" || canvasPayload.operation === "generate_media_complete") return;
        const { canvasPatch: _patch, ...detail } = canvasPayload;
        const id = canvasPayload.callId ? `canvas-${event.runId}-${canvasPayload.callId}` : event.eventId;
        setMessages((current) =>
            upsertCloudAgentCanvasMutation(current, {
                id,
                role: "tool",
                title: "canvas_apply_ops",
                text: canvasPayload.text || "画布操作已完成",
                detail: { ...detail, runId: event.runId, eventType: event.type },
            }),
        );
        return;
    }
    if (event.type.startsWith("tool_") && agentToolRetry(payload)) {
        const message: CloudAgentChatMessage = { id: event.eventId, role: "tool", title: truncateToolTitle(payload), text, detail: { ...payload, eventType: event.type } };
        setMessages((current) => mergeAgentToolRetry(current, message));
        if (event.type === "tool_failed") return;
    }
    if (isAgentEvent(event, "tool_completed") && event.payload.toolName === "previs_preview") {
        const result = toolDetailRecord(event.payload.result);
        requestPreview?.({
            sceneId: scalarString(result.sceneId) || "",
            canvasId: scalarString(result.canvasId) || "",
            shotId: scalarString(result.shotId) || "",
            duration: Number(result.duration || 0),
            fps: Number(result.fps || 0),
            previewRequestId: scalarString(result.previewRequestId) || event.payload.callId || "",
        });
        setMessages((current) =>
            appendUniqueMessage(current, {
                id: event.eventId,
                role: "tool",
                title: "previs_preview",
                text: text || "已请求世界引擎生成白模预演",
                detail: { ...event.payload, eventType: event.type },
            }),
        );
        return;
    }
    if (isAgentEvent(event, "tool_completed") && typeof event.payload.callId === "string" && CANVAS_MUTATION_TOOLS.has(event.payload.toolName || "")) {
        const id = `canvas-${event.runId}-${event.payload.callId}`;
        const message: CloudAgentChatMessage = {
            id,
            role: "tool",
            title: event.payload.toolName || "工具执行",
            text: text || "画布操作已完成",
            detail: { ...event.payload, runId: event.runId, eventType: event.type, completionEventType: event.type },
        };
        setMessages((current) => upsertCloudAgentCanvasMutation(current, message));
        return;
    }
    if (isAgentEvent(event, "generation_task_created")) {
        const message: CloudAgentChatMessage = { id: event.eventId, role: "tool", title: "generate_media", text: text || event.type, detail: { ...event.payload, eventType: event.type } };
        setMessages((current) => upsertMediaToolTrace(current, message));
        return;
    }
    if (event.type.startsWith("tool_")) {
        const message: CloudAgentChatMessage = { id: event.eventId, role: "tool", title: truncateToolTitle(payload), text: text || event.type, detail: { ...payload, eventType: event.type } };
        if (payload.toolName === "generate_media") {
            setMessages((current) => upsertMediaToolTrace(current, message));
        } else {
            setMessages((current) => appendUniqueMessage(current, message));
        }
        return;
    }
    if (isAgentEvent(event, "run_failed") || isAgentEvent(event, "error")) setMessages((current) => upsertRunFailure(current, event, text));
}

function truncateToolTitle(payload: Record<string, unknown>): string {
    if (typeof payload.toolName === "string" && payload.toolName) return payload.toolName;
    if (typeof payload.title === "string" && payload.title) return payload.title;
    return "工具执行";
}

function upsertRunFailure(current: CloudAgentChatMessage[], event: AgentEvent, text: string) {
    const id = `terminal-${event.runId}`;
    const message: CloudAgentChatMessage = { id, role: "error", ...agentErrorPresentation(text), errorSeverity: "error" };
    // 失败事件和终态快照描述的是同一次失败；重放时同时收敛已缓存的事件行。
    const next = current.filter((item) => item.role !== "error" || item.id !== event.eventId || item.id === id);
    const index = next.findIndex((item) => item.id === id);
    if (index < 0) return [...next, message];
    const previous = next[index];
    const hasDetails = message.text !== message.title;
    const hadDetails = previous.text !== previous.title;
    // 快照的公开原因优先；乱序到达的通用通知不能覆盖更完整的说明。
    if (!hasDetails || (event.type !== "run_status" && hadDetails)) return next;
    next[index] = message;
    return next;
}

export function toolDetailRecord(value: unknown): Record<string, unknown> {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

export function toolDetailNodeIds(detail: unknown): Set<string> {
    const payload = toolDetailRecord(detail);
    const ids = new Set<string>();
    for (const value of [payload.nodeId, toolDetailRecord(payload.result).nodeId]) {
        if (typeof value === "string" && value) ids.add(value);
    }
    if (Array.isArray(payload.actions)) {
        for (const action of payload.actions) {
            const nodeId = toolDetailRecord(action).nodeId;
            if (typeof nodeId === "string" && nodeId) ids.add(nodeId);
        }
    }
    if (typeof payload.arguments === "string") {
        try {
            const args = toolDetailRecord(JSON.parse(payload.arguments));
            if (Array.isArray(args.ops)) {
                for (const op of args.ops) {
                    const nodeId = toolDetailRecord(op).id;
                    if (typeof nodeId === "string" && nodeId) ids.add(nodeId);
                }
            }
        } catch {
            // Tool arguments are diagnostic data; a malformed value must not break the event feed.
        }
    }
    return ids;
}

export function toolDetailTaskIds(detail: unknown): Set<string> {
    const payload = toolDetailRecord(detail);
    const ids = new Set<string>();
    for (const value of [payload.taskId, toolDetailRecord(payload.result).taskId]) {
        if (typeof value === "string" && value) ids.add(value);
    }
    return ids;
}

export function mergeToolDetails(previous: unknown, next: unknown): Record<string, unknown> {
    const previousDetail = toolDetailRecord(previous);
    const nextDetail = toolDetailRecord(next);
    return {
        ...previousDetail,
        ...nextDetail,
        actions: Array.isArray(nextDetail.actions) ? nextDetail.actions : previousDetail.actions,
        arguments: nextDetail.arguments || previousDetail.arguments,
    };
}

export function upsertMediaToolTrace(current: CloudAgentChatMessage[], message: CloudAgentChatMessage): CloudAgentChatMessage[] {
    const nextNodeIds = toolDetailNodeIds(message.detail);
    const nextTaskIds = toolDetailTaskIds(message.detail);
    const index = current.findIndex((item) => {
        if (item.role !== "tool") return false;
        const itemToolName = item.title || "";
        if (itemToolName !== "canvas_apply_ops" && itemToolName !== "generate_media") return false;
        const itemNodeIds = toolDetailNodeIds(item.detail);
        const itemTaskIds = toolDetailTaskIds(item.detail);
        return [...nextNodeIds].some((id) => itemNodeIds.has(id)) || [...nextTaskIds].some((id) => itemTaskIds.has(id));
    });
    if (index < 0) return appendUniqueMessage(current, message);
    const next = [...current];
    const previous = next[index];
    next[index] = {
        ...previous,
        ...message,
        id: previous.id,
        detail: mergeToolDetails(previous.detail, message.detail),
    };
    return next;
}

export function upsertCloudAgentCanvasMutation(current: CloudAgentChatMessage[], message: CloudAgentChatMessage): CloudAgentChatMessage[] {
    const index = current.findIndex((item) => item.id === message.id);
    if (index < 0) return [...current, message];
    const next = [...current];
    const previous = next[index];
    const previousDetail = toolDetailRecord(previous.detail);
    const nextDetail = toolDetailRecord(message.detail);
    const canvasUpdate = nextDetail.eventType === "canvas_updated" ? nextDetail : previousDetail;
    const toolCompletion = nextDetail.completionEventType === "tool_completed" ? nextDetail : previousDetail;
    next[index] = {
        ...previous,
        ...message,
        id: previous.id,
        detail: { ...canvasUpdate, ...toolCompletion, eventType: "canvas_updated", completionEventType: "tool_completed" },
    };
    return next;
}

export function appendUniqueMessage(current: CloudAgentChatMessage[], message: CloudAgentChatMessage) {
    return current.some((item) => item.id === message.id) ? current : [...current, message];
}

export function upsertTextMessage(current: CloudAgentChatMessage[], id: string, text: string, append: boolean): CloudAgentChatMessage[] {
    const index = current.findIndex((item) => item.id === id);
    if (index < 0) return [...current, { id, role: "assistant" as const, text, streaming: append }];
    if (!append && current[index].text === text && !current[index].streaming) return current;
    const next = [...current];
    next[index] = { ...next[index], text: append ? `${next[index].text}${text}` : text, streaming: append };
    return next;
}

export function appendAgentError(current: CloudAgentChatMessage[], id: string, cause: unknown, fallback?: string, options?: { severity?: CloudAgentChatMessage["errorSeverity"] }) {
    const message = agentErrorPresentation(cause, fallback);
    const last = current.at(-1);
    if (last?.role === "error" && last.title === message.title && last.text === message.text) return current;
    return appendUniqueMessage(current, { id, role: "error", ...message, ...(options?.severity ? { errorSeverity: options.severity } : {}) });
}

export function isNotFoundError(cause: unknown) {
    if (!cause || typeof cause !== "object") return false;
    const status = "status" in cause ? (cause as { status?: unknown }).status : undefined;
    return status === 404 || (cause instanceof Error && /\(404\)/u.test(cause.message));
}
