import { canvasAssetKind, type CanvasAssetKind } from "./canvas-asset-catalog";
import { currentMediaVersion, listMediaVersions, mediaVersionPreviewNode } from "./canvas-media-versions";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { applyCutEdit, cutInsertionTime, cutLayout, wholeClip, type CutAsset, type EpisodeCut } from "@/lib/drama/episode-cut";
import { cutCaptionTrack, editedCueTrack } from "@/lib/drama/cut-captions";

export const CUT_RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4"] as const;
export type CanvasCut = EpisodeCut & { aspectRatio?: (typeof CUT_RATIOS)[number] };
export type CanvasCutSource = { key: string; name: string; kind: CanvasAssetKind; node: CanvasNodeData };
export type CutDestination = "picture" | "audio" | "voice" | "ambience" | "overlay" | "captions";

export function canvasCutKey(scope: string, canvasId: string) {
    if (!scope.trim() || !canvasId.trim()) throw new Error("缺少账号或画布，无法保存剪辑稿");
    return JSON.stringify([scope, "canvas", canvasId, "cut"]);
}

/** 剪辑按可引入的版本展示。批次根的主图在子节点里已有一份，合成成品则单列。 */
export function canvasCutSources(nodes: CanvasNodeData[]) {
    const items: CanvasCutSource[] = [];
    const byId = new Map(nodes.map((node) => [node.id, node]));
    for (const node of nodes) {
        const m = node.metadata;
        if (!m || m.fileUpload) continue;
        if (node.type === CanvasNodeType.Script) {
            for (const row of m.storyboard?.rows ?? []) {
                const text = row.dialogue?.trim();
                if (text) items.push({ key: `${node.id}:line:${row.id}`, name: `${node.title} · 镜头 ${row.shotNumber}`, kind: "txt", node: { ...node, metadata: { content: text } } });
            }
            continue;
        }
        const current = currentMediaVersion(node);
        const primary = m.primaryImageId && byId.get(m.primaryImageId);
        const repeated = m.isBatchRoot && primary && primary.metadata?.batchRootId === node.id && (m.storageKey ? m.storageKey === primary.metadata.storageKey : m.content === primary.metadata.content);
        const kind = canvasAssetKind(node);
        if (kind && !repeated && (!m.imageLayerGroup?.compositeStatus || m.imageLayerGroup.compositeStatus === "ready")) {
            items.push({ key: node.id, name: node.title, kind, node });
        }
        for (const version of listMediaVersions(node)) {
            if (version.id === current?.id) continue;
            const preview = mediaVersionPreviewNode(node, version);
            const versionKind = canvasAssetKind(preview);
            if (versionKind) items.push({ key: preview.id, name: `${node.title} · V${version.number}`, kind: versionKind, node: preview });
        }
    }
    return items;
}

export function defaultCutDestination(kind: CanvasAssetKind): CutDestination {
    if (kind === "audio") return "audio";
    if (kind === "txt" || kind === "markdown") return "captions";
    return "picture";
}

export function addCutMedia(cut: CanvasCut, asset: CutAsset, destination: Exclude<CutDestination, "captions">, time?: number) {
    const layout = cutLayout(cut.clips);
    const duration = layout.at(-1)?.end ?? 0;
    if (destination === "picture") {
        const clip = wholeClip(asset, crypto.randomUUID());
        const row = time !== undefined && layout.find((item) => time >= item.start && time < item.end);
        const at = row ? cutInsertionTime(row, time!) : duration;
        const next = at === duration ? applyCutEdit(cut, { type: "append", clip }) : applyCutEdit(cut, { type: "insert", clip, atMs: at, rightId: crypto.randomUUID() });
        if (next === cut) throw new Error("当前位置无法插入，请移到片段边界重试");
        return { next, at };
    }
    if (!duration) throw new Error("请先添加画面或字卡");
    const at = time !== undefined && time >= 0 && time < duration ? Math.round(time) : 0;
    if (destination === "overlay") {
        const overlay = { asset, startMs: at, durationMs: Math.min(duration - at, asset.contentDurationMs ?? asset.durationMs), scale: 0.35, corner: "tr" as const };
        return { next: applyCutEdit(cut, { type: "overlay", overlay }), at };
    }
    const track = { asset, startMs: at, volume: destination === "voice" ? 1 : destination === "audio" ? 0.5 : 0.35 };
    const next = destination === "audio" ? applyCutEdit(cut, { type: "music", music: track }) : applyCutEdit(cut, { type: "audioLayer", layer: { ...track, id: crypto.randomUUID(), role: destination } });
    return { next, at };
}

export function addCutText(cut: CanvasCut, text: string, at: number) {
    const duration = cutLayout(cut.clips).at(-1)?.end ?? 0;
    const cues = cutCaptionTrack(cut);
    const startMs = at >= duration ? 0 : at;
    const limit = cues.find((item) => item.startMs >= startMs)?.startMs ?? duration;
    if (!duration || limit <= startMs || cues.some((cue) => cue.startMs < startMs && startMs < cue.endMs)) throw new Error("请把播放头移到空白字幕区");
    // 长文按段落和标点拆开，所有字幕必须放得下才一起写入，避免覆盖下一句或截掉后文。
    const parts: string[] = [];
    for (const line of text.trim().split(/\r?\n/)) {
        const chars = Array.from(line.trim());
        for (let start = 0; start < chars.length;) {
            let end = Math.min(chars.length, start + 30);
            if (end < chars.length) {
                const boundary = chars.slice(start, end).findLastIndex((char) => /[。！？；，、.!?,;\s]/u.test(char));
                if (boundary >= 14) end = start + boundary + 1;
            }
            const value = chars.slice(start, end).join("").trim();
            if (value) parts.push(value);
            start = end;
        }
    }
    if (!parts.length) throw new Error("请输入字幕文字");
    const available = Math.min(limit - startMs, duration - startMs, 3000 * parts.length);
    if (parts.length > 1 && available < parts.length * 1000) throw new Error(`文字需要拆成 ${parts.length} 条字幕，请预留至少 ${parts.length} 秒的空白字幕区，或分段添加`);
    const time = (index: number) => startMs + Math.floor((index * available) / parts.length);
    const changed = parts.map((part, index) => ({ id: crypto.randomUUID(), startMs: time(index), endMs: time(index + 1), text: part }));
    return { cue: changed[0], next: applyCutEdit(cut, { type: "captions", cues: editedCueTrack(cues, changed, duration) }) };
}
