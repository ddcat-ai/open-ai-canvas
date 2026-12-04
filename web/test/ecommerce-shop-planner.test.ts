import { expect, test } from "bun:test";
import { emptyEcommerceDraft, type EcommerceDraft, type EcommercePlanImage } from "../src/services/api/ecommerce";
import { commerceInputSignature, plannerPrompt } from "../src/pages/ecommerce/planner";
import { commerceImagePrompt } from "../src/pages/ecommerce/workflow";

import { commerceAllowsText } from "../src/pages/ecommerce/creative-controls";
import { commercePlatformImageRule, commercePlatformListingMain } from "../src/pages/ecommerce/platform-style";

const free: EcommerceDraft = { ...emptyEcommerceDraft(), referenceMode: "detail", imageType: "detail", count: 1, references: [{ resourceId: "product", role: "primary" }], layoutReferences: [{ resourceId: "layout", role: "style" }] };
const reference: EcommerceDraft = { ...free, typeOptions: { detailCreationMode: "reference" }, detailScreenCount: 0, autoPackage: { slots: [{ kind: "detail", ratio: "3:4", title: "Leaves" }] } };

test("only marked drafts include package inputs in the planning contract and signature", () => {
    const changes = { autoPackage: reference.autoPackage, detailScreenCount: 1, productVisualStyle: "matte" };
    expect(commerceInputSignature({ ...free, ...changes })).toBe(commerceInputSignature(free));
    expect(plannerPrompt({ ...free, ...changes })).toBe(plannerPrompt(free));
    for (const change of [{ detailScreenCount: 1 }, { productVisualStyle: "matte" }, { autoPackage: { slots: [{ kind: "detail" as const, ratio: "1:1" }] } }]) {
        expect(commerceInputSignature({ ...reference, ...change })).not.toBe(commerceInputSignature(reference));
    }
    expect(plannerPrompt(reference)).toContain("最多 20 屏");
    expect(plannerPrompt(reference)).toContain('"title":"Leaves"');
    expect(plannerPrompt({ ...reference, detailScreenCount: 1 })).toContain("恰好 1 张");
});

test("promotional purpose agrees across copy preview, planning and rendering", () => {
    const platform = "amazon";
    for (const base of [free, reference]) {
        const promotion = { ...base, platform, imageType: "set", typeOptions: { ...base.typeOptions, purpose: "宣传图" } };
        expect(commerceAllowsText(promotion, "main")).toBe(true);
        expect(plannerPrompt(promotion)).toContain("本轮制作宣传图");
        expect(commercePlatformListingMain(platform, "main", "宣传图")).toBe(false);
        expect(commercePlatformImageRule(platform, "main", "宣传图")).not.toContain("平台主图硬性规则");
        expect(commerceAllowsText({ ...promotion, noText: true }, "main")).toBe(false);
        expect(commerceAllowsText({ ...promotion, typeOptions: base.typeOptions }, "main")).toBe(false);
        expect(commercePlatformImageRule(platform, "main")).toContain("平台主图硬性规则");
    }
});

test("a reference-only information screen uses its two neighboring edge descriptions", () => {
    const screen = { sourceResourceId: "layout", screenIndex: 2, top: 0.25, bottom: 0.75, content: "leaves", layout: "centered", visual: "green", productView: "none" as const, bottomJoin: "soft green" };
    const image = { imageType: "detail", ratio: "3:4", prompt: "show leaves", manualPrompt: true, referenceScreen: screen } as EcommercePlanImage;
    const pages = [{ ...image, referenceScreen: { ...screen, screenIndex: 1, bottomJoin: "dark green" } }, image];
    const prompt = commerceImagePrompt(reference, image, "", "", { size: "3:4" }, pages);
    for (const text of ["本屏商品不出镜", "【上边缘衔接】dark green", "【下边缘衔接】soft green"]) expect(prompt).toContain(text);
    expect(commerceImagePrompt(free, image, "", "", { size: "3:4" }, pages)).not.toContain("【上边缘衔接】");
});
