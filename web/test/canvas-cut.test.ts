import { expect, test } from "bun:test";
import { canvasCutKey, canvasCutSources, addCutMedia, addCutText, defaultCutDestination, type CanvasCut } from "../src/lib/canvas/canvas-cut";
import { createStoryboardRow } from "../src/lib/canvas/canvas-project-domain";
import { applyCutEdit, cutLayout, type CutAsset } from "../src/lib/drama/episode-cut";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

const image: CutAsset = { origin: "file", id: "sun", name: "晨光", durationMs: 60000, contentDurationMs: 3000, still: true };
const video: CutAsset = { origin: "file", id: "scene", name: "远景", durationMs: 2400 };
const sound: CutAsset = { origin: "file", id: "wind", name: "风声", durationMs: 6000 };
const empty: CanvasCut = { clips: [], music: null, aspectRatio: "9:16" };
function node(id: string, type: CanvasNodeType, metadata?: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id, type, title: id, metadata, position: { x: 10, y: 0 }, width: 100, height: 50 };
}

test("画布和短剧草稿按账号、画布与来源分别存储", () => {
    const key = canvasCutKey("account-a", "project");
    expect(key).not.toBe(canvasCutKey("account-b", "project"));
    expect(key).not.toBe(canvasCutKey("account-a", "other"));
    expect(key).not.toBe(JSON.stringify(["account-a", "canvas", "project"]));
    expect(() => canvasCutKey("", "project")).toThrow();
    expect(() => canvasCutKey("account-a", " ")).toThrow();
});

test("画布素材包含媒体历史、文本、Markdown、分镜台词，过滤空节点和批次重复主图", () => {
    const picture = node("sun", CanvasNodeType.Image, {
        storageKey: "resource:sun",
        currentMediaVersionId: "v2",
        mediaVersions: ["dawn", "sun"].map((value, i) => ({ id: `v${i + 1}`, number: i + 1, createdAt: "2026-01-01T00:00:00Z", source: "upload", media: { storageKey: `resource:${value}` } })),
    });
    const list = canvasCutSources([
        picture,
        node("empty", CanvasNodeType.Image),
        node("root", CanvasNodeType.Image, { isBatchRoot: true, primaryImageId: "child", storageKey: "resource:lake" }),
        node("child", CanvasNodeType.Image, { batchRootId: "root", storageKey: "resource:lake" }),
        node("scene", CanvasNodeType.Video, { content: "blob:scene" }),
        node("wind", CanvasNodeType.Audio, { storageKey: "resource:wind" }),
        node("title", CanvasNodeType.Text, { content: "第一幕" }),
        node("notes.md", CanvasNodeType.Text, { content: "笔记" }),
        node("script", CanvasNodeType.Script, { storyboard: { rows: [createStoryboardRow(1, { id: "line-a", dialogue: " 等风来。 " }), createStoryboardRow(2)], visibleColumns: ["dialogue"], referenceNodeIds: [] } }),
    ]);
    expect(list.map(({ key }) => key)).toEqual(["sun", "sun:version:v1", "child", "scene", "wind", "title", "notes.md", "script:line:line-a"]);
    expect(list[1].node.metadata?.storageKey).toBe("resource:dawn");
    expect(picture.metadata?.storageKey).toBe("resource:sun");
    expect(list.at(-1)?.node.metadata?.content).toBe("等风来。");
    expect(list.map(({ kind }) => defaultCutDestination(kind))).toEqual(["picture", "picture", "picture", "picture", "audio", "captions", "captions", "captions"]);
});

test("图片按三秒静帧加入，裁切后仍可接视频，画幅和原稿不变", () => {
    const first = addCutMedia(empty, image, "picture").next;
    const clip = first.clips[0];
    expect([clip.inMs, clip.outMs, clip.volume]).toEqual([0, 3000, 0]);
    const trimmed = applyCutEdit(first, { type: "trim", id: clip.id, inMs: 0, outMs: 4100 });
    const { at, next } = addCutMedia(trimmed, video, "picture");
    expect(at).toBe(4100);
    expect(cutLayout(next.clips).at(-1)?.end).toBe(6500);
    expect((next as CanvasCut).aspectRatio).toBe("9:16");
    expect(clip.outMs).toBe(3000);
    expect(next.clips[1].volume).toBe(1);
    expect(empty.clips).toHaveLength(0);
});

test("主轨中间插入自动切分，后方画中画、配乐和独立音轨顺移，跨点字幕分开", () => {
    let cut = addCutMedia(empty, video, "picture").next;
    cut = addCutText(cut, "开场", 0).next;
    cut = addCutMedia(cut, image, "overlay", 1400).next;
    cut = addCutMedia(cut, sound, "audio", 1700).next;
    cut = addCutMedia(cut, sound, "voice", 1200).next;
    cut = addCutMedia(cut, sound, "ambience", 100).next;
    const result = addCutMedia(cut, image, "picture", 1200);
    expect(result.at).toBe(1200);
    const next = result.next;
    expect(next.clips.map((c) => [c.asset.id, c.inMs, c.outMs])).toEqual([
        ["scene", 0, 1200],
        ["sun", 0, 3000],
        ["scene", 1200, 2400],
    ]);
    expect(new Set(next.clips.map((c) => c.id)).size).toBe(3);
    expect(next.captions?.map((c) => [c.startMs, c.endMs])).toEqual([
        [0, 1200],
        [4200, 5400],
    ]);
    expect(next.overlay?.startMs).toBe(4400);
    expect(next.music?.startMs).toBe(4700);
    expect(next.audioLayers?.map((layer) => layer.startMs)).toEqual([4200, 100]);
    expect(cut.clips).toHaveLength(1);
    expect(cut.captions).toHaveLength(1);
});

test("吸附最短片段边界，字幕限定空档，不覆盖已有字幕", () => {
    const base = addCutMedia(empty, video, "picture").next;
    expect(addCutMedia(base, image, "picture", 20).at).toBe(0);
    expect(addCutMedia(base, image, "picture", 2390).at).toBe(2400);
    expect(() => addCutMedia(empty, image, "overlay")).toThrow();
    expect(() => addCutMedia(empty, sound, "audio")).toThrow();
    const late = addCutText(base, "最后一句", 1500).next;
    expect(addCutText(late, "开场", 100).cue.endMs).toBe(1500);
    expect(() => addCutText(late, "冲突", 1800)).toThrow("空白字幕区");
    expect(() => addCutText(base, "   ", 0)).toThrow("字幕文字");
    expect(late.captions?.[0].text).toBe("最后一句");
});

test("长文按换行、标点拆成独立字幕且一次撤销，不静默丢弃超出空档的文字", () => {
    const cut = addCutMedia(empty, image, "picture").next;
    const line = "远山的另一边有座小小的房子，";
    const more = "云层背后传来回声，天空渐渐变得明亮。";
    const text = `${line}${more}\r\n\n日出。`;
    const result = addCutText(cut, text, 0);
    expect(result.next.captions?.map(({ startMs, endMs, text }) => [startMs, endMs, text])).toEqual([
        [0, 1000, `${line}云层背后传来回声，`],
        [1000, 2000, "天空渐渐变得明亮。"],
        [2000, 3000, "日出。"],
    ]);
    expect(result.cue.id).toBe(result.next.captions?.[0].id);
    expect(() => addCutText(cut, text, 1)).toThrow("至少 3 秒");
    expect(cut.captions).toBeUndefined();
});
