import { afterAll, beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";

// 图片加载失败不再留下透明空白：先强制重签一次原图地址自动重试，仍失败才显示「重新加载」。
const dom = new Window({ url: "http://localhost/" });
const failingUrls = new Set<string>();
const imageDimensions = new Map<string, { width: number; height: number }>();
class FakeImage {
    onload: ((event: Event) => void) | null = null;
    onerror: (() => void) | null = null;
    decoding = "async";
    complete = false;
    naturalWidth = 0;
    naturalHeight = 0;
    private current = "";
    get src() {
        return this.current;
    }
    set src(value: string) {
        this.current = value;
        queueMicrotask(() => {
            if (failingUrls.has(value)) return this.onerror?.();
            const size = imageDimensions.get(value) || { width: 1824, height: 1024 };
            this.complete = true;
            this.naturalWidth = size.width;
            this.naturalHeight = size.height;
            this.onload?.(new Event("load"));
        });
    }
    removeAttribute() {}
    decode() {
        return Promise.resolve();
    }
}
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    MouseEvent: dom.MouseEvent,
    Image: FakeImage,
    localStorage: dom.localStorage,
    sessionStorage: dom.sessionStorage,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { apiClient } = await import("../src/services/api/request");
const { RetainedCanvasImage, ImageContent } = await import("../src/components/canvas/canvas-node-media-content");
const { CanvasNodeActionContext } = await import("../src/components/canvas/canvas-node-action-context");
const { CanvasNodeType } = await import("../src/types/canvas");
import type { CanvasNodeData } from "../src/types/canvas";
const { canvasThemes } = await import("../src/lib/canvas-theme");

const accessRequests: unknown[] = [];
let nextAccessUrl = "https://cdn.example.com/fresh.png";
let nextThumbnailUrl = "";
let nextAccessVariant: "original" | "thumbnail" = "original";
let nextAccessDimensions: { originalWidth?: number; originalHeight?: number } = {};
const previousAdapter = apiClient.defaults.adapter;
apiClient.defaults.adapter = async (config) => {
    const payload = JSON.parse(String(config.data || "[]")) as Array<{ resourceId: string; variant?: "original" | "thumbnail" }>;
    accessRequests.push(...payload);
    const items = payload.map((item) => {
        const useThumbOverride = item.variant === "thumbnail" && Boolean(nextThumbnailUrl);
        return {
            access: {
                resourceId: item.resourceId,
                url: useThumbOverride ? nextThumbnailUrl : nextAccessUrl,
                delivery: "cdn",
                actualVariant: useThumbOverride ? "thumbnail" : nextAccessVariant,
                requestedVariant: item.variant || "original",
                issuedAt: new Date().toISOString(),
                ...nextAccessDimensions,
            },
        };
    });
    return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { items } } };
};

afterAll(() => {
    apiClient.defaults.adapter = previousAdapter;
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

beforeEach(() => {
    failingUrls.clear();
    imageDimensions.clear();
    accessRequests.length = 0;
    nextAccessUrl = "https://cdn.example.com/fresh.png";
    nextThumbnailUrl = "";
    nextAccessVariant = "original";
    nextAccessDimensions = {};
});

const settle = async () => {
    for (let index = 0; index < 8; index += 1) await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
};

async function mount(props: { src: string; storageKey?: string; variant?: "original" | "thumbnail"; accessFailed?: boolean; identity: string }) {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => {
        root.render(<RetainedCanvasImage {...props} fallbackSrc="" originalSize={{}} fitToImage={() => {}} className="" loading={false} theme={canvasThemes.dark} />);
    });
    await settle();
    return { host, unmount: () => act(() => root.unmount()) };
}

test("首次地址失败时强制重签原图地址并自动重试一次", async () => {
    failingUrls.add("https://cdn.example.com/stale.png");
    const view = await mount({ identity: "a", src: "https://cdn.example.com/stale.png", storageKey: "resource:r1" });
    expect(view.host.querySelector("img")?.getAttribute("src")).toBe("https://cdn.example.com/fresh.png");
    expect(view.host.querySelector(".canvas-image-state")).toBeNull();
    expect(accessRequests).toHaveLength(1);
    await view.unmount();
});

test("重签后仍失败显示可重试的失败态，点击重新加载后恢复显示", async () => {
    // 加载器会缓存已解码图片，每个用例使用独立地址。
    nextAccessUrl = "https://cdn.example.com/fresh-b.png";
    failingUrls.add("https://cdn.example.com/stale-b.png");
    failingUrls.add(nextAccessUrl);
    const view = await mount({ identity: "b", src: "https://cdn.example.com/stale-b.png", storageKey: "resource:r2" });
    const error = view.host.querySelector('.canvas-image-state[data-state="error"]');
    expect(error?.textContent).toContain("图片暂时无法显示");
    expect(view.host.querySelector("img")?.getAttribute("src")).toBeNull();

    failingUrls.delete(nextAccessUrl);
    await act(async () => (view.host.querySelector(".canvas-image-state-retry") as HTMLButtonElement).click());
    await settle();
    expect(view.host.querySelector("img")?.getAttribute("src")).toBe(nextAccessUrl);
    expect(view.host.querySelector(".canvas-image-state")).toBeNull();
    expect(accessRequests).toHaveLength(2);
    await view.unmount();
});

test("访问地址换取失败且无回退时直接显示失败态，重试会重新换取地址", async () => {
    nextAccessUrl = "https://cdn.example.com/fresh-c.png";
    const view = await mount({ identity: "c", src: "", storageKey: "resource:r3", accessFailed: true });
    expect(view.host.querySelector('.canvas-image-state[data-state="error"]')).not.toBeNull();
    await act(async () => (view.host.querySelector(".canvas-image-state-retry") as HTMLButtonElement).click());
    await settle();
    expect(accessRequests).toHaveLength(1);
    expect(view.host.querySelector("img")?.getAttribute("src")).toBe(nextAccessUrl);
    await view.unmount();
});

test("尚无地址时用静态底板占位，而不是露出画布", async () => {
    const view = await mount({ identity: "d", src: "", storageKey: "resource:r4" });
    expect(view.host.querySelector('.canvas-image-state[data-state="idle"]')).not.toBeNull();
    expect(view.host.querySelector(".canvas-image-state-retry")).toBeNull();
    expect(accessRequests).toHaveLength(0);
    await view.unmount();
});

test("骨架微光只给占用下载并发位的图片，排队中的保持静止", async () => {
    // 让图片一直处于加载中，占满 4 个并发位后第 5 个只能排队。
    const hang = "https://cdn.example.com/hang-";
    const originalSetter = Object.getOwnPropertyDescriptor(FakeImage.prototype, "src")!;
    Object.defineProperty(FakeImage.prototype, "src", {
        configurable: true,
        get: originalSetter.get,
        set(value: string) {
            if (value.startsWith(hang)) return;
            originalSetter.set!.call(this, value);
        },
    });
    try {
        const views = [];
        for (let index = 0; index < 5; index += 1) views.push(await mount({ identity: `q${index}`, src: `${hang}${index}.png` }));
        const active = views.map((view) => view.host.querySelector(".canvas-image-skeleton")?.getAttribute("data-active"));
        expect(active.filter((value) => value === "true")).toHaveLength(4);
        expect(active[4]).toBeNull();
        for (const view of views) await view.unmount();
    } finally {
        Object.defineProperty(FakeImage.prototype, "src", originalSetter);
    }
});

test("非资源图片失败时不请求访问地址，直接显示失败态", async () => {
    failingUrls.add("https://provider.example.com/a.png");
    const view = await mount({ identity: "e", src: "https://provider.example.com/a.png" });
    expect(view.host.querySelector('.canvas-image-state[data-state="error"]')).not.toBeNull();
    expect(accessRequests).toHaveLength(0);
    await view.unmount();
});

test("缩略图加载失败时优先重签缩略图，仅在缩略图不可用时再降级原图", async () => {
    failingUrls.add("https://cdn.example.com/stale-orig.png");
    nextThumbnailUrl = "https://cdn.example.com/ready-thumb.jpg";
    const view = await mount({ identity: "thumb-1", src: "https://cdn.example.com/stale-orig.png", storageKey: "resource:rt1", variant: "thumbnail" });
    expect(view.host.querySelector("img")?.getAttribute("src")).toBe(nextThumbnailUrl);
    expect(accessRequests).toHaveLength(1);
    expect((accessRequests[0] as { variant?: string }).variant).toBe("thumbnail");
    await view.unmount();
});

async function mountImageNode(initialNode: CanvasNodeData) {
    let node = initialNode;
    const updates: CanvasNodeData[] = [];
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const actions = {
        updateMediaNode: (_id: string, updater: (current: CanvasNodeData) => CanvasNodeData) => {
            const next = updater(node);
            if (next !== node) {
                node = next;
                updates.push(next);
            }
        },
    };
    await act(async () => {
        root.render(
            <CanvasNodeActionContext.Provider value={actions}>
                <ImageContent renderLOD="full" node={node} theme={canvasThemes.dark} isBatchRoot={false} batchCount={0} batchExpanded={false} />
            </CanvasNodeActionContext.Provider>,
        );
    });
    await settle();
    return {
        host,
        getNode: () => node,
        updates,
        unmount: () => act(() => root.unmount()),
    };
}

test("thumbnail 返回可信原图尺寸 1024x1024 时，512 缩略图不覆写且保留节点布局", async () => {
    nextAccessUrl = "https://cdn.example.com/thumb-1024.png";
    nextAccessVariant = "thumbnail";
    nextAccessDimensions = { originalWidth: 1024, originalHeight: 1024 };
    imageDimensions.set(nextAccessUrl, { width: 512, height: 512 });

    const view = await mountImageNode({
        id: "img-1024",
        type: CanvasNodeType.Image,
        title: "方图",
        position: { x: 120, y: 80 },
        width: 300,
        height: 300,
        metadata: { storageKey: "resource:r1024", content: "", naturalWidth: 1024, naturalHeight: 1024 },
    });

    expect(accessRequests).toEqual([expect.objectContaining({ resourceId: "r1024", variant: "thumbnail" })]);
    expect(view.host.querySelector("img")?.getAttribute("src")).toBe(nextAccessUrl);
    expect(view.getNode().metadata?.naturalWidth).toBe(1024);
    expect(view.getNode().metadata?.naturalHeight).toBe(1024);
    expect(view.getNode().width).toBe(300);
    expect(view.getNode().height).toBe(300);
    expect(view.getNode().position.x).toBe(120);
    expect(view.getNode().position.y).toBe(80);
    expect(view.updates).toHaveLength(0);
    await view.unmount();
});

test("thumbnail 返回可信原图尺寸 2160x3840 时纠正 metadata 且不改变已有布局", async () => {
    nextAccessUrl = "https://cdn.example.com/thumb-2160x3840.png";
    nextAccessVariant = "thumbnail";
    nextAccessDimensions = { originalWidth: 2160, originalHeight: 3840 };
    imageDimensions.set(nextAccessUrl, { width: 288, height: 512 });

    const view = await mountImageNode({
        id: "img-2160",
        type: CanvasNodeType.Image,
        title: "竖图",
        position: { x: 20, y: 40 },
        width: 240,
        height: 426,
        metadata: { storageKey: "resource:r2160", content: "", naturalWidth: 288, naturalHeight: 512 },
    });

    expect(view.getNode().metadata?.naturalWidth).toBe(2160);
    expect(view.getNode().metadata?.naturalHeight).toBe(3840);
    expect(view.getNode().width).toBe(240);
    expect(view.getNode().height).toBe(426);
    expect(view.getNode().position.x).toBe(20);
    expect(view.getNode().position.y).toBe(40);
    await view.unmount();
});

test("thumbnail 缺失可信原图尺寸时不把 512 写入 metadata，保持未知", async () => {
    nextAccessUrl = "https://cdn.example.com/thumb-unknown.png";
    nextAccessVariant = "thumbnail";
    nextAccessDimensions = {};
    imageDimensions.set(nextAccessUrl, { width: 512, height: 512 });

    const view = await mountImageNode({
        id: "img-unknown",
        type: CanvasNodeType.Image,
        title: "未知原图尺寸",
        position: { x: 0, y: 0 },
        width: 320,
        height: 320,
        metadata: { storageKey: "resource:r-unknown", content: "" },
    });

    expect(view.host.querySelector("img")?.getAttribute("src")).toBe(nextAccessUrl);
    expect(view.getNode().metadata?.naturalWidth).toBeUndefined();
    expect(view.getNode().metadata?.naturalHeight).toBeUndefined();
    expect(view.updates).toHaveLength(0);
    await view.unmount();
});

test("actualVariant 为 original 且无可信尺寸时，允许按原图解码尺寸更新", async () => {
    nextAccessUrl = "https://cdn.example.com/orig-2160x3840.png";
    nextAccessVariant = "original";
    nextAccessDimensions = {};
    imageDimensions.set(nextAccessUrl, { width: 2160, height: 3840 });

    const view = await mountImageNode({
        id: "img-orig",
        type: CanvasNodeType.Image,
        title: "原图回退",
        position: { x: 10, y: 10 },
        width: 240,
        height: 426,
        metadata: { storageKey: "resource:r-orig", content: "" },
    });

    expect(view.getNode().metadata?.naturalWidth).toBe(2160);
    expect(view.getNode().metadata?.naturalHeight).toBe(3840);
    expect(view.getNode().width).toBe(240);
    expect(view.getNode().height).toBe(426);
    await view.unmount();
});

test("LibTV 导入节点跳过 fitToImage，不覆盖自带尺寸", async () => {
    nextAccessUrl = "https://cdn.example.com/libtv-thumb.png";
    nextAccessVariant = "thumbnail";
    nextAccessDimensions = { originalWidth: 1024, originalHeight: 1024 };
    imageDimensions.set(nextAccessUrl, { width: 512, height: 512 });

    const view = await mountImageNode({
        id: "img-libtv",
        type: CanvasNodeType.Image,
        title: "LibTV",
        position: { x: 0, y: 0 },
        width: 300,
        height: 200,
        metadata: {
            storageKey: "resource:r-libtv",
            content: "",
            naturalWidth: 1920,
            naturalHeight: 1080,
            importSource: { provider: "libtv" },
        },
    });

    expect(view.getNode().metadata?.naturalWidth).toBe(1920);
    expect(view.getNode().metadata?.naturalHeight).toBe(1080);
    expect(view.updates).toHaveLength(0);
    await view.unmount();
});
