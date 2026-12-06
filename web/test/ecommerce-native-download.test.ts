import { expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { EcommerceExportItem } from "../src/pages/ecommerce/export";

test("ZIP download submits its native request synchronously and preserves selection order", async () => {
    const dom = new Window({ url: "http://localhost:3000/ecommerce" });
    const previous = Object.getOwnPropertyDescriptor(globalThis, "document");
    Object.defineProperty(globalThis, "document", { value: dom.document, configurable: true });
    const { startEcommerceDownload } = await import("../src/pages/ecommerce/export");
    let requested: string[] = [];
    const submit = spyOn(dom.HTMLFormElement.prototype, "submit").mockImplementation(function (this: HTMLFormElement) {
        expect(this.ownerDocument).not.toBe(dom.document as unknown as Document);
        expect(this.ownerDocument.querySelector('meta[name="referrer"]')?.getAttribute("content")).toBe("strict-origin");
        expect(this.method).toBe("post");
        expect(this.action).toBe("http://localhost:3000/api/ecommerce/download");
        requested = Array.from(this.querySelectorAll("input")).map((field) => field.value);
    });
    try {
        const items = Array.from({ length: 9 }, (_, i) => ({ resourceId: `image-${i}`, assetId: `asset-${i}`, index: i, image: {} })) as EcommerceExportItem[];
        expect(startEcommerceDownload(items)).toBe(true);
        expect(submit).toHaveBeenCalledTimes(1);
        expect(requested).toEqual(items.map((item) => item.resourceId!));
        expect(dom.document.querySelector("form")).toBeNull();
    } finally {
        submit.mockRestore();
        if (previous) Object.defineProperty(globalThis, "document", previous);
        else Reflect.deleteProperty(globalThis, "document");
    }
});

test("ZIP download preserves slow in-flight iframes and reclaims them on load or after proxy timeout", async () => {
    const dom = new Window({ url: "http://localhost/ecommerce" });
    const prevDoc = Object.getOwnPropertyDescriptor(globalThis, "document");
    const prevSetTimeout = globalThis.setTimeout;
    const prevClearTimeout = globalThis.clearTimeout;
    const scheduled: Array<{ fn: () => void; delay: number }> = [];
    Object.defineProperty(globalThis, "document", { value: dom.document, configurable: true });
    globalThis.setTimeout = ((fn: () => void, delay?: number) => {
        scheduled.push({ fn, delay: Number(delay) });
        return scheduled.length as unknown as ReturnType<typeof setTimeout>;
    }) as typeof setTimeout;
    globalThis.clearTimeout = (() => {}) as typeof clearTimeout;
    const { startEcommerceDownload } = await import("../src/pages/ecommerce/export");
    const submit = spyOn(dom.HTMLFormElement.prototype, "submit").mockImplementation(() => {});
    try {
        const items = [
            { resourceId: "image-1", assetId: "asset-1", index: 0, image: {} },
            { resourceId: "image-2", assetId: "asset-2", index: 1, image: {} },
        ] as EcommerceExportItem[];
        expect(startEcommerceDownload(items)).toBe(true);
        expect(startEcommerceDownload(items)).toBe(true);
        expect(dom.document.querySelectorAll("iframe")).toHaveLength(2);
        expect(scheduled).toHaveLength(2);
        // Must not abort slow (>30s) ZIP header responses; matches nginx proxy_read_timeout (3600s).
        expect(scheduled[0].delay).toBeGreaterThanOrEqual(3_600_000);
        scheduled[0].fn();
        expect(dom.document.querySelectorAll("iframe")).toHaveLength(1);
        // Cross-origin or error load reclaims the iframe immediately.
        const secondFrame = dom.document.querySelector("iframe")!;
        Object.defineProperty(secondFrame, "contentDocument", {
            get() {
                throw new Error("cross-origin");
            },
        });
        secondFrame.onload?.(new dom.Event("load") as unknown as Event);
        expect(dom.document.querySelectorAll("iframe")).toHaveLength(0);
    } finally {
        submit.mockRestore();
        globalThis.setTimeout = prevSetTimeout;
        globalThis.clearTimeout = prevClearTimeout;
        if (prevDoc) Object.defineProperty(globalThis, "document", prevDoc);
        else Reflect.deleteProperty(globalThis, "document");
    }
});
