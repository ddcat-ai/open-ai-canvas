import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasNodeData, CanvasConnection } from "../../src/types/canvas";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { useCanvasConnectionController } = await import("../../src/pages/canvas/use-canvas-connection-controller");
const { useCanvasNodeOperations } = await import("../../src/pages/canvas/use-canvas-node-operations");
const { CloudCanvasWorkspaceContext, useCloudCanvasRoute, SHOP_CLOUD_CANVAS_PATH } = await import("../../src/components/canvas/cloud-canvas-workspace");
const { MemoryRouter } = await import("react-router");
const { defaultFeatureAvailability, useUserStore } = await import("../../src/stores/use-user-store");
const { useCanvasCreateCommands } = await import("../../src/components/canvas/use-canvas-create-commands");
const { CanvasCreateMenu } = await import("../../src/components/canvas/canvas-create-menu");
const { CanvasConnectionCreateMenu } = await import("../../src/components/canvas/canvas-workspace-overlays");
const { useCanvasGenerationBatches } = await import("../../src/pages/canvas/use-canvas-generation-batches");
const { apiClient } = await import("../../src/services/api/request");
const { getAddNodeMenuCommands } = await import("../../src/lib/canvas/tool-registry");
const { CanvasConnectionDrafts } = await import("../../src/components/canvas/canvas-connection-drafts");
const { defaultConfig, useConfigStore } = await import("../../src/stores/use-config-store");
const { canvasThemes } = await import("../../src/lib/canvas-theme");
const { CanvasNodeType } = await import("../../src/types/canvas");
const { CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT } = await import("../../src/lib/canvas/canvas-live-viewport");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

const noop = () => {};
const nodes: CanvasNodeData[] = [
    { id: "source", title: "来源", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 },
    { id: "front", title: "前景", type: CanvasNodeType.Text, position: { x: 300, y: 0 }, width: 200, height: 200 },
    { id: "back", title: "后景", type: CanvasNodeType.Text, position: { x: 300, y: 0 }, width: 200, height: 200 },
];

async function mount(initialNodes = nodes, selected: string[] = [], workspacePath?: string) {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let controller!: ReturnType<typeof useCanvasConnectionController>;
    let createNode!: ReturnType<typeof useCanvasNodeOperations>["createNode"];
    let addDepthCapture!: ReturnType<typeof useCanvasNodeOperations>["addDepthCapture"];
    let operations!: ReturnType<typeof useCanvasNodeOperations>;
    let edges: CanvasConnection[] = [];
    let canvasNodes = initialNodes;
    const fittedSelections: string[][] = [];
    let hit: Element | null = null;
    const originalHit = document.elementFromPoint;
    document.elementFromPoint = () => hit;
    function Harness() {
        const [items, setNodes] = useState(initialNodes);
        canvasNodes = items;
        const [connections, setConnections] = useState<CanvasConnection[]>([]);
        const nodesRef = useRef(items);
        nodesRef.current = items;
        const connectionsRef = useRef(connections);
        connectionsRef.current = connections;
        const viewportRef = useRef({ x: 0, y: 0, k: 1 });
        const containerRef = useRef<HTMLDivElement>(null);
        const selectedNodeIdsRef = useRef(new Set(selected));
        edges = connections;
        operations = useCanvasNodeOperations({
            projectId: "test",
            defaultDrawingEngine: "excalidraw",
            nodesRef,
            connectionsRef,
            selectedNodeIdsRef,
            getCanvasCenter: () => ({ x: 200, y: 100 }),
            setNodes,
            setConnections,
            setSelectedNodeIds: noop,
            fitCanvasSelection: () => {
                fittedSelections.push([...selectedNodeIdsRef.current]);
            },
            setSelectedConnectionId: noop,
            setContextMenu: noop,
            setDialogNodeId: noop,
            onNodesDeleted: noop,
        });
        ({ createNode, addDepthCapture } = operations);
        controller = useCanvasConnectionController({
            projectId: "test",
            config: defaultConfig,
            defaultDrawingEngine: "excalidraw",
            nodesRef,
            connectionsRef,
            viewportRef,
            scriptScrollTopById: {},
            screenToCanvas: (x, y) => ({ x, y }),
            setNodes,
            setConnections,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            setContextMenu: noop,
            setDialogNodeId: noop,
            setDrawingNodeId: noop,
        });
        const commands = useCanvasCreateCommands({
            workspaceMode: "professional",
            isProjectLinked: false,
            handlers: {
                onAddText: noop,
                onAddImage: noop,
                onAddVideo: noop,
                onAddAudio: noop,
                onAddScript: noop,
                onAddFrame: noop,
                onAddFolder: noop,
                onAddDrawing: noop,
                onAddWorkflow: noop,
                onAddExtensionNode: createNode,
                onChooseStyle: noop,
                onOpenPrevis: noop,
                onUpload: noop,
                onOpenMyAssets: noop,
                onOpenProjectCharacters: noop,
            },
        });
        return (
            <div ref={containerRef}>
                <button onPointerDown={(event) => controller.handleConnectStart(event, "source", "source")}>start</button>
                <button onPointerDown={(event) => controller.startBatchConnection(event, ["source"])}>batch</button>
                {workspacePath && (
                    <>
                        <section data-add-menu>
                            <CanvasCreateMenu commands={commands} />
                        </section>
                        <CanvasConnectionCreateMenu
                            pending={{ position: { x: 20, y: 20 }, connection: { nodeId: "source", handleType: "source" } }}
                            viewport={viewportRef.current}
                            viewportSize={{ width: 1200, height: 800 }}
                            containerRef={containerRef}
                            canCreateDrawing
                            getDisabledReason={() => ""}
                            onClose={noop}
                            onCreate={(type) => void controller.createConnectedNode(type, { position: { x: 20, y: 20 }, connection: { nodeId: "source", handleType: "source" } })}
                        />
                    </>
                )}
                {items.map((node) => (
                    <div key={node.id} className="node-element" data-node-id={node.id}>
                        <span>{node.title}</span>
                    </div>
                ))}
                <CanvasConnectionDrafts
                    containerRef={containerRef}
                    viewport={viewportRef.current}
                    theme={canvasThemes.dark}
                    connectingParams={controller.connectingParams}
                    batchConnectionPreview={controller.batchConnectionPreview}
                    mouseWorld={controller.mouseWorld}
                    nodeById={new Map(items.map((node) => [node.id, node]))}
                    scriptScrollTopById={{}}
                />
            </div>
        );
    }
    function RoutedHarness() {
        const workspace = useCloudCanvasRoute();
        return (
            <CloudCanvasWorkspaceContext value={workspace}>
                <Harness />
            </CloudCanvasWorkspaceContext>
        );
    }
    await act(async () =>
        root.render(
            <App>
                {workspacePath ? (
                    <MemoryRouter initialEntries={[workspacePath]}>
                        <RoutedHarness />
                    </MemoryRouter>
                ) : (
                    <Harness />
                )}
            </App>,
        ),
    );
    const event = (type: string, x: number, y: number) => new dom.PointerEvent(type, { bubbles: true, pointerId: 1, clientX: x, clientY: y, button: 0 });
    return {
        host,
        controller: () => controller,
        createNode: (...args: Parameters<typeof createNode>) => createNode(...args),
        operations: () => operations,
        addDepthCapture: (video: CanvasNodeData) => addDepthCapture(video),
        nodes: () => canvasNodes,
        fittedSelections,
        edges: () => edges,
        hit: (id: string | null) => {
            hit = id ? host.querySelector(`[data-node-id="${id}"] span`) : null;
        },
        start: async (batch = false) => {
            await act(async () => host.querySelectorAll("button")[batch ? 1 : 0].dispatchEvent(event("pointerdown", 100, 50)));
        },
        pointer: async (type: string, x = 400, y = 100) => {
            await act(async () => {
                window.dispatchEvent(event(type, x, y));
                if (type === "pointermove") await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()));
            });
        },
        dispose: async () => {
            await act(async () => root.unmount());
            document.elementFromPoint = originalHit;
            host.remove();
        },
    };
}

test("电商节点仅在已授权的电商云画布可见、可新建；普通画布保留原菜单和已有节点", async () => {
    const previousSession = useUserStore.getState();
    const user = { id: "shop-canvas-user", username: "shop", displayName: "shop", role: "user" as const, status: "active" as const };
    const types = [CanvasNodeType.ProductDetail, CanvasNodeType.ProductReplica] as const;
    const captions = types.map((type) => getAddNodeMenuCommands().find((command) => command.id === type)!.label);
    const originalToolbarIds = ["text", "drawing", "script", "frame", "folder", "image", "project-character", "video", "media-conversion", "batch-table", "depth-capture", "previs", "audio"];
    const toolbarLabels = originalToolbarIds.map((id) => getAddNodeMenuCommands().find((command) => command.id === id)!.label);
    const originalConnections = ["文本生成", "分镜脚本", "批量创作表", "图片生成", "生成配置", "绘图", "视频生成", "音频参考", "转换", getAddNodeMenuCommands().find((command) => command.id === "depth-capture")!.label];
    const existing = { ...nodes[0], id: "legacy-commerce", type: types[0] };
    try {
        for (const [url, authenticated, enabled, allowed] of [
            ["/canvas/test?workspace=commerce", true, true, false],
            ["/teams/shop/canvas/test", true, true, false],
            ["/shop/canvas/local", true, true, false],
            [`${SHOP_CLOUD_CANVAS_PATH}/test`, true, false, false],
            [`${SHOP_CLOUD_CANVAS_PATH}/test`, false, true, false],
            [`${SHOP_CLOUD_CANVAS_PATH}/test`, true, true, true],
        ] as const) {
            useUserStore.setState({ hydrated: true, user: authenticated ? user : null, features: { ...defaultFeatureAvailability, ecommerceEnabled: enabled } });
            const h = await mount([nodes[0], existing], [], url);
            try {
                const toolbar = [...h.host.querySelectorAll<HTMLButtonElement>("[data-add-menu] [role=group]:first-of-type button")];
                const labels = toolbar.map((button) => button.querySelectorAll("span")[1].textContent);
                expect(labels).toEqual(allowed ? [...toolbarLabels.slice(0, 6), ...captions, ...toolbarLabels.slice(6)] : toolbarLabels);
                const options = [...h.host.querySelectorAll<HTMLButtonElement>("[data-create-option]")];
                expect(options.map((button) => button.dataset.createOption)).toEqual(allowed ? [...originalConnections.slice(0, 3), ...captions, ...originalConnections.slice(3)] : originalConnections);
                expect(options.every((button) => button.getAttribute("aria-description")?.trim())).toBe(true);
                if (allowed) {
                    await act(async () => toolbar.find((button) => button.title === captions[0])!.click());
                    await act(async () => options.find((button) => button.dataset.createOption === captions[1])!.click());
                    expect(
                        h
                            .nodes()
                            .slice(2)
                            .map((node) => node.type),
                    ).toEqual(types);
                    expect(h.edges()).toMatchObject([{ fromNodeId: nodes[0].id, toNodeId: h.nodes()[3].id }]);
                    expect(h.nodes()[3].metadata?.commerceWorkflow?.followTemplate).toBe(true);
                } else {
                    await act(async () => {
                        h.createNode(types[0]);
                        await h.controller().createConnectedNode(types[1], { position: { x: 0, y: 0 }, connection: { nodeId: nodes[0].id, handleType: "source" } });
                        h.operations().duplicateNode(existing.id);
                        h.operations().restoreCopiedNodesFromText(`open-ai-canvas-nodes-json:${JSON.stringify({ nodes: [existing], connections: [] })}`);
                        h.operations().pasteCopiedNodes();
                    });
                    expect(h.nodes()).toEqual([nodes[0], existing]);
                    expect(h.edges()).toEqual([]);
                }
            } finally {
                await h.dispose();
            }
        }
    } finally {
        useUserStore.setState(previousSession);
    }
});

test("旧电商批次只在授权编辑器继续；等候名额时离开或关闭开关不提交", async () => {
    const adapter = apiClient.defaults.adapter;
    const originalConfig = useConfigStore.getState();
    useConfigStore.setState({ isAiConfigReady: () => true });
    const source: CanvasNodeData = {
        ...nodes[0],
        type: CanvasNodeType.ProductDetail,
        metadata: {
            generationBatches: [
                {
                    id: "batch",
                    projectId: "test",
                    sourceNodeId: nodes[0].id,
                    mode: "batch_image",
                    status: "queued",
                    createdAt: "",
                    updatedAt: "",
                    items: [{ id: "row", rowId: "screen", nodeId: "image", status: "waiting", retryCount: 0 }],
                },
            ],
        },
    };
    const image = { ...nodes[0], type: CanvasNodeType.Image, id: "image", metadata: { prompt: "first screen" } };
    try {
        for (const mode of ["creative", "leave", "revoke", "authorized"]) {
            const host = document.createElement("div");
            document.body.append(host);
            const root = createRoot(host);
            const quota = Promise.withResolvers<void>();
            let unmounted = false;
            let requests = 0;
            let submissions = 0;
            apiClient.defaults.adapter = async (config) => {
                expect(config.url).toBe("/tasks");
                requests++;
                await quota.promise;
                return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: [], msg: "ok" } };
            };
            const nodesRef = { current: [source, image] };
            function Queue() {
                useCanvasGenerationBatches({
                    projectId: "test",
                    projectLoaded: true,
                    nodes: nodesRef.current,
                    nodesRef,
                    connectionsRef: { current: [] },
                    assets: [],
                    setNodes: noop,
                    handleGenerateNode: async () => {
                        submissions++;
                    },
                });
                return null;
            }
            const renderQueue = (enabled: boolean) =>
                root.render(
                    <App>
                        <CloudCanvasWorkspaceContext value={{ isCommerce: true, commerceNodesEnabled: enabled, libraryPath: SHOP_CLOUD_CANVAS_PATH }}>
                            <Queue />
                        </CloudCanvasWorkspaceContext>
                    </App>,
                );
            try {
                await act(async () => renderQueue(mode !== "creative"));
                expect(requests).toBe(mode === "creative" ? 0 : 1);
                if (mode === "leave") {
                    await act(async () => root.unmount());
                    unmounted = true;
                }
                if (mode === "revoke") await act(async () => renderQueue(false));
                await act(async () => quota.resolve());
                expect(submissions).toBe(mode === "authorized" ? 1 : 0);
            } finally {
                quota.resolve();
                if (!unmounted) await act(async () => root.unmount());
                host.remove();
            }
        }
    } finally {
        apiClient.defaults.adapter = adapter;
        useConfigStore.setState(originalConfig);
    }
});

for (const batch of [false, true]) {
    test(`${batch ? "批量" : "普通"}连接只在释放时提交到可见前景节点`, async () => {
        const h = await mount();
        try {
            await h.start(batch);
            h.hit("front");
            await h.pointer("pointermove");
            expect(h.edges()).toHaveLength(0);
            expect(batch ? h.controller().batchConnectionPreview?.targetNodeId : h.controller().connectionTargetNodeId).toBe("front");
            const draft = h.host.querySelector("[data-canvas-connection-drafts]")!;
            const base = draft.querySelector("path")!;
            const beam = draft.querySelector("[data-connection-beam]")!;
            expect(base.parentElement === beam.parentElement).toBe(true);
            expect(base.nextElementSibling === beam).toBe(true);
            expect(base.getAttribute("d")).toEndWith("400 100");
            draft.parentElement!.dispatchEvent(new dom.CustomEvent(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, { detail: { x: 80, y: 40, k: 0.5 } }));
            expect((draft.firstElementChild as HTMLElement).style.transform).toBe("translate3d(80px, 40px, 0) scale(0.5)");
            await h.pointer("pointerup");
            expect(h.edges()).toHaveLength(1);
            expect(h.edges()[0].toNodeId).toBe("front");
            expect(h.host.querySelector("[data-canvas-connection-drafts]") === null).toBe(true);
        } finally {
            await h.dispose();
        }
    });
}

test("无效可见主体不穿透也不打开新增菜单", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("source");
        await h.pointer("pointermove");
        await h.pointer("pointerup");
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().pendingConnectionCreate).toBeNull();
        expect(h.controller().connectingParams).toBeNull();
    } finally {
        await h.dispose();
    }
});

test("取消不提交连线，空白处释放仍可新增", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("front");
        await h.pointer("pointermove");
        await h.pointer("pointercancel");
        expect(h.edges()).toHaveLength(0);
        expect(h.host.querySelector("[data-canvas-connection-drafts]") === null).toBe(true);
        await h.start();
        h.hit(null);
        await h.pointer("pointerup", 900, 900);
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().pendingConnectionCreate).not.toBeNull();
    } finally {
        await h.dispose();
    }
});

test("从视频输出创建深度动作捕捉，再从深度输出创建视频时预填引用", async () => {
    const h = await mount([...nodes, { ...nodes[0], id: "video", type: CanvasNodeType.Video }]);
    try {
        const pending = { position: { x: 600, y: 100 }, connection: { nodeId: "video", handleType: "source" as const } };
        expect(h.controller().getConnectionCreateDisabledReason("depth-capture", pending)).toBe("");
        expect(h.controller().getConnectionCreateDisabledReason("depth-capture", { ...pending, connection: { ...pending.connection, nodeId: "source" } })).not.toBe("");
        expect(h.controller().getConnectionCreateDisabledReason("depth-capture", { ...pending, connection: { ...pending.connection, handleType: "target" } })).not.toBe("");
        expect(h.controller().getConnectionCreateDisabledReason("depth-capture", { ...pending, batchSourceNodeIds: ["video", "source"] })).not.toBe("");

        await act(async () => h.controller().createConnectedNode("depth-capture", pending));
        const capture = h.nodes().at(-1)!;
        expect(capture.type).toBe(CanvasNodeType.MediaConversion);
        expect(capture.metadata?.mediaConversion).toEqual({ schemaVersion: 1, operation: "depth", videoDepthOnly: true, status: "idle" });
        expect(h.edges()[0]).toMatchObject({ fromNodeId: "video", toNodeId: capture.id });

        await act(async () => h.controller().createConnectedNode(CanvasNodeType.Video, { ...pending, connection: { ...pending.connection, nodeId: capture.id } }));
        const target = h.nodes().at(-1)!;
        expect(target.type).toBe(CanvasNodeType.Video);
        expect(target.metadata?.prompt).toContain(`@[node:${capture.id}]`);
        expect(h.edges()[1]).toMatchObject({ fromNodeId: capture.id, toNodeId: target.id });
    } finally {
        await h.dispose();
    }
});

test("添加菜单从选中的单个视频创建深度节点，保留右键指定的落点", async () => {
    const command = getAddNodeMenuCommands().find((item) => item.id === "depth-capture")!;
    expect(command.section).toBe("node");
    const h = await mount([{ ...nodes[0], id: "video", type: CanvasNodeType.Video }], ["video"]);
    try {
        const position = { x: 900, y: 600 };
        await act(async () => h.createNode(command.id, position));
        const capture = h.nodes().at(-1)!;
        expect(capture.title).toBe(command.label);
        expect(capture.position).toEqual({ x: position.x - capture.width / 2, y: position.y - capture.height / 2 });
        expect(h.edges()).toHaveLength(1);
        expect(h.edges()[0]).toMatchObject({ fromNodeId: "video", toNodeId: capture.id });

        await act(async () => h.createNode(command.id));
        expect(h.nodes().at(-1)?.metadata?.mediaConversion?.videoDepthOnly).toBe(true);
        expect(h.edges()).toHaveLength(1);
        expect(h.fittedSelections).toEqual([]);
    } finally {
        await h.dispose();
    }
});

test("工具栏从选中视频旁创建深度节点后聚焦该节点", async () => {
    const video = { ...nodes[0], id: "wide-video", type: CanvasNodeType.Video, width: 2400 };
    const h = await mount([video], [video.id]);
    try {
        await act(async () => h.createNode("depth-capture"));
        const capture = h.nodes().at(-1)!;
        expect(capture.position.x).toBeGreaterThan(video.position.x + video.width);
        expect(h.fittedSelections).toEqual([[capture.id]]);
    } finally {
        await h.dispose();
    }
});

test("视频快捷工具从实际点击的视频创建深度节点，即使当前选中另一个视频", async () => {
    const selected = { ...nodes[0], id: "selected-video", type: CanvasNodeType.Video, metadata: { content: "selected.mp4" } };
    const clicked = { ...selected, id: "clicked-video", position: { x: 1200, y: 500 }, metadata: { storageKey: "resource:clicked" } };
    const h = await mount([selected, clicked], [selected.id]);
    try {
        await act(async () => h.addDepthCapture(clicked));
        expect(h.nodes()).toHaveLength(3);
        const capture = h.nodes()[2];
        expect(capture.metadata?.mediaConversion).toMatchObject({ operation: "depth", videoDepthOnly: true, status: "idle" });
        expect(h.edges()).toHaveLength(1);
        expect(h.edges()[0]).toMatchObject({ fromNodeId: clicked.id, toNodeId: capture.id });
        expect(capture.position.x).toBeGreaterThan(clicked.position.x + clicked.width);
        expect(h.fittedSelections).toEqual([[capture.id]]);
    } finally {
        await h.dispose();
    }
});
