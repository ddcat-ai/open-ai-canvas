import localforage from "localforage";

import { getActiveUserScope, scopedStorageKey, setActiveUserScope } from "../../src/lib/user-scope";

type InstanceHook = (storeName: string, key: string, value: unknown) => Promise<void> | void;

type Scenario =
    | "image-cleanup"
    | "scope-cleanup-switch"
    | "scope-cleanup-late-canvas-reference"
    | "video-commit-race"
    | "audio-commit-race"
    | "canvas-batch-commit-race"
    | "canvas-multi-output"
    | "canvas-copy-generation"
    | "canvas-mask-batch"
    | "canvas-asset-preparation"
    | "canvas-reentry-observation"
    | "canvas-reentry-deleted"
    | "canvas-reentry-newer"
    | "canvas-video-reentry";

function installStorageHarness() {
    const originalCreateInstance = localforage.createInstance.bind(localforage);
    const originalGetItem = localforage.getItem.bind(localforage);
    const originalSetItem = localforage.setItem.bind(localforage);
    const originalRemoveItem = localforage.removeItem.bind(localforage);
    const originalWindow = (globalThis as { window?: unknown }).window;
    const originalNavigator = (globalThis as { navigator?: unknown }).navigator;
    const originalDocument = (globalThis as { document?: unknown }).document;
    const realSetTimeout = globalThis.setTimeout.bind(globalThis);

    const defaultValues = new Map<string, unknown>();
    const instanceValues = new Map<string, Map<string, unknown>>();
    const localStorageValues = new Map<string, string>();
    const scheduled: Promise<void>[] = [];
    const hooks: { onSet?: InstanceHook } = {};
    const lockTails = new Map<string, Promise<void>>();

    const storeValues = (storeName: string) => {
        let values = instanceValues.get(storeName);
        if (!values) {
            values = new Map<string, unknown>();
            instanceValues.set(storeName, values);
        }
        return values;
    };

    localforage.getItem = (async (key: string) => defaultValues.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        defaultValues.set(key, value);
        await hooks.onSet?.("app_state", key, value);
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = (async (key: string) => {
        defaultValues.delete(key);
    }) as typeof localforage.removeItem;
    localforage.createInstance = ((options: { storeName?: string }) => {
        const storeName = options.storeName || "default";
        const values = storeValues(storeName);
        return {
            getItem: async (key: string) => values.get(key) ?? null,
            setItem: async (key: string, value: unknown) => {
                values.set(key, value);
                await hooks.onSet?.(storeName, key, value);
                return value;
            },
            removeItem: async (key: string) => {
                values.delete(key);
            },
            iterate: async (iterator: (value: unknown, key: string, iterationNumber: number) => unknown) => {
                let index = 1;
                for (const [key, value] of values) {
                    const result = iterator(value, key, index);
                    index += 1;
                    if (result !== undefined) return result;
                }
                return undefined;
            },
            clear: async () => values.clear(),
            keys: async () => [...values.keys()],
            length: async () => values.size,
        } as never;
    }) as typeof localforage.createInstance;

    Object.defineProperty(globalThis, "window", {
        configurable: true,
        writable: true,
        value: {
            localStorage: {
                getItem: (key: string) => localStorageValues.get(key) ?? null,
                setItem: (key: string, value: string) => localStorageValues.set(key, value),
                removeItem: (key: string) => localStorageValues.delete(key),
            },
            setTimeout: (handler: () => unknown, delay = 0) => {
                const scheduledRun = new Promise<void>((resolve, reject) => {
                    realSetTimeout(() => {
                        Promise.resolve(handler()).then(() => resolve(), reject);
                    }, delay);
                });
                scheduled.push(scheduledRun);
                return scheduled.length;
            },
            clearTimeout: () => undefined,
            addEventListener: () => undefined,
            removeEventListener: () => undefined,
        },
    });
    Object.defineProperty(globalThis, "navigator", {
        configurable: true,
        writable: true,
        value: {
            locks: {
                request: async <T>(name: string, callback: () => Promise<T>) => {
                    const previous = lockTails.get(name) ?? Promise.resolve();
                    let release!: () => void;
                    const tail = new Promise<void>((resolve) => {
                        release = resolve;
                    });
                    const queued = previous.catch(() => undefined).then(() => tail);
                    lockTails.set(name, queued);
                    await previous.catch(() => undefined);
                    try {
                        return await callback();
                    } finally {
                        release();
                        if (lockTails.get(name) === queued) lockTails.delete(name);
                    }
                },
            },
        },
    });
    delete (globalThis as { document?: unknown }).document;

    return {
        hooks,
        scheduled,
        realSetTimeout,
        restore() {
            localforage.createInstance = originalCreateInstance as typeof localforage.createInstance;
            localforage.getItem = originalGetItem;
            localforage.setItem = originalSetItem;
            localforage.removeItem = originalRemoveItem;
            if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
            else Object.defineProperty(globalThis, "window", { configurable: true, writable: true, value: originalWindow });
            if (originalNavigator === undefined) delete (globalThis as { navigator?: unknown }).navigator;
            else Object.defineProperty(globalThis, "navigator", { configurable: true, writable: true, value: originalNavigator });
            if (originalDocument === undefined) delete (globalThis as { document?: unknown }).document;
            else Object.defineProperty(globalThis, "document", { configurable: true, writable: true, value: originalDocument });
        },
    };
}

async function runImageCleanup() {
    const previousScope = getActiveUserScope();
    const harness = installStorageHarness();
    const scope = "generation-image-cleanup";
    const usedKey = `generation-image:${scope}:used`;
    const unusedKey = `generation-image:${scope}:unused`;
    const imageStorage = await import("../../src/services/image-storage.ts?generation-image-cleanup-contract-worker");

    try {
        setActiveUserScope(scope);
        await imageStorage.setImageBlob(usedKey, new Blob(["used"], { type: "image/png" }));
        await imageStorage.setImageBlob(unusedKey, new Blob(["unused"], { type: "image/png" }));
        await imageStorage.cleanupUnusedImages({ assets: [{ data: { storageKey: usedKey } }] });
        return {
            usedPresent: (await imageStorage.getImageBlob(usedKey)) instanceof Blob,
            unusedPresent: (await imageStorage.getImageBlob(unusedKey)) instanceof Blob,
        };
    } finally {
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

async function runScopeCleanupAfterSwitch() {
    const previousScope = getActiveUserScope();
    const harness = installStorageHarness();
    const scopeA = "cleanup-account-a";
    const scopeB = "cleanup-account-b";
    const referencedKey = `image:${scopeA}:canvas-only`;
    const unusedKey = `image:${scopeA}:unused`;
    const otherScopeKey = `image:${scopeB}:unrelated`;

    try {
        setActiveUserScope(scopeA);
        const imageStorage = await import("../../src/services/image-storage.ts?scope-cleanup-switch-worker");
        const { useAssetStore } = await import("../../src/stores/use-asset-store");
        const { useCanvasStore } = await import("../../src/stores/canvas/use-canvas-store");
        await imageStorage.setImageBlob(referencedKey, new Blob(["account-a-referenced"], { type: "image/png" }));
        await imageStorage.setImageBlob(unusedKey, new Blob(["account-a-unused"], { type: "image/png" }));
        await imageStorage.setImageBlob(otherScopeKey, new Blob(["account-b-unrelated"], { type: "image/png" }));
        useAssetStore.setState({ assets: [] });
        useCanvasStore.setState({
            projects: [
                {
                    id: "canvas-account-a",
                    title: "account A",
                    createdAt: "2026-08-14T00:00:00.000Z",
                    updatedAt: "2026-08-14T00:00:00.000Z",
                    nodes: [
                        {
                            id: "node-account-a-image",
                            type: "image",
                            title: "account A image",
                            position: { x: 0, y: 0 },
                            width: 1,
                            height: 1,
                            metadata: { storageKey: referencedKey },
                        },
                    ],
                    connections: [],
                    chatSessions: [],
                    activeChatId: null,
                    backgroundMode: "dots",
                    showImageInfo: false,
                    viewport: { x: 0, y: 0, k: 1 },
                    directorScenes: [],
                },
            ],
        } as never);

        useAssetStore.getState().cleanupImages({ assets: [] });
        const cleanupRun = harness.scheduled.at(-1);
        if (!cleanupRun) throw new Error("cleanup was not scheduled");

        setActiveUserScope(scopeB);
        useAssetStore.setState({ assets: [] });
        useCanvasStore.setState({
            projects: [
                {
                    id: "canvas-account-b",
                    title: "account B",
                    createdAt: "2026-08-14T00:00:00.000Z",
                    updatedAt: "2026-08-14T00:00:00.000Z",
                    nodes: [],
                    connections: [],
                    chatSessions: [],
                    activeChatId: null,
                    backgroundMode: "dots",
                    showImageInfo: false,
                    viewport: { x: 0, y: 0, k: 1 },
                    directorScenes: [],
                },
            ],
        } as never);
        await cleanupRun;

        return {
            referencedPresent: (await imageStorage.getImageBlob(referencedKey)) instanceof Blob,
            unusedPresent: (await imageStorage.getImageBlob(unusedKey)) instanceof Blob,
            otherScopePresent: (await imageStorage.getImageBlob(otherScopeKey)) instanceof Blob,
        };
    } finally {
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

async function runScopeCleanupAfterLateCanvasReference() {
    const previousScope = getActiveUserScope();
    const harness = installStorageHarness();
    const scope = "cleanup-late-canvas-reference";
    const referencedKey = `image:${scope}:late-canvas-only`;
    const unusedKey = `image:${scope}:unused`;

    try {
        setActiveUserScope(scope);
        const imageStorage = await import("../../src/services/image-storage.ts?scope-cleanup-late-canvas-reference-worker");
        const { useAssetStore } = await import("../../src/stores/use-asset-store");
        const { useCanvasStore } = await import("../../src/stores/canvas/use-canvas-store");
        await imageStorage.setImageBlob(referencedKey, new Blob(["late-canvas-reference"], { type: "image/png" }));
        await imageStorage.setImageBlob(unusedKey, new Blob(["still-unused"], { type: "image/png" }));
        useAssetStore.setState({ assets: [] });
        useCanvasStore.setState({ projects: [] });

        useAssetStore.getState().cleanupImages({ assets: [] });
        const cleanupRun = harness.scheduled.at(-1);
        if (!cleanupRun) throw new Error("cleanup was not scheduled");

        useCanvasStore.setState({
            projects: [
                {
                    id: "canvas-late-reference",
                    title: "late reference",
                    createdAt: "2026-08-14T00:00:00.000Z",
                    updatedAt: "2026-08-14T00:00:00.000Z",
                    nodes: [
                        {
                            id: "node-late-reference",
                            type: "image",
                            title: "late referenced image",
                            position: { x: 0, y: 0 },
                            width: 1,
                            height: 1,
                            metadata: { storageKey: referencedKey },
                        },
                    ],
                    connections: [],
                    chatSessions: [],
                    activeChatId: null,
                    backgroundMode: "dots",
                    showImageInfo: false,
                    viewport: { x: 0, y: 0, k: 1 },
                    directorScenes: [],
                },
            ],
        } as never);

        await cleanupRun;

        return {
            referencedPresent: (await imageStorage.getImageBlob(referencedKey)) instanceof Blob,
            unusedPresent: (await imageStorage.getImageBlob(unusedKey)) instanceof Blob,
        };
    } finally {
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

async function runMediaCommitRace(mediaType: "video" | "audio") {
    const previousScope = getActiveUserScope();
    const harness = installStorageHarness();
    const scope = `generation-media-commit-race-${mediaType}`;
    let releaseMediaWrite!: () => void;
    const mediaWriteGate = new Promise<void>((resolve) => {
        releaseMediaWrite = resolve;
    });
    let mediaWriteStartedResolve!: () => void;
    const mediaWriteStarted = new Promise<void>((resolve) => {
        mediaWriteStartedResolve = resolve;
    });
    let blocked = false;
    harness.hooks.onSet = async (storeName, key) => {
        if (!blocked && storeName === "media_files" && key.startsWith(`generation-${mediaType}:${scope}:`)) {
            blocked = true;
            mediaWriteStartedResolve();
            await mediaWriteGate;
        }
    };

    try {
        setActiveUserScope(scope);
        const { materializeGenerationTaskAssets } = await import("../../src/services/project-asset-sync.ts?generation-media-commit-race-worker");
        const { useAssetStore } = await import("../../src/stores/use-asset-store");
        await import("../../src/stores/canvas/use-canvas-store");
        const fileStorage = await import("../../src/services/file-storage");
        const task = {
            id: `remote-generation-media-race-${mediaType}`,
            provider: "remote-test-provider",
            type: mediaType,
            status: "succeeded",
            prompt: "redacted",
            attempts: 1,
            resultState: "PENDING_MATERIALIZATION",
            resultJson: JSON.stringify(
                mediaType === "video"
                    ? {
                          mode: "video",
                          video: {
                              dataUrl: "data:video/mp4;base64,AAAA",
                              width: 16,
                              height: 9,
                              mimeType: "video/mp4",
                          },
                      }
                    : {
                          mode: "audio",
                          audio: {
                              dataUrl: "data:audio/mpeg;base64,AAAA",
                              mimeType: "audio/mpeg",
                          },
                      },
            ),
            createdAt: "2026-08-14T00:00:00.000Z",
            updatedAt: "2026-08-14T00:00:00.000Z",
        } as const;

        const materializing = materializeGenerationTaskAssets(task as never);
        await mediaWriteStarted;
        useAssetStore.getState().cleanupImages({ assets: [] });
        const cleanupRun = harness.scheduled.at(-1);
        if (!cleanupRun) throw new Error("cleanup was not scheduled");
        await Promise.race([
            cleanupRun,
            new Promise<void>((resolve) => {
                harness.realSetTimeout(resolve, 20);
            }),
        ]);

        releaseMediaWrite();
        const materialized = await materializing;
        await cleanupRun;

        const assetId = materialized.outputs?.[0]?.materializedAssetId;
        const asset = useAssetStore.getState().assets.find((candidate) => candidate.id === assetId);
        const storageKey = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.storageKey : undefined;
        const blobPresent = storageKey ? (await fileStorage.getMediaBlob(storageKey)) instanceof Blob : false;
        const generationAssetCount = useAssetStore.getState().assets.filter((candidate) => candidate.metadata?.generationEffectKey === `materialize:${task.id}:0`).length;
        return { kind: asset?.kind, storageKey, blobPresent, generationAssetCount };
    } finally {
        releaseMediaWrite();
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

async function runCanvasBatchCommitRace(multiOutput = false, mask = false, reentry = false, video = false, scenario?: Scenario) {
    const harness = installStorageHarness();
    const previousScope = getActiveUserScope();
    const { apiClient } = await import("../../src/services/api/request");
    const originalAdapter = apiClient.defaults.adapter;
    const manualRecovery = reentry && !video;
    let serverProject: import("../../src/stores/canvas/use-canvas-store").CanvasProject | undefined;
    apiClient.defaults.adapter = async (config) => {
        if (serverProject && config.method === "get") {
            if (config.url === `/canvas-projects/${serverProject.id}`) return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { project: serverProject } } };
            if (config.url === "/tasks/previous-task") return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { id: "previous-task", createdAt: scenario === "canvas-reentry-newer" ? "2026-09-22T00:00:00Z" : "2026-09-20T00:00:00Z", status: "succeeded" } } };
        }
        if (config.method !== "post" || config.url !== "/resources/access") throw new Error(`Unexpected request: ${config.method} ${config.url}`);
        const requests = JSON.parse(config.data) as { resourceId: string; variant: string }[];
        const items = requests.map(({ resourceId, variant }) => {
            if (!["image-0", "image-1", "image-2", "image-3"].includes(resourceId)) throw new Error(`Unexpected resource: ${resourceId}`);
            return {
                resourceId,
                access: {
                    resourceId,
                    requestedVariant: variant,
                    actualVariant: variant,
                    url: `/api/resources/${resourceId}/content`,
                    delivery: "platform-local",
                    issuedAt: new Date().toISOString(),
                    refreshAt: new Date(Date.now() + 60000).toISOString(),
                    revision: "test",
                },
            };
        });
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items }, msg: "ok" } };
    };
    let unregister: (() => void) | undefined;
    try {
        setActiveUserScope("canvas-batch-commit-race");
        if (video) {
            const { primeResourceBlobCache } = await import("../../src/services/resource-blob-cache");
            for (const index of [0, 1]) await primeResourceBlobCache(`resource:image-${index}`, new Blob(["test-video"], { type: "video/mp4" }), { createObjectURL: false });
        }
        const { useCanvasStore, flushCanvasStorePersistence, CANVAS_STORE_KEY } = await import("../../src/stores/canvas/use-canvas-store");
        const { useAssetStore } = await import("../../src/stores/use-asset-store");
        const { applyCanvasGenerationTaskNodeEffect, registerCanvasGenerationLiveProject } = await import("../../src/services/canvas-generation-consumer");
        const { createCanvasStateWriter } = await import("../../src/lib/canvas/canvas-editor-state");
        const { localForageStorageForScope } = await import("../../src/lib/localforage-storage");
        const { parseCanvasStorageDocument } = await import("../../src/lib/canvas/canvas-storage-revision");
        const { CanvasNodeType } = await import("../../src/types/canvas");
        const projectId = useCanvasStore.getState().createProject("batch race");
        const nodes = Array.from({ length: 5 }, (_, index) => ({
            id: `node-${index}`,
            type: video ? CanvasNodeType.Video : CanvasNodeType.Image,
            title: `image-${index}`,
            position: { x: index * 400, y: 0 },
            width: 320,
            height: 240,
            metadata: {
                taskId: `task-${index}`,
                status: index < 2 ? ("loading" as const) : ("error" as const),
                content: undefined,
                storageKey: undefined,
                assetId: undefined,
                taskProgress: undefined,
                taskCompletedAt: undefined,
                ...(mask ? { batchRootId: "mask-root" } : {}),
            },
        })).filter((node) => !multiOutput || node.id !== "node-1");
        const ref: { current: import("../../src/types/canvas").CanvasNodeData[] } = { current: nodes };
        if (mask)
            ref.current = [
                ...nodes,
                { id: "mask-root", type: CanvasNodeType.Image, title: "局部重绘", position: { x: -400, y: 0 }, width: 320, height: 240, metadata: { isBatchRoot: true, batchChildIds: nodes.map((node) => node.id), status: "loading" } },
            ];
        const setNodes = createCanvasStateWriter(ref, () => {});
        useCanvasStore.getState().updateProject(projectId, { nodes: ref.current });
        await flushCanvasStorePersistence();
        if (reentry) {
            serverProject = { ...useCanvasStore.getState().openProject(projectId)!, revision: 5, nodes: scenario === "canvas-reentry-deleted" ? [] : ref.current };
            useCanvasStore.getState().updateProject(projectId, { revision: 4, nodes: ref.current.map((node) => node.id === "node-0" ? { ...node, metadata: { ...node.metadata, taskId: manualRecovery ? "previous-task" : node.metadata?.taskId, status: "error", errorDetails: "previous apply failed", resourceReloadAvailable: true } } : node) });
            await flushCanvasStorePersistence();
            setNodes((current) => current.map((node) => node.id === "node-0" ? { ...node, metadata: { ...node.metadata, status: "loading", taskStage: "正在重新加载资源" } } : node));
        }
        // 模拟任务状态已到编辑器、自动保存尚未跟上的真实生成完成窗口。
        setNodes((current) => current.map((node) => ({ ...node, metadata: { ...node.metadata, taskStage: "正在应用结果" } })));
        useAssetStore.setState({
            assets: (multiOutput ? [0, 1, 2, 3] : [0, 1]).map((index) => ({
                id: `asset-${index}`,
                kind: video ? "video" as const : "image" as const,
                title: "generated",
                coverUrl: "/image.png",
                tags: [],
                createdAt: "2026-09-21T00:00:00Z",
                updatedAt: "2026-09-21T00:00:00Z",
                data: { url: "/video.mp4", dataUrl: "/image.png", storageKey: `resource:image-${index}`, width: multiOutput ? 640 + index : 640, height: mask ? 360 : 480, bytes: 100, mimeType: video ? "video/mp4" : "image/png", duration: 5 },
            })),
        });
        unregister = registerCanvasGenerationLiveProject({ scope: getActiveUserScope(), projectId, adapter: { read: () => ({ nodes: ref.current, connections: [], chatSessions: [], activeChatId: null }), write: (state) => setNodes(state.nodes) } });
        let edited = false;
        harness.hooks.onSet = (storeName, _key, value) => {
            if (edited || storeName !== "app_state" || typeof value !== "string" || !value.includes("attach:task-")) return;
            edited = true;
            setNodes((current) => [...current.map((node) => (node.id === "node-0" ? { ...node, title: "用户改名", position: { x: 700, y: 500 } } : node)), { ...nodes[0], id: "new-during-save", metadata: {} }]);
        };
        await Promise.all(
            (multiOutput || manualRecovery ? [0] : [0, 1]).map((index) =>
                applyCanvasGenerationTaskNodeEffect({
                    projectId,
                    nodeId: `node-${index}`,
                    manualRecovery: manualRecovery && index === 0,
                    nodesRef: ref,
                    setNodes,
                    task: {
                        id: `task-${index}`,
                        projectId,
                        type: video ? "canvas_video" : "canvas_image",
                        status: "succeeded",
                        prompt: "test",
                        attempts: 1,
                        createdAt: "2026-09-21T00:00:00Z",
                        updatedAt: "2026-09-21T00:00:01Z",
                        ...(mask ? { inputJson: JSON.stringify({ metadata: { edit: "mask" } }) } : {}),
                        resultJson: multiOutput ? JSON.stringify({ images: [0, 1, 2, 3].map((i) => ({ dataUrl: "/image.png", storageKey: `resource:image-${i}` })) }) : "{}",
                        ...(multiOutput ? { outputs: [0, 1, 2, 3].map((i) => ({ outputIndex: i, mediaType: "image" as const, materializedAssetId: `asset-${i}` })) } : {}),
                    },
                    output: { outputIndex: 0, mediaType: video ? "video" : "image", materializedAssetId: `asset-${index}` },
                    effectKey: `attach:task-${index}:0`,
                }),
            ),
        );
        useCanvasStore.getState().updateProject(projectId, { nodes: ref.current });
        await flushCanvasStorePersistence();
        const stored = parseCanvasStorageDocument(await localForageStorageForScope(getActiveUserScope()).getItem(CANVAS_STORE_KEY), []);
        const restored = stored.state.projects.find((project) => project.id === projectId)?.nodes;
        const live = ref.current;
        if (multiOutput) {
            setNodes(restored!);
            await applyCanvasGenerationTaskNodeEffect({
                projectId,
                nodeId: "node-0",
                nodesRef: ref,
                setNodes,
                task: {
                    id: "task-0",
                    projectId,
                    type: "canvas_image",
                    status: "succeeded",
                    prompt: "test",
                    attempts: 1,
                    createdAt: "",
                    updatedAt: "",
                    resultJson: JSON.stringify({ images: [0, 1, 2, 3].map((i) => ({ dataUrl: "/image.png", storageKey: `resource:image-${i}` })) }),
                },
                output: { outputIndex: 0, mediaType: "image", materializedAssetId: "asset-0" },
                effectKey: "attach:task-0:0",
            });
        }
        return { edited, live, restored, replayed: ref.current };
    } finally {
        unregister?.();
        apiClient.defaults.adapter = originalAdapter;
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

/** 使用真实画布存储和生成持久化入口验证复制流程，不调用供应商或生成付费媒体。 */
async function runCanvasCopyGeneration() {
    const harness = installStorageHarness();
    const previousScope = getActiveUserScope();
    try {
        setActiveUserScope("canvas-copy-generation");
        const { useCanvasStore, flushCanvasStorePersistence, CANVAS_STORE_KEY } = await import("../../src/stores/canvas/use-canvas-store");
        const { persistCanvasGenerationEffect } = await import("../../src/services/canvas-generation-consumer");
        const { isolateCopiedNodeMetadata } = await import("../../src/lib/canvas/canvas-node-copy");
        const { localForageStorageForScope } = await import("../../src/lib/localforage-storage");
        const { parseCanvasStorageDocument } = await import("../../src/lib/canvas/canvas-storage-revision");
        const { CanvasNodeType } = await import("../../src/types/canvas");
        const projectId = useCanvasStore.getState().createProject("copy generation");
        const readNodes = async () => {
            const stored = parseCanvasStorageDocument(await localForageStorageForScope(getActiveUserScope()).getItem(CANVAS_STORE_KEY));
            return stored.state.projects.find((project) => project.id === projectId)!.nodes;
        };
        const initial: import("../../src/types/canvas").CanvasNodeData = {
            id: "source",
            type: CanvasNodeType.Image,
            title: "source",
            position: { x: 0, y: 0 },
            width: 320,
            height: 240,
            metadata: { content: "original-image", prompt: "test prompt", status: "success" },
        };
        useCanvasStore.getState().updateProject(projectId, { nodes: [initial] });
        await flushCanvasStorePersistence();
        const sourceEffect = "attach-node:old-task:source:0";
        await persistCanvasGenerationEffect({
            projectId,
            effectKey: sourceEffect,
            previousNodes: [initial],
            nodes: [{ ...initial, metadata: { ...initial.metadata, generationEffectKeys: [sourceEffect] } }],
        });
        const source = (await readNodes())[0]!;
        const copy = { ...source, id: "copy", title: "source_copy1", position: { x: 400, y: 0 }, metadata: isolateCopiedNodeMetadata(source, new Map([["source", "copy"]])) };
        useCanvasStore.getState().updateProject(projectId, { nodes: [source, copy] });
        await flushCanvasStorePersistence();
        const beforeGeneration = await readNodes();
        if (!beforeGeneration.some((node) => node.id === "copy")) throw new Error("复制节点在普通保存后丢失");

        const pendingNodes = [source, { ...copy, metadata: { ...copy.metadata, status: "loading" as const, taskId: "new-task" } }];
        useCanvasStore.getState().updateProject(projectId, { nodes: pendingNodes });
        await flushCanvasStorePersistence();
        // Force a real same-field race: the generation snapshot also changed the
        // title while the latest ordinary save already persisted a user rename.
        useCanvasStore.getState().updateProject(projectId, { nodes: pendingNodes.map((node) => node.id === "copy" ? { ...node, title: "Latest user title", position: { x: 700, y: 500 } } : node) });
        await flushCanvasStorePersistence();
        const copyEffect = "attach-node:new-task:copy:0";
        await persistCanvasGenerationEffect({
            projectId,
            effectKey: copyEffect,
            previousNodes: pendingNodes,
            nodes: pendingNodes.map((node) => (node.id === "copy" ? { ...node, title: "Stale generation title", metadata: { ...node.metadata, content: "new-image", status: "success", generationEffectKeys: [copyEffect] } } : node)),
        });
        await flushCanvasStorePersistence();
        return { beforeGeneration, restored: await readNodes() };
    } finally {
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

async function runCanvasAssetPreparation() {
    const harness = installStorageHarness();
    const previousScope = getActiveUserScope();
    try {
        setActiveUserScope("canvas-asset-preparation");
        const { useCanvasStore, flushCanvasStorePersistence } = await import("../../src/stores/canvas/use-canvas-store");
        const { useAssetStore, flushAssetStorePersistence, ASSET_STORE_KEY } = await import("../../src/stores/use-asset-store");
        const { prepareCanvasMediaNodeAsset, isCanvasGenerationDurableAckError } = await import("../../src/services/canvas-generation-consumer");
        const { localForageStorageForScope } = await import("../../src/lib/localforage-storage");
        const { CanvasNodeType } = await import("../../src/types/canvas");
        const projectId = useCanvasStore.getState().createProject("asset preparation");
        const placeholder = { id: "result", type: CanvasNodeType.Image, position: { x: 0, y: 0 }, width: 320, height: 240, metadata: { status: "loading" as const } };
        useCanvasStore.getState().updateProject(projectId, { nodes: [placeholder] });
        await flushCanvasStorePersistence();
        const candidate = { ...placeholder, metadata: { status: "success" as const, content: "/derived.png", storageKey: "resource:derived", imageLayerGroup: { width: 640, height: 480, layers: [] } } };
        let release!: () => void;
        let entered!: () => void;
        const started = new Promise<void>((resolve) => {
            entered = resolve;
        });
        const gate = new Promise<void>((resolve) => {
            release = resolve;
        });
        harness.hooks.onSet = async (_store, key) => {
            if (key !== scopedStorageKey(ASSET_STORE_KEY)) return;
            entered();
            await gate;
        };
        let resolved = false;
        const pending = prepareCanvasMediaNodeAsset(projectId, candidate).then((node) => {
            resolved = true;
            return node;
        });
        await Promise.race([
            started,
            pending.then(() => {
                throw new Error("素材持久化等待被绕过");
            }),
        ]);
        const resolvedBeforePersistence = resolved;
        const nodesBeforePersistence = useCanvasStore.getState().projects.find((project) => project.id === projectId)!.nodes;
        release();
        const prepared = await pending;
        harness.hooks.onSet = undefined;
        const persisted = await localForageStorageForScope(getActiveUserScope()).getItem(ASSET_STORE_KEY);
        const countBeforeReuse = useAssetStore.getState().assets.length;
        const reused = await prepareCanvasMediaNodeAsset(projectId, prepared);
        const countAfterReuse = useAssetStore.getState().assets.length;
        let missingBindingError = false;
        try {
            await prepareCanvasMediaNodeAsset(projectId, { ...candidate, metadata: { content: "/original.png", storageKey: "resource:original", taskId: "task" } });
        } catch (error) {
            missingBindingError = isCanvasGenerationDurableAckError(error);
        }
        const controller = new AbortController();
        controller.abort();
        let aborted = false;
        try {
            await prepareCanvasMediaNodeAsset(projectId, candidate, controller.signal);
        } catch (error) {
            aborted = error instanceof Error && error.name === "AbortError";
        }
        await flushAssetStorePersistence();
        return { resolvedBeforePersistence, nodesBeforePersistence, prepared, persisted, countBeforeReuse, countAfterReuse, reusedSameNode: reused === prepared, missingBindingError, aborted, finalAssetCount: useAssetStore.getState().assets.length };
    } finally {
        setActiveUserScope(previousScope);
        harness.restore();
    }
}

self.onmessage = async (event: MessageEvent<Scenario>) => {
    try {
        if (event.data === "canvas-video-reentry") {
            self.postMessage({ ok: true, result: await runCanvasBatchCommitRace(false, false, true, true) });
            return;
        }
        if (event.data === "canvas-reentry-observation" || event.data === "canvas-reentry-deleted" || event.data === "canvas-reentry-newer") {
            self.postMessage({ ok: true, result: await runCanvasBatchCommitRace(false, false, true, false, event.data) });
            return;
        }
        if (event.data === "canvas-mask-batch" || event.data === "canvas-asset-preparation") {
            const result = event.data === "canvas-mask-batch" ? await runCanvasBatchCommitRace(false, true) : await runCanvasAssetPreparation();
            self.postMessage({ ok: true, result });
            return;
        }
        const result =
            event.data === "image-cleanup"
                ? await runImageCleanup()
                : event.data === "scope-cleanup-switch"
                  ? await runScopeCleanupAfterSwitch()
                  : event.data === "scope-cleanup-late-canvas-reference"
                    ? await runScopeCleanupAfterLateCanvasReference()
                    : event.data === "canvas-multi-output"
                      ? await runCanvasBatchCommitRace(true)
                      : event.data === "canvas-copy-generation"
                        ? await runCanvasCopyGeneration()
                        : event.data === "canvas-batch-commit-race"
                          ? await runCanvasBatchCommitRace()
                          : await runMediaCommitRace(event.data === "audio-commit-race" ? "audio" : "video");
        self.postMessage({ ok: true, result });
    } catch (error) {
        self.postMessage({ ok: false, error: error instanceof Error ? `${error.name}: ${error.message}` : String(error) });
    }
};
