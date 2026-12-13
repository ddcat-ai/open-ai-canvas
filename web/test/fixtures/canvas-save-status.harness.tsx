import { afterAll, beforeEach, afterEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/canvas/board" });
// happy-dom 取消原生动画会抛出未捕获的 AbortError，使用 Motion 自带的无 WAAPI 路径。
Reflect.deleteProperty(dom.Element.prototype, "animate");
for (const name of [
    "document",
    "navigator",
    "localStorage",
    "HTMLElement",
    "HTMLInputElement",
    "SVGElement",
    "Element",
    "ShadowRoot",
    "Node",
    "NodeFilter",
    "MutationObserver",
    "ResizeObserver",
    "Event",
    "CustomEvent",
    "MouseEvent",
    "Document",
    "DocumentFragment",
] as const) {
    Object.defineProperty(globalThis, name, { value: dom[name], configurable: true, writable: true });
}
Object.assign(globalThis, {
    window: dom,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
});

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { MemoryRouter } = await import("react-router");
const { CanvasSyncStatus } = await import("@/pages/canvas/canvas-sync-status");
const { useSyncProgressStore } = await import("@/stores/use-sync-progress-store");

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
beforeEach(() => {
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
});
afterEach(async () => {
    await act(async () => {
        root.unmount();
    });
    container.remove();
});
afterAll(() => dom.happyDOM.abort());

test("同步错误显示原因，本机落盘不能掩盖云端失败，保存完成才清除提示", async () => {
    const setProgress = useSyncProgressStore.getState().setProjectProgress;
    try {
        setProgress("status-test", { phase: "pending", errorKind: "resources", message: "本地媒体不存在，请重新添加" });
        await act(async () => {
            root.render(<CanvasSyncStatus projectId="status-test" />);
        });
        await act(async () => {
            setProgress("status-test", { localPhase: "saved" });
        });
        const markup = container.innerHTML;
        expect(markup).toContain('role="status"');
        expect(markup).toContain("本地媒体不存在");
        expect(markup).toContain("canvas-sync-status-trigger--warning");
        expect(markup).not.toContain("canvas-sync-status-spinner");
        expect(markup).not.toContain("<button");
        expect(markup).not.toContain("采用云端");
        expect(markup).not.toContain("另存");
        expect(markup).not.toContain("导出");
        await act(async () => {
            setProgress("status-test", { phase: "done", errorKind: undefined, localPhase: "error", localError: "磁盘空间不足" });
        });
        expect(container.innerHTML).toContain("磁盘空间不足");
        await act(async () => {
            setProgress("status-test", { localPhase: "saved", localError: undefined });
        });
        expect(container.innerHTML).toContain("canvas-sync-status-trigger--done");
    } finally {
        await act(async () => {
            setProgress("status-test", null);
        });
    }
});

test("手动保存缺图画布时直接提示缺失的节点，不提示全量保存成功", async () => {
    const { useCanvasProjectLifecycle } = await import("@/pages/canvas/use-canvas-project-lifecycle");
    const { normalizeCanvasAppearance } = await import("@/lib/canvas/canvas-appearance");
    const sync = await import("@/services/user-data-sync");
    const { MissingLocalMediaError } = await import("@/services/user-data-sync-media");
    const projectId = "missing-image";
    const failure = new MissingLocalMediaError("image:private", ["片头参考图"]);
    const save = spyOn(sync, "saveRemoteUserDataNow").mockImplementation(async () => {
        useSyncProgressStore.getState().setProjectProgress(projectId, { phase: "pending", errorKind: "resources", message: failure.message });
        throw failure;
    });
    let saveCanvasProject!: ReturnType<typeof useCanvasProjectLifecycle>["saveCanvasProject"];
    function Editor() {
        const noop = () => {};
        const viewport = { x: 0, y: 0, k: 1 };
        const lifecycle = useCanvasProjectLifecycle({
            projectId,
            projectLoaded: true,
            nodes: [],
            connections: [],
            chatSessions: [],
            activeChatId: null,
            canvasAppearance: normalizeCanvasAppearance(undefined, "light"),
            backgroundMode: "dots",
            showImageInfo: false,
            nodesRef: { current: [] },
            connectionsRef: { current: [] },
            chatSessionsRef: { current: [] },
            activeChatIdRef: { current: null },
            viewport,
            viewportRef: { current: viewport },
            historyPausedRef: { current: false },
            setNodes: noop,
            setConnections: noop,
            setChatSessions: noop,
            setActiveChatId: noop,
            setCanvasAppearance: noop,
            setBackgroundMode: noop,
            setShowImageInfo: noop,
            setViewport: noop,
            setProjectLoaded: noop,
            resetHistory: noop,
            cleanupAssetImages: noop,
            cleanupCanvasFiles: noop,
        });
        saveCanvasProject = lifecycle.saveCanvasProject;
        return null;
    }
    try {
        await act(async () => {
            root.render(
                <MemoryRouter>
                    <App>
                        <Editor />
                    </App>
                </MemoryRouter>,
            );
        });
        await act(async () => {
            expect(await saveCanvasProject({ requireRemote: false })).toBe(false);
        });
        expect(save).toHaveBeenCalledTimes(1);
        expect(document.body.textContent).toContain("片头参考图");
        expect(document.body.textContent).toContain("重新添加缺失的文件");
        expect(document.body.textContent).not.toContain("image:private");
        expect(document.body.textContent).not.toContain("已保存到云端");
    } finally {
        save.mockRestore();
        useSyncProgressStore.getState().setProjectProgress(projectId, null);
    }
});
