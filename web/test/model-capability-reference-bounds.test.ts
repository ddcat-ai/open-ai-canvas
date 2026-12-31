import { describe, expect, it } from "bun:test";

import { referenceImageBoundsError } from "@/lib/model-capabilities";

describe("referenceImageBoundsError", () => {
    it("allows images with unknown dimensions or within declared bounds", () => {
        const bounds = { minImageWidth: 256, minImageHeight: 256, maxImageWidth: 4096, maxImageHeight: 4096, minImageAspectRatio: 0.4, maxImageAspectRatio: 2.5 };
        expect(
            referenceImageBoundsError(bounds, [
                { width: 0, height: 0 },
                { width: 1600, height: 900 },
            ]),
        ).toBe("");
    });

    it("rejects out-of-range pixel dimensions and extreme aspect ratios", () => {
        const bounds = { minImageWidth: 300, minImageHeight: 300, minImageAspectRatio: 0.4, maxImageAspectRatio: 2.5 };
        expect(referenceImageBoundsError(bounds, [{ width: 200, height: 200 }])).toContain("200×200");
        expect(
            referenceImageBoundsError(bounds, [
                { width: 1000, height: 1000 },
                { width: 3000, height: 600 },
            ]),
        ).toContain("第 2 张参考图宽高比");
    });
});
