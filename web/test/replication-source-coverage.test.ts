import { expect, test } from "bun:test";
import { wholeReplicationPlan, estimateSegments, referenceSegmentLimit, referenceClipSeconds } from "../src/pages/ecommerce/video/replication-strategy";

test("上传音色后按原片覆盖范围报价，保留不足一秒的尾部", () => {
    const allowed = [5, 10, 15, 20];
    const limit = referenceSegmentLimit(20, allowed, 15, true, 0);
    expect(limit).toBe(10);
    expect(estimateSegments(19574, limit, allowed, true)).toEqual([10, 10]);
    expect(estimateSegments(10300, limit, allowed, true)).toEqual([10, 5]);
    expect(referenceSegmentLimit(20, allowed, 15, false, 0)).toBe(15);
    expect(referenceSegmentLimit(20, allowed, 8, true, 0)).toBe(0);
    expect(referenceSegmentLimit(20, allowed, 30, true, 21)).toBe(10);
});

test("商品替换覆盖 18.533 秒只报一次，保留合计上限", () => {
    const values = Array.from({ length: 26 }, (_, i) => i + 5);
    const cap = referenceSegmentLimit(30, values, 15, true, 0, true);
    expect(estimateSegments(18533, cap, values, true)).toEqual([19]);
    expect(estimateSegments(20001, cap, values, true)).toHaveLength(2);
    expect(referenceSegmentLimit(30, values, 15, true, 30, true)).toBe(20);
});

test("Wan 3.0 换商品按参考和输出合计 30 秒报价，原速保留片尾", () => {
    const values = Array.from({ length: 29 }, (_, i) => i + 2);
    const cap = referenceSegmentLimit(30, values, 15, false, 30, true);
    expect(cap).toBe(20);
    expect(estimateSegments(15933, cap, values, true)).toEqual([16]);
    expect(referenceClipSeconds(16, 15, 30)).toBe(14);
    expect(referenceClipSeconds(20, 15, 30)).toBe(10);
    expect(estimateSegments(20001, cap, values, true)).toHaveLength(2);
    const original = referenceSegmentLimit(30, values, 15, false, 30, false);
    expect(original).toBe(15);
    expect(estimateSegments(15933, original, values, true)).toEqual([12, 4]);
    expect(referenceSegmentLimit(30, [5, 10, 15, 21, 30], 15, false, 30, true)).toBe(15);
});

test("三种声音使用同一套整秒计划，无法附加原片时拒绝额外拆单", () => {
    const values = Array.from({ length: 27 }, (_, i) => i + 4);
    for (const ms of [30000, 30020, 30999]) {
        expect(wholeReplicationPlan(ms, 30, values, 0)).toEqual([30]);
        expect(wholeReplicationPlan(ms, 15, values.slice(0, 12), 30)).toEqual([15, 15]);
        expect(wholeReplicationPlan(ms, 30, values, 30)).toEqual([]);
    }
    expect(wholeReplicationPlan(40870, 30, values, 0)).toEqual([30, 10]);
    expect(wholeReplicationPlan(40870, 30, values, 30)).toEqual([20, 20]);
    expect(wholeReplicationPlan(15933, 30, values, 30)).toEqual([15]);
    expect(wholeReplicationPlan(31000, 30, values, 0)).toEqual([27, 4]);
    expect(wholeReplicationPlan(19000, 15, [5, 10, 15], 0)).toEqual([]);
});
