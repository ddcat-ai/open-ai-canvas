import assert from "node:assert/strict";
import { test } from "node:test";

import { averageShotSeconds, clampEpisodeSeconds, formatEpisodeSeconds, lineTarget, normalizeStoryboard, parseEpisodeSeconds, segmentLimits, segmentTargetSeconds, shotTarget } from "./storyboard";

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
    assert.deepEqual(segmentLimits(fast, 15), { mode: "fixed", min: 10, max: 10 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({ segmentMode: "fixed", segmentSeconds: 30 }), 15), { mode: "fixed", min: 15, max: 15 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({}), 15), { mode: "range", min: 8, max: 15 });
    assert.deepEqual(segmentLimits(defaultRules, 30, { selection: "enum", values: [25, 30], default: 25 }), { mode: "range", min: 25, max: 25 });
    assert.deepEqual(segmentLimits(defaultRules, 15, { selection: "enum", values: [5, 10, 15], default: 10 }), { mode: "range", min: 10, max: 15 });
    assert.deepEqual(segmentLimits(normalizeStoryboard({ segmentMode: "fixed", segmentSeconds: 8 }), 15, { selection: "enum", values: [5, 10, 15], default: 10 }), { mode: "fixed", min: 8, max: 8, unavailable: true });
    const range = normalizeStoryboard({ segmentMode: "range", segmentMinSeconds: 20, segmentMaxSeconds: 8 });
    assert.deepEqual([range.segmentMinSeconds, range.segmentMaxSeconds], [8, 20]);
    assert.deepEqual(segmentLimits(range, 15), { mode: "range", min: 8, max: 15 });
    assert.equal(segmentTargetSeconds(segmentLimits(range, 15)), 11);
    assert.equal(normalizeStoryboard({ segmentSeconds: 2 }).segmentSeconds, 4);
    assert.equal(normalizeStoryboard({ segmentSeconds: 600 }).segmentSeconds, 60);
});
