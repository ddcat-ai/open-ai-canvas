import { afterAll, afterEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://commerce.example.com/admin/ecommerce-knowledge" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    location: dom.location,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    HTMLButtonElement: dom.HTMLButtonElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLSelectElement: dom.HTMLSelectElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    DOMParser: dom.DOMParser,
    ResizeObserver: dom.ResizeObserver,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    matchMedia: () => ({ matches: false, media: "", onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false }),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { http } = await import("@/services/api/request");
const { default: EcommerceKnowledgePage } = await import("@/pages/admin/ecommerce-knowledge-page");
const { default: EcommerceCategoriesPage } = await import("@/pages/admin/ecommerce-categories-page");
const { default: EcommerceSkillsPage } = await import("@/pages/admin/ecommerce-skills-page");

let host: HTMLDivElement | undefined;
let root: ReturnType<typeof createRoot> | undefined;

afterEach(async () => {
    await act(async () => root?.unmount());
    root = undefined;
    host?.remove();
    host = undefined;
    mock.restore();
});

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of globals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function makeEntry(id: string, title: string) {
    return { id, title, knowledgeType: "rule", category: "通用", sourceId: "s", sourceUrl: "", sourceCommit: "", license: "MIT", reviewStatus: "approved", trustLevel: "verified", contentJson: "{}", updatedAt: "2026-12-01T00:00:00Z" };
}

test("knowledge search aborts stale requests, ignores out-of-order responses, and keeps latest filter after async review", async () => {
    const entriesCalls: Array<{ keyword: string; signal?: AbortSignal; res: ReturnType<typeof deferred<unknown>> }> = [];
    const reviewCalls: Array<{ url: string; res: ReturnType<typeof deferred<unknown>> }> = [];
    const statsPayload = { sourceCount: 1, entryCount: 2, approvedCount: 2, pendingCount: 0, rejectedCount: 0, expiredCount: 0, categoryCoverage: {}, domainCoverage: {}, lastSyncDuplicateCount: 0, sources: [] };
    spyOn(http, "get").mockImplementation((url: string, config?: { signal?: AbortSignal; params?: Record<string, unknown> }) => {
        if (url.startsWith("/ecommerce/knowledge/stats")) return Promise.resolve(statsPayload) as never;
        const match = /[?&]keyword=([^&]*)/.exec(url);
        const keyword = String(config?.params?.keyword ?? decodeURIComponent(match?.[1] || ""));
        const res = deferred<unknown>();
        entriesCalls.push({ keyword, signal: config?.signal, res });
        return res.promise as never;
    });
    spyOn(http, "patch").mockImplementation((url: string) => {
        const res = deferred<unknown>();
        reviewCalls.push({ url, res });
        return res.promise as never;
    });

    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => {
        root!.render(
            <App>
                <EcommerceKnowledgePage />
            </App>,
        );
    });

    await act(async () => {
        entriesCalls[0].res.resolve({ entries: [makeEntry("init", "初始条目")], total: 1, page: 1, limit: 20 });
    });

    const entriesTab = Array.from(host.querySelectorAll<HTMLElement>('[role="tab"]')).find((el) => el.textContent?.includes("知识条目"))!;
    await act(async () => entriesTab.click());

    const input = host.querySelector<HTMLInputElement>('input[placeholder="搜索知识标题"]')!;
    const searchBtn = host.querySelector<HTMLButtonElement>(".ant-input-search-btn, .ant-input-search-button")!;
    expect(searchBtn).not.toBeNull();
    const setInputValue = (value: string) => {
        const setter = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!;
        setter.call(input, value);
        input.dispatchEvent(new dom.Event("input", { bubbles: true }));
    };

    // 1. Slow search "慢词" vs fast search "快词"
    await act(async () => setInputValue("慢词"));
    await act(async () => searchBtn.click());
    const slowCall = entriesCalls.find((call) => call.keyword === "慢词")!;
    expect(slowCall).toBeDefined();
    expect(slowCall.signal?.aborted).toBe(false);

    await act(async () => setInputValue("快词"));
    await act(async () => searchBtn.click());
    const fastCall = entriesCalls.find((call) => call.keyword === "快词")!;
    expect(fastCall).toBeDefined();
    expect(slowCall.signal?.aborted).toBe(true);

    await act(async () => {
        fastCall.res.resolve({ entries: [makeEntry("fast", "快词结果")], total: 1, page: 1, limit: 20 });
    });
    expect(host.textContent).toContain("快词结果");

    await act(async () => {
        slowCall.res.resolve({ entries: [makeEntry("slow", "慢词结果")], total: 1, page: 1, limit: 20 });
    });
    expect(host.textContent).toContain("快词结果");
    expect(host.textContent).not.toContain("慢词结果");

    // 2. Review in flight on "快词", user searches "最新词" before review finishes -> post-review refresh MUST query "最新词"
    const approveBtn = Array.from(host.querySelectorAll<HTMLButtonElement>("button")).find((btn) => btn.textContent?.replace(/\s+/g, "") === "通过")!;
    expect(approveBtn).toBeDefined();
    await act(async () => approveBtn.click());
    expect(reviewCalls).toHaveLength(1);

    await act(async () => setInputValue("最新词"));
    await act(async () => searchBtn.click());
    const newestCall = entriesCalls.filter((call) => call.keyword === "最新词").at(-1)!;
    expect(newestCall).toBeDefined();
    await act(async () => {
        newestCall.res.resolve({ entries: [makeEntry("newest", "最新词结果")], total: 1, page: 1, limit: 20 });
    });
    expect(host.textContent).toContain("最新词结果");

    const countBeforeReviewResolve = entriesCalls.length;
    await act(async () => {
        reviewCalls[0].res.resolve({ status: "approved" });
    });
    expect(entriesCalls.length).toBeGreaterThan(countBeforeReviewResolve);
    const postReviewCall = entriesCalls.at(-1)!;
    expect(postReviewCall.keyword).toBe("最新词");
    await act(async () => {
        postReviewCall.res.resolve({ entries: [makeEntry("newest-2", "最新词刷新后结果")], total: 1, page: 1, limit: 20 });
    });
    expect(host.textContent).toContain("最新词刷新后结果");
    expect(host.textContent).not.toContain("快词结果");
});

test("categories and skills search bars allow shrinking inside narrow grid containers", async () => {
    spyOn(http, "get").mockImplementation((url: string) => {
        if (url.includes("/skills")) return Promise.resolve({ skills: [] }) as never;
        return Promise.resolve({
            nodes: [],
            total: 0,
            lineage: [],
            coverage: { industryMethods: 1, specializedAncestors: 0, indexedNodes: 1, source: { name: "Shopify", version: "1.0", url: "https://example.com", roots: 1, nodes: 1, leaves: 1 } },
        }) as never;
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    for (const [Page, expectedWidth] of [
        [EcommerceCategoriesPage, "360px"],
        [EcommerceSkillsPage, "300px"],
    ] as const) {
        await act(async () => {
            root!.render(
                <App>
                    <Page />
                </App>,
            );
        });
        const searchWrapper = host.querySelector<HTMLElement>(".ant-input-search")!;
        expect(searchWrapper).not.toBeNull();
        expect(searchWrapper.style.width).toBe(expectedWidth);
        expect(searchWrapper.style.minWidth).toBe("0");
        expect(searchWrapper.style.maxWidth).toBe("100%");
        expect(searchWrapper.parentElement?.style.minWidth).toBe("0");
    }
});
