import assert from "node:assert/strict";
import { test } from "node:test";

import { averageShotSeconds, clampEpisodeSeconds, formatEpisodeSeconds, lineTarget, normalizeStoryboard, parseEpisodeSeconds, segmentLimits, shotTarget } from "./storyboard";

test("parses free-form episode durations", () => {
    assert.equal(parseEpisodeSeconds("90"), 90);
    assert.equal(parseEpisodeSeconds("5分钟"), 300);
    assert.equal(parseEpisodeSeconds("5 min"), 300);
    assert.equal(parseEpisodeSeconds("2:30"), 150);
    assert.equal(parseEpisodeSeconds("1分30秒"), 90);
    assert.equal(parseEpisodeSeconds("1.5分钟"), 90);
    assert.equal(parseEpisodeSeconds("很长"), null);
    assert.equal(clampEpisodeSeconds(5000), 1200);
    assert.equal(formatEpisodeSeconds(300), "5 分钟");
    assert.equal(formatEpisodeSeconds(150), "2 分 30 秒");
});

test("storyboard rules mirror the backend", () => {
    const defaultRules = normalizeStoryboard();
    assert.equal(shotTarget(defaultRules, 30), 7);
    assert.equal(averageShotSeconds(defaultRules), 4.5);
    assert.equal(defaultRules.dialogue, "standard");
    assert.equal(defaultRules.cameraMotion, 5);
    const rapid = normalizeStoryboard({ pacing: "rapid", dialogue: "dense", cameraMotion: 3 });
    assert.equal(shotTarget(rapid, 30), 15);
    assert.equal(lineTarget(rapid, 30), 10);
    assert.equal(rapid.cameraMotion, 3);
    const fast = normalizeStoryboard({ pacing: "fast", dialogue: "dense", segmentMode: "fixed", segmentSeconds: 10 });
    assert.equal(averageShotSeconds(fast), 2.5);
    assert.equal(shotTarget(fast, 300), 120);
    assert.equal(lineTarget(fast, 300), 100);
    assert.deepEqual(segmentLimits(fast, 15), { mode: "fixed", min: 10, max: 10, targetSeconds: 10 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({ segmentMode: "fixed", segmentSeconds: 30 }), 15), { mode: "fixed", min: 15, max: 15, targetSeconds: 15 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({}), 15), { mode: "range", min: 8, max: 15, targetSeconds: 11 });
    assert.deepEqual(segmentLimits(defaultRules, 30, { selection: "enum", values: [25, 30], default: 25 }), { mode: "range", min: 25, max: 25, targetSeconds: 25 });
    assert.deepEqual(segmentLimits(defaultRules, 15, { selection: "enum", values: [5, 10, 15], default: 10 }), { mode: "range", min: 10, max: 15, targetSeconds: 15 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({ segmentMode: "fixed", segmentSeconds: 8 }), 15, { selection: "enum", values: [5, 10, 15], default: 10 }), { mode: "fixed", min: 8, max: 8, targetSeconds: 0, unavailable: true });
    const range = normalizeStoryboard({ segmentMode: "range", segmentMinSeconds: 20, segmentMaxSeconds: 8 });
    assert.deepEqual([range.segmentMinSeconds, range.segmentMaxSeconds], [8, 20]);
    assert.deepEqual(segmentLimits(range, 15), { mode: "range", min: 8, max: 15, targetSeconds: 11 });
    const sparse = normalizeStoryboard({ segmentMode: "range", segmentMinSeconds: 5, segmentMaxSeconds: 29 });
    assert.equal(segmentLimits(sparse, 30, { selection: "enum", values: [5, 8, 15, 22, 30], default: 8 }).targetSeconds, 22);
    assert.equal(normalizeStoryboard({ segmentSeconds: 2 }).segmentSeconds, 4);
    assert.equal(normalizeStoryboard({ segmentSeconds: 600 }).segmentSeconds, 60);
});

test("智能分段按可生成的时长估算，保留模型单次上限", () => {
    const auto = normalizeStoryboard({ segmentMode: "auto" });
    assert.deepEqual(segmentLimits(auto, 30, { selection: "range", min: 4, max: 30, step: 1, default: 6 }), { mode: "auto", min: 4, max: 30, targetSeconds: 15 });
    assert.equal(segmentLimits(auto, 30, { selection: "range", min: 4, max: 30, step: 4, default: 4 }).targetSeconds, 12);
    for (const [values, target] of [
        [[5, 10], 10],
        [[25, 30], 25],
        [[4, 30], 30],
        [[5, 17, 30], 17],
        [[4, 6], 6],
        [[30, 15, 5, 10], 15],
    ] as const) {
        assert.equal(segmentLimits(auto, undefined, { selection: "enum", values: [...values], default: values[0] }).targetSeconds, target);
    }
    assert.equal(segmentLimits(auto).targetSeconds, 0);
});
