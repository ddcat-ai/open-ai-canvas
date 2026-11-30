import { expect, test } from "bun:test";
import { cutCaptionFrames, cutCaptionTrack, cutSrt, editedCueTrack, importCutSrt } from "../src/lib/drama/cut-captions";
import {
    applyCutEdit,
    canSplitClip,
    clipDuration,
    CUT_SPEEDS,
    cutFadeGain,
    cutFades,
    cutFadeWindow,
    cutFramingAt,
    cutInsertionTime,
    cutLayout,
    cutMotionPoints,
    cutTimecode,
    cutTransform,
    maxEqualCutParts,
    overlayPosition,
    sourceAt,
    wholeClip,
    type EpisodeCut,
} from "../src/lib/drama/episode-cut";
import { hasPartialAudioFade } from "../src/services/drama-timeline-studio";

test("新建剧情段以正片作为初始出点，手动剪点仍可用完整素材", () => {
    const asset = { id: "video", origin: "episode" as const, name: "来信", durationMs: 15000, contentDurationMs: 9200 };
    const clip = wholeClip(asset, "scene");
    expect([clip.inMs, clip.outMs, clip.asset.durationMs]).toEqual([0, 9200, 15000]);
    const edited = applyCutEdit({ clips: [clip], music: null }, { type: "trim", id: clip.id, inMs: 800, outMs: 14800 });
    expect([edited.clips[0].inMs, edited.clips[0].outMs]).toEqual([800, 14800]);
    expect(wholeClip({ ...asset, contentDurationMs: 0 }, "legacy").outMs).toBe(15000);
    expect(wholeClip({ ...asset, durationMs: 8400 }, "shorter").outMs).toBe(8400);
});

test("在变速片段中手动插字卡，字幕让开字卡，后续音画同步后移", () => {
    const asset = { id: "source", origin: "episode" as const, name: "院外", durationMs: 7000 };
    const take = { ...wholeClip(asset, "scene"), inMs: 1000, speed: 2, caption: "原片台词" };
    const card = wholeClip({ id: "title", origin: "file", name: "字卡 · 次日", durationMs: 1500 }, "card");
    const cut: EpisodeCut = {
        clips: [take],
        music: { asset, startMs: 0, volume: 0.3 },
        audioLayers: [{ id: "voice", role: "voice", asset, startMs: 1000, volume: 1 }],
        overlay: { asset, startMs: 2000, durationMs: 500, scale: 0.35, corner: "tr" },
        captions: [
            { id: "crossing", startMs: 400, endMs: 1400, text: "过门" },
            { id: "after", startMs: 1500, endMs: 2000, text: "进屋" },
        ],
    };
    const edit = { type: "insert" as const, clip: card, atMs: 1000, rightId: "right" };
    const result = applyCutEdit(cut, edit);
    expect(result.clips.map(({ id, inMs, outMs }) => [id, inMs, outMs])).toEqual([
        ["scene", 1000, 3000],
        ["card", 0, 1500],
        ["right", 3000, 7000],
    ]);
    expect(cutLayout(result.clips).at(-1)?.end).toBe(4500);
    expect(result.captions?.map(({ startMs, endMs, text }) => [startMs, endMs, text])).toEqual([
        [400, 1000, "过门"],
        [2500, 2900, "过门"],
        [3000, 3500, "进屋"],
    ]);
    expect(result.music).toBe(cut.music);
    expect(result.audioLayers?.[0].startMs).toBe(2500);
    expect(result.overlay?.startMs).toBe(3500);
    const withoutTrack = applyCutEdit({ ...cut, captions: undefined }, edit);
    expect(cutCaptionTrack(withoutTrack).map(({ startMs, endMs }) => [startMs, endMs])).toEqual([
        [0, 1000],
        [2500, 4500],
    ]);
    const [row] = cutLayout(cut.clips);
    for (const [position, exact, ids] of [
        [10, 0, ["card", "scene"]],
        [2999, 3000, ["scene", "card"]],
    ] as const) {
        const atMs = cutInsertionTime(row, position);
        expect(atMs).toBe(exact);
        expect(applyCutEdit(cut, { ...edit, atMs }).clips.map(({ id }) => id)).toEqual([...ids]);
    }
    expect(applyCutEdit(cut, { ...edit, atMs: 3001 })).toBe(cut);
});

test("trim, split and reorder keep the original media range, caption and gain", () => {
    const asset = { id: "video", origin: "episode" as const, name: "镜头", durationMs: 6000 };
    const original: EpisodeCut = { clips: [wholeClip(asset, "first")], music: null };
    let cut = applyCutEdit(original, { type: "trim", id: "first", inMs: 1200, outMs: 5600 });
    cut = applyCutEdit(cut, { type: "volume", id: "first", value: 0.42 });
    cut = applyCutEdit(cut, { type: "caption", id: "first", text: "回家" });
    cut = applyCutEdit(cut, { type: "split", id: "first", offsetMs: 900, newId: "second" });
    cut = applyCutEdit(cut, { type: "move", id: "second", to: 0 });
    expect(cut.clips.map(({ id, inMs, outMs, volume, caption }) => [id, inMs, outMs, volume, caption])).toEqual([
        ["second", 2100, 5600, 0.42, "回家"],
        ["first", 1200, 2100, 0.42, "回家"],
    ]);
    expect(cutLayout(cut.clips).map(({ start, end }) => [start, end])).toEqual([
        [0, 3500],
        [3500, 4400],
    ]);
    expect(original.clips).toEqual([wholeClip(asset, "first")]);
    expect(applyCutEdit(cut, { type: "split", id: "second", offsetMs: 0, newId: "empty" })).toBe(cut);
});

test("变速后的拆分、淡化和叠加使用各自的时间基准", () => {
    const asset = { id: "take", origin: "file" as const, name: "镜头", durationMs: 6000 };
    const initial: EpisodeCut = { clips: [{ ...wholeClip(asset, "take"), inMs: 1000, outMs: 5000, fadeInMs: 300, fadeOutMs: 400 }], music: null };
    const fast = applyCutEdit(initial, { type: "speed", id: "take", speed: 2 });
    expect(clipDuration(fast.clips[0])).toBe(2000);
    expect(sourceAt(fast.clips[0], 750)).toBe(2500);
    const split = applyCutEdit(fast, { type: "split", id: "take", newId: "tail", offsetMs: 750 });
    expect(cutLayout(split.clips).map(({ start, end }) => [start, end])).toEqual([
        [0, 750],
        [750, 2000],
    ]);
    expect(split.clips.map(cutFades)).toEqual([
        { fadeIn: 300, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 400 },
    ]);
    const overlay = { asset, startMs: 500, durationMs: 1000, corner: "tr" as const, scale: 0.35 };
    const layered = applyCutEdit(split, { type: "overlay", overlay });
    expect(overlayPosition(overlay)).toEqual({ x: 0.61, y: 0.04 });
    expect(applyCutEdit(layered, { type: "duplicate", id: "take", newId: "copy" }).clips[1].speed).toBe(2);
    expect(applyCutEdit(layered, { type: "overlay", overlay: { ...overlay, durationMs: 6001 } })).toBe(layered);
    expect(applyCutEdit(layered, { type: "speed", id: "take", speed: 0 })).toBe(layered);
});

test("等分只替换选中的源区间，每段独立，全部切点一次生效", () => {
    const asset = { id: "one-video", origin: "file" as const, name: "成片", durationMs: 9000 };
    const clip = { ...wholeClip(asset, "main"), inMs: 1001, outMs: 7003, volume: 0.4, caption: "回家", speed: 1.5, fadeInMs: 120, fadeOutMs: 140 };
    const before = wholeClip(asset, "before");
    const after = wholeClip(asset, "after");
    const project: EpisodeCut = { clips: [before, clip, after], captions: [{ id: "cue", text: "整轨", startMs: 400, endMs: 1200 }], music: { asset, startMs: 0, volume: 0.25 } };
    const divided = applyCutEdit(project, { type: "splitEqual", id: clip.id, newIds: ["middle", "right"] });
    expect(divided.clips.map((part) => part.id)).toEqual(["before", "main", "middle", "right", "after"]);
    const parts = divided.clips.slice(1, 4);
    expect(parts.map(({ inMs, outMs }) => [inMs, outMs])).toEqual([
        [1001, 3002],
        [3002, 5002],
        [5002, 7003],
    ]);
    expect(parts.map(cutFades)).toEqual([
        { fadeIn: 120, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 140 },
    ]);
    expect(parts.every((part) => part.asset === asset && part.volume === clip.volume && part.speed === clip.speed && part.caption === clip.caption)).toBe(true);
    expect(divided.captions).toBe(project.captions);
    expect(divided.music).toBe(project.music);
    expect(divided.clips[0]).toBe(before);
    expect(divided.clips.at(-1)).toBe(after);
    const trimmed = applyCutEdit(divided, { type: "trim", id: "middle", inMs: 3600, outMs: 4100 });
    expect(trimmed.clips[1]).toBe(parts[0]);
    expect(trimmed.clips[2].inMs).toBe(3600);
    expect(trimmed.clips[3]).toBe(parts[2]);
    expect(project.clips[1]).toEqual(clip);
    expect(maxEqualCutParts(clip)).toBe(60);
    for (const newIds of [[], ["middle", "middle"], [before.id], Array.from({ length: 60 }, (_, index) => `part-${index}`)]) {
        expect(applyCutEdit(project, { type: "splitEqual", id: clip.id, newIds })).toBe(project);
    }
});

test("在变速片段上连续下刀和多等分都保持总时长与相邻素材边界", () => {
    const asset = { id: "take", origin: "episode" as const, name: "原片", durationMs: 9000 };
    for (const speed of CUT_SPEEDS) {
        const clip = { ...wholeClip(asset, "part-0"), inMs: 103, outMs: 8384, speed };
        const original = { clips: [clip], music: null };
        const originalDuration = clipDuration(clip);
        const positions = [417, 1007, 1429];
        let project: EpisodeCut = original;
        for (const [index, position] of positions.entries()) {
            const active = cutLayout(project.clips).at(-1)!;
            const offsetMs = position - active.start;
            expect(canSplitClip(active.clip, offsetMs)).toBe(true);
            project = applyCutEdit(project, { type: "split", id: active.clip.id, offsetMs, newId: `part-${index + 1}` });
            expect(Math.abs(cutLayout(project.clips).at(-1)!.start - position)).toBeLessThanOrEqual(1);
            expect(cutLayout(project.clips).at(-1)!.end).toBe(originalDuration);
        }
        const equal = applyCutEdit(original, { type: "splitEqual", id: clip.id, newIds: Array.from({ length: 81 }, (_, index) => `equal-${index}`) });
        expect(equal.clips).toHaveLength(82);
        for (const cut of [project, equal]) {
            expect(cut.clips[0].inMs).toBe(clip.inMs);
            expect(cut.clips.at(-1)!.outMs).toBe(clip.outMs);
            for (const [index, part] of cut.clips.entries()) {
                if (index) expect(part.inMs).toBe(cut.clips[index - 1].outMs);
                expect(sourceAt(part, 0)).toBe(part.inMs);
                expect(sourceAt(part, clipDuration(part))).toBe(part.outMs);
            }
            expect(cutLayout(cut.clips).at(-1)!.end).toBe(originalDuration);
        }
        for (const offsetMs of [0, 10, originalDuration, NaN]) {
            expect(canSplitClip(clip, offsetMs)).toBe(false);
            expect(applyCutEdit(original, { type: "split", id: clip.id, newId: "invalid", offsetMs })).toBe(original);
        }
    }
});

test("切过淡化内部并继续等分时，每一帧亮度和原声增益与原素材一致", () => {
    const asset = { id: "stage", origin: "episode" as const, name: "舞台", durationMs: 10000 };
    for (const speed of [0.75, 1, 1.5]) {
        const clip = { ...wholeClip(asset, "main"), inMs: 731, outMs: 6731, speed, volume: 0.8, fadeInMs: 1800, fadeOutMs: 1700 };
        const original: EpisodeCut = { clips: [clip], music: null };
        const originalFade = cutFadeWindow(clip);
        const first = applyCutEdit(original, { type: "split", id: clip.id, offsetMs: 601, newId: "tail" });
        const split = applyCutEdit(first, { type: "splitEqual", id: "tail", newIds: ["middle", "penultimate", "end"] });
        expect(split.clips).toHaveLength(5);
        for (const { clip: part, start, end } of cutLayout(split.clips)) {
            const window = cutFadeWindow(part);
            for (const offset of [0, (end - start) / 3, (2 * (end - start)) / 3, end - start]) expect(cutFadeGain(window, offset)).toBeCloseTo(cutFadeGain(originalFade, start + offset), 10);
        }
        const reshaped = applyCutEdit(split, { type: "fade", id: "tail", edge: "fadeInMs", ms: 200 });
        const adjusted = cutFadeWindow(reshaped.clips[1]);
        expect(cutFadeGain(adjusted, 0)).toBe(0);
        expect(cutFadeGain(adjusted, 100)).toBe(0.5);
        expect(cutFadeGain(adjusted, 200)).toBe(1);
    }
});

test("工程导出只提示音量与首尾淡化无法还原的半段原声渐变", () => {
    const asset = { id: "stage", origin: "file" as const, name: "舞台", durationMs: 6000 };
    const original: EpisodeCut = { clips: [{ ...wholeClip(asset, "all"), fadeInMs: 2000, fadeOutMs: 2000 }], music: null };
    const thirds = applyCutEdit(original, { type: "splitEqual", id: "all", newIds: ["middle", "tail"] });
    expect(thirds.clips.map(cutFades)).toEqual([
        { fadeIn: 2000, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 0 },
        { fadeIn: 0, fadeOut: 2000 },
    ]);
    expect(hasPartialAudioFade(thirds)).toBe(false);
    const trimmed = applyCutEdit(original, { type: "split", id: "all", offsetMs: 1000, newId: "halfway" });
    expect(hasPartialAudioFade(trimmed)).toBe(true);
    expect(hasPartialAudioFade({ ...trimmed, clips: [trimmed.clips[0]] })).toBe(false);
    expect(hasPartialAudioFade(applyCutEdit(trimmed, { type: "volume", id: "halfway", value: 0 }))).toBe(false);
});

test("运镜关键帧锚定源画面，变速拆分或裁切后仍衔接", () => {
    const asset = { id: "garden", origin: "file" as const, name: "庭院", durationMs: 6000 };
    const initial = { clips: [{ ...wholeClip(asset, "shot"), inMs: 1000, outMs: 5000, speed: 2 }], music: null };
    const wide = { scale: 1.2, panX: -0.5, panY: 0 };
    const close = { scale: 1.8, panX: 1, panY: 0.5 };
    let cut = applyCutEdit(initial, { type: "framingKey", id: "shot", sourceMs: 3500, framing: close });
    cut = applyCutEdit(cut, { type: "framingKey", id: "shot", sourceMs: 1500, framing: wide });
    const clip = cut.clips[0];
    expect(cutFramingAt(clip, 1000)).toEqual(wide);
    expect(cutFramingAt(clip, 4000)).toEqual(close);
    const mid = cutTransform(cutFramingAt(clip, 2500));
    expect(mid.scale).toBeCloseTo(1.5);
    expect(mid.x).toBeCloseTo(-17.5);
    expect(mid.y).toBeCloseTo(-10);
    const split = applyCutEdit(cut, { type: "split", id: "shot", offsetMs: 750, newId: "next" });
    expect(cutMotionPoints(split.clips[0]).at(-1)).toEqual({ offsetMs: 750, ...mid });
    expect(cutMotionPoints(split.clips[1])[0]).toEqual({ offsetMs: 0, ...mid });
    const trimmed = applyCutEdit(cut, { type: "trim", id: "shot", inMs: 2000, outMs: 3000 });
    const points = cutMotionPoints(trimmed.clips[0]);
    expect(points.map(({ offsetMs }) => offsetMs)).toEqual([0, 500]);
    expect(points[0].scale).toBeCloseTo(1.35);
    expect(points[1].scale).toBeCloseTo(1.65);
    const removed = applyCutEdit(cut, { type: "framingKey", id: "shot", sourceMs: 1510, framing: null });
    expect(removed.clips[0].framingKeys?.length).toBe(1);
    const still = applyCutEdit(removed, { type: "framingKey", id: "shot", sourceMs: 3500, framing: null });
    expect(cutFramingAt(still.clips[0], 2000)).toEqual(close);
    expect(cutTimecode(33)).toBe("00:00:00:01");
    expect(cutTimecode(3_600_967)).toBe("01:00:00:29");
});

test("字幕按工程时间跨镜头，导入与导出保留间隙，短片尾只剪交付范围", () => {
    const asset = { id: "take", origin: "file" as const, name: "镜头", durationMs: 1000 };
    const original: EpisodeCut = { clips: [{ ...wholeClip(asset, "first"), caption: "旧稿字幕" }, wholeClip(asset, "second")], music: null };
    expect(cutCaptionTrack(original)[0].endMs).toBe(1000);
    const srt = "1\n00:00:00,200 --> 00:00:01,300\n跨镜一句\n\n2\n00:00:01,500 --> 00:00:01,900\n收尾\n";
    const track = importCutSrt(srt, [], 2000);
    expect(cutSrt(track, 2000)).toBe(srt);
    expect(cutCaptionFrames(track, 1600)).toEqual([
        { text: "", frames: 6 },
        { text: "跨镜一句", frames: 33 },
        { text: "", frames: 6 },
        { text: "收尾", frames: 3 },
    ]);
    const cut = applyCutEdit(original, { type: "captions", cues: track });
    expect(cutCaptionTrack(applyCutEdit(cut, { type: "move", id: "second", to: 0 }))).toEqual(track);
    expect(() => editedCueTrack(track, [{ ...track[1], startMs: 1100 }], 2000)).toThrow("重叠");
    expect(() => importCutSrt(srt + "\n损坏的字幕", [], 2000)).toThrow("完整 SRT");
    expect(() => importCutSrt(srt, [], 1500)).toThrow("本集范围");
    expect(cutSrt(track, 1200)).toContain("00:00:01,200");
});
