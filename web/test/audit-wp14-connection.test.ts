import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { Window } from "happy-dom";
import { findNearestReferenceChip, readReferenceChipTarget } from "@/lib/canvas/canvas-reference-chip";

test("同节点拖放结束连线会话，不留草稿线；拖到其他节点仍会连线", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/audit-wp14-connection.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("2 pass");
    expect(output).toContain("0 fail");
}, 35000);

test("最近参考图卡片判定：按水平中心距离找同一张卡", () => {
    const dom = new Window();
    const document = dom.document;
    const shelf = document.createElement("div");
    const chips = [
        { id: "a", left: 0, width: 40, target: "n1", old: "o1", label: "甲", refId: "r1", title: "标题甲" },
        { id: "b", left: 100, width: 40, target: "n2", old: "o2", label: "乙", refId: "r2", title: "标题乙" },
        { id: "c", left: 300, width: 40, target: "n3", old: "o3", label: "丙", refId: "r3", title: "标题丙" },
    ];
    for (const chip of chips) {
        const element = document.createElement("div");
        element.setAttribute("data-reference-chip", "");
        element.setAttribute("data-target-node-id", chip.target);
        element.setAttribute("data-reference-node-id", chip.old);
        element.setAttribute("data-reference-label", chip.label);
        element.setAttribute("data-reference-id", chip.refId);
        element.setAttribute("data-reference-title", chip.title);
        element.getBoundingClientRect = () => ({ left: chip.left, width: chip.width, top: 0, height: 20, right: chip.left + chip.width, bottom: 20, x: chip.left, y: 0, toJSON: () => ({}) }) as DOMRect;
        shelf.append(element);
    }
    const nearest = findNearestReferenceChip(shelf as unknown as HTMLElement, 115);
    expect(nearest?.getAttribute("data-reference-node-id")).toBe("o2");
    const target = readReferenceChipTarget(nearest as unknown as HTMLElement);
    expect(target).toEqual({ targetNodeId: "n2", oldNodeId: "o2", oldLabel: "乙", oldRefId: "r2", oldTitle: "标题乙" });
    // 缺目标节点或原节点时不算命中。
    const bare = document.createElement("div");
    expect(readReferenceChipTarget(bare as unknown as HTMLElement)).toBeNull();
    // 没有卡片返回 null。
    expect(findNearestReferenceChip(document.createElement("div") as unknown as HTMLElement, 0)).toBeNull();
});

test("批量来源过滤与最近卡片判定不再重复实现", () => {
    const controller = readFileSync(resolve(import.meta.dir, "../src/pages/canvas/use-canvas-connection-controller.ts"), "utf8");
    expect(controller.match(/batchSourceRestriction\(/g)?.length).toBe(1);
    expect(controller).not.toContain("Number.POSITIVE_INFINITY");
    expect(controller).not.toMatch(/\n\s+setConnecting,\n\s+};\n}/);
    expect(controller).not.toContain("export type ConnectionReplaceHover");
    const chipHelper = readFileSync(resolve(import.meta.dir, "../src/lib/canvas/canvas-reference-chip.ts"), "utf8");
    expect(chipHelper).toContain("Number.POSITIVE_INFINITY");
});
