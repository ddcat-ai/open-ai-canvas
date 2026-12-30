import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { createCanvasTransferHistory } from "@/lib/canvas/canvas-transfer-history";
import { canvasAppearanceForTheme } from "@/lib/canvas/canvas-appearance";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import type { CanvasNodeData } from "@/types/canvas";
import type { CanvasHistorySnapshot } from "@/pages/canvas/use-canvas-history";

const dom = new Window({ url: "http://localhost/" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const React = await import("react");
const { act } = React;
const { createRoot } = await import("react-dom/client");
const { useCanvasHistory } = await import("@/pages/canvas/use-canvas-history");
afterAll(() => dom.happyDOM.abort());

test.each(["reset", "discard-future", "evict-past"])("%s 清理已经无法撤销或重做的附属文档", async (mode) => {
    let nodes: CanvasNodeData[] = [];
    let project = { previsScenes: [] } as unknown as CanvasProject;
    const scene = { id: "imported" } as CanvasProject["previsScenes"][number];
    const frame = { id: "frame", metadata: { transferGroup: { nodeIds: [], sceneIds: [scene.id], clipIds: [], trackIds: [] } } } as unknown as CanvasNodeData;
    const apply = createCanvasTransferHistory(
        () => project,
        (patch) => {
            project = { ...project, ...patch };
        },
    );
    const retain = (ids: ReadonlySet<string>) => apply.retain(ids);
    const base = { connections: [], chatSessions: [], activeChatId: null, canvasAppearance: canvasAppearanceForTheme("light"), backgroundMode: "dots", showImageInfo: false } satisfies Omit<CanvasHistorySnapshot, "nodes">;
    let history!: ReturnType<typeof useCanvasHistory>;
    const noop = () => {};
    function Harness() {
        history = useCanvasHistory({
            ...base,
            nodes,
            projectLoaded: true,
            onApplyNodeHistory: apply,
            onRetainNodeHistory: retain,
            publishNodes: (next) => {
                nodes = next.map((node) => ({ ...node, updatedAt: Date.now() }));
                return nodes;
            },
            setConnections: noop,
            setChatSessions: noop,
            setActiveChatId: noop,
            applyCanvasAppearance: noop,
            setBackgroundMode: noop,
            setShowImageInfo: noop,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            setContextMenu: noop,
        });
        return null;
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const render = async () => {
        await act(async () => {
            root.render(<Harness />);
        });
    };
    const change = async (next: CanvasNodeData[]) => {
        nodes = next;
        await render();
        await act(async () => history.commitHistoryNow());
    };
    const travel = async (direction: "undoCanvas" | "redoCanvas") => {
        await act(async () => {
            history[direction]();
            await new Promise((resolve) => setTimeout(resolve, 5));
        });
        await render();
    };
    try {
        await render();
        await act(async () => history.resetHistory({ ...base, nodes }));
        project = { ...project, previsScenes: [scene] };
        await change([frame]);
        await travel("undoCanvas");
        expect(project.previsScenes).toEqual([]);
        await travel("redoCanvas");
        expect(history.getHistoryCleanupContext().lastHistory?.nodes).toBe(nodes);
        expect(project.previsScenes).toEqual([scene]);
        if (mode === "evict-past") {
            await change([]);
            await travel("undoCanvas");
            expect(history.getHistoryCleanupContext().lastHistory?.nodes).toBe(nodes);
            await act(async () => history.commitHistoryNow());
            expect(history.historyState.canRedo).toBe(true);
            await travel("redoCanvas");
            expect(nodes).toEqual([]);
            for (let i = 0; i < 51; i++) await change([{ id: "marker", title: String(i) } as CanvasNodeData]);
        } else {
            await travel("undoCanvas");
            if (mode === "reset") await act(async () => history.resetHistory({ ...base, nodes }));
            else await change([{ id: "marker" } as CanvasNodeData]);
        }
        // 已淘汰的帧即使再次出现，也不能从旧撤销缓存带回附属工程文档。
        apply([], [frame]);
        expect(project.previsScenes).toEqual([]);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
