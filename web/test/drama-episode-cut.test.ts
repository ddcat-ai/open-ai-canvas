import { expect, test } from "bun:test";
import { cutCaptionFrames, cutCaptionTrack, cutSrt, editedCueTrack, importCutSrt } from "../src/lib/drama/cut-captions";
import { applyCutEdit, clipDuration, cutFades, cutFramingAt, cutLayout, cutMotionPoints, cutTimecode, cutTransform, overlayPosition, sourceAt, wholeClip, type EpisodeCut } from "../src/lib/drama/episode-cut";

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
