import { useCallback, useEffect, useRef, useState, type Dispatch, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type RefObject, type SetStateAction } from "react";

import { applyCanvasLiveViewport, applyCanvasNodeDragPreview, applyCanvasNodeSelectionPreview, applyCanvasSelectionPreview } from "@/lib/canvas/canvas-live-viewport";
import { calculateNodeAlignment, createNodeAlignmentContext, sameStringSet, type NodeAlignmentContext } from "@/lib/canvas/canvas-project-domain";
import { applyFrameDrop, buildCanvasFrameDropIndex, findFrameDropTargetFromIndex, getFrameChildIds, isFrameNode } from "@/lib/canvas/canvas-frame";
import {
    applyCanvasSelectionStrategy,
    canvasSelectionHitsBounds,
    createCanvasSelectionBounds,
    createCanvasSelectionSpatialIndexCache,
    resolveCanvasSelectionHitMode,
    resolveCanvasSelectionPreviewDelta,
    resolveCanvasSelectionStrategy,
} from "@/lib/canvas/canvas-selection";
import { canvasNodeBounds } from "@/lib/canvas/canvas-spatial-index";
import type { CanvasNodeData, Position, SelectionBox, ViewportTransform } from "@/types/canvas";

type UseCanvasSelectionControllerOptions = {
    containerRef: RefObject<HTMLDivElement | null>;
    nodesRef: { current: CanvasNodeData[] };
    viewportRef: { current: ViewportTransform };
    selectedNodeIdsRef: { current: Set<string> };
    historyPausedRef: { current: boolean };
    screenToCanvas: (clientX: number, clientY: number) => Position;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    cancelPendingConnectionCreate: () => void;
    onCanvasSelectionStart: () => void;
    onNodeInteractionStart: (selectionModifier: boolean) => void;
    onNodeBringToFront?: (nodeId: string) => void;
    onNodeClick: (node: CanvasNodeData) => void;
    onNodeDragEnd?: (nodeId: string) => void;
    onBatchConnectionTarget?: (event: ReactMouseEvent | ReactPointerEvent, nodeId: string) => boolean;
    onLinkedFolderDrop?: (folder: CanvasNodeData, nodes: CanvasNodeData[]) => void;
    onDeselect: () => void;
    /** 拖节点到边缘自动平移后，在松手时提交最终视口。 */
    onViewportChange?: (viewport: ViewportTransform) => void;
};

type DragState = {
    isDraggingNode: boolean;
    hasMoved: boolean;
    openPanelOnClick: boolean;
    startX: number;
    startY: number;
    startWorld: Position;
    draggedNodeIds: string[];
    draggedRenderNodeIds: string[];
    draggedRenderNodeIdSet: Set<string>;
    initialSelectedNodes: Array<{ id: string; x: number; y: number }>;
};

type SelectionGestureState = { phase: "idle" } | { phase: "pending" | "selecting"; initialSelection: Set<string>; selection: SelectionBox };

const EMPTY_DRAG_STATE: DragState = {
    isDraggingNode: false,
    hasMoved: false,
    openPanelOnClick: true,
    startX: 0,
    startY: 0,
    startWorld: { x: 0, y: 0 },
    draggedNodeIds: [],
    draggedRenderNodeIds: [],
    draggedRenderNodeIdSet: new Set(),
    initialSelectedNodes: [],
};

export function useCanvasSelectionController({
    containerRef,
    nodesRef,
    viewportRef,
    selectedNodeIdsRef,
    historyPausedRef,
    screenToCanvas,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    cancelPendingConnectionCreate,
    onCanvasSelectionStart,
    onNodeInteractionStart,
    onNodeBringToFront,
    onNodeClick,
    onNodeDragEnd,
    onBatchConnectionTarget,
    onLinkedFolderDrop,
    onDeselect,
    onViewportChange,
}: UseCanvasSelectionControllerOptions) {
    const dragFrameRef = useRef<number | null>(null);
    const pendingNodeDragRef = useRef<Position>({ x: 0, y: 0 });
    const alignmentContextRef = useRef<NodeAlignmentContext | null>(null);
    const lastFrameDropCheckRef = useRef(0);
    const selectionFrameRef = useRef<number | null>(null);
    const selectionBoundsElementRef = useRef<HTMLDivElement>(null);
    const selectionSpatialIndexCacheRef = useRef(createCanvasSelectionSpatialIndexCache());
    const pendingSelectionPointRef = useRef<Position | null>(null);
    const selectionGestureRef = useRef<SelectionGestureState>({ phase: "idle" });
    const nodeDraggingRef = useRef(false);
    const edgePanFrameRef = useRef<number | null>(null);
    const lastDragPointerRef = useRef<Position | null>(null);
    const edgePannedRef = useRef(false);
    const dragRef = useRef<DragState>({ ...EMPTY_DRAG_STATE });
    const dragPointerIdRef = useRef<number | null>(null);
    const frameDropIndexRef = useRef(buildCanvasFrameDropIndex([]));
    const draggedNodesRef = useRef<CanvasNodeData[]>([]);
    const [selectionBox, setSelectionBox] = useState<SelectionBox | null>(null);
    const [frameDropTargetId, setFrameDropTargetId] = useState<string | null>(null);
    const [isNodeDragging, setIsNodeDragging] = useState(false);
    const [dragPreview, setDragPreview] = useState<{ x: number; y: number; nodeIds: Set<string> } | null>(null);

    const resetSelectionBox = useCallback(() => {
        selectionGestureRef.current = { phase: "idle" };
        pendingSelectionPointRef.current = null;
        if (selectionFrameRef.current) cancelAnimationFrame(selectionFrameRef.current);
        selectionFrameRef.current = null;
        applyCanvasNodeSelectionPreview(containerRef.current, null);
        setSelectionBox(null);
    }, [containerRef]);

    const cancelSelectionBox = useCallback(() => {
        const gesture = selectionGestureRef.current;
        const initialSelection = gesture.phase === "selecting" ? gesture.initialSelection : null;
        resetSelectionBox();
        if (!initialSelection) return;
        const restoredSelection = new Set(initialSelection);
        if (sameStringSet(restoredSelection, selectedNodeIdsRef.current)) return;
        selectedNodeIdsRef.current = restoredSelection;
        setSelectedNodeIds(restoredSelection);
    }, [resetSelectionBox, selectedNodeIdsRef, setSelectedNodeIds]);

    const deselectCanvas = useCallback(() => {
        cancelPendingConnectionCreate();
        cancelSelectionBox();
        const emptySelection = new Set<string>();
        selectedNodeIdsRef.current = emptySelection;
        setSelectedNodeIds(emptySelection);
        setSelectedConnectionId(null);
        onDeselect();
    }, [cancelPendingConnectionCreate, cancelSelectionBox, onDeselect, selectedNodeIdsRef, setSelectedConnectionId, setSelectedNodeIds]);

    const handleCanvasMouseDown = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            cancelPendingConnectionCreate();
            onCanvasSelectionStart();
            if (event.button !== 0) return;
            if ("isPrimary" in event && !event.isPrimary) return;
            const world = screenToCanvas(event.clientX, event.clientY);
            const strategy = resolveCanvasSelectionStrategy(event);
            const initialSelection = new Set(selectedNodeIdsRef.current);
            const nextSelectionBox: SelectionBox = {
                startWorldX: world.x,
                startWorldY: world.y,
                currentWorldX: world.x,
                currentWorldY: world.y,
                strategy,
                hitMode: "intersect",
                initialSelectedNodeIds: Array.from(initialSelection),
            };
            selectionGestureRef.current = { phase: "pending", initialSelection, selection: nextSelectionBox };
            selectionSpatialIndexCacheRef.current.get(nodesRef.current);
            setSelectedConnectionId(null);
        },
        [cancelPendingConnectionCreate, nodesRef, onCanvasSelectionStart, screenToCanvas, selectedNodeIdsRef, setSelectedConnectionId],
    );

    const handleNodeMouseDown = useCallback(
        (event: ReactMouseEvent | ReactPointerEvent, nodeId: string) => {
            event.stopPropagation();
            if (event.button !== 0) return;
            if ("isPrimary" in event && !event.isPrimary) return;
            // 下拉菜单、弹层等经 React Portal 渲染，事件沿组件树冒泡到节点外壳，但 DOM 不在节点内。
            // 不能把它当成节点拖动：拖动预览会改写样式并让锚定弹层提前关闭，菜单项点击随之失效。
            if (event.target instanceof Node && event.currentTarget instanceof Node && !event.currentTarget.contains(event.target)) return;
            // 子组件的 pointerdown 停止冒泡不会阻止随后独立派发的 mousedown。
            // 编辑、控件操作和表内滚动均不能启动节点选择/拖动，也不能暂停历史记录。
            if (event.target instanceof Element && event.target.closest('input, textarea, select, button, a[href], [contenteditable]:not([contenteditable="false"]), [role="textbox"], [data-canvas-no-drag]')) return;
            if (onBatchConnectionTarget?.(event, nodeId)) return;
            // Paint order is session-local UI state. Update it once at the start
            // of a real node interaction so dragging also survives deselection.
            onNodeBringToFront?.(nodeId);
            setSelectedConnectionId(null);
            const currentNodes = nodesRef.current;
            const nextSelected = new Set(selectedNodeIdsRef.current);
            const isSubtractClick = event.altKey;
            const isMultiSelectClick = !isSubtractClick && (event.shiftKey || event.metaKey || event.ctrlKey);
            const isSelectionModifier = isSubtractClick || isMultiSelectClick;
            onNodeInteractionStart(isSelectionModifier);

            if (isSubtractClick) nextSelected.delete(nodeId);
            else if (isMultiSelectClick) {
                if (nextSelected.has(nodeId)) nextSelected.delete(nodeId);
                else nextSelected.add(nodeId);
            } else if (!nextSelected.has(nodeId)) {
                nextSelected.clear();
                nextSelected.add(nodeId);
            }

            selectedNodeIdsRef.current = nextSelected;
            setSelectedNodeIds(nextSelected);
            if (isSelectionModifier && !nextSelected.has(nodeId)) {
                dragRef.current = { ...EMPTY_DRAG_STATE, openPanelOnClick: false };
                return;
            }

            const clickedNode = currentNodes.find((node) => node.id === nodeId);
            if (clickedNode?.metadata?.locked) {
                dragRef.current = { ...EMPTY_DRAG_STATE };
                onNodeClick(clickedNode);
                return;
            }

            const draggedNodeIds = currentNodes.filter((node) => nextSelected.has(node.id) && !node.metadata?.locked && !(node.parentId && nextSelected.has(node.parentId))).map((node) => node.id);
            const dragIds = new Set(nextSelected);
            currentNodes.forEach((node) => {
                if (nextSelected.has(node.id)) node.metadata?.batchChildIds?.forEach((childId) => dragIds.add(childId));
                if (nextSelected.has(node.id) && isFrameNode(node)) getFrameChildIds(node.id, currentNodes).forEach((childId) => dragIds.add(childId));
            });
            currentNodes.forEach((node) => {
                if (dragIds.has(node.id)) node.metadata?.batchChildIds?.forEach((childId) => dragIds.add(childId));
            });
            const initialSelectedNodes = currentNodes.filter((node) => dragIds.has(node.id) && !node.metadata?.locked).map((node) => ({ id: node.id, x: node.position.x, y: node.position.y }));
            if (!initialSelectedNodes.length) return;

            if ("pointerId" in event && event.pointerType === "touch") {
                event.preventDefault();
                event.currentTarget.setPointerCapture(event.pointerId);
                dragPointerIdRef.current = event.pointerId;
            } else dragPointerIdRef.current = null;

            frameDropIndexRef.current = buildCanvasFrameDropIndex(currentNodes);
            draggedNodesRef.current = currentNodes.filter((node) => dragIds.has(node.id) && !node.metadata?.locked);
            const draggedRenderNodeIds = initialSelectedNodes.map((item) => item.id);
            const draggedRenderNodeIdSet = new Set(draggedRenderNodeIds);
            dragRef.current = {
                isDraggingNode: true,
                hasMoved: false,
                openPanelOnClick: !isMultiSelectClick,
                startX: event.clientX,
                startY: event.clientY,
                startWorld: screenToCanvas(event.clientX, event.clientY),
                draggedNodeIds,
                draggedRenderNodeIds,
                draggedRenderNodeIdSet,
                initialSelectedNodes,
            };
            historyPausedRef.current = true;
            nodeDraggingRef.current = true;
            pendingNodeDragRef.current = { x: 0, y: 0 };
            alignmentContextRef.current = createNodeAlignmentContext(currentNodes, initialSelectedNodes);
            lastFrameDropCheckRef.current = 0;
            setIsNodeDragging(true);
            setDragPreview({ x: 0, y: 0, nodeIds: draggedRenderNodeIdSet });
            applyCanvasNodeDragPreview(containerRef.current, { x: 0, y: 0, nodeIds: draggedRenderNodeIdSet }, selectionBoundsElementRef.current);
        },
        [containerRef, historyPausedRef, nodesRef, onBatchConnectionTarget, onNodeBringToFront, onNodeClick, onNodeInteractionStart, screenToCanvas, selectedNodeIdsRef, setSelectedConnectionId, setSelectedNodeIds],
    );

    const renderDragPreview = useCallback(() => {
        const aligned = calculateNodeAlignment(alignmentContextRef.current, pendingNodeDragRef.current, 7 / viewportRef.current.k);
        const latest = aligned.offset;
        const now = performance.now();
        if (now - lastFrameDropCheckRef.current >= 100) {
            lastFrameDropCheckRef.current = now;
            const draggedNodeIds = new Set(dragRef.current.draggedNodeIds);
            setFrameDropTargetId(findFrameDropTargetFromIndex(frameDropIndexRef.current, draggedNodesRef.current, draggedNodeIds, latest));
        }
        applyCanvasNodeDragPreview(containerRef.current, { ...latest, nodeIds: dragRef.current.draggedRenderNodeIdSet, guides: aligned.guides }, selectionBoundsElementRef.current);
    }, [containerRef, viewportRef]);

    // 拖动节点时指针进入视口边缘区，画布朝该方向自动平移（越靠边越快），
    // 节点世界坐标随视口移动同步增长，松手落点与预览一致；多选拖动同样适用。
    const stopEdgePan = useCallback(() => {
        if (edgePanFrameRef.current) cancelAnimationFrame(edgePanFrameRef.current);
        edgePanFrameRef.current = null;
    }, []);

    const startEdgePan = useCallback(() => {
        if (edgePanFrameRef.current) return;
        const EDGE_THRESHOLD = 48;
        const MAX_EDGE_SPEED = 16;
        const tick = () => {
            edgePanFrameRef.current = null;
            const pointer = lastDragPointerRef.current;
            const container = containerRef.current;
            if (!dragRef.current.isDraggingNode || !dragRef.current.hasMoved || !pointer || !container) return;
            const rect = container.getBoundingClientRect();
            if (rect.width <= EDGE_THRESHOLD * 2 || rect.height <= EDGE_THRESHOLD * 2) return;
            const localX = pointer.x - rect.left;
            const localY = pointer.y - rect.top;
            const axisSpeed = (distanceToEdge: number) => Math.min(Math.max((EDGE_THRESHOLD - distanceToEdge) / EDGE_THRESHOLD, 0), 1.5) * MAX_EDGE_SPEED;
            const panX = axisSpeed(localX) - axisSpeed(rect.width - localX);
            const panY = axisSpeed(localY) - axisSpeed(rect.height - localY);
            if (panX === 0 && panY === 0) return;
            const current = viewportRef.current;
            const next = { x: current.x + panX, y: current.y + panY, k: current.k };
            viewportRef.current = next;
            edgePannedRef.current = true;
            applyCanvasLiveViewport(container, next);
            const world = screenToCanvas(pointer.x, pointer.y);
            pendingNodeDragRef.current = { x: world.x - dragRef.current.startWorld.x, y: world.y - dragRef.current.startWorld.y };
            renderDragPreview();
            edgePanFrameRef.current = requestAnimationFrame(tick);
        };
        edgePanFrameRef.current = requestAnimationFrame(tick);
    }, [containerRef, renderDragPreview, screenToCanvas, viewportRef]);

    const finishNodeDrag = useCallback(
        (clientX?: number, clientY?: number) => {
            if (dragFrameRef.current) {
                cancelAnimationFrame(dragFrameRef.current);
                dragFrameRef.current = null;
            }
            stopEdgePan();
            lastDragPointerRef.current = null;
            if (edgePannedRef.current) {
                edgePannedRef.current = false;
                onViewportChange?.({ ...viewportRef.current });
            }
            if (!dragRef.current.isDraggingNode) return;
            dragPointerIdRef.current = null;
            const shouldOpenPanelOnClick = dragRef.current.openPanelOnClick;
            const wasClick = shouldOpenPanelOnClick && !dragRef.current.hasMoved && dragRef.current.draggedNodeIds.length === 1;
            const clickedNodeId = dragRef.current.draggedNodeIds[0];
            const currentViewport = viewportRef.current;
            const world = clientX == null || clientY == null ? dragRef.current.startWorld : screenToCanvas(clientX, clientY);
            const rawOffset = { x: world.x - dragRef.current.startWorld.x, y: world.y - dragRef.current.startWorld.y };
            const initialPositions = dragRef.current.initialSelectedNodes;
            const initialById = new Map(initialPositions.map((item) => [item.id, item]));
            const { x: dx, y: dy } = calculateNodeAlignment(alignmentContextRef.current, rawOffset, 7 / currentViewport.k).offset;

            historyPausedRef.current = false;
            nodeDraggingRef.current = false;
            applyCanvasNodeDragPreview(containerRef.current, null);
            setIsNodeDragging(false);
            setDragPreview(null);
            if (dragRef.current.hasMoved) {
                const draggedNodeIds = new Set(dragRef.current.draggedNodeIds);
                const positioned =
                    clientX == null || clientY == null
                        ? nodesRef.current
                        : nodesRef.current.map((node) => {
                              const initial = initialById.get(node.id);
                              return initial ? { ...node, position: { x: initial.x + dx, y: initial.y + dy } } : node;
                          });
                const targetId = findFrameDropTargetFromIndex(frameDropIndexRef.current, draggedNodesRef.current, draggedNodeIds, { x: dx, y: dy });
                const target = targetId ? positioned.find((node) => node.id === targetId) : undefined;
                const linkedFolder = target?.metadata?.folder?.assetFolderId ? target : undefined;
                // 素材库文件夹只建立归档关系，不把画布节点变成其本地子节点。
                setNodes(linkedFolder ? positioned : applyFrameDrop(positioned, draggedNodeIds, targetId));
                if (linkedFolder)
                    onLinkedFolderDrop?.(
                        linkedFolder,
                        positioned.filter((node) => draggedNodeIds.has(node.id)),
                    );
                if (clickedNodeId) onNodeDragEnd?.(clickedNodeId);
            }
            setFrameDropTargetId(null);
            alignmentContextRef.current = null;
            draggedNodesRef.current = [];
            dragRef.current = { ...EMPTY_DRAG_STATE };
            if (wasClick && clickedNodeId) {
                const clickedNode = nodesRef.current.find((node) => node.id === clickedNodeId);
                if (clickedNode) onNodeClick(clickedNode);
            }
        },
        [historyPausedRef, nodesRef, onLinkedFolderDrop, onNodeClick, onNodeDragEnd, onViewportChange, screenToCanvas, setNodes, stopEdgePan, viewportRef],
    );

    const handleNodeDragMove = useCallback(
        (event: MouseEvent | PointerEvent) => {
            if (!dragRef.current.isDraggingNode) return;
            if (dragPointerIdRef.current !== null && (!("pointerId" in event) || event.pointerId !== dragPointerIdRef.current)) return;
            // 拖动中缩放不能重新缩放已走过的屏幕位移；抓取点始终以画布坐标为基准。
            lastDragPointerRef.current = { x: event.clientX, y: event.clientY };
            const world = screenToCanvas(event.clientX, event.clientY);
            pendingNodeDragRef.current = { x: world.x - dragRef.current.startWorld.x, y: world.y - dragRef.current.startWorld.y };
            if (Math.abs(event.clientX - dragRef.current.startX) > 3 || Math.abs(event.clientY - dragRef.current.startY) > 3) dragRef.current.hasMoved = true;
            if (dragRef.current.hasMoved) startEdgePan();
            // 点击时指针常有 1~3px 抖动；未越过拖动阈值前不预览位移，否则对齐吸附会把节点
            // 临时拉偏最多 7px，松手判定为点击后又弹回原位，表现为“点一下左右抖动”。
            if (!dragRef.current.hasMoved) return;
            if (dragFrameRef.current) return;
            dragFrameRef.current = requestAnimationFrame(() => {
                dragFrameRef.current = null;
                renderDragPreview();
            });
        },
        [renderDragPreview, screenToCanvas, startEdgePan],
    );

    const updateSelectionPreview = useCallback(
        (world: Position, commit: boolean) => {
            let gesture = selectionGestureRef.current;
            if (gesture.phase === "idle") return false;
            let selection = gesture.selection;
            if (gesture.phase === "pending") {
                const threshold = 4 / viewportRef.current.k;
                if (Math.hypot(world.x - selection.startWorldX, world.y - selection.startWorldY) < threshold) return false;
                selection = { ...selection, currentWorldX: world.x, currentWorldY: world.y, hitMode: resolveCanvasSelectionHitMode(selection.startWorldX, world.x) };
                gesture = { phase: "selecting", initialSelection: gesture.initialSelection, selection };
                selectionGestureRef.current = gesture;
                // React only learns that a gesture exists. All subsequent geometry
                // and node feedback stays outside React until pointer-up.
                setSelectionBox(selection);
            }
            const bounds = createCanvasSelectionBounds(selection.startWorldX, selection.startWorldY, world.x, world.y);
            selection = { ...selection, currentWorldX: world.x, currentWorldY: world.y, hitMode: resolveCanvasSelectionHitMode(selection.startWorldX, world.x) };
            selectionGestureRef.current = { phase: "selecting", initialSelection: gesture.initialSelection, selection };
            applyCanvasSelectionPreview(containerRef.current, selection);
            const queryBounds = { ...bounds, right: Math.max(bounds.right, bounds.left + 0.01), bottom: Math.max(bounds.bottom, bounds.top + 0.01) };
            const hitNodeIds = new Set(
                selectionSpatialIndexCacheRef.current
                    .get(nodesRef.current)
                    .query(queryBounds)
                    .filter((node) => canvasSelectionHitsBounds(queryBounds, canvasNodeBounds(node), selection.hitMode))
                    .map((node) => node.id),
            );
            applyCanvasNodeSelectionPreview(containerRef.current, resolveCanvasSelectionPreviewDelta(gesture.initialSelection, hitNodeIds, selection.strategy));
            if (!commit) return true;
            const nextSelected = applyCanvasSelectionStrategy(gesture.initialSelection, hitNodeIds, selection.strategy);
            if (!sameStringSet(nextSelected, selectedNodeIdsRef.current)) {
                selectedNodeIdsRef.current = nextSelected;
                setSelectedNodeIds(nextSelected);
            }
            return true;
        },
        [containerRef, nodesRef, selectedNodeIdsRef, setSelectedNodeIds, viewportRef],
    );

    const handlePointerMove = useCallback(
        (event: PointerEvent) => {
            if (dragRef.current.isDraggingNode) {
                handleNodeDragMove(event);
                return;
            }
            const currentGesture = selectionGestureRef.current;
            if (currentGesture.phase === "idle") return;
            pendingSelectionPointRef.current = screenToCanvas(event.clientX, event.clientY);
            if (selectionFrameRef.current) return;
            selectionFrameRef.current = requestAnimationFrame(() => {
                selectionFrameRef.current = null;
                const world = pendingSelectionPointRef.current;
                if (world) updateSelectionPreview(world, false);
            });
        },
        [handleNodeDragMove, screenToCanvas, updateSelectionPreview],
    );

    const finishSelection = useCallback(
        (clientX: number, clientY: number) => {
            const gesture = selectionGestureRef.current;
            const hadPendingSelection = gesture.phase !== "idle";
            const strategy = gesture.phase === "idle" ? null : gesture.selection.strategy;
            if (selectionFrameRef.current) cancelAnimationFrame(selectionFrameRef.current);
            selectionFrameRef.current = null;
            const wasSelection = hadPendingSelection && updateSelectionPreview(screenToCanvas(clientX, clientY), true);
            resetSelectionBox();
            if (hadPendingSelection && !wasSelection && strategy === "replace") deselectCanvas();
        },
        [deselectCanvas, resetSelectionBox, screenToCanvas, updateSelectionPreview],
    );

    // 重渲染只更新回调，不能拆掉进行中的手势监听并清除 iframe 保护层 / 待执行帧。
    const gestureHandlersRef = useRef({ finishNodeDrag, finishSelection, cancelSelectionBox, handleNodeDragMove, handlePointerMove });
    useEffect(() => {
        gestureHandlersRef.current = { finishNodeDrag, finishSelection, cancelSelectionBox, handleNodeDragMove, handlePointerMove };
    });

    useEffect(() => {
        const handleMouseUp = (event: MouseEvent) => {
            if (dragPointerIdRef.current !== null) return;
            gestureHandlersRef.current.finishNodeDrag(event.clientX, event.clientY);
        };
        const handlePointerUp = (event: PointerEvent) => {
            if (dragPointerIdRef.current !== null && event.pointerId !== dragPointerIdRef.current) return;
            gestureHandlersRef.current.finishNodeDrag(event.clientX, event.clientY);
            gestureHandlersRef.current.finishSelection(event.clientX, event.clientY);
        };
        const cancel = () => {
            dragRef.current.openPanelOnClick = false;
            gestureHandlersRef.current.finishNodeDrag();
            gestureHandlersRef.current.cancelSelectionBox();
        };
        const onMouseMove = (event: MouseEvent) => gestureHandlersRef.current.handleNodeDragMove(event);
        const onPointerMove = (event: PointerEvent) => gestureHandlersRef.current.handlePointerMove(event);
        const onPointerDown = (event: PointerEvent) => {
            if (event.pointerType === "touch" && !event.isPrimary && dragPointerIdRef.current !== null) cancel();
        };
        window.addEventListener("mousemove", onMouseMove);
        window.addEventListener("mouseup", handleMouseUp);
        window.addEventListener("pointermove", onPointerMove);
        window.addEventListener("pointerdown", onPointerDown, true);
        window.addEventListener("pointerup", handlePointerUp);
        window.addEventListener("pointercancel", cancel);
        window.addEventListener("blur", cancel);
        return () => {
            if (dragFrameRef.current) cancelAnimationFrame(dragFrameRef.current);
            if (edgePanFrameRef.current) cancelAnimationFrame(edgePanFrameRef.current);
            if (selectionFrameRef.current) cancelAnimationFrame(selectionFrameRef.current);
            applyCanvasNodeDragPreview(containerRef.current, null);
            window.removeEventListener("mousemove", onMouseMove);
            window.removeEventListener("mouseup", handleMouseUp);
            window.removeEventListener("pointermove", onPointerMove);
            window.removeEventListener("pointerdown", onPointerDown, true);
            window.removeEventListener("pointerup", handlePointerUp);
            window.removeEventListener("pointercancel", cancel);
            window.removeEventListener("blur", cancel);
        };
    }, [containerRef]);

    return {
        cancelSelectionBox,
        deselectCanvas,
        dragPreview,
        frameDropTargetId,
        handleCanvasMouseDown,
        handleNodeMouseDown,
        isNodeDragging,
        nodeDraggingRef,
        selectionBoundsElementRef,
        selectionBox,
    };
}
