import { useLayoutEffect, useRef, type RefObject } from "react";
import { Group, Leafer, Path, Rect } from "leafer-ui";

import { canvasConnectionPath } from "@/components/canvas/canvas-connections";
import { CanvasConnectionDrafts } from "./canvas-connection-drafts";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import type { CanvasNodeResizeMotion } from "@/lib/canvas/canvas-node-resize-motion";
import type { CanvasBatchConnectionPreview } from "@/lib/canvas/canvas-batch-connection";
import { batchCellAnchor, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import { subscribeCanvasGraphicsViewportPreview, subscribeCanvasNodeDragPreview, subscribeCanvasSelectionPreview, type CanvasNodeDragPreview } from "@/lib/canvas/canvas-live-viewport";
import { calculateCanvasPreviewTransform, sameCanvasViewport, shouldRebaseCanvasRaster } from "@/lib/canvas/canvas-leafer-viewport";
import { offsetSelectedNodeBounds } from "@/lib/canvas/canvas-selection";
import { CANVAS_CONNECTION_STROKE_WIDTH, type CanvasTheme } from "@/lib/canvas-theme";
import type { CanvasDisplayConnection, CanvasNodeData, ConnectionHandle, Position, SelectionBox, ViewportTransform } from "@/types/canvas";

type NodeBounds = { left: number; top: number; width: number; height: number; count: number } | null;

type CanvasLeaferGraphicsLayerProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    theme: CanvasTheme;
    displayConnections: CanvasDisplayConnection[];
    scriptScrollTopById: Record<string, number>;
    batchScrollById?: Record<string, BatchScroll>;
    connectingParams: ConnectionHandle | null;
    batchConnectionPreview: CanvasBatchConnectionPreview | null;
    mouseWorld: Position;
    nodeById: Map<string, CanvasNodeData>;
    selectionBox: SelectionBox | null;
    selectedNodeBounds: NodeBounds;
    alignmentGuides: { vertical?: number; horizontal?: number };
    emphasizedConnectionIds?: ReadonlySet<string>;
};

type LeaferScene = {
    leafer: Leafer;
    world: Group;
    host: HTMLDivElement;
};

type UnderlayScene = LeaferScene & {
    resizeMotion: CanvasNodeResizeMotion | null;
    connections: Group;
    connectionEntries: Map<string, ConnectionSceneEntry>;
    connectionIdsByNodeId: Map<string, Set<string>>;
    dragPreview: CanvasNodeDragPreview | null;
    dragPreviewConnectionIds: Set<string>;
};

type ConnectionSceneEntry = {
    resizeMotion: CanvasNodeResizeMotion | null;
    path: Path;
    glow: Path;
    tail: Path;
    head: Path;
    dual: Path[];
    phase: number;
    emphasized: boolean;
    pathD: string;
    length: number;
    connection: CanvasDisplayConnection["connection"];
    from: CanvasNodeData;
    to: CanvasNodeData;
    signature: string;
};

// LibTV 风格流光：白/冷白细线上跑一段蓝色光带。单位是世界坐标，
// 光带长度不随缩放变化，缩放时只改变它在屏幕上的视觉长度。
const GLINT_TAIL_LENGTH = 40;
const GLINT_HEAD_LENGTH = 14;
const GLINT_TAIL_COLOR = "#3f9bff";
const GLINT_SPEED = 130;
// 跑到两端时淡出/淡入，避免循环处光带瞬移。
const GLINT_FADE = 34;
const GLINT_MAX_PER_FRAME = 90;

type OverlayScene = LeaferScene & {
    selection: Rect;
    selectionBounds: Rect;
    guides: Path;
    dragPreview: CanvasNodeDragPreview | null;
};

export function CanvasLeaferGraphicsLayer(props: CanvasLeaferGraphicsLayerProps) {
    const resizeMotion = useCanvasNodeResizeMotion();
    const underlayHostRef = useRef<HTMLDivElement>(null);
    const overlayHostRef = useRef<HTMLDivElement>(null);
    const underlayRef = useRef<UnderlayScene | null>(null);
    const overlayRef = useRef<OverlayScene | null>(null);
    const viewportRef = useRef(props.viewport);
    const rasterViewportRef = useRef(props.viewport);
    const containerSizeRef = useRef({ width: 1, height: 1 });
    const propsRef = useRef(props);
    propsRef.current = props;

    useLayoutEffect(() => {
        const underlayHost = underlayHostRef.current;
        const overlayHost = overlayHostRef.current;
        // 子组件 layout effect 可能早于父层 ref 对外可见，host 的直接父元素才是此刻最可靠的画布容器。
        const container = (props.containerRef.current || underlayHost?.parentElement) as HTMLDivElement | null;
        if (!underlayHost || !overlayHost || !container) return;

        const underlay = createUnderlayScene(underlayHost, resizeMotion);
        const overlay = createOverlayScene(overlayHost);
        containerSizeRef.current = { width: Math.max(1, container.clientWidth), height: Math.max(1, container.clientHeight) };
        underlayRef.current = underlay;
        overlayRef.current = overlay;

        const resize = () => {
            const rect = container.getBoundingClientRect();
            containerSizeRef.current = { width: Math.max(1, rect.width), height: Math.max(1, rect.height) };
            const size = { ...containerSizeRef.current, pixelRatio: canvasPixelRatio() };
            underlay.leafer.resize(size);
            overlay.leafer.resize(size);
            syncViewport(rasterViewportRef.current, size.width, size.height, underlay, overlay, propsRef.current);
            if (isViewportPreview(container, viewportRef.current, rasterViewportRef.current)) {
                applyScenePreview(viewportRef.current, rasterViewportRef.current, underlay, overlay);
            }
        };
        const resizeObserver = new ResizeObserver(resize);
        resizeObserver.observe(container);
        window.addEventListener("resize", resize);
        const unsubscribe = subscribeCanvasGraphicsViewportPreview(container, (next) => {
            viewportRef.current = next;
            if (isViewportPreview(container, next, rasterViewportRef.current)) {
                if (shouldRebaseCanvasRaster(next, rasterViewportRef.current)) {
                    syncViewport(next, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, propsRef.current);
                    rasterViewportRef.current = next;
                    forceSceneRender(underlay, overlay);
                    resetScenePreview(underlay, overlay);
                    return;
                }
                applyScenePreview(next, rasterViewportRef.current, underlay, overlay);
                return;
            }
            resetScenePreview(underlay, overlay);
            if (sameCanvasViewport(next, rasterViewportRef.current)) return;
            syncViewport(next, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, propsRef.current);
            rasterViewportRef.current = next;
        });
        const unsubscribeSelection = subscribeCanvasSelectionPreview(container, (selection) => {
            syncSelection(overlay.selection, selection, propsRef.current.theme);
        });
        const unsubscribeNodeDrag = subscribeCanvasNodeDragPreview(container, (preview) => {
            applyConnectionDragPreview(underlay, propsRef.current, preview);
            overlay.dragPreview = preview;
            syncLiveSelectionBounds(overlay, propsRef.current, viewportRef.current.k);
        });
        const unsubscribeResize = resizeMotion?.subscribe((nodeId) => {
            // 只刷新这个节点的相邻连线，不重建整张图的连接索引。
            for (const connectionId of underlay.connectionIdsByNodeId.get(nodeId) || []) {
                const entry = underlay.connectionEntries.get(connectionId);
                if (entry) syncConnectionPath(entry, propsRef.current, underlay.dragPreview);
            }
        });
        resize();
        const stopGlints = startConnectionGlints(underlay, container);

        return () => {
            stopGlints();
            unsubscribe();
            unsubscribeSelection();
            unsubscribeNodeDrag();
            unsubscribeResize?.();
            resizeObserver.disconnect();
            window.removeEventListener("resize", resize);
            underlay.leafer.destroy(true);
            overlay.leafer.destroy(true);
            underlayRef.current = null;
            overlayRef.current = null;
        };
    }, [props.containerRef, resizeMotion]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        if (!underlay) return;
        rebuildConnections(underlay, props);
    }, [props.displayConnections, props.scriptScrollTopById, props.batchScrollById, props.theme]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        if (!underlay) return;
        syncConnectionEmphasis(underlay, props);
    }, [props.emphasizedConnectionIds, props.displayConnections, props.theme]);

    useLayoutEffect(() => {
        const overlay = overlayRef.current;
        if (!overlay) return;
        syncOverlayContent(overlay, props, viewportRef.current.k);
    }, [props.selectedNodeBounds, props.selectionBox, props.theme]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        const overlay = overlayRef.current;
        const container = props.containerRef.current;
        if (!underlay || !overlay || !container) return;
        viewportRef.current = props.viewport;
        const hadPreview = hasScenePreview(underlay, overlay);
        if (hadPreview || !sameCanvasViewport(props.viewport, rasterViewportRef.current)) {
            syncViewport(props.viewport, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, props);
        }
        rasterViewportRef.current = props.viewport;
        // 新视口先同步到真实 DPR backing store，再撤销交互期的合成变换，避免出现跳帧。
        if (hadPreview) forceSceneRender(underlay, overlay);
        resetScenePreview(underlay, overlay);
    }, [props.containerRef, props.viewport]);

    useLayoutEffect(() => {
        const underlay = underlayRef.current;
        const overlay = overlayRef.current;
        const container = props.containerRef.current;
        if (!underlay || !overlay || !container) return;
        syncViewport(rasterViewportRef.current, containerSizeRef.current.width, containerSizeRef.current.height, underlay, overlay, props);
        if (isViewportPreview(container, viewportRef.current, rasterViewportRef.current)) {
            applyScenePreview(viewportRef.current, rasterViewportRef.current, underlay, overlay);
        }
    }, [props.alignmentGuides, props.containerRef, props.theme]);

    return (
        <>
            <div ref={underlayHostRef} data-canvas-leafer-underlay className="pointer-events-none absolute inset-0 z-0 overflow-hidden" aria-hidden />
            <div ref={overlayHostRef} data-canvas-leafer-overlay className="pointer-events-none absolute inset-0 z-[var(--z-canvas-overlay)] overflow-hidden" aria-hidden />
            <CanvasConnectionDrafts {...props} />
        </>
    );
}

function createUnderlayScene(host: HTMLDivElement, resizeMotion: CanvasNodeResizeMotion | null): UnderlayScene {
    const leafer = new Leafer({ view: host, width: 1, height: 1, pixelRatio: canvasPixelRatio(), fill: "transparent", hittable: false, smooth: true });
    const world = new Group({ hittable: false });
    const connections = new Group({ hittable: false });
    world.add(connections);
    leafer.add(world);
    return { leafer, world, host, resizeMotion, connections, connectionEntries: new Map(), connectionIdsByNodeId: new Map(), dragPreview: null, dragPreviewConnectionIds: new Set() };
}

function createOverlayScene(host: HTMLDivElement): OverlayScene {
    const leafer = new Leafer({ view: host, width: 1, height: 1, pixelRatio: canvasPixelRatio(), fill: "transparent", hittable: false, smooth: true });
    const world = new Group({ hittable: false });
    const selection = new Rect({ visible: false, hittable: false });
    const selectionBounds = new Rect({ visible: false, hittable: false, fill: "transparent" });
    const guides = new Path({ visible: false, hittable: false });
    world.add(selection);
    world.add(selectionBounds);
    world.add(guides);
    leafer.add(world);
    return { leafer, world, host, selection, selectionBounds, guides, dragPreview: null };
}

function rebuildConnections(scene: UnderlayScene, props: CanvasLeaferGraphicsLayerProps) {
    const nextIds = new Set(props.displayConnections.map(({ connection }) => connection.id));
    for (const [connectionId, entry] of scene.connectionEntries) {
        if (nextIds.has(connectionId)) continue;
        entry.path.remove();
        entry.glow.remove();
        entry.tail.remove();
        entry.head.remove();
        entry.dual.forEach((path) => path.remove());
        scene.connectionEntries.delete(connectionId);
    }

    scene.connectionIdsByNodeId.clear();
    const previewIds = scene.dragPreview ? scene.dragPreview.nodeIds : null;
    for (const { connection, from, to } of props.displayConnections) {
        const signature = connectionSceneSignature(connection, from, to, props);
        let entry = scene.connectionEntries.get(connection.id);
        if (!entry) {
            const path = new Path({ hittable: false });
            const glow = new Path(glintInput({ width: 8, opacity: 0.22 }));
            const tail = new Path(glintInput({ width: 2.4, opacity: 0.78 }));
            const head = new Path(glintInput({ width: 1.8, opacity: 1, color: props.theme.connection.beam }));
            scene.connections.add(path);
            scene.connections.add(glow);
            scene.connections.add(tail);
            scene.connections.add(head);
            entry = { path, glow, tail, head, dual: [], phase: connectionGlintPhase(connection.id), emphasized: false, pathD: "", length: 0, connection, from, to, resizeMotion: scene.resizeMotion, signature: "" };
            scene.connectionEntries.set(connection.id, entry);
        }
        entry.connection = connection;
        entry.from = from;
        entry.to = to;
        if (entry.signature !== signature || scene.dragPreview) {
            syncConnectionPath(entry, props, scene.dragPreview, previewIds);
            entry.signature = signature;
        }
        for (const nodeId of [from.id, to.id]) {
            const connectionIds = scene.connectionIdsByNodeId.get(nodeId) || new Set<string>();
            connectionIds.add(connection.id);
            scene.connectionIdsByNodeId.set(nodeId, connectionIds);
        }
    }

    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, scene.dragPreview);
    syncConnectionEmphasis(scene, props);
}

function connectionSceneSignature(connection: CanvasDisplayConnection["connection"], from: CanvasNodeData, to: CanvasNodeData, props: CanvasLeaferGraphicsLayerProps) {
    const fromCell = batchCellAnchor(from, connection.fromHandleId, props.batchScrollById?.[from.id]);
    const toCell = batchCellAnchor(to, connection.toHandleId, props.batchScrollById?.[to.id]);
    return [
        connection.id,
        connection.fromNodeId,
        connection.toNodeId,
        connection.fromHandleId || "",
        connection.toHandleId || "",
        from.id,
        from.position.x,
        from.position.y,
        from.width,
        from.height,
        to.id,
        to.position.x,
        to.position.y,
        to.width,
        to.height,
        props.scriptScrollTopById[from.id] || 0,
        props.scriptScrollTopById[to.id] || 0,
        fromCell?.x,
        fromCell?.y,
        toCell?.x,
        toCell?.y,
        props.theme.connection.stroke,
    ].join("|");
}

function syncConnectionPath(entry: ConnectionSceneEntry, props: CanvasLeaferGraphicsLayerProps, preview: CanvasNodeDragPreview | null, previewIds: ReadonlySet<string> | null = preview?.nodeIds || null) {
    const from = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.from) || entry.from, previewIds, preview);
    const to = translatePreviewNode(entry.resizeMotion?.resolveNode(entry.to) || entry.to, previewIds, preview);
    const geometry = canvasConnectionPath(entry.connection, from, to, props.scriptScrollTopById[entry.from.id] || 0, props.scriptScrollTopById[entry.to.id] || 0, props.batchScrollById?.[entry.from.id], props.batchScrollById?.[entry.to.id]);
    const pathD = geometry.pathD;
    entry.pathD = pathD;
    entry.length = geometry.length;
    entry.path.set({
        path: pathD,
        stroke: props.theme.connection.stroke,
        strokeWidth: CANVAS_CONNECTION_STROKE_WIDTH,
        strokeScaleFixed: true,
        strokeCap: "round",
        opacity: 0.8,
        hittable: false,
    });
    const patterns = glintPatterns(geometry.length);
    entry.glow.set({ path: pathD, dashPattern: patterns.tailPattern });
    entry.tail.set({ path: pathD, dashPattern: patterns.tailPattern });
    entry.head.set({ path: pathD, dashPattern: patterns.headPattern, stroke: props.theme.connection.beam });
    entry.dual.forEach((path, index) => path.set({
        path: pathD,
        dashPattern: index === entry.dual.length - 1 ? patterns.headPattern : patterns.tailPattern,
        stroke: index === entry.dual.length - 1 ? props.theme.connection.beam : GLINT_TAIL_COLOR,
    }));
}

// 每条连线一个 0–1 的相位，按弧长取模后光带不会整屏同步。
function connectionGlintPhase(connectionId: string) {
    let hash = 0;
    for (let index = 0; index < connectionId.length; index += 1) hash = (hash * 31 + connectionId.charCodeAt(index)) | 0;
    return (Math.abs(hash) % 1000) / 1000;
}

// gap 取弧长减去光带：整条线上永远恰好有一段光在跑，不会出现"闪一下又没了"。
function glintPatterns(length: number) {
    const safeLength = Math.max(1, length);
    const tail = Math.min(GLINT_TAIL_LENGTH, Math.max(10, safeLength * 0.42));
    const head = Math.min(GLINT_HEAD_LENGTH, Math.max(5, tail * 0.4));
    return {
        tail,
        head,
        tailPattern: [tail, Math.max(0.5, safeLength - tail)] as [number, number],
        headPattern: [head, Math.max(0.5, safeLength - head)] as [number, number],
    };
}

type GlintInput = {
    width: number;
    opacity: number;
    color?: string;
};

function glintInput({ width, opacity, color = GLINT_TAIL_COLOR }: GlintInput) {
    return {
        hittable: false,
        stroke: color,
        strokeWidth: width,
        strokeCap: "round" as const,
        strokeScaleFixed: true,
        opacity,
        visible: true,
    };
}

function syncConnectionEmphasis(scene: UnderlayScene, props: CanvasLeaferGraphicsLayerProps) {
    const emphasized = props.emphasizedConnectionIds;
    for (const [connectionId, entry] of scene.connectionEntries) {
        setConnectionEmphasis(scene, entry, Boolean(emphasized?.has(connectionId)), props.theme.connection.beam);
    }
}

function setConnectionEmphasis(scene: UnderlayScene, entry: ConnectionSceneEntry, emphasized: boolean, headColor: string) {
    if (entry.emphasized === emphasized) return;
    entry.emphasized = emphasized;
    if (emphasized && entry.dual.length === 0) {
        const patterns = glintPatterns(entry.length);
        const tail = new Path({ ...glintInput({ width: 2, opacity: 0.55 }), dashPattern: patterns.tailPattern });
        const head = new Path({ ...glintInput({ width: 1.5, opacity: 0.9, color: headColor }), dashPattern: patterns.headPattern });
        scene.connections.add(tail);
        scene.connections.add(head);
        entry.dual.push(tail, head);
        if (entry.pathD) {
            tail.set({ path: entry.pathD });
            head.set({ path: entry.pathD });
        }
    }
    entry.dual.forEach((path) => path.set({ visible: emphasized }));
}

function applyConnectionGlint(entry: ConnectionSceneEntry, advanceBase: number) {
    const length = Math.max(1, entry.length);
    const advance = (advanceBase + entry.phase * length) % length;
    const patterns = glintPatterns(length);
    // 两端淡入淡出：光带从源头出现、到终点消失，循环处不会瞬移。
    const fadeSpan = Math.min(GLINT_FADE, length * 0.2);
    const fade = Math.min(1, advance / fadeSpan, (length - advance) / fadeSpan);
    entry.glow.dashOffset = -advance;
    entry.glow.opacity = 0.22 * fade;
    entry.tail.dashOffset = -advance;
    entry.tail.opacity = 0.78 * fade;
    entry.head.dashOffset = -(advance + patterns.tail - patterns.head);
    entry.head.opacity = fade;
    for (let index = 0; index < entry.dual.length; index += 2) {
        const dualAdvance = (advance + length / 2) % length;
        const dualFade = Math.min(1, dualAdvance / fadeSpan, (length - dualAdvance) / fadeSpan);
        entry.dual[index].dashOffset = -dualAdvance;
        entry.dual[index].opacity = 0.55 * dualFade;
        entry.dual[index + 1].dashOffset = -(dualAdvance + patterns.tail - patterns.head);
        entry.dual[index + 1].opacity = 0.9 * dualFade;
    }
}

function startConnectionGlints(scene: UnderlayScene, container: HTMLElement) {
    if (typeof window === "undefined") return () => undefined;
    let frame = 0;
    let last = 0;
    let elapsed = 0;
    let tick = 0;
    const step = (now: number) => {
        frame = requestAnimationFrame(step);
        if (!last) last = now;
        const delta = Math.min(0.05, (now - last) / 1000);
        last = now;
        if (document.hidden || document.documentElement.classList.contains("no-motion") || container.closest('[data-canvas-viewport-interacting="true"]')) return;
        // 连线很多时降到 30fps，避免整层重绘把交互拖慢。
        tick += 1;
        if (scene.connectionEntries.size > GLINT_MAX_PER_FRAME && tick % 2 === 0) return;
        elapsed += delta;
        const advanceBase = elapsed * GLINT_SPEED;
        for (const entry of scene.connectionEntries.values()) applyConnectionGlint(entry, advanceBase);
    };
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
}

function translatePreviewNode(node: CanvasNodeData, previewIds: ReadonlySet<string> | null, preview: CanvasNodeDragPreview | null) {
    if (!preview || !previewIds?.has(node.id) || (preview.x === 0 && preview.y === 0)) return node;
    return { ...node, position: { x: node.position.x + preview.x, y: node.position.y + preview.y } };
}

function collectPreviewConnectionIds(scene: UnderlayScene, preview: CanvasNodeDragPreview | null) {
    const connectionIds = new Set<string>();
    if (!preview) return connectionIds;
    for (const nodeId of preview.nodeIds) {
        scene.connectionIdsByNodeId.get(nodeId)?.forEach((connectionId) => connectionIds.add(connectionId));
    }
    return connectionIds;
}

function applyConnectionDragPreview(scene: UnderlayScene, props: CanvasLeaferGraphicsLayerProps, preview: CanvasNodeDragPreview | null) {
    const affectedConnectionIds = new Set(scene.dragPreviewConnectionIds);
    const previewIds = preview?.nodeIds || null;
    collectPreviewConnectionIds(scene, preview).forEach((connectionId) => affectedConnectionIds.add(connectionId));
    scene.dragPreview = preview;
    scene.dragPreviewConnectionIds = collectPreviewConnectionIds(scene, preview);
    for (const connectionId of affectedConnectionIds) {
        const entry = scene.connectionEntries.get(connectionId);
        if (!entry) continue;
        syncConnectionPath(entry, props, preview, previewIds);
    }
}

function syncOverlayContent(scene: OverlayScene, props: CanvasLeaferGraphicsLayerProps, viewportScale: number) {
    const selection = props.selectionBox;
    scene.selection.visible = Boolean(selection);
    if (selection) {
        syncSelection(scene.selection, selection, props.theme);
    }

    const bounds = props.selectedNodeBounds;
    scene.selectionBounds.visible = Boolean(bounds && !selection);
    if (bounds && !selection) {
        syncSelectionBounds(scene.selectionBounds, liveSelectedNodeBounds(bounds, scene.dragPreview), viewportScale);
        scene.selectionBounds.stroke = props.theme.node.label;
    }
}

function syncSelection(rect: Rect, selection: SelectionBox, theme: CanvasTheme) {
    rect.set({
        x: Math.min(selection.startWorldX, selection.currentWorldX),
        y: Math.min(selection.startWorldY, selection.currentWorldY),
        width: Math.abs(selection.currentWorldX - selection.startWorldX),
        height: Math.abs(selection.currentWorldY - selection.startWorldY),
        fill: "transparent",
        stroke: theme.node.label,
        opacity: selection.hitMode === "intersect" ? 0.82 : 0.68,
    });
}

function syncViewport(viewport: ViewportTransform, width: number, height: number, underlay: UnderlayScene, overlay: OverlayScene, props: CanvasLeaferGraphicsLayerProps) {
    const scale = Math.max(viewport.k, 0.05);
    for (const scene of [underlay, overlay]) scene.world.set({ x: viewport.x, y: viewport.y, scaleX: scale, scaleY: scale });

    overlay.selection.set({
        strokeWidth: 1 / scale,
        cornerRadius: 2 / scale,
        dashPattern: [4 / scale, 4 / scale],
    });
    if (props.selectedNodeBounds) syncSelectionBounds(overlay.selectionBounds, liveSelectedNodeBounds(props.selectedNodeBounds, overlay.dragPreview), scale);
    overlay.selectionBounds.set({
        strokeWidth: 1 / scale,
        cornerRadius: 2 / scale,
        dashPattern: [4 / scale, 4 / scale],
        opacity: 0.68,
    });
    overlay.guides.set({
        visible: typeof props.alignmentGuides.vertical === "number" || typeof props.alignmentGuides.horizontal === "number",
        path: guidePath(viewport, width, height, props.alignmentGuides),
        stroke: props.theme.accent.primary,
        strokeWidth: 1 / scale,
        dashPattern: [5 / scale, 5 / scale],
        opacity: 0.72,
    });
}

function isViewportPreview(container: HTMLDivElement, viewport: ViewportTransform, rasterViewport: ViewportTransform) {
    return container.dataset.canvasViewportInteracting === "true" && !sameCanvasViewport(viewport, rasterViewport);
}

function applyScenePreview(viewport: ViewportTransform, rasterViewport: ViewportTransform, ...scenes: LeaferScene[]) {
    // 将已栅格画面的屏幕坐标映射到实时视口，缩放手势期间不触碰 Leafer 场景树。
    const { ratio, x, y } = calculateCanvasPreviewTransform(viewport, rasterViewport);
    for (const scene of scenes) {
        scene.host.style.transformOrigin = "0 0";
        scene.host.style.transform = `translate3d(${x}px, ${y}px, 0) scale(${ratio})`;
        scene.host.style.willChange = "transform";
        scene.host.dataset.canvasLeaferPreview = "true";
    }
}

function hasScenePreview(...scenes: LeaferScene[]) {
    return scenes.some((scene) => scene.host.dataset.canvasLeaferPreview === "true");
}

function resetScenePreview(...scenes: LeaferScene[]) {
    for (const scene of scenes) {
        scene.host.style.transform = "";
        scene.host.style.transformOrigin = "";
        scene.host.style.willChange = "";
        delete scene.host.dataset.canvasLeaferPreview;
    }
}

function forceSceneRender(...scenes: LeaferScene[]) {
    for (const scene of scenes) scene.leafer.forceRender(undefined, true);
}

function liveSelectedNodeBounds(bounds: NonNullable<NodeBounds>, preview: CanvasNodeDragPreview | null) {
    return offsetSelectedNodeBounds(bounds, preview);
}

function syncLiveSelectionBounds(scene: OverlayScene, props: CanvasLeaferGraphicsLayerProps, viewportScale: number) {
    const bounds = props.selectedNodeBounds;
    const selection = props.selectionBox;
    scene.selectionBounds.visible = Boolean(bounds && !selection);
    if (!bounds || selection) return;
    syncSelectionBounds(scene.selectionBounds, liveSelectedNodeBounds(bounds, scene.dragPreview), viewportScale);
    scene.selectionBounds.stroke = props.theme.node.label;
}

function syncSelectionBounds(rect: Rect, bounds: NonNullable<NodeBounds>, viewportScale: number) {
    const padding = 12 / Math.max(viewportScale, 0.05);
    rect.set({
        x: bounds.left - padding,
        y: bounds.top - padding,
        width: bounds.width + padding * 2,
        height: bounds.height + padding * 2,
    });
}

function guidePath(viewport: ViewportTransform, width: number, height: number, guides: { vertical?: number; horizontal?: number }) {
    const scale = Math.max(viewport.k, 0.05);
    const left = -viewport.x / scale;
    const top = -viewport.y / scale;
    const right = left + width / scale;
    const bottom = top + height / scale;
    const commands: string[] = [];
    if (typeof guides.vertical === "number") commands.push(`M ${guides.vertical} ${top} L ${guides.vertical} ${bottom}`);
    if (typeof guides.horizontal === "number") commands.push(`M ${left} ${guides.horizontal} L ${right} ${guides.horizontal}`);
    return commands.join(" ");
}

function canvasPixelRatio() {
    return Math.min(3, Math.max(1, window.devicePixelRatio || 1));
}
