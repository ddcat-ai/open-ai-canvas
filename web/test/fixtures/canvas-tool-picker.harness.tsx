import { afterAll, afterEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasTool } from "@/lib/creation/canvas-tools";

const dom = new Window({ url: "http://localhost/" });
for (const name of [
    "window",
    "document",
    "navigator",
    "localStorage",
    "HTMLElement",
    "HTMLInputElement",
    "HTMLBodyElement",
    "HTMLHtmlElement",
    "Element",
    "Node",
    "SVGElement",
    "ShadowRoot",
    "Event",
    "MouseEvent",
    "MutationObserver",
    "ResizeObserver",
] as const) {
    Object.defineProperty(globalThis, name, { configurable: true, writable: true, value: dom[name] });
}
Object.assign(globalThis, { getComputedStyle: dom.getComputedStyle.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { createMemoryRouter, RouterProvider } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App } = await import("antd");
const { CanvasToolPicker } = await import("@/pages/create/canvas-tool-picker");
const { apiClient } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { useAssetStore } = await import("@/stores/use-asset-store");
const imageStorage = await import("@/services/image-storage");
const sync = await import("@/services/user-data-sync");
const user = { id: "viewer", username: "viewer", displayName: "成员", role: "user" as const, status: "active" as const };
const host = document.createElement("div");
document.body.append(host);
let root: ReturnType<typeof createRoot>;
let router: ReturnType<typeof createMemoryRouter>;
let client: InstanceType<typeof QueryClient>;
const requests: string[] = [];
const confirm = () => document.querySelector<HTMLButtonElement>(".asset-picker-actions button:last-child")!;
async function render(tool: CanvasTool) {
    setActiveUserScope(user.id);
    useUserStore.setState({ user, hydrated: true });
    useAssetStore.setState({ assets: [] });
    requests.length = 0;
    apiClient.defaults.adapter = async (config) => {
        requests.push(`${config.method} ${config.url} ${config.params?.kind}`);
        const asset = {
            id: "remote&1",
            title: "片段",
            kind: "video",
            coverUrl: "",
            tags: [],
            createdAt: "2026-01-01",
            updatedAt: "2026-01-01",
            data: { url: "/clip.mp4", storageKey: "resource:clip", width: 640, height: 480, bytes: 123, mimeType: "video/mp4" },
        };
        const assets = config.params?.kind === "video" ? [asset] : [];
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { assets, page: 1, pageSize: 40, total: assets.length, hasMore: false } } };
    };
    router = createMemoryRouter([
        { path: "/", element: <CanvasToolPicker tool={tool} title="工具" onClose={() => {}} /> },
        { path: "/canvas", element: <div /> },
    ]);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <RouterProvider router={router} />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => {
        await Bun.sleep(30);
    });
}
afterEach(async () => {
    await act(async () => root.unmount());
    router.dispose();
    client.clear();
    mock.restore();
});
afterAll(() => dom.happyDOM.abort());

test("未缓存的远端视频只有点击确认后才交给画布，不读取官方库或创建任务", async () => {
    await render("remake");
    expect(requests).toEqual(["get /assets video"]);
    const card = document.querySelector<HTMLButtonElement>(".asset-picker-card-action")!;
    await act(async () => card.click());
    expect(router.state.location.pathname).toBe("/");
    await act(async () => confirm().click());
    expect(router.state.location.pathname).toBe("/canvas");
    expect(router.state.location.search).toBe("?mode=handoff&asset=remote%261&studioTool=remake");
    expect(requests).toEqual(["get /assets video"]);
});

test("用户切换后不能继续使用原账号的选中素材", async () => {
    await render("cut");
    await act(async () => document.querySelector<HTMLButtonElement>(".asset-picker-card-action")!.click());
    setActiveUserScope("another");
    await act(async () => confirm().click());
    expect(document.querySelector(".asset-picker-footer-error")?.textContent).toContain("个人空间");
    expect(router.state.location.pathname).toBe("/");
});

test("拉片提示手动执行，搜索和输入法组合时快捷键不交接，选中卡片后可用快捷键确认", async () => {
    await render("breakdown");
    expect(document.querySelector(".asset-picker-heading")?.textContent).toContain("运行后生成分镜表");
    const card = document.querySelector<HTMLButtonElement>(".asset-picker-card-action")!;
    const shortcut = (target: Element, isComposing = false) => target.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, isComposing, bubbles: true, cancelable: true }) as unknown as Event);
    await act(async () => {
        shortcut(card);
        card.click();
    });
    await act(async () => {
        shortcut(document.querySelector(".asset-picker-search input")!);
        shortcut(card, true);
    });
    expect(router.state.location.pathname).toBe("/");
    await act(async () => {
        shortcut(card);
    });
    expect(router.state.location.search).toBe("?mode=handoff&asset=remote%261&studioTool=breakdown");
});

function dragFile(type: "dragover" | "drop", file: File) {
    const event = new Event(type, { bubbles: true, cancelable: true });
    Object.defineProperty(event, "dataTransfer", { value: { types: ["Files"], files: [file] } });
    document.querySelector(".asset-picker-grid-wrap")!.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
}

test("拉片拖入非视频文件时提示原因，不提交或跳转", async () => {
    await render("breakdown");
    const file = new dom.File(["image"], "portrait.png", { type: "image/png" }) as unknown as File;
    await act(async () => dragFile("dragover", file));
    expect(document.querySelector(".asset-picker-drop")?.textContent).toContain("视频");
    await act(async () => dragFile("drop", file));
    expect(document.querySelector(".asset-picker-drop")).toBeNull();
    expect(document.querySelector(".asset-picker-footer-error")?.textContent).toContain("请选择一个视频文件");
    expect(confirm().disabled).toBe(true);
    expect(requests).toEqual(["get /assets video"]);
    expect(router.state.location.pathname).toBe("/");
});

test.each(["click", "drop", "failure"])("人物图上传只有素材云同步成功才可确认，场景 %s", async (scenario) => {
    await render("try-on");
    expect(document.querySelector(".asset-picker-title")?.textContent).toContain("人物图");
    const input = document.querySelector<HTMLInputElement>('.asset-picker-footer input[type="file"]')!;
    expect(input.accept).toBe("image/*");
    expect(input.multiple).toBe(false);
    const saved = spyOn(sync, "saveRemoteAssetsNow").mockImplementation(async () => {
        if (scenario === "failure") throw new Error("同步失败");
    });
    spyOn(imageStorage, "uploadImage").mockResolvedValue({ url: "/portrait.png", storageKey: "resource:portrait", width: 512, height: 512, bytes: 123, mimeType: "image/png" });
    const file = new dom.File(["image"], "portrait.png", { type: "image/png" }) as unknown as File;
    await act(async () => {
        if (scenario === "drop") dragFile("drop", file);
        else {
            Object.defineProperty(input, "files", { configurable: true, value: [file] });
            input.dispatchEvent(new Event("change", { bubbles: true }));
        }
        await Bun.sleep(30);
    });
    expect(saved, document.querySelector(".asset-picker-footer-error")?.textContent ?? "").toHaveBeenCalledTimes(1);
    expect(router.state.location.pathname).toBe("/");
    if (scenario === "failure") {
        expect(confirm().disabled).toBe(true);
        expect(document.querySelector(".asset-picker-footer-error")?.textContent).toContain("云端同步尚未完成");
        return;
    }
    await act(async () => confirm().click());
    const id = useAssetStore.getState().assets[0].id;
    expect(router.state.location.search).toBe(`?mode=handoff&asset=${id}&studioTool=try-on`);
});
