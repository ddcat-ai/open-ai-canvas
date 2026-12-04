import { describe, expect, test } from "bun:test";
import localforage from "localforage";
import { detailProductDraft, ecommerceProjectEntryUrl, readDetailProduct, startDetailProduct } from "../src/pages/ecommerce/detail-entry-state";
import { emptyEcommerceDraft, type EcommerceDraft, type EcommerceProject } from "../src/services/api/ecommerce";

const example = (): EcommerceDraft => ({
    ...emptyEcommerceDraft(),
    productName: "便携香薰机",
    brand: "品牌",
    claims: "USB 供电",
    region: "JP",
    language: "ja",
    imageType: "detail",
    referenceMode: "detail",
    references: [
        { role: "primary", resourceId: "photo" },
        { role: "sku", resourceId: "sku-photo" },
        { role: "style", resourceId: "style" },
    ],
    layoutReferences: [{ role: "competitor", resourceId: "competitor" }],
    skus: [{ id: "old-sku", name: "绿色", color: "绿", spec: "", packaging: "", claims: "", price: "", count: 1, resourceId: "sku-photo" }],
    planningTaskId: "old-task",
    directionsTaskId: "old-vision",
    creativeDirectionId: "old-direction",
    instruction: "上轮需求",
    typeOptions: { detailCreationMode: "reference", executionId: "old-run" },
});

describe("详情图创作入口", () => {
    test("历史项目和直链根据持久化标记恢复，原有参考长图模式仍打开自由创作", () => {
        const history = (draft: EcommerceDraft) => ({ id: "project / 1", draftJson: JSON.stringify(draft) }) as EcommerceProject;
        const legacy = { ...example(), typeOptions: undefined };
        const free = new URL(ecommerceProjectEntryUrl(history(legacy), "image / 2"), "https://test.local");
        expect(free.searchParams.get("project")).toBe("project / 1");
        expect(free.searchParams.get("focus")).toBe("image / 2");
        expect(free.searchParams.has("detailMode")).toBe(false);
        const reference = new URL(ecommerceProjectEntryUrl(history(example())), free);
        expect(reference.searchParams.get("detailMode")).toBe("reference");
        expect(reference.searchParams.get("project")).toBe("project / 1");
    });
    test("独立副本保留商品及 SKU 资料，清除流程与素材布局", () => {
        const source = example();
        const copy = detailProductDraft(source);
        expect(copy).toMatchObject({ productName: source.productName, brand: source.brand, claims: source.claims, region: "JP", language: "ja", imageType: "detail", count: 9, layoutReferences: [], referenceMode: "product", instruction: "" });
        expect(copy.references.map((ref) => ref.resourceId)).toEqual(["photo", "sku-photo"]);
        expect(copy.skus[0]).toMatchObject({ name: "绿色", resourceId: "sku-photo" });
        expect(copy.skus[0]!.id).not.toBe(source.skus[0]!.id);
        expect(JSON.stringify(copy)).not.toContain("old-");
        copy.references[0]!.name = "副本";
        expect(source.references[0]!.name).toBeUndefined();
    });
    test("两种模式都获得独立的空白会话，资料按账号和 URL 隔离并可重读", async () => {
        const values = new Map<string, unknown>();
        const get = localforage.getItem,
            set = localforage.setItem;
        localforage.setItem = (async (key: string, value: unknown) => {
            values.set(key, structuredClone(value));
            return value;
        }) as typeof set;
        localforage.getItem = (async (key: string) => structuredClone(values.get(key) ?? null)) as typeof get;
        try {
            for (const mode of ["reference", "free"] as const) {
                const url = new URL(await startDetailProduct("user-a", example(), mode), "https://test.local");
                const id = url.searchParams.get("new");
                expect(id).toBeTruthy();
                expect([...url.searchParams.keys()].sort()).toEqual(["detailMode", "new"]);
                expect(url.searchParams.get("detailMode")).toBe(mode);
                expect((await readDetailProduct("user-a", id!))?.productName).toBe("便携香薰机");
                expect(await readDetailProduct("user-b", id!)).toBeNull();
            }
            expect(values.size).toBe(2);
        } finally {
            localforage.getItem = get;
            localforage.setItem = set;
        }
    });
});
