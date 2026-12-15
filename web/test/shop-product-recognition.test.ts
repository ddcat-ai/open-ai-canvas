import { expect, test } from "bun:test";
import { detailProductDraft } from "../src/pages/ecommerce/detail-entry-state";
import { commerceInputSignature } from "../src/pages/ecommerce/planner";
import { assertCommerceImageReferenceCapacity, commerceRequiredImageReferenceCount } from "../src/pages/ecommerce/workflow";
import {
    clearPackageProduct,
    packageProduct,
    packageSlots,
    readCurrentPackageRecognition,
    readPackageRecognition,
    recognitionImagesMatch,
    reconcilePackageRecognition,
    updateDetailPromptReferences,
    withPackageProduct,
    withoutPackageRecognition,
} from "../src/pages/shop/detail-execution";
import { emptyEcommerceDraft, type EcommerceDraft, type EcommercePackageSlot } from "../src/services/api/ecommerce";
import type { GenerationTask } from "../src/services/api/task-center";

const main: EcommercePackageSlot = { kind: "main", ratio: "1:1" };
const base = (): EcommerceDraft => ({
    ...emptyEcommerceDraft(),
    imageType: "main",
    style: "",
    instruction: "保留手写说明 @商品图1",
    brand: "手填品牌",
    references: [{ resourceId: "red", role: "primary" }],
    autoPackage: { slots: [main] },
});
const initialProduct = { productName: "红色商品", brand: "识别出的品牌", category: "文具", style: "浅色", geometryLock: "红色轮廓", printedTexts: "OLD" };
const fixture = (product: Record<string, string>, outline: unknown[] = [{ title: "首图", description: "细节" }]): GenerationTask => ({
    id: "recognition-1",
    type: "canvas_text",
    status: "succeeded",
    prompt: "",
    attempts: 1,
    createdAt: "",
    updatedAt: "",
    resultJson: JSON.stringify({ text: JSON.stringify({ product, outline }) }),
});
function recognized() {
    const draft = base();
    const result = readPackageRecognition(fixture(initialProduct), draft);
    return withPackageProduct({ ...draft, autoPackage: { slots: result.outline } }, result.product);
}

test("识别期间仅改补充要求可使用已完成的任务，换图和更改模型仍会失效", () => {
    const source = base();
    const request = { source, settingsSignature: commerceInputSignature(source) };
    const task = fixture(initialProduct);
    const current = { ...source, instruction: "使用浅灰背景" };
    const result = readCurrentPackageRecognition(task, request, current);
    expect(result.instructionChanged).toBe(true);
    expect(result.product.productName).toBe("红色商品");
    expect(withPackageProduct(current, result.product).instruction).toBe("使用浅灰背景");
    expect(readCurrentPackageRecognition(task, request, source).instructionChanged).toBe(false);
    for (const changes of [{ imageModel: "changed" }, { references: [{ role: "primary" as const, resourceId: "blue" }] }]) {
        expect(() => readCurrentPackageRecognition(task, request, { ...current, ...changes })).toThrow("素材或参数已变化");
    }
});

test("一张商品图配多张版式图按单张出图用量校验，商品图本身超限时阻止提交", () => {
    const draft: EcommerceDraft = { ...base(), referenceMode: "style", layoutReferences: ["a", "b"].map((resourceId) => ({ resourceId, role: "style" })) };
    expect(commerceRequiredImageReferenceCount(draft)).toBe(2);
    expect(commerceRequiredImageReferenceCount({ ...draft, imageType: "detail", detailCreationMode: "free" })).toBe(1);
    expect(commerceRequiredImageReferenceCount({ ...draft, imageType: "detail", referenceMode: "detail" })).toBe(2);
    draft.references.push({ role: "detail", resourceId: "back" }, { role: "detail", resourceId: "side" });
    expect(() => assertCommerceImageReferenceCapacity(commerceRequiredImageReferenceCount(draft), 2)).toThrow();
});

test("以此商品另开创作保留自动字段归属，移除旧版式和任务，后续换图保留手填品牌", () => {
    const source = recognized();
    source.planningTaskId = "old-plan";
    source.layoutReferences = [{ resourceId: "old-layout", role: "style" }];
    const copy = detailProductDraft(source);
    expect(copy.productRecognition?.resourceIds).toEqual(["red"]);
    expect(copy.productRecognition?.generatedFields).toContain("productName");
    expect(copy.productRecognition?.generatedFields).not.toContain("style");
    expect(copy.productRecognition?.generatedFields).not.toContain("brand");
    expect(copy.planningTaskId).toBeUndefined();
    expect(copy.autoPackage).toBeUndefined();
    expect(copy.layoutReferences || []).toEqual([]);
    const added = updateDetailPromptReferences(copy, { ...copy, references: [...copy.references, { role: "detail", resourceId: "back" }] });
    expect(added.productName).toBe("");
    expect(added.brand).toBe("手填品牌");
    expect(source.productName).toBe("红色商品");
    expect(source.productRecognition?.generatedFields).toContain("style");
    expect(detailProductDraft({ ...source, references: [] }).productName).toBe("");
});

test("清空商品后隐藏信息及绑定一起移除，普通补充说明保留", () => {
    const draft = recognized();
    const cleared = clearPackageProduct(updateDetailPromptReferences(draft, { ...draft, references: [] }));
    expect(cleared.instruction.trim()).toBe("保留手写说明");
    expect(cleared.productName).toBe("");
    expect(cleared.brand).toBe("");
    expect(cleared.geometryLock).toBeUndefined();
    expect(cleared.printedTexts).toBeUndefined();
    expect(cleared.productRecognition).toBeUndefined();
    const replaced = withPackageProduct(draft, { productName: "新品", category: "", brand: "", style: "", materials: "", specifications: "", packaging: "", audience: "", scene: "", claims: "" });
    expect(replaced.geometryLock).toBeUndefined();
    expect(replaced.printedTexts).toBeUndefined();
    expect(replaced.productRecognition).toBeUndefined();
});

test("重新识别只保留人工资料，新结果缺少可选字段时不继承旧值", () => {
    const draft = recognized();
    expect(draft.productRecognition?.resourceIds).toEqual(["red"]);
    expect(draft.brand).toBe("手填品牌");
    expect(draft.geometryLock).toBe("红色轮廓");
    const input = withoutPackageRecognition(draft);
    expect(input.brand).toBe("手填品牌");
    expect(input.instruction).toBe(draft.instruction);
    expect(input.productName).toBe("");
    expect(input.stylePrompt).toBe("");
    expect(input.geometryLock).toBeUndefined();
    expect(input.printedTexts).toBeUndefined();
    const second = readPackageRecognition(fixture({ productName: "新品", printedTexts: "NEW" }), draft);
    const next = withPackageProduct(draft, second.product);
    expect(next.productName).toBe("新品");
    expect(next.brand).toBe("手填品牌");
    expect(next.geometryLock).toBeUndefined();
    expect(next.printedTexts).toBe("NEW");
    expect(draft.printedTexts).toBe("OLD");
});

test("重开草稿校验商品图顺序，追加或替换商品图只丢弃自动填写项与旧提纲", () => {
    const saved = recognized();
    const restored = reconcilePackageRecognition(JSON.parse(JSON.stringify(saved)));
    expect(packageProduct(restored)).toEqual(packageProduct(saved));
    const other = { resourceId: "blue", role: "detail" as const };
    for (const references of [[other], [...saved.references, other], []]) {
        const changed = updateDetailPromptReferences(saved, { ...saved, references });
        expect(changed.productName).toBe("");
        expect(changed.brand).toBe("手填品牌");
        expect(changed.geometryLock).toBeUndefined();
        expect(changed.printedTexts).toBeUndefined();
        expect(changed.productRecognition).toBeUndefined();
        expect(changed.autoPackage?.slots).toEqual([main]);
        expect(recognitionImagesMatch(saved, changed)).toBe(false);
    }
    const two = { ...saved, references: [...saved.references, other], productRecognition: { ...saved.productRecognition!, resourceIds: ["blue", "red"] } };
    expect(reconcilePackageRecognition(two).productRecognition).toBeUndefined();
});

test("仅替换参考图保留同商品识别信息，但不恢复旧版式的识别任务", () => {
    const saved = recognized();
    const next = updateDetailPromptReferences(saved, { ...saved, layoutReferences: [{ resourceId: "layout", role: "style" }] });
    expect(packageProduct(next)).toEqual(packageProduct(saved));
    expect(recognitionImagesMatch(saved, next)).toBe(false);
    expect(recognitionImagesMatch(next, JSON.parse(JSON.stringify(next)))).toBe(true);
});

test("无来源的旧草稿去掉外形和印字，保留可见信息及原始历史快照", () => {
    const draft = { ...base(), geometryLock: "旧轮廓", printedTexts: "旧印字" };
    const restored = reconcilePackageRecognition(draft);
    expect(restored.geometryLock).toBeUndefined();
    expect(restored.printedTexts).toBeUndefined();
    expect(restored.instruction).toBe(draft.instruction);
    expect(restored.brand).toBe("手填品牌");
    expect(draft.geometryLock).toBe("旧轮廓");
});

test("旧版参考创作按自定义张数读普通提纲，新版只接受有尺寸的参考分屏", () => {
    const draft: EcommerceDraft = {
        ...base(),
        imageType: "detail",
        typeOptions: { detailCreationMode: "reference" },
        layoutReferences: [{ resourceId: "layout", role: "style", width: 320, height: 640 }],
    };
    const sizes = ["1:1", "1:2", "3:4"];
    const slots = packageSlots(draft, sizes);
    expect(slots).toEqual([{ kind: "detail", ratio: "1:2" }]);
    const native = { ...draft, autoPackage: { slots: [...slots, ...slots] } };
    expect(packageSlots(native, sizes)).toHaveLength(2);
    const outline = [
        { title: "首屏", description: "商品" },
        { title: "第二屏", description: "细节" },
    ];
    const result = readPackageRecognition(fixture(initialProduct, outline), native);
    expect(result.outline[1]).toMatchObject({ ...slots[0], ...outline[1] });
    expect(result.referenceTaskId).toBeUndefined();
    expect(() => readPackageRecognition(fixture(initialProduct, []), native)).toThrow("不完整");
    const measured: EcommerceDraft = { ...draft, detailCreationMode: "reference", autoPackage: { slots: [] } };
    expect(packageSlots(measured, sizes)).toHaveLength(0);
    expect(() => readPackageRecognition(fixture(initialProduct, outline), measured)).toThrow("参考分屏缺少比例");
    const screen = { ...outline[0], ratio: "1:2", referenceScreen: { width: 320, height: 640 } };
    const analyzed = readPackageRecognition(fixture(initialProduct, [screen]), measured);
    expect(analyzed.referenceTaskId).toBe("recognition-1");
    expect(analyzed.outline[0]).toMatchObject(screen);
});
