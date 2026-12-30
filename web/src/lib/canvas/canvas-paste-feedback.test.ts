import assert from "node:assert/strict";
import test from "node:test";

// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { resolveCanvasPasteFeedback } from "./canvas-paste-feedback.ts";

test("单个文本节点：提示已粘贴并高亮，不自动打开编辑窗口", () => {
    const feedback = resolveCanvasPasteFeedback([{ id: "t1", type: "text" as never }]);
    assert.equal(feedback.toast, "已粘贴");
    assert.deepEqual(feedback.highlightIds, ["t1"]);
    assert.equal("openTextEditorId" in feedback, false);
});

test("单个非文本节点：提示已粘贴并高亮，与文本节点一致", () => {
    const feedback = resolveCanvasPasteFeedback([{ id: "i1", type: "image" as never }]);
    assert.equal(feedback.toast, "已粘贴");
    assert.deepEqual(feedback.highlightIds, ["i1"]);
    assert.equal("openTextEditorId" in feedback, false);
});

test("整组粘贴：只提示加高亮整组", () => {
    const feedback = resolveCanvasPasteFeedback([
        { id: "t1", type: "text" as never },
        { id: "t2", type: "text" as never },
        { id: "child", type: "text" as never, parentId: "t1" },
    ]);
    assert.equal(feedback.toast, "已粘贴");
    assert.deepEqual(feedback.highlightIds, ["t1", "t2"]);
    assert.equal("openTextEditorId" in feedback, false);
});
