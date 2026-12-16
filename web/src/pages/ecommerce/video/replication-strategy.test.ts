import assert from "node:assert/strict";
import { test } from "node:test";

import { estimateSegments, voiceReferenceSegmentSeconds } from "./replication-strategy";

test("估算在毫秒切段后取整，不丢失容器尾部导致的额外分段", () => {
    const cases: [number, number[]][] = [
        [15000, [15]],
        [15104, [15]],
        [15999, [15]],
        [16000, [12, 4]],
        [16001, [12, 4]],
        [30000, [15, 15]],
        [30104, [15, 11, 4]],
        [30500, [15, 12, 4]],
        [42000, [15, 15, 12]],
        [45000, [15, 15, 15]],
        [45047, [15, 15, 11, 4]],
        [8823, [9]],
        [8001, [8]],
    ];
    for (const [durationMs, expected] of cases) {
        assert.deepEqual(estimateSegments(durationMs, 15), expected, `durationMs=${durationMs}`);
    }
});

test("分别计时保留12秒单段，缺省或合计计时保留音色预留分段", () => {
    const allowed = Array.from({ length: 12 }, (_, index) => index + 4);
    const independent = voiceReferenceSegmentSeconds(15, 15, 1, true, allowed, "independent");
    assert.equal(independent, 15);
    assert.deepEqual(estimateSegments(12000, independent, allowed), [12]);
    for (const mode of [undefined, "combined"] as const) {
        const combined = voiceReferenceSegmentSeconds(15, 15, 1, true, allowed, mode);
        assert.equal(combined, 10);
        assert.deepEqual(estimateSegments(12000, combined, allowed), [8, 4]);
    }
    assert.equal(voiceReferenceSegmentSeconds(15, 15, 0, true, allowed), 15);
    assert.equal(voiceReferenceSegmentSeconds(15, 15, 1, false, allowed), 15);
});

test("非法时长或窗口不产生估算任务", () => {
    for (const invalid of [0, -1, NaN, Infinity, -Infinity]) {
        assert.deepEqual(estimateSegments(invalid, 15), []);
        assert.deepEqual(estimateSegments(15000, invalid), []);
    }
});

test("模型窗口及声音预留预算改变有效单段上限", () => {
    assert.deepEqual(estimateSegments(15104, 10), [10, 5]);
    assert.deepEqual(estimateSegments(30104, 10), [10, 10, 6, 4]);
    assert.deepEqual(estimateSegments(22000, 7), [7, 7, 4, 4]);
    assert.deepEqual(estimateSegments(15104, 15, [5, 10, 15]), [15]);
    assert.deepEqual(estimateSegments(15104, 10, [5, 10, 15]), [10, 5]);
});

test("报价秒数按每段round后取最近可用档位，同距取较长档位", () => {
    assert.deepEqual(estimateSegments(30104, 15, [5, 10, 15]), [15, 10, 5]);
    assert.deepEqual(estimateSegments(30500, 15, [4, 10, 14, 15]), [15, 14, 4]);
    assert.deepEqual(estimateSegments(8500, 15, [2, 4, 8, 10, 15]), [10]);
    assert.deepEqual(estimateSegments(4000, 15, [2, 3]), [3]);
    assert.deepEqual(estimateSegments(70000, 90), [60]);
});

test("所有支持窗口的整数秒和毫秒边界段数符合后端的最少分段及单段尾裁政策", () => {
    // 后端只在整片超过一个窗口不超过1秒时裁尾，通常需要ceil(total/window)段。
    // 4秒窗口无法再缩短前段留出4秒尾段，后端会吸收不足500ms的尾部。
    // 段数与模型秒数档位无关，不能先把整片round或按窗口倍数扩大1秒尾裁。
    const allowedSets = [[], [4, 5, 10, 15], [2, 3], [4, 8, 12, 16, 22, 30]];
    for (const limit of [4, 5, 7, 10, 15, 22, 30, 60]) {
        for (let whole = 4; whole <= 120; whole++) {
            for (const padding of [0, 1, 104, 499, 500, 999]) {
                const durationMs = whole * 1000 + padding;
                const overMs = durationMs - limit * 1000;
                const expectedCount = overMs > 0 && overMs < 1000 ? 1 : Math.ceil((durationMs - (limit === 4 ? 499 : 0)) / (limit * 1000));
                for (const allowed of allowedSets) {
                    const result = estimateSegments(durationMs, limit, allowed);
                    assert.equal(result.length, expectedCount, JSON.stringify({ durationMs, limit, allowed }));
                    if (allowed.length) {
                        const usable = allowed.some((value) => value >= 4) ? allowed.filter((value) => value >= 4) : allowed;
                        assert.ok(result.every((value) => usable.includes(value)));
                    } else {
                        assert.ok(result.every((value) => Number.isInteger(value) && value >= 4 && value <= 60));
                    }
                }
            }
        }
    }
});
