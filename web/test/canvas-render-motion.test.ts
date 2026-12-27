import { describe, expect, test } from "bun:test";
import { CanvasRenderGovernor, canvasRasterPixelRatio } from "../src/lib/canvas/canvas-render-motion";

function probe(memory = 8, threads = 8) {
    const governor = new CanvasRenderGovernor(memory, threads);
    let now = 0;
    governor.sample(0, 1, 1);
    return {
        governor,
        window(cpu: number) {
            for (let i = 0; i < 125; i++) governor.sample((now += 16), cpu, 1);
            return now;
        },
    };
}

describe("adaptive render budget", () => {
    test("two independent slow windows queue one demotion, applied only after the gesture", () => {
        const { governor, window } = probe();
        window(13);
        expect(governor.pending).toBe(false);
        const stop = window(13);
        expect(governor.pending).toBe(true);
        expect(governor.tier).toBe("conservative");
        expect(governor.apply(stop + 400)).toBe(true);
        expect(governor.tier).toBe("pressure");
        expect(governor.apply(stop + 800)).toBe(false);
        for (let index = 0; index < 3; index++) window(2);
        expect(governor.pending).toBe(false);
    });

    test.each([
        [4, 8],
        [16, 2],
    ])("constrains devices with %i GiB and %i threads", (memory, threads) => {
        const { governor, window } = probe(memory, threads);
        expect(governor.tier).toBe("pressure");
        window(1);
        window(1);
        expect(governor.pending).toBe(false);
        expect(governor.apply(window(1) + 400)).toBe(true);
        expect(governor.tier).toBe("conservative");
        for (let i = 0; i < 12; i++) window(1);
        expect(governor.pending).toBe(false);
    });

    test("invalidates timing history after a DPR change or long interruption", () => {
        const { governor, window } = probe();
        const now = window(1);
        expect(governor.snapshot().baseline).toBe(16);
        governor.sample(now + 16, 0, 2);
        expect(governor.snapshot()).toMatchObject({ frames: 0, baseline: null, streak: 0 });
        for (let i = 1; i <= 12; i++) governor.sample(now + 16 + i * 8, 0, 2);
        expect(governor.snapshot().baseline).toBe(8);
        governor.sample(now + 800, 1, 2);
        expect(governor.snapshot().baseline).toBeNull();
    });

    test("limits large backing stores without reducing ordinary 2x and 3x screens", () => {
        expect(canvasRasterPixelRatio(1175, 943, 2, 448)).toBe(2);
        expect(canvasRasterPixelRatio(1175, 943, 4, 512)).toBe(3);
        expect(canvasRasterPixelRatio(3840, 2160, 3, 448)).toBeLessThan(2);
        expect(canvasRasterPixelRatio(8192, 8192, 3, 448)).toBe(1);
    });
});
