import { translate } from "@/i18n";
import { createCanvasReferenceLabeler } from "@/lib/canvas/canvas-reference-slots";
import { normalizeCharacterImageMentions } from "@/lib/canvas/canvas-character-reference";
import { canvasNodeVideoPreviewUrl, canvasVideoAssetPreviewUrl } from "@/lib/canvas/canvas-media-preview";
import { nodeGenerationPrompt } from "@/lib/canvas/generation-contract";
import { writeCanvasNodePrompt } from "@/lib/canvas/canvas-node-prompt";
import { getNodeResourceKind } from "@/lib/canvas/node-registry";
import type { Skill } from "@/services/api/skills";
import type { Asset, AssetCategory } from "@/stores/use-asset-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeTypeId } from "@/types/canvas";

export type CanvasResourceKind = "image" | "video" | "audio" | "text" | "skill" | "character" | "tool";

export type CanvasResourceReference = {
    id: string;
    nodeId: string;
    kind: CanvasResourceKind;
    label: string;
    title: string;
    previewUrl?: string;
    /** 仅素材库视频在没有静态封面时使用的首帧回退源。 */
    mediaUrl?: string;
    durationMs?: number;
    materialCategory?: string;
    storageKey?: string;
    /** 视频首帧是独立的图片资源，不能用视频 storageKey 解析。 */
    previewStorageKey?: string;
    /** 绘图预览保存在按项目隔离的本地绘图仓库，不复用普通图片 storageKey。 */
    drawingId?: string;
    drawingRevision?: number;
    text?: string;
    active: boolean;
    sourceType?: CanvasNodeTypeId;
    skill?: Skill;
    assetId?: string;
    category?: AssetCategory;
    mentionToken?: string;
    /** 展示名可以包含资产名称与造型；序列化始终使用 mentionToken 或 label。 */
    displayLabel?: string;
    assetKind?: "character" | "scene" | "prop" | "image";
    assetKindLabel?: string;
    /** 仅 kind === "tool" 时使用，对应后端工具 ID。 */
    toolId?: number;
    /** 仅 kind === "tool" 时使用，对应工具类型（style/nine_grid/effect/motion）。 */
    toolType?: string;
    /** 仅 kind === "tool" 时使用，lucide 图标名称。 */
    toolIcon?: string;
};

export function canvasSkillMentionToken(skillId: string) {
    return `@[skill:${skillId}]`;
}

export function canvasToolMentionToken(toolId: number, label: string, type: string, icon: string) {
    return `@[tool:${type}:${toolId}:${encodeURIComponent(label)}:${icon}]`;
}

const TOOL_REF_PATTERN = /@\[tool:(\w+):(\d+):([^:\]]+):([^\]]+)\]/g;

function decodeToolMentionLabel(label: string) {
    try {
        return decodeURIComponent(label);
    } catch {
        // Keep readable text for malformed imported labels.
        return label;
    }
}

/** 从文本中解析所有 @[tool:type:ID:label:icon] 令牌，返回去重的工具引用。 */
export function parseToolMentionTokens(text: string): { type: string; toolId: number; label: string; icon: string }[] {
    const results: { type: string; toolId: number; label: string; icon: string }[] = [];
    const seen = new Set<string>();
    for (const match of text.matchAll(TOOL_REF_PATTERN)) {
        const toolId = Number(match[2]);
        const identity = `${match[1]}:${toolId}`;
        if (seen.has(identity)) continue;
        seen.add(identity);
        results.push({ type: match[1], toolId, label: decodeToolMentionLabel(match[3]), icon: match[4] });
    }
    return results;
}

/**
 * 提示词的单行可读摘要，用于节点标题等展示：工具标签换成名称，节点、素材、技能、附件这类只含内部 ID 的令牌去掉。
 * 提交生成仍使用原提示词。
 */
export function canvasPromptSummaryText(prompt: string) {
    return prompt
        .replace(TOOL_REF_PATTERN, (_token, _type: string, _id: string, label: string) => ` ${decodeToolMentionLabel(label)} `)
        .replace(/@\[(?:node|asset|skill|attachment):[^\]]*\]/gu, " ")
        .replace(/\s+/gu, " ")
        .trim();
}

export function removeToolMentions(prompt: string, type: string) {
    return prompt.replace(new RegExp(`@\\[tool:${escapeRegExp(type)}:\\d+:[^\\]]*\\]`, "gu"), "").trim();
}

export function applyToolMention(prompt: string, tool: { id: number; type: string; label: string }, icon = "Wrench") {
    const reference = buildToolMentionReference(tool.id, tool.label, tool.type, icon);
    const replaced = overwriteSameTypeToolMention(prompt, reference);
    if (replaced != null) return replaced;
    if (parseToolMentionTokens(prompt).some((item) => item.type === tool.type && item.toolId === tool.id)) return prompt;
    return [prompt.trim(), reference.mentionToken].filter(Boolean).join(" ");
}

export function canvasNodeMentionToken(nodeId: string) {
    return `@[node:${nodeId}]`;
}

export function prefillCanvasDepthReferencePrompt(source: CanvasNodeData, target: CanvasNodeData) {
    if (source.type !== CanvasNodeType.MediaConversion || !source.metadata?.mediaConversion?.videoDepthOnly || target.type !== CanvasNodeType.Video) return target;
    if (nodeGenerationPrompt(target).trim() || target.metadata?.composerContent?.trim() || target.metadata?.prompt?.trim() || target.metadata?.promptTemplateOperation) return target;
    return writeCanvasNodePrompt(target, translate("canvasPage.depthCapture.referencePrompt", { video: canvasNodeMentionToken(source.id) }));
}

export function canvasReferenceDisplayName(reference: CanvasResourceReference) {
    const displayLabel = reference.displayLabel?.trim();
    if (displayLabel) return displayLabel;
    const title = reference.title.trim();
    return title && title !== reference.label ? `${title} · ${reference.label}` : reference.label;
}

const ASSET_MENTION_PATTERN = /@\[asset:([^\]]+)\]/g;
const ASSET_ID_MAX_BYTES = 80;

/**
 * 提示词里 @[asset:ID] 只存在于字符串中，不会出现在 assetId 字段里。
 * 打开画布和生成前据此按需拉取素材；超出服务端 ID 约束的令牌直接忽略，交给生成校验报错。
 */
export function canvasPromptAssetMentionIds(text: string): string[] {
    if (!text.includes("@[asset:")) return [];
    const encoder = new TextEncoder();
    const ids = [...text.matchAll(ASSET_MENTION_PATTERN)].map((match) => match[1]).filter((id) => id === id.trim() && encoder.encode(id).length <= ASSET_ID_MAX_BYTES);
    return [...new Set(ids)];
}

/** 只有角色卡能作为生成引用；场景、道具设定尚无图片或角色合同。旧记录缺分类时与服务端一致按角色处理。 */
export function isCharacterEntityAsset(asset: Asset) {
    return asset.kind === "entity" && (asset.category ?? "character") === "character";
}

/** 这些工具类型的标签在提示词中唯一，再次选择时直接覆盖旧标签而不是追加。 */
const UNIQUE_TOOL_MENTION_TYPES = new Set(["style", "nine_grid", "effect"]);

/**
 * 用新工具标签覆盖提示词中已有的同类型（style/nine_grid/effect）标签：
 * 第一处原位替换，多余同类型标签连同其后一个空白一并清理。
 * 没有同类型旧标签时返回 null，由调用方走普通插入。
 */
export function overwriteSameTypeToolMention(prompt: string, reference: CanvasResourceReference): string | null {
    if (reference.kind !== "tool" || reference.toolId == null) return null;
    const toolType = reference.toolType ?? "nine_grid";
    if (!UNIQUE_TOOL_MENTION_TYPES.has(toolType)) return null;
    const token = canvasResourceMentionToken(reference);
    const pattern = new RegExp(`@\\[tool:${escapeRegExp(toolType)}:\\d+:[^\\]]*\\]`, "gu");
    const segments = prompt.split(pattern);
    if (segments.length === 1) return null;
    let result = `${segments[0]}${token}${segments[1]}`;
    for (let index = 2; index < segments.length; index += 1) {
        result += segments[index].replace(/^\s/, "");
    }
    return result;
}

export function canvasResourceMentionToken(reference: CanvasResourceReference) {
    if (reference.mentionToken) return reference.mentionToken;
    if (reference.kind === "skill" && reference.skill?.skillId) return canvasSkillMentionToken(reference.skill.skillId);
    if (reference.kind === "tool" && reference.toolId != null) return canvasToolMentionToken(reference.toolId, reference.label, reference.toolType ?? "nine_grid", reference.toolIcon ?? "Grid3x3");
    if (reference.assetId) return `@[asset:${reference.assetId}]`;
    return `@${reference.label}`;
}

export function normalizeCanvasNodeMentionTokens(prompt: string, references: CanvasResourceReference[]) {
    const normalized = references.reduce((value, reference) => {
        if (!reference.nodeId || reference.assetId || reference.kind === "skill" || reference.kind === "tool") return value;
        return value.split(canvasNodeMentionToken(reference.nodeId)).join(`@${reference.label}`);
    }, prompt);
    const active = references.filter((reference) => reference.active && !reference.assetId);
    return normalizeCharacterImageMentions(
        normalized,
        active.filter((reference) => reference.kind === "image").length,
        active.filter((reference) => reference.kind === "character").map((reference) => reference.label),
    );
}

/** 将提示词内已连接素材的名称替换为对应引用；同名的每处指代都会保留为独立引用。 */
export function autoMentionCanvasResourceReferences(prompt: string, references: CanvasResourceReference[]) {
    const referenceByName = new Map<string, CanvasResourceReference | null>();
    references
        .filter((reference) => reference.active && !reference.assetId && reference.kind !== "skill" && reference.kind !== "tool")
        .forEach((reference, index) => {
            canvasResourceMentionNames(reference, index, true).forEach((name) => {
                if (!referenceByName.has(name)) {
                    referenceByName.set(name, reference);
                    return;
                }
                if (referenceByName.get(name)?.id !== reference.id) referenceByName.set(name, null);
            });
        });
    const names = [...referenceByName]
        .filter(([, reference]) => Boolean(reference))
        .map(([name]) => name)
        .sort((left, right) => right.length - left.length);
    if (!names.length) return prompt;

    const matcher = new RegExp(`(^|[^A-Za-z0-9_@])(${names.map(escapeRegExp).join("|")})(?![A-Za-z0-9_])`, "gu");
    return prompt
        .split(/(@\[[^\]]+\]|@[^\s@,.;:!?，。；：！？、)\]}】）]+)/gu)
        .map((part) => {
            if (part.startsWith("@")) return part;
            return part.replace(matcher, (match, prefix: string, name: string, offset: number, source: string) => {
                const nextCharacter = source[offset + match.length];
                if (/^\d+$/u.test(name) && ((prefix && !/[\s,.!?;:，。！？；：、)\]}】）]/u.test(prefix)) || (nextCharacter && !/[\s,.!?;:，。！？；：、)\]}】）]/u.test(nextCharacter)))) return match;
                const separator = needsAutoMentionSeparator(nextCharacter) ? " " : "";
                return `${prefix}${canvasResourceMentionToken(referenceByName.get(name)!)}${separator}`;
            });
        })
        .join("");
}

export type CanvasResourceAutoLinkMatch = {
    reference: CanvasResourceReference;
    start: number;
    end: number;
    query: string;
};

export function findCanvasResourceAutoLinkMatch(prompt: string, cursor: number, references: CanvasResourceReference[]): CanvasResourceAutoLinkMatch | null {
    if (cursor <= 0 || cursor > prompt.length) return null;
    const prefix = prompt.slice(0, cursor);
    if (/@(?:\[[^\]]*|[^\s@,.;:!?，。；：！？、)\]}】）]*)$/u.test(prefix)) return null;
    const aliases = new Map<string, CanvasResourceReference | null>();
    references
        .filter((reference) => reference.active && !reference.assetId && reference.kind !== "skill" && reference.kind !== "tool")
        .forEach((reference, index) => {
            canvasResourceMentionNames(reference, index, true).forEach((name) => {
                if (!aliases.has(name)) aliases.set(name, reference);
                else if (aliases.get(name)?.id !== reference.id) aliases.set(name, null);
            });
        });
    const candidates = [...aliases]
        .filter(([, reference]) => Boolean(reference))
        .map(([name, reference]) => ({ name, reference: reference!, isBareOrder: /^\d+$/u.test(name) }))
        .sort((left, right) => right.name.length - left.name.length);
    for (const candidate of candidates) {
        if (!prefix.endsWith(candidate.name)) continue;
        const start = cursor - candidate.name.length;
        const previous = prompt[start - 1];
        const next = prompt[cursor];
        if (previous === "@") continue;
        if (next && /[A-Za-z0-9_]/u.test(next)) continue;
        if (candidate.isBareOrder && previous && !/[\s,.!?;:，。！？；：、)\]}】）]/u.test(previous)) continue;
        if (candidate.isBareOrder && next && !/[\s,.!?;:，。！？；：、)\]}】）]/u.test(next)) continue;
        if (/^[A-Za-z0-9_]+$/u.test(candidate.name) && previous && /[A-Za-z0-9_]/u.test(previous)) continue;
        return { reference: candidate.reference, start, end: cursor, query: candidate.name };
    }
    return null;
}

function canvasResourceMentionNames(reference: CanvasResourceReference, index: number, includeBareNumber: boolean) {
    const names = new Set([reference.label.trim(), reference.title.trim()].filter(Boolean));
    const order = index + 1;
    names.add(`图片${order}`);
    names.add(`图${order}`);
    names.add(`image${order}`);
    names.add(`image ${order}`);
    const imageLabelMatch = /^图片(\d+)$/u.exec(reference.label.trim());
    if (imageLabelMatch) {
        names.add(`图${imageLabelMatch[1]}`);
        names.add(`image${imageLabelMatch[1]}`);
        names.add(`image ${imageLabelMatch[1]}`);
    }
    if (includeBareNumber) names.add(String(order));
    return names;
}

function escapeRegExp(value: string) {
    return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function needsAutoMentionSeparator(nextCharacter: string | undefined) {
    return Boolean(nextCharacter && !/[\s,.!?;:，。！？；：、)\]}】）]/u.test(nextCharacter));
}

const CANVAS_RESOURCE_MENTION_BOUNDARY = /(?:$|\s|[,.!?;:，。！？；：、)\]}】）])/;

function canvasResourceReferenceMentionTokens(reference: CanvasResourceReference) {
    const tokens = [canvasResourceMentionToken(reference), `@${reference.label}`];
    if (reference.nodeId && !reference.assetId && reference.kind !== "skill" && reference.kind !== "tool") tokens.push(canvasNodeMentionToken(reference.nodeId));
    return [...new Set(tokens.filter(Boolean))];
}

function removeCanvasResourceReferenceTokens(prompt: string, references: CanvasResourceReference[]) {
    return compactRemovedCanvasMentionPrompt(
        references.reduce((value, reference) => {
            let next = value;
            for (const token of canvasResourceReferenceMentionTokens(reference)) {
                next = removeCanvasMentionToken(next, token);
            }
            return next;
        }, prompt),
    );
}

function rewriteCanvasPromptAfterReferenceChange(prompt: string, previousReferences: CanvasResourceReference[], nextReferences: CanvasResourceReference[]) {
    const previousCanvasReferences = canvasNodeBoundReferences(previousReferences);
    const nextCanvasReferences = canvasNodeBoundReferences(nextReferences);
    if (!previousCanvasReferences.length || !canvasReferenceIdentityChanged(previousCanvasReferences, nextCanvasReferences)) return prompt;

    const nextByNodeId = new Map(nextCanvasReferences.map((reference) => [reference.nodeId, reference]));
    let value = prompt;
    previousCanvasReferences.forEach((reference) => {
        const nodeToken = canvasNodeMentionToken(reference.nodeId);
        canvasResourceReferenceMentionTokens(reference).forEach((token) => {
            if (token !== nodeToken) value = replaceCanvasMentionToken(value, token, nodeToken);
        });
    });
    previousCanvasReferences
        .filter((reference) => !nextByNodeId.has(reference.nodeId))
        .forEach((reference) => {
            value = removeCanvasMentionToken(value, canvasNodeMentionToken(reference.nodeId));
        });
    value = normalizeCanvasNodeMentionTokens(value, nextCanvasReferences);
    return value === prompt ? prompt : compactRemovedCanvasMentionPrompt(value);
}

export function applyCanvasConnectionPromptSync(previousNodes: CanvasNodeData[], previousConnections: CanvasConnection[], nextNodes: CanvasNodeData[], nextConnections: CanvasConnection[], options: { clearPromptTemplate?: boolean } = {}) {
    nextNodes = detachRemovedBatchCellConnections(nextNodes, previousConnections, nextConnections);
    const previousMap = buildCanvasNodeMentionReferenceMap(previousNodes, previousConnections, nextNodes);
    const nextMap = buildCanvasNodeMentionReferenceMap(nextNodes, nextConnections, nextNodes);
    // 未完成的捕捉还没有素材槽位，断线时也要清理预填的节点引用。
    const pendingDepthIds = new Set(previousNodes.filter((node) => node.metadata?.mediaConversion?.videoDepthOnly && !getNodeResourceKind(node)).map((node) => node.id));
    const detachedDepthByTarget = new Map<string, string[]>();
    if (pendingDepthIds.size) {
        const retainedIds = new Set(nextConnections.map((connection) => connection.id));
        for (const edge of previousConnections) {
            if (!pendingDepthIds.has(edge.fromNodeId) || retainedIds.has(edge.id)) continue;
            const detached = detachedDepthByTarget.get(edge.toNodeId) || [];
            detached.push(edge.fromNodeId);
            detachedDepthByTarget.set(edge.toNodeId, detached);
        }
    }
    let changed = false;
    const mapped = nextNodes.map((node) => {
        const previousPrompt = nodeGenerationPrompt(node);
        let nextPrompt = rewriteCanvasPromptAfterReferenceChange(previousPrompt, previousMap.get(node.id) || [], nextMap.get(node.id) || []);
        for (const detachedId of detachedDepthByTarget.get(node.id) || []) {
            const token = canvasNodeMentionToken(detachedId);
            if (nextPrompt.includes(token)) {
                nextPrompt = nextPrompt === translate("canvasPage.depthCapture.referencePrompt", { video: token }) ? "" : compactRemovedCanvasMentionPrompt(removeCanvasMentionToken(nextPrompt, token));
            }
        }
        if (nextPrompt === previousPrompt) return node;
        changed = true;
        return writeCanvasNodePrompt(node, nextPrompt, options);
    });
    return changed ? mapped : nextNodes;
}

function canvasNodeBoundReferences(references: CanvasResourceReference[]) {
    return references.filter((reference) => reference.nodeId && !reference.assetId && reference.kind !== "skill" && reference.kind !== "tool");
}

function canvasReferenceIdentityChanged(previousReferences: CanvasResourceReference[], nextReferences: CanvasResourceReference[]) {
    if (previousReferences.length !== nextReferences.length) return true;
    const nextLabelByNodeId = new Map(nextReferences.map((reference) => [reference.nodeId, reference.label]));
    return previousReferences.some((reference) => nextLabelByNodeId.get(reference.nodeId) !== reference.label);
}

function removeCanvasMentionToken(value: string, token: string) {
    return replaceCanvasMentionToken(value, token, "");
}

export function replaceCanvasMentionToken(value: string, token: string, replacement: string) {
    if (!token) return value;
    const escapedToken = token.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    // Numbered media mentions can touch Chinese prose or another mention, but not a longer number.
    const boundary = /^@(图片|角色|绘图|视频|音频|文本)\d+$/.test(token) ? "(?![0-9])" : token.startsWith("@[node:") ? "" : `(?=${CANVAS_RESOURCE_MENTION_BOUNDARY.source})`;
    return value.replace(new RegExp(`${escapedToken}${boundary}`, "gu"), replacement);
}

/**
 * 替换提示词中针对某参考对象的所有引用（包含 @图片1、@原标题、@[node:xxx]）。
 * 只要提示词中存在指向该对象的标记，同步全部替换为新标记。
 */
export function replaceCanvasReferenceMentions(prompt: string, oldReference: { label?: string; title?: string; nodeId?: string }, replacementToken: string, replacementTitle?: string): string {
    let result = prompt;
    const cleanToken = replacementToken.startsWith("@") ? replacementToken : `@${replacementToken}`;
    const cleanOldLabel = oldReference.label?.replace(/^@/, "");
    if (cleanOldLabel) {
        result = replaceCanvasMentionToken(result, `@${cleanOldLabel}`, cleanToken);
    }
    const cleanOldTitle = oldReference.title?.replace(/^@/, "");
    if (cleanOldTitle && cleanOldTitle !== cleanOldLabel) {
        const cleanRepTitle = replacementTitle?.replace(/^@/, "");
        const targetTitleToken = cleanRepTitle ? `@${cleanRepTitle}` : cleanToken;
        result = replaceCanvasMentionToken(result, `@${cleanOldTitle}`, targetTitleToken);
    }
    if (oldReference.nodeId) {
        result = replaceCanvasMentionToken(result, canvasNodeMentionToken(oldReference.nodeId), cleanToken);
    }
    return result;
}

function compactRemovedCanvasMentionPrompt(value: string) {
    return value
        .replace(/[ \t]+\n/g, "\n")
        .replace(/\n{3,}/g, "\n\n")
        .replace(/[ \t]{2,}/g, " ")
        .replace(/^[ \t]+|[ \t]+$/g, "")
        .replace(/^\n+|\n+$/g, "");
}

export function buildAssetMentionReferences(assets: Asset[]): CanvasResourceReference[] {
    return assets.flatMap((asset): CanvasResourceReference[] => {
        // @ 菜单只列生成阶段能解析的素材，否则选中后必然报“没有对应的资源”。
        if (asset.kind === "model" || (asset.kind === "entity" && !isCharacterEntityAsset(asset))) return [];
        const kind: CanvasResourceKind = asset.kind === "entity" ? "character" : asset.kind;
        const previewUrl = asset.kind === "image" ? asset.data.dataUrl : asset.kind === "video" ? canvasVideoAssetPreviewUrl(asset.data.url, asset.coverUrl) : asset.coverUrl;
        const text = asset.kind === "text" ? asset.data.content : undefined;
        return [
            {
                id: `asset:${asset.id}`,
                nodeId: "",
                assetId: asset.id,
                kind,
                label: asset.title,
                title: asset.title,
                previewUrl,
                mediaUrl: asset.kind === "video" && !previewUrl ? asset.data.url : undefined,
                storageKey: "storageKey" in asset.data ? asset.data.storageKey : undefined,
                text,
                active: false,
                category: asset.category || "other",
            },
        ];
    });
}

export function buildCanvasResourceReferences(nodes: CanvasNodeData[], connections: CanvasConnection[], contextNodeId?: string | null, targetNodes?: CanvasNodeData[]) {
    const contextNodes = contextNodeId ? getMentionResourceNodes(contextNodeId, nodes, connections) : [];
    const sourceNodes = targetNodes ? uniqueCanvasNodes([...targetNodes, ...contextNodes]) : nodes;
    const globalReferences = labelResourceNodes(sourceNodes.filter(isResourceNode), false);
    const activeByNodeId = new Map(labelResourceNodes(contextNodes, true).map((reference) => [reference.nodeId, reference]));
    return globalReferences.map((reference) => activeByNodeId.get(reference.nodeId) || reference);
}

/** Agent 的 @ 菜单覆盖整个画布，而不是只覆盖可作为生成输入的资源节点。 */
export function buildCanvasAgentMentionReferences(nodes: CanvasNodeData[]): CanvasResourceReference[] {
    return nodes.map((node, index) => {
        const kind = resourceKind(node) || "text";
        const fallbackTitle = `节点 ${index + 1}`;
        return {
            id: node.id,
            nodeId: node.id,
            kind,
            label: node.title?.trim() || fallbackTitle,
            title: node.title?.trim() || fallbackTitle,
            previewUrl:
                node.metadata?.workflowKind === "character"
                    ? node.metadata.characterCoverUrl
                    : node.type === CanvasNodeType.Drawing
                      ? node.metadata?.drawingPreviewUrl
                      : kind === "video"
                        ? canvasNodeVideoPreviewUrl(node)
                        : node.metadata?.previewContent || node.metadata?.content,
            storageKey: node.metadata?.storageKey,
            previewStorageKey: kind === "video" ? node.metadata?.videoPreview?.storageKey : undefined,
            drawingId: node.type === CanvasNodeType.Drawing ? node.metadata?.drawingId : undefined,
            drawingRevision: node.type === CanvasNodeType.Drawing ? node.metadata?.drawingRevision : undefined,
            text: node.metadata?.content || nodeGenerationPrompt(node) || node.title,
            active: true,
            sourceType: node.type,
            mentionToken: canvasNodeMentionToken(node.id),
        };
    });
}

function uniqueCanvasNodes(nodes: CanvasNodeData[]) {
    const seen = new Set<string>();
    return nodes.filter((node) => {
        if (seen.has(node.id)) return false;
        seen.add(node.id);
        return true;
    });
}

export function buildNodeMentionReferences(node: CanvasNodeData, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    return labelResourceNodes(getMentionResourceNodes(node.id, nodes, connections), true);
}

export function buildCanvasNodeMentionReferenceMap(nodes: CanvasNodeData[], connections: CanvasConnection[], targetNodes: CanvasNodeData[] = nodes) {
    const resolve = buildCanvasResourceInputResolver(nodes, connections);
    return new Map(targetNodes.map((node) => [node.id, labelResourceNodes(resolve(node.id), true)]));
}

/** 批次关系属于分组，不是媒体输入；展示与提交共用这一份输入顺序解析。 */
function buildCanvasResourceInputResolver(nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const nodeById = new Map(nodes.map((node) => [node.id, node]));
    const resourceInputsByTargetId = new Map<string, CanvasNodeData[]>();
    const configTargetBySourceId = new Map<string, string>();
    for (const connection of connections) {
        const source = nodeById.get(connection.fromNodeId);
        const target = nodeById.get(connection.toNodeId);
        if (!source || !target) continue;
        if (isResourceNode(source) && target.metadata?.batchRootId !== source.id) {
            const inputs = resourceInputsByTargetId.get(target.id) || [];
            inputs.push(source);
            resourceInputsByTargetId.set(target.id, inputs);
        }
        if (target.type === CanvasNodeType.Config && !configTargetBySourceId.has(source.id)) {
            configTargetBySourceId.set(source.id, target.id);
        }
    }

    return function resolve(nodeId: string, includeSelf = false, visited = new Set<string>()): CanvasNodeData[] {
        if (visited.has(nodeId)) return [];
        visited.add(nodeId);
        const node = nodeById.get(nodeId);
        if (!node) return [];
        const configTargetId = configTargetBySourceId.get(nodeId);
        const configInputs = configTargetId ? (resourceInputsByTargetId.get(configTargetId) || []).filter((input) => input.id !== nodeId) : [];
        const ownInputs = (resourceInputsByTargetId.get(nodeId) || []).filter((input) => input.id !== nodeId);
        if (configInputs.length) return uniqueCanvasNodes(configInputs);
        if (ownInputs.length) return uniqueCanvasNodes(ownInputs);
        const batchRoot = node.metadata?.batchRootId ? nodeById.get(node.metadata.batchRootId) : undefined;
        if (batchRoot?.metadata?.isBatchRoot) return resolve(batchRoot.id, false, visited);
        return includeSelf && isResourceNode(node) ? [node] : [];
    };
}

export function buildOrderedCanvasResourceReferences(nodes: CanvasNodeData[], active = true) {
    return labelResourceNodes(nodes.filter(isResourceNode), active);
}

export function imageGenerationReferenceConnections(sourceNodeId: string, targetNodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[], createId: () => string): CanvasConnection[] {
    if (!sourceNodeId || sourceNodeId === targetNodeId) return [];
    const existing = new Set(connections.filter((connection) => connection.toNodeId === targetNodeId).map((connection) => connection.fromNodeId));
    return getMentionResourceNodes(sourceNodeId, nodes, connections)
        .filter((node) => node.id !== sourceNodeId && node.id !== targetNodeId && !existing.has(node.id))
        .map((node) => ({ id: createId(), fromNodeId: node.id, toNodeId: targetNodeId }));
}

export function getMentionResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    // 没有入边时，资源节点可以把自身当作 @图片1 / @视频1，用于图生图、视频再编辑。
    // 有入边时仍只暴露上游，避免自身把槽位序号挤掉。
    return buildCanvasResourceInputResolver(nodes, connections)(nodeId, true);
}

export function getGenerationResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    return buildCanvasResourceInputResolver(nodes, connections)(nodeId);
}

/** 收集节点自身及其上游链路中的视频节点，用于时间线片段导入定位真正的视频源。 */
export function collectUpstreamVideoNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]): CanvasNodeData[] {
    const queue = [nodeId];
    const visited = new Set<string>();
    const result: CanvasNodeData[] = [];
    while (queue.length) {
        const currentId = queue.shift()!;
        if (visited.has(currentId)) continue;
        visited.add(currentId);
        const node = nodes.find((item) => item.id === currentId);
        if (node?.type === CanvasNodeType.Video && Boolean(node.metadata?.content || node.metadata?.storageKey)) result.push(node);
        connections.filter((connection) => connection.toNodeId === currentId).forEach((connection) => queue.push(connection.fromNodeId));
    }
    return result;
}

/**
 * 该节点的直接上游素材节点（按连线取 fromNodeId，只保留构成素材的）。
 * 扩展节点经 CanvasNodeGraphContext 复用它，不要另写一份取上游的逻辑。
 */
export function getContextResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    return connections
        .filter((connection) => connection.toNodeId === nodeId)
        .map((connection) => nodes.find((node) => node.id === connection.fromNodeId))
        .filter((node): node is CanvasNodeData => Boolean(node && isResourceNode(node)));
}

/**
 * 调整目标节点的素材输入边顺序。连接数组是引用编号的唯一顺序源；只替换相关
 * 输入边所在槽位，避免改变主链和其他节点的连线顺序。
 */
export function reorderCanvasResourceConnections(targetNodeId: string, orderedNodeIds: string[], nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const uniqueOrder = [...new Set(orderedNodeIds.filter(Boolean))];
    if (uniqueOrder.length < 2) return connections;
    const configNodeId = connections.find((connection) => connection.fromNodeId === targetNodeId && nodes.find((node) => node.id === connection.toNodeId)?.type === CanvasNodeType.Config)?.toNodeId;
    const configInputs = configNodeId ? getContextResourceNodes(configNodeId, nodes, connections).filter((node) => node.id !== targetNodeId) : [];
    const receiverId = configInputs.length ? configNodeId! : targetNodeId;
    const orderSet = new Set(uniqueOrder);
    const slots = connections.map((connection, index) => ({ connection, index })).filter(({ connection }) => connection.toNodeId === receiverId && orderSet.has(connection.fromNodeId));
    if (slots.length !== uniqueOrder.length) return connections;
    const connectionBySource = new Map(slots.map(({ connection }) => [connection.fromNodeId, connection]));
    if (uniqueOrder.some((nodeId) => !connectionBySource.has(nodeId))) return connections;
    const reordered = uniqueOrder.map((nodeId) => connectionBySource.get(nodeId)!);
    if (slots.every(({ connection }, index) => connection === reordered[index])) return connections;
    const next = [...connections];
    slots.forEach(({ index }, orderIndex) => {
        next[index] = reordered[orderIndex];
    });
    return next;
}

function labelResourceNodes(nodes: CanvasNodeData[], active: boolean) {
    const nextLabel = createCanvasReferenceLabeler();
    return nodes.flatMap((node): CanvasResourceReference[] => {
        const kind = resourceKind(node);
        if (!kind) return [];
        const label = nextLabel(node.type === CanvasNodeType.Drawing ? "drawing" : kind);
        return [
            {
                id: node.id,
                nodeId: node.id,
                kind,
                label,
                title: node.title || label,
                // Keep the stable numbered label for serialization (for example
                // @图片1), while showing the canvas node's own name in the
                // inline mention chip and mention picker.  The generated prompt
                // must continue to use `label` so existing references and
                // connection rewrites remain backwards compatible.
                displayLabel: node.title?.trim() || label,
                previewUrl:
                    node.metadata?.workflowKind === "character"
                        ? node.metadata.characterCoverUrl
                        : node.type === CanvasNodeType.Drawing
                          ? node.metadata?.drawingPreviewUrl
                          : kind === "video"
                            ? canvasNodeVideoPreviewUrl(node)
                            : node.metadata?.previewContent || node.metadata?.content,
                storageKey: node.metadata?.storageKey,
                previewStorageKey: kind === "video" ? node.metadata?.videoPreview?.storageKey : undefined,
                drawingId: node.type === CanvasNodeType.Drawing ? node.metadata?.drawingId : undefined,
                drawingRevision: node.type === CanvasNodeType.Drawing ? node.metadata?.drawingRevision : undefined,
                mediaUrl: kind === "audio" ? node.metadata?.content : undefined,
                durationMs: kind === "audio" || kind === "video" ? node.metadata?.durationMs : undefined,
                text:
                    node.metadata?.workflowKind === "character"
                        ? node.metadata.characterPrompt
                        : node.type === CanvasNodeType.Text
                          ? node.metadata?.content || node.metadata?.prompt
                          : node.type === CanvasNodeType.Skill
                            ? skillResourceText(node)
                            : undefined,
                active,
                sourceType: node.type,
            },
        ];
    });
}

function isResourceNode(node: CanvasNodeData) {
    return Boolean(resourceKind(node));
}

function resourceKind(node: CanvasNodeData): CanvasResourceKind | null {
    // 角色卡是跨类型覆盖：任何节点带上角色元数据都按角色处理，故先于按类型判定。
    if (node.metadata?.workflowKind === "character" && (node.metadata.characterAssetId || node.metadata.officialAssetId)) return "character";
    return getNodeResourceKind(node);
}

function skillResourceText(node: CanvasNodeData) {
    const skill = node.metadata?.skillSnapshot;
    if (!skill) return node.metadata?.content || "";
    return [skill.name, skill.description, skill.template, skill.outputContract].filter(Boolean).join("\n\n");
}

export function buildToolMentionReference(toolId: number, label: string, type: string, icon: string): CanvasResourceReference {
    return {
        id: `tool:${type}:${toolId}`,
        nodeId: `tool:${type}:${toolId}`,
        kind: "tool",
        label,
        title: label,
        active: true,
        toolId,
        toolType: type,
        toolIcon: icon,
        mentionToken: canvasToolMentionToken(toolId, label, type, icon),
    };
}
import { detachRemovedBatchCellConnections } from "./canvas-batch-references";
