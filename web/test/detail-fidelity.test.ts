import { expect, test } from "bun:test";
import { emptyEcommerceDraft, type EcommercePlanImage } from "../src/services/api/ecommerce";
import { matchDetailEdge } from "../src/pages/ecommerce/detail-seam";
import { commerceInputSignature } from "../src/pages/ecommerce/planner";
import { commerceImagePrompt, commerceImageReferences, commerceRequiredImageReferenceCount } from "../src/pages/ecommerce/workflow";
import { editDetailReferences } from "../src/pages/shop/detail-regenerate";
import { defaultWebSearchPlatforms } from "../src/pages/shop/shop-auto-package-fields";

const baseImage: EcommercePlanImage = {
    id: "image-1",
    imageType: "detail",
    platform: "taobao",
    language: "zh-CN",
    goal: "展示卖点",
    theme: "轻便随行",
    composition: "右图左文",
    mainVisual: "水杯置于桌面",
    verifiedClaims: "",
    copy: "轻量随行",
    lighting: "自然柔光",
    fidelity: "保持外观",
    prompt: "便携水杯置于桌面",
    negativePrompt: "",
    imageModel: "channel::image",
    ratio: "3:4",
    resolution: "2k",
    productView: "whole",
};

test("自由创作不把灵感参考图发给生图模型，且前端保真段包含几何锁", () => {
    const draft = {
        ...emptyEcommerceDraft(),
        imageType: "detail",
        detailCreationMode: "free" as const,
        referenceMode: "style" as const,
        geometryLock: "圆柱直筒杯身，高宽比 2:1",
        printedTexts: "MEIYE, 500ml",
        references: [{ resourceId: "own-product", role: "primary" as const }],
        layoutReferences: [
            { resourceId: "competitor-1", role: "style" as const },
            { resourceId: "competitor-2", role: "style" as const },
        ],
    };
    const refs = commerceImageReferences(draft, baseImage, 0, false);
    expect(refs.map((r) => r.resourceId)).toEqual(["own-product"]);
    expect(commerceRequiredImageReferenceCount(draft)).toBe(1);
    const prompt = commerceImagePrompt(draft, baseImage, "便携水杯", "极简留白");
    expect(prompt).toContain("逐部件保真优先");
    expect(prompt).toContain("圆柱直筒杯身");
    expect(prompt).toContain("MEIYE, 500ml");
    const shot = { ...baseImage, freeDetailShot: { focus: "杯口内缘", productState: "空杯" } };
    expect(commerceImagePrompt(draft, shot)).toContain("本屏焦点：杯口内缘。本屏状态：空杯");
    expect(commerceImagePrompt(draft, { ...shot, productView: "none" })).not.toContain("空杯");
    expect(commerceImagePrompt(draft, { ...shot, manualPrompt: true })).not.toContain("空杯");
});

test("非自由多参考模式每屏最多发一张指定版式参考图，不把全部竞品图同时塞进模型", () => {
    const draft = {
        ...emptyEcommerceDraft(),
        imageType: "set",
        referenceMode: "style" as const,
        references: [{ resourceId: "own-product", role: "primary" as const }],
        layoutReferences: [
            { resourceId: "layout-1", role: "style" as const },
            { resourceId: "layout-2", role: "style" as const },
            { resourceId: "layout-3", role: "style" as const },
        ],
    };
    expect(commerceImageReferences(draft, baseImage, 0, false).map((r) => r.resourceId)).toEqual(["own-product", "layout-1"]);
    expect(commerceImageReferences(draft, baseImage, 1, false).map((r) => r.resourceId)).toEqual(["own-product", "layout-2"]);
    expect(commerceRequiredImageReferenceCount(draft)).toBe(2);
});

test("工作台改图优先附带原商品图锚定外观，且商品不出镜屏不强塞商品图", () => {
    const draft = {
        ...emptyEcommerceDraft(),
        references: [
            { resourceId: "primary-prod", role: "primary" as const },
            { resourceId: "detail-prod", role: "detail" as const },
            { resourceId: "model-ref", role: "model" as const },
        ],
        layoutReferences: [{ resourceId: "competitor", role: "style" as const }],
    };
    const refs = editDetailReferences(draft, baseImage, "generated-out", 6);
    expect(refs.map((r) => r.resourceId)).toEqual(["generated-out", "primary-prod", "detail-prod"]);
    const noneRefs = editDetailReferences(draft, { ...baseImage, productView: "none" }, "generated-out", 6);
    expect(noneRefs.map((r) => r.resourceId)).toEqual(["generated-out"]);
});

test("详情页拼缝在前景商品触边时不产生竖向像素拉丝，且保留干净背景的自然过渡", () => {
    const width = 240;
    const half = 24;
    const data = new Uint8ClampedArray(width * half * 2 * 4);
    const setPx = (x: number, y: number, r: number, g: number, b: number) => {
        const i = (y * width + x) * 4;
        data[i] = r;
        data[i + 1] = g;
        data[i + 2] = b;
        data[i + 3] = 255;
    };
    for (let y = 0; y < half * 2; y++) {
        for (let x = 0; x < width; x++) {
            if (y < half) {
                if (x >= 70 && x <= 170) {
                    const shade = Math.round(((x - 70) % 12) * 3);
                    setPx(x, y, 82 + shade, 96 + shade, 120 + shade);
                } else {
                    setPx(x, y, 214, 226, 238);
                }
            } else {
                setPx(x, y, 224, 234, 244);
            }
        }
    }
    matchDetailEdge(data, width, half);
    // Lower clean backdrop below earpad has zero dark vertical streaks extruded.
    for (let x = 72; x <= 168; x += 4) {
        const idx = (half * width + x) * 4;
        expect(Math.abs(data[idx] - 224)).toBeLessThanOrEqual(2);
        expect(Math.abs(data[idx + 1] - 234)).toBeLessThanOrEqual(2);
        expect(Math.abs(data[idx + 2] - 244)).toBeLessThanOrEqual(2);
    }
    // Upper row at seam converges smoothly to lower backdrop (no hard horizontal cut line).
    for (let x = 20; x <= 220; x += 20) {
        const topPx = ((half - 1) * width + x) * 4;
        const botPx = (half * width + x) * 4;
        expect(Math.abs(data[topPx] - data[botPx])).toBeLessThanOrEqual(3);
    }
});

test("详情页拼缝对暖米色到浅蓝背景(图1)和满幅实拍接纯色底(图2)均实现零硬线自然过渡且不伤文字", () => {
    const width = 240;
    const half = 24;
    const makeBuf = () => new Uint8ClampedArray(width * half * 2 * 4);
    const setPx = (buf: Uint8ClampedArray, x: number, y: number, r: number, g: number, b: number) => {
        const i = (y * width + x) * 4;
        buf[i] = r;
        buf[i + 1] = g;
        buf[i + 2] = b;
        buf[i + 3] = 255;
    };

    // Case 1 (Fig 1): warm beige-right (#EFE8E0) -> cool sky-blue (#CDE0F2), plus dark headline at bottom.
    const bgBuf = makeBuf();
    for (let y = 0; y < half * 2; y++) {
        for (let x = 0; x < width; x++) {
            if (y < half) {
                const t = x / (width - 1);
                setPx(bgBuf, x, y, Math.round(222 + 17 * t), Math.round(231 + 1 * t), Math.round(242 - 18 * t));
            } else {
                // Dark headline stroke at y = half + 16..20 must stay sharp and dark.
                if (y >= half + 16 && y <= half + 20 && x >= 60 && x <= 180) {
                    setPx(bgBuf, x, y, 30, 42, 60);
                } else {
                    setPx(bgBuf, x, y, 205, 224, 242);
                }
            }
        }
    }
    matchDetailEdge(bgBuf, width, half);
    for (let x = 10; x < width - 10; x += 15) {
        const top = ((half - 1) * width + x) * 4;
        const bot = (half * width + x) * 4;
        expect(Math.abs(bgBuf[top] - bgBuf[bot])).toBeLessThanOrEqual(2);
        expect(Math.abs(bgBuf[top + 1] - bgBuf[bot + 1])).toBeLessThanOrEqual(2);
        expect(Math.abs(bgBuf[top + 2] - bgBuf[bot + 2])).toBeLessThanOrEqual(2);
    }
    // Headline text remains dark & untouched.
    const textIdx = ((half + 18) * width + 120) * 4;
    expect(bgBuf[textIdx]).toBeLessThan(40);

    // Case 2 (Fig 2): full-bleed soft-focus photo (bag/shirt/trousers/skin panels) on upper -> clean #DDE6F0 backdrop on lower.
    const photoBuf = makeBuf();
    for (let y = 0; y < half * 2; y++) {
        for (let x = 0; x < width; x++) {
            if (y < half) {
                if (x < 70) setPx(photoBuf, x, y, 232, 228, 218); // beige tote bag (smooth)
                else if (x < 120) setPx(photoBuf, x, y, 130, 162, 198); // blue shirt sleeve (smooth)
                else if (x < 210) setPx(photoBuf, x, y, 204, 196, 184); // khaki trousers (smooth)
                else if (x < 255) setPx(photoBuf, x, y, 132, 165, 202); // blue shirt (smooth)
                else setPx(photoBuf, x, y, 210, 170, 152); // skin/arm (smooth)
            } else {
                setPx(photoBuf, x, y, 221, 230, 240);
            }
        }
    }
    matchDetailEdge(photoBuf, width, half);
    // Seam row converges seamlessly to #DDE6F0 with zero hard line AND lower backdrop is 100% untouched.
    for (let x = 10; x < width - 10; x += 10) {
        const top = ((half - 1) * width + x) * 4;
        const bot = (half * width + x) * 4;
        expect(Math.abs(photoBuf[top] - 221)).toBeLessThanOrEqual(2);
        expect(Math.abs(photoBuf[top + 1] - 230)).toBeLessThanOrEqual(2);
        expect(Math.abs(photoBuf[top + 2] - 240)).toBeLessThanOrEqual(2);
        expect(photoBuf[bot]).toBe(221);
        expect(photoBuf[bot + 1]).toBe(230);
        expect(photoBuf[bot + 2]).toBe(240);
    }
    // Upper rows far from the seam preserve the original photo colors (no over-washing).
    const bagTop = (0 * width + 30) * 4;
    expect(photoBuf[bagTop]).toBe(232);

    // Case 3: photo <-> photo softens the boundary without leaving a harsh guillotine step.
    const dualPhoto = makeBuf();
    for (let y = 0; y < half * 2; y++) {
        for (let x = 0; x < width; x++) {
            if (y < half) {
                const v = (Math.floor(x / 35) % 2 === 0) ? 210 : 120;
                setPx(dualPhoto, x, y, v, v - 10, v - 20);
            } else {
                const v = (Math.floor((x + 17) / 35) % 2 === 0) ? 150 : 230;
                setPx(dualPhoto, x, y, v - 15, v, v + 10);
            }
        }
    }
    matchDetailEdge(dualPhoto, width, half);
    for (let x = 15; x < width - 15; x += 15) {
        const top = ((half - 1) * width + x) * 4;
        const bot = (half * width + x) * 4;
        expect(Math.abs(dualPhoto[top] - dualPhoto[bot])).toBeLessThanOrEqual(3);
    }
});

test("电商联网开关与多平台选择参与策划签名并正确生成默认平台", () => {
    const base = emptyEcommerceDraft();
    const sigOff = commerceInputSignature(base);
    const sigOn = commerceInputSignature({ ...base, webSearch: true, webSearchPlatforms: ["douyin", "xiaohongshu"] });
    const sigDiff = commerceInputSignature({ ...base, webSearch: true, webSearchPlatforms: ["douyin", "pdd"] });
    expect(sigOn).not.toBe(sigOff);
    expect(sigDiff).not.toBe(sigOn);
    expect(defaultWebSearchPlatforms("taobao")).toContain("taobao");
    expect(defaultWebSearchPlatforms("douyin")).toEqual(["douyin", "doudian", "xiaohongshu", "pdd"]);
});

test("打包下载优先走 CDN 直下浏览器零压缩打包，非直连存储或异常时自动回退服务端流", async () => {
    const { Window } = await import("happy-dom");
    const { spyOn } = await import("bun:test");
    const { readZip } = await import("../src/lib/zip");
    const resources = await import("../src/services/api/resources");
    const { downloadEcommercePackage } = await import("../src/pages/ecommerce/export");
    const dom = new Window({ url: "https://example.com/shop/detail" });
    const prevDoc = Object.getOwnPropertyDescriptor(globalThis, "document");
    Object.defineProperty(globalThis, "document", { value: dom.document, configurable: true });
    const accessSpy = spyOn(resources, "getResourceAccess").mockImplementation(async (key) => ({
        resourceId: String(key).replace("resource:", ""),
        requestedVariant: "original",
        actualVariant: "original",
        url: `https://cdn.example.com/${key}.png?sign=ok`,
        delivery: "cdn",
        issuedAt: new Date().toISOString(),
        expiresAt: new Date(Date.now() + 300_000).toISOString(),
        refreshAt: new Date(Date.now() + 240_000).toISOString(),
        revision: "rev-1",
    }));
    const blobSpy = spyOn(resources, "getResourceBlob").mockImplementation(async (key, purpose) => {
        expect(purpose).toBe("browser-process");
        return new Blob([new TextEncoder().encode(`png:${key}`)], { type: "image/png" });
    });
    try {
        const items = [
            { resourceId: "res-1", assetId: "", index: 0, image: { imageType: "detail" } },
            { resourceId: "res-2", assetId: "", index: 1, image: { imageType: "detail" } },
        ] as Parameters<typeof downloadEcommercePackage>[1];
        const progress: string[] = [];
        const downloaded = await downloadEcommercePackage("六面空间站", items, (p) => progress.push(`${p.phase}:${p.completed}/${p.total}`));
        expect(downloaded).not.toBeNull();
        expect(downloaded!.fileName).toBe("六面空间站-电商图片.zip");
        expect(dom.document.querySelectorAll("iframe")).toHaveLength(0);
        expect(progress).toContain("pack:2/2");
        const unzipped = await readZip(downloaded!.blob);
        expect(await unzipped.get("01.png")?.text()).toBe("png:resource:res-1");
        expect(await unzipped.get("02.png")?.text()).toBe("png:resource:res-2");

        // Fallback to server ZIP stream when delivery is platform-proxy only.
        accessSpy.mockImplementation(async (key) => ({
            resourceId: String(key).replace("resource:", ""),
            requestedVariant: "original",
            actualVariant: "original",
            url: `/api/resources/${key}/file`,
            delivery: "platform-proxy",
            issuedAt: new Date().toISOString(),
            expiresAt: null,
            refreshAt: new Date(Date.now() + 240_000).toISOString(),
            revision: "rev-2",
        }));
        const fallback = await downloadEcommercePackage("六面空间站", items);
        expect(fallback).toBeNull();
        expect(dom.document.querySelectorAll("iframe").length).toBeGreaterThanOrEqual(1);
    } finally {
        accessSpy.mockRestore();
        blobSpy.mockRestore();
        if (prevDoc) Object.defineProperty(globalThis, "document", prevDoc);
        else Reflect.deleteProperty(globalThis, "document");
    }
});

test("长图下载走 CDN 直下并输出 1600px 2x 清晰度 JPEG，跨域失败时自动回退同源代理", async () => {
    const { Window } = await import("happy-dom");
    const { spyOn } = await import("bun:test");
    const resources = await import("../src/services/api/resources");
    const { exportEcommerceLongImage } = await import("../src/pages/ecommerce/export");
    const dom = new Window({ url: "https://example.com/shop/detail" });
    const prevDoc = Object.getOwnPropertyDescriptor(globalThis, "document");
    const prevCreateImageBitmap = globalThis.createImageBitmap;
    Object.defineProperty(globalThis, "document", { value: dom.document, configurable: true });
    const accessSpy = spyOn(resources, "getResourceAccess").mockImplementation(async (key) => ({
        resourceId: String(key).replace("resource:", ""),
        requestedVariant: "original",
        actualVariant: "original",
        url: `https://cdn.example.com/${key}.png?sign=ok`,
        delivery: "cdn",
        issuedAt: new Date().toISOString(),
        expiresAt: new Date(Date.now() + 300_000).toISOString(),
        refreshAt: new Date(Date.now() + 240_000).toISOString(),
        revision: "rev-1",
    }));
    const purposes: string[] = [];
    const blobSpy = spyOn(resources, "getResourceBlob").mockImplementation(async (_key, purpose) => {
        purposes.push(purpose || "browser-process");
        return new Blob([new Uint8Array([1, 2, 3])], { type: "image/png" });
    });
    let closed = 0;
    globalThis.createImageBitmap = (async () => ({
        width: 2448,
        height: 3264,
        close: () => {
            closed++;
        },
    })) as unknown as typeof createImageBitmap;
    const recorded: { width?: number; height?: number; mime?: string; quality?: number } = {};
    const origCreate = dom.document.createElement.bind(dom.document);
    const createSpy = spyOn(dom.document, "createElement").mockImplementation(((tag: string) => {
        const el = origCreate(tag);
        if (tag.toLowerCase() === "canvas") {
            const canvas = el as unknown as HTMLCanvasElement;
            canvas.getContext = (() => ({
                fillStyle: "",
                imageSmoothingEnabled: true,
                imageSmoothingQuality: "high",
                fillRect: () => {},
                drawImage: () => {},
                getImageData: (_x: number, _y: number, w: number, h: number) => ({ data: new Uint8ClampedArray(w * h * 4), width: w, height: h }),
                putImageData: () => {},
            })) as unknown as HTMLCanvasElement["getContext"];
            canvas.toBlob = ((cb: BlobCallback, mime?: string, quality?: number) => {
                recorded.width = canvas.width;
                recorded.height = canvas.height;
                recorded.mime = mime;
                recorded.quality = quality;
                cb(new Blob([new Uint8Array([255, 216, 255])], { type: mime || "image/jpeg" }));
            }) as unknown as HTMLCanvasElement["toBlob"];
        }
        return el;
    }) as typeof dom.document.createElement);
    try {
        const items = Array.from({ length: 10 }, (_, index) => ({
            resourceId: `screen-${index + 1}`,
            assetId: "",
            index,
            image: { imageType: "detail" },
        })) as Parameters<typeof exportEcommerceLongImage>[1];
        const result = await exportEcommerceLongImage("六面空间站", items);
        expect(purposes.every((p) => p === "browser-process")).toBe(true);
        expect(recorded.width).toBe(1600);
        expect(recorded.height).toBe(Math.round((3264 * 1600) / 2448) * 10);
        expect(recorded.mime).toBe("image/jpeg");
        expect(recorded.quality).toBe(0.92);
        expect(result.fileName).toBe("六面空间站-详情长图.jpg");
        expect(closed).toBe(10);

        // Verify fallback to ecommerce-export when browser-process fails with CORS/network error.
        purposes.length = 0;
        blobSpy.mockImplementation(async (_key, purpose) => {
            purposes.push(purpose || "browser-process");
            if (purpose === "browser-process") throw new TypeError("Failed to fetch");
            return new Blob([new Uint8Array([1, 2, 3])], { type: "image/png" });
        });
        const fallback = await exportEcommerceLongImage("六面空间站", items.slice(0, 2));
        expect(fallback.fileName).toBe("六面空间站-详情长图.jpg");
        expect(purposes).toContain("ecommerce-export");
    } finally {
        accessSpy.mockRestore();
        blobSpy.mockRestore();
        createSpy.mockRestore();
        globalThis.createImageBitmap = prevCreateImageBitmap;
        if (prevDoc) Object.defineProperty(globalThis, "document", prevDoc);
        else Reflect.deleteProperty(globalThis, "document");
    }
});
