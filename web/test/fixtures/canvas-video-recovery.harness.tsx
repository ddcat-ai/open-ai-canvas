import { afterAll, beforeEach, afterEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasNodeData } from "@/types/canvas";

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

const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { MemoryRouter } = await import("react-router");
const { default: TasksPage } = await import("@/pages/tasks");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { CanvasWorkspacePanel } = await import("@/components/canvas/canvas-workspace-panel");
const { canvasWorkspaceTasksKey } = await import("@/pages/canvas/use-canvas-workspace-tasks");
const { useCanvasUpload } = await import("@/pages/canvas/use-canvas-upload");
const { observeGenerationTaskStatus } = await import("@/services/generation-completion-tracker");
const { apiClient } = await import("@/services/api/request");
const { useUserStore } = await import("@/stores/use-user-store");
const { setActiveUserScope } = await import("@/lib/user-scope");

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
const originalAdapter = apiClient.defaults.adapter;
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
    apiClient.defaults.adapter = originalAdapter;
});
afterAll(() => dom.happyDOM.abort());

test("重开旧快照自动发现同节点新结果和未保存的新节点，按原资源逐个找回，普通历史能翻到第 31 条", async () => {
    setActiveUserScope("owner");
    useUserStore.setState({ user: { id: "owner" } as NonNullable<ReturnType<typeof useUserStore.getState>["user"]> });
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } });
    // 会话关闭前的空列表仍在缓存里，重开必须发现这段时间完成的任务。
    queryClient.setQueryData(canvasWorkspaceTasksKey("owner", "board", "videos"), { pages: [{ tasks: [] }], pageParams: [undefined] });
    const requests: string[] = [];
    const task = (id: string) => ({
        id,
        type: "canvas_video" as const,
        status: "succeeded" as const,
        projectId: "board",
        previewKind: "video" as const,
        previewUrl: "/api/resources/" + id + "/file",
        prompt: id,
        createdAt: "2026-01-01",
        updatedAt: "2026-01-01",
        completedAt: "2026-01-01",
        attempts: 1,
    });
    const linked = Array.from({ length: 100 }, (_, i) => task("linked-" + i));
    const results = [
        { ...task("new-a"), clientContext: { nodeId: "old" } },
        { ...task("new-b"), clientContext: { nodeId: "missing-node" } },
    ];
    apiClient.defaults.adapter = async (config) => {
        const response = (data: unknown) => ({ config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } });
        requests.push(config.method + " " + config.url);
        if (config.url === "/tasks") {
            expect(config.params).toMatchObject({ pagination: "cursor", projectId: "board" });
            if (!config.params.videoResultsOnly) {
                expect(config.params.pageSize).toBe(30);
                if (!config.params.cursor) return response({ tasks: linked.slice(0, 30), nextCursor: "page2" });
                expect(config.params.cursor).toBe("page2");
                return response({ tasks: [task("record-31")] });
            }
            expect(config.params.pageSize).toBe(100);
            if (!config.params.cursor) return response({ tasks: linked, nextCursor: "older" });
            expect(config.params.cursor).toBe("older");
            return response({ tasks: [...results] });
        }
        const id = config.params.resourceId;
        expect(config.url).toBe("/tasks/" + id + "/output-asset");
        return response({
            asset: {
                id: "asset-" + id,
                kind: "video",
                title: "Original",
                coverUrl: "",
                tags: [],
                createdAt: "2026-01-01",
                updatedAt: "2026-01-01",
                metadata: { librarySaved: false },
                data: { url: "/api/resources/" + id + "/file", storageKey: "resource:" + id, width: 1280, height: 720, bytes: 1000, mimeType: "video/mp4" },
            },
        });
    };
    const existing = {
        id: "old",
        type: "video",
        title: "existing",
        width: 100,
        height: 100,
        position: { x: 0, y: 0 },
        metadata: { storageKey: "resource:linked-0", taskId: "old-task", mediaVersions: linked.slice(1).map(({ id }) => ({ media: { storageKey: "resource:" + id } })) },
    } as CanvasNodeData;
    let renderedNodes: CanvasNodeData[] = [];
    const focused: string[] = [];
    const noop = () => {};
    const center = () => ({ x: 0, y: 0 });
    function Workspace() {
        const [open, setOpen] = useState(false);
        const [nodes, setNodes] = useState([existing]);
        renderedNodes = nodes;
        const { handleProjectAssetsInsert } = useCanvasUpload({
            canvasId: "board",
            nodesRef: { current: nodes },
            selectedNodeIdsRef: { current: new Set() },
            getCanvasCenter: center,
            screenToCanvas: center,
            setNodes,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            setContextMenu: noop,
            setDialogNodeId: noop,
        });
        return (
            <CanvasWorkspacePanel
                projectId="board"
                discoverVideos
                nodes={nodes}
                selectedNodeIds={new Set()}
                onClose={() => setOpen(false)}
                open={open}
                onOpen={() => setOpen(true)}
                onInsertAssets={handleProjectAssetsInsert}
                onFocus={(id) => focused.push(id)}
                onAssets={noop}
                onCancelTask={noop}
            />
        );
    }
    const button = (label: string) => Array.from(container.querySelectorAll("button")).find((item) => item.title === label || item.textContent.includes(label));
    const click = async (label: string, twice = false) => {
        const deadline = Date.now() + 2000;
        while (!button(label) && Date.now() < deadline)
            await act(async () => {
                await Bun.sleep(10);
            });
        const target = button(label);
        expect(target, container.textContent).toBeDefined();
        await act(async () => {
            target!.click();
            if (twice) target!.click();
        });
    };
    try {
        await act(async () => {
            root.render(
                <QueryClientProvider client={queryClient}>
                    <App>
                        <Workspace />
                    </App>
                </QueryClientProvider>,
            );
        });
        await click("找回");
        expect(requests).toEqual(["get /tasks", "get /tasks"]);
        expect(renderedNodes).toEqual([existing]);
        expect(focused).toEqual([]);
        expect(container.textContent).toContain("new-a");
        expect(container.textContent).toContain("new-b");
        expect(container.textContent).not.toContain("linked-");
        await click("添加为新节点", true);
        expect(renderedNodes, document.body.textContent).toHaveLength(2);
        expect(focused).toEqual([renderedNodes[1]!.id]);
        await click("添加为新节点");
        expect(renderedNodes).toHaveLength(3);
        expect(focused).toEqual(renderedNodes.slice(1).map((node) => node.id));
        expect(renderedNodes[0]).toEqual(existing);
        for (const [index, node] of renderedNodes.entries()) {
            for (const other of renderedNodes.slice(0, index)) {
                const separateX = node.position.x >= other.position.x + other.width || other.position.x >= node.position.x + node.width;
                const separateY = node.position.y >= other.position.y + other.height || other.position.y >= node.position.y + node.height;
                expect(separateX || separateY, "连续找回的视频不能遮住已有节点或上一次找回的视频").toBe(true);
            }
        }
        for (const [index, id] of ["new-a", "new-b"].entries()) {
            expect(renderedNodes[index + 1]).toMatchObject({ type: "video", metadata: { assetId: "asset-" + id, storageKey: "resource:" + id, content: "/api/resources/" + id + "/file" } });
        }
        expect(button("添加为新节点")).toBeUndefined();
        expect(requests).toEqual(["get /tasks", "get /tasks", "get /tasks/new-a/output-asset", "get /tasks/new-b/output-asset"]);

        await click("打开历史");
        await click("加载更早的任务");
        const deadline = Date.now() + 2000;
        while (!container.textContent.includes("record-31") && Date.now() < deadline)
            await act(async () => {
                await Bun.sleep(10);
            });
        expect(container.textContent).toContain("record-31");
        expect(container.querySelectorAll('span[title*=":linked-"]')).toHaveLength(30);
        expect(button("加载更早的任务")).toBeUndefined();
        expect(button("找回")).toBeUndefined();
        const later = { ...task("new-c"), clientContext: { nodeId: "not-saved" } };
        results.push(later);
        await act(async () => {
            observeGenerationTaskStatus({ ...later, status: "running" });
            observeGenerationTaskStatus(later);
        });
        await click("找回");
        expect(container.textContent).toContain("new-c");
        expect(container.textContent).not.toContain("new-a");
        expect(renderedNodes).toHaveLength(3);
    } finally {
        queryClient.clear();
    }
});

test("任务中心加载更早记录后直接展示第 101 条，末页不再显示继续加载", async () => {
    setActiveUserScope("history-owner");
    useUserStore.setState((state) => ({
        user: { id: "history-owner", username: "owner", displayName: "Owner", role: "user", status: "active" },
        features: { ...state.features, shortDramaEnabled: false },
    }));
    const pages: string[] = [];
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/tasks");
        expect(config.params).toMatchObject({ pagination: "cursor", pageSize: 100 });
        const cursor = config.params.cursor;
        pages.push(cursor ?? "");
        const tasks = Array.from({ length: cursor ? 6 : 100 }, (_, index) => {
            const n = (cursor ? 101 : 1) + index;
            const time = new Date(Date.UTC(2026, 0, 1, 0, 0, -n)).toISOString();
            return { id: "result-" + n, prompt: "result-" + n, status: "succeeded", type: "canvas_video", createdAt: time, updatedAt: time, attempts: 1 };
        });
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { tasks, nextCursor: cursor ? undefined : "page2" } } };
    };
    await act(async () => {
        root.render(
            <MemoryRouter initialEntries={["/tasks"]}>
                <App>
                    <TasksPage />
                </App>
            </MemoryRouter>,
        );
    });
    const titles = () => Array.from(container.querySelectorAll<HTMLElement>(".task-center-row-title"), (row) => row.title);
    expect(titles()).toHaveLength(20);
    expect(titles()[0]).toBe("result-1");
    const more = () => Array.from(container.querySelectorAll("button")).find((b) => b.textContent.includes("加载更早的任务"));
    await act(async () => {
        more()!.click();
    });
    expect(titles()).toEqual(["result-101", "result-102", "result-103", "result-104", "result-105", "result-106"]);
    expect(more()).toBeUndefined();
    expect(pages).toEqual(["", "page2"]);
});
