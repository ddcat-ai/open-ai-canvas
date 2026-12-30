import { describe, expect, it, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { copyImageAddressFallback } from "@/lib/canvas/canvas-image-address-fallback";

describe("图片复制回退到图片地址", () => {
    it("Clipboard API 拒绝且旧接口也失败时返回 false，不提示已复制", async () => {
        let legacyCalls = 0;
        const copied = await copyImageAddressFallback(
            "https://example.com/a.png",
            async () => {
                throw new Error("Document is not focused");
            },
            () => {
                legacyCalls += 1;
                return false;
            },
        );
        expect(copied).toBe(false);
        expect(legacyCalls).toBe(1);
    });

    it("Clipboard API 拒绝但旧接口成功时返回 true", async () => {
        const copied = await copyImageAddressFallback(
            "https://example.com/a.png",
            async () => {
                throw new Error("Document is not focused");
            },
            () => true,
        );
        expect(copied).toBe(true);
    });

    it("Clipboard API 成功时不再调用旧接口", async () => {
        let legacyCalls = 0;
        let written = "";
        const copied = await copyImageAddressFallback(
            "https://example.com/a.png",
            async (text) => {
                written = text;
            },
            () => {
                legacyCalls += 1;
                return true;
            },
        );
        expect(copied).toBe(true);
        expect(written).toBe("https://example.com/a.png");
        expect(legacyCalls).toBe(0);
    });

    it("没有 Clipboard API 时直接走旧接口", async () => {
        expect(await copyImageAddressFallback("https://example.com/a.png", undefined, () => true)).toBe(true);
        expect(await copyImageAddressFallback("https://example.com/a.png", undefined, () => false)).toBe(false);
    });
});

test("图片复制分支只在真正写入成功后提示已复制", () => {
    const source = readFileSync(resolve(import.meta.dir, "../src/pages/canvas/project.tsx"), "utf8");
    expect(source).not.toContain("writeText(fallbackUrl).catch(() => undefined)");
    expect(source).toContain("copyImageAddressFallback(");
    expect(source).toMatch(/if \(copied\) \{\s+message\.info\("由于浏览器未获得焦点，已为您复制图片地址"\);\s+return;/);
    // 回退失败时抛出原始错误，由外层 catch 统一提示复制失败。
    expect(source).toContain("throw imageErr;");
});
