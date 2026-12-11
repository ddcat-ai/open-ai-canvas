import { expect, test } from "bun:test";

import { commercePlanningSource } from "../src/pages/ecommerce/workflow";

const draft = (overrides: Record<string, unknown> = {}) =>
    ({
        productName: "测试商品",
        references: [],
        layoutReferences: [],
        skus: [],
        creativeOptions: {},
        ...overrides,
    }) as any;

const task = (inputJson?: string) =>
    ({
        id: "task-snapshot",
        type: "canvas_text",
        status: "succeeded",
        prompt: "",
        attempts: 1,
        createdAt: "",
        updatedAt: "",
        inputJson,
    }) as any;

test("commerce planning uses the snapshot stored on the task", () => {
    const input = JSON.stringify({ metadata: { source: "ecommerce-agent", ecommerceDraft: draft({ productName: "任务快照商品" }) } });
    expect(commercePlanningSource(task(input), draft({ productName: "当前草稿" })).productName).toBe("任务快照商品");
});

test("commerce planning falls back to the submitted draft when prompt privacy strips the snapshot", () => {
    // ecommerce 任务的内部提示词投影只保留 source/ecommerceProjectId，metadata.ecommerceDraft 会被清掉。
    const input = JSON.stringify({ metadata: { source: "ecommerce-agent", ecommerceProjectId: "project-1" } });
    const source = commercePlanningSource(task(input), draft({ productName: "已提交商品" }));
    expect(source.productName).toBe("已提交商品");
    expect(Array.isArray(source.references)).toBe(true);
    expect(Array.isArray(source.skus)).toBe(true);
    expect(source.creativeOptions).toBeDefined();
});

test("commerce planning ignores a malformed task snapshot and keeps the submitted draft", () => {
    const input = JSON.stringify({ metadata: { source: "ecommerce-agent", ecommerceDraft: { productName: 1 } } });
    expect(commercePlanningSource(task(input), draft({ productName: "已提交商品" })).productName).toBe("已提交商品");
});

test("invalid task JSON cannot replace the submitted snapshot or manufacture an empty draft", () => {
    expect(commercePlanningSource(task("{"), draft({ productName: "原提交" })).productName).toBe("原提交");
    expect(() => commercePlanningSource(task("{"))).toThrow("策划任务缺少提交时的参数快照");
});

test("commerce planning still asks for a new plan when no snapshot or fallback exists", () => {
    expect(() => commercePlanningSource(task(JSON.stringify({ metadata: { source: "ecommerce-agent" } })))).toThrow("策划任务缺少提交时的参数快照，请重新策划");
});
