import { expect, test } from "bun:test";
import { prepareHotLaunch, takeHotLaunch } from "../src/pages/shop/hot-launch";

test("做同款只移交一次用户确认的分析费，包括免费报价", () => {
    const work = { replaceMode: "product" as const, prompt: "杯子", materials: [] };
    for (const price of [0, 0.5]) {
        const key = prepareHotLaunch(work, price);
        expect(takeHotLaunch("other")).toBeUndefined();
        expect(takeHotLaunch(key)).toEqual({ work, analysisCredits: price });
        expect(takeHotLaunch(key)).toBeUndefined();
    }
});
