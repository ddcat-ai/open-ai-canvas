import type { WorkbenchKind, WorkbenchReferenceSlot, WorkbenchTool } from "@/services/api/workbench";

export function workbenchVideoOperation(references: ReadonlyArray<{ kind: string }>, additionalImages = 0) {
    if (references.some((reference) => reference.kind === "video")) return "reference_to_video";
    if (additionalImages > 0 || references.some((reference) => reference.kind === "image")) return "image_to_video";
    if (references.some((reference) => reference.kind === "audio")) return "audio_to_video";
    return "text_to_video";
}

export function workbenchVideoReferenceName(name: string) {
    return name.replace(/(?:参考)?(?:首尾帧|首帧|尾帧|目标帧)/g, "参考图");
}

// 首尾帧过渡有两个独立的图片输入，不能把它们都改名为「参考图」。
export function workbenchFramePair(slots: WorkbenchReferenceSlot[] = []) {
    if (slots.length !== 2 || !slots.every((slot) => slot.mediaTypes.length === 1 && slot.mediaTypes[0] === "image" && slot.minCount <= 1)) return;
    const first = slots.find((slot) => slot.name === "首帧");
    const last = slots.find((slot) => slot.name === "尾帧");
    return first && last ? { first: first.key, last: last.key } : undefined;
}

export function workbenchVideoTool(tool: WorkbenchTool) {
    if (tool.kind !== "video" || !tool.inputContract) return tool;
    const pair = workbenchFramePair(tool.inputContract.slots);
    const slots = tool.inputContract.slots.map((slot) => (pair ? { ...slot, maxCount: 1 } : { ...slot, name: workbenchVideoReferenceName(slot.name) }));
    return { ...tool, inputContract: { ...tool.inputContract, slots } };
}

export function workbenchSubmitLabel(kind: WorkbenchKind, count: number) {
    if (count > 1) return `立即生成 ${count} ${kind === "image" ? "张" : "条"}`;
    return kind === "image" ? "立即生成图片" : "立即生成视频";
}

export function workbenchPromptRequired(tool: WorkbenchTool | null) {
    return !tool || tool.inputContract?.promptRequired !== false || (tool.inputContract?.minTextReferences || 0) > 0;
}

export function missingWorkbenchInput(tool: WorkbenchTool | null, references: Array<{ slotKey?: string; resourceId?: string; uploading?: boolean; error?: string }>) {
    return tool?.inputContract?.slots.find((slot) => references.filter((reference) => reference.slotKey === slot.key && reference.resourceId && !reference.uploading && !reference.error).length < Math.max(slot.minCount, slot.required ? 1 : 0));
}

type MediaReference = { id: string; kind: "image" | "video" | "audio" };
const mediaNames = { image: "图片", video: "视频", audio: "音频" };
export function workbenchReferenceLabels(items: MediaReference[]) {
    const indices = { image: 0, video: 0, audio: 0 };
    return items.map((item) => mediaNames[item.kind] + ++indices[item.kind]);
}

// 先按原资源 ID 定位，再统一重排编号，避免删除图片 2 后把旧的 @图片2 指向下一张。
export function reindexWorkbenchPrompt(value: string, before: MediaReference[], after: MediaReference[]) {
    const labels = workbenchReferenceLabels(after);
    const next = new Map(after.map((item, i) => [item.id, labels[i]]));
    const tokens = new Map<string, string>();
    workbenchReferenceLabels(before).forEach((label, i) => {
        const id = before[i].id;
        const replacement = next.has(id) ? "@" + next.get(id) : "【已移除" + label + "】";
        tokens.set("@" + label, replacement);
        tokens.set("@[node:" + id + "]", replacement);
    });
    return value.replace(/@(图片|视频|音频)\d+|@\[node:[^\]]+\]/g, (token) => tokens.get(token) ?? token);
}

export function workbenchMentionIssue(value: string, labels: string[], textLabel: string) {
    const missing = value.match(/【已移除(?:图片|视频|音频)\d+】/);
    if (missing) return `请在${textLabel}中删除或替换` + missing[0];
    for (const [token] of value.matchAll(/@(?:图片|视频|音频)\d+/g)) {
        if (!labels.includes(token.slice(1))) return token + ` 没有对应素材，请修改${textLabel}或补充素材`;
    }
    return "";
}
