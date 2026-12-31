import { translate } from "@/i18n";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type Dispatch, type RefObject, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type SetStateAction } from "react";
import { App } from "antd";
import { nanoid } from "nanoid";
import { CANVAS_CONNECTION_DRAG_THRESHOLD, CANVAS_CONNECTION_PORT_RADIUS, CANVAS_CONNECTION_RELEASE_DISTANCE } from "@/lib/canvas/canvas-connection-geometry";
import { latchCanvasConnectionApproach, type CanvasConnectionApproach } from "@/lib/canvas/canvas-connection-tilt";
import { findNearestReferenceChip, readReferenceChipTarget } from "@/lib/canvas/canvas-reference-chip";

import type { PendingConnectionCreate } from "@/components/canvas/canvas-workspace-overlays";
import { getNodeSpec } from "@/constant/canvas";
import { batchCellSourcesError, batchConnectionRejectReason, batchSourceRestriction, buildBatchConnectionCreateRequest, hasBatchConnectionCandidate, planBatchConnections, type CanvasBatchConnectionPreview } from "@/lib/canvas/canvas-batch-connection";
import { batchCellConnectionError, batchCellHandle, parseBatchCellHandle, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import { connectedNodeCenterFromEdgeDrop, resolveNonOverlappingConnectedNodePosition } from "@/lib/canvas/canvas-connected-node-placement";
import { canvasConnectionError, connectionInputSummary } from "@/lib/canvas/canvas-connection-policy";
import { resolveCanvasConnectionTarget, type CanvasConnectionDropTarget as ConnectionDropTarget } from "@/lib/canvas/canvas-connection-hit";
import { CANVAS_WHEEL_POPUP_SELECTOR } from "@/lib/canvas/canvas-wheel-intent";
import { useCanvasEdgePan } from "./use-canvas-edge-pan";
import { audioModelForConnectionInput } from "@/lib/model-selection";
import { attachNodeToStoryboardRow, createCanvasNode, normalizeConnection, storyboardRowMediaDraft } from "@/lib/canvas/canvas-project-domain";
import { canvasImageNodeDimensions } from "@/lib/canvas/canvas-reference-image-size";
import { imageNodeSizeFromRatio } from "@/lib/canvas/canvas-node-size";
import { createCanvasDrawingFromImage } from "@/lib/canvas/canvas-drawing-storage";
import { isDrawingEngineAvailable, type CanvasDrawingEngine } from "@/lib/canvas/canvas-drawing-engine";
import { normalizeRunningHubCapability, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata, type ConnectionHandle, type ContextMenuState, type Position, type ViewportTransform } from "@/types/canvas";
import { workflowProviderPluginEnabled } from "@/lib/plugins/builtin/workflows";
import { usePluginStore } from "@/stores/use-plugin-store";

type UseCanvasConnectionControllerOptions = {
    projectId: string;
    config: AiConfig;
    defaultDrawingEngine: CanvasDrawingEngine;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    containerRef: RefObject<HTMLDivElement | null>;
    viewportRef: { current: ViewportTransform };
    /** 拖连线到边缘自动平移后，在松手/取消时提交最终视口。 */
    onViewportChange?: (viewport: ViewportTransform) => void;
    scriptScrollTopById: Record<string, number>;
    batchScrollById?: Record<string, BatchScroll>;
    screenToCanvas: (clientX: number, clientY: number) => Position;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setDrawingNodeId: Dispatch<SetStateAction<string | null>>;
    onReplaceReference?: (targetNodeId: string, oldReference: { id: string; nodeId?: string; label?: string; title?: string }, sourceNodeId: string) => void;
    onBatchCellConnect?: (tableId: string, rowId: string, columnId: string, sourceId: string) => void;
};

type ConnectionReplaceHover = {
    targetNodeId: string;
    referenceLabel: string;
    clientX: number;
    clientY: number;
};

type BatchConnectionDropTarget = ConnectionDropTarget;
const CONNECTION_POPUP_SELECTOR = `${CANVAS_WHEEL_POPUP_SELECTOR},[data-connection-create-menu]`;
type ConnectionPointerSession = {
    pointerId: number;
    current: ConnectionHandle;
    start: Position;
    last: { x: number; y: number; inside: boolean };
    moved: boolean;
};

// 松手后没有 click 到来时（指针移出窗口、触摸的 click 来得晚）守卫最多保留这么久。
const BATCH_PRESS_GUARD_MS = 500;
const NODE_STATUS_IDLE = "idle" as const;

function selectRunningHubWorkflow(config: AiConfig) {
    const capability = normalizeRunningHubCapability(config.runningHub.capability);
    return (
        config.runningHub.workflows.find((item) => item.workflowId.trim() === config.runningHub.workflowId.trim() && (item.kind === "app" ? "app" : "workflow") === config.runningHub.selectedKind) ||
        config.runningHub.workflows.find((item) => normalizeRunningHubCapability(item.capability, capability) === capability) ||
        config.runningHub.workflows[0]
    );
}

type StoryboardRow = NonNullable<NonNullable<CanvasNodeMetadata["storyboard"]>["rows"]>[number];
type ConnectedNodeType = CanvasNodeType.Image | CanvasNodeType.Text | CanvasNodeType.Script | CanvasNodeType.BatchTable | CanvasNodeType.Video | CanvasNodeType.Audio | CanvasNodeType.Drawing | CanvasNodeType.Config | CanvasNodeType.MediaConversion;

type ConnectedNodeMetadataContext = {
    nodeType: ConnectedNodeType;
    selectedWorkflowProvider?: "runninghub";
    workflowCapability: ReturnType<typeof normalizeRunningHubCapability>;
    runningHubWorkflow?: ReturnType<typeof selectRunningHubWorkflow>;
    defaultDrawingEngine: CanvasDrawingEngine;
    scriptPrompt: string;
    storyboardRow?: StoryboardRow;
    videoDraft?: ReturnType<typeof storyboardRowMediaDraft>;
};

function connectedNodeMetadata({ nodeType, selectedWorkflowProvider, workflowCapability, runningHubWorkflow, defaultDrawingEngine, scriptPrompt, storyboardRow, videoDraft }: ConnectedNodeMetadataContext): CanvasNodeMetadata | undefined {
    if (nodeType === CanvasNodeType.Config) {
        return {
            generationMode: selectedWorkflowProvider ? (workflowCapability === "video" ? ("video" as const) : workflowCapability === "audio" ? ("audio" as const) : ("image" as const)) : ("image" as const),
            workflowProvider: selectedWorkflowProvider || "model",
            status: NODE_STATUS_IDLE,
            ...(selectedWorkflowProvider === "runninghub"
                ? {
                      workflowTitle: translate("canvasPage.connection.runningHubWorkflow"),
                      ...(runningHubWorkflow ? { runningHubWorkflowId: runningHubWorkflow.workflowId, runningHubWorkflowKind: runningHubWorkflow.kind === "app" ? ("app" as const) : ("workflow" as const) } : {}),
                  }
                : {}),
        };
    }
    if (nodeType === CanvasNodeType.Drawing) return { drawingEngine: defaultDrawingEngine };
    if (nodeType === CanvasNodeType.Script && scriptPrompt) return { prompt: scriptPrompt, composerContent: scriptPrompt };
    if (storyboardRow && videoDraft) {
        return {
            ...videoDraft,
            composerContent: videoDraft.prompt,
            generationMode: "video" as const,
            videoEditOperation: "text_to_video" as const,
            workflowKind: "shot" as const,
            workflowTitle: translate("canvasPage.storyboard.shotVideoWorkflow", { shot: storyboardRow.shotNumber }),
            shotIndex: storyboardRow.shotNumber,
            seconds: String(storyboardRow.durationSeconds),
            status: NODE_STATUS_IDLE,
        };
    }
    return undefined;
}

export function useCanvasConnectionController({
    projectId,
    config,
    defaultDrawingEngine,
    nodesRef,
    connectionsRef,
    containerRef,
    viewportRef,
    onViewportChange,
    scriptScrollTopById,
    batchScrollById,
    screenToCanvas,
    setNodes,
    setConnections,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setDialogNodeId,
    setDrawingNodeId,
    onReplaceReference,
    onBatchCellConnect,
}: UseCanvasConnectionControllerOptions) {
    const { message } = App.useApp();
    const tldrawLicenseKey = useUserStore((state) => state.drawingEngine.tldrawLicenseKey);
    const runtimeStatuses = usePluginStore((state) => state.runtimeStatuses);
    const [connectingParams, setConnectingParams] = useState<ConnectionHandle | null>(null);
    const [connectionTargetNodeId, setConnectionTargetNodeId] = useState<string | null>(null);
    const [connectionApproach, setConnectionApproach] = useState<CanvasConnectionApproach>(null);
    const [connectionReplaceHover, setConnectionReplaceHover] = useState<ConnectionReplaceHover | null>(null);
    const [pendingConnectionCreate, setPendingConnectionCreate] = useState<PendingConnectionCreate | null>(null);
    const [batchConnectionPreview, setBatchConnectionPreview] = useState<CanvasBatchConnectionPreview | null>(null);
    const [mouseWorld, setMouseWorld] = useState<Position>({ x: 0, y: 0 });
    const connectingParamsRef = useRef(connectingParams);
    const connectingPointerIdRef = useRef<number | null>(null);
    const connectingPointerStartRef = useRef<Position | null>(null);
    const connectionSessionRef = useRef<ConnectionPointerSession | null>(null);
    const pendingConnectionCreateRef = useRef(pendingConnectionCreate);
    const batchConnectionPreviewRef = useRef<CanvasBatchConnectionPreview | null>(null);
    const batchConnectionPointerIdRef = useRef<number | null>(null);
    const batchConnectionPointerStartRef = useRef<Position | null>(null);
    const lastConnectionPointerRef = useRef<Position | null>(null);
    const pointerMoveFrameRef = useRef<number | null>(null);
    const latestPointerMoveRef = useRef<PointerEvent | null>(null);
    const hoveredReplaceElRef = useRef<HTMLElement | null>(null);
    // 按钮入口的按下被接管后，同一次操作随后的鼠标事件和 click 由它吞掉。
    const batchPressGuardRef = useRef<{ pointerId: number; timer: number | null } | null>(null);

    const releaseBatchPressGuard = useCallback(() => {
        const guard = batchPressGuardRef.current;
        if (!guard) return;
        if (guard.timer !== null) window.clearTimeout(guard.timer);
        batchPressGuardRef.current = null;
    }, []);

    const updateConnectionReplaceHover = useCallback((element: HTMLElement | null, clientX = 0, clientY = 0) => {
        if (hoveredReplaceElRef.current === element) {
            if (element) {
                setConnectionReplaceHover((prev) => (prev ? { ...prev, clientX, clientY } : null));
            }
            return;
        }
        if (hoveredReplaceElRef.current) {
            hoveredReplaceElRef.current.removeAttribute("data-connection-hover-replace");
        }
        hoveredReplaceElRef.current = element;
        if (element) {
            element.setAttribute("data-connection-hover-replace", "true");
            const targetNodeId = element.getAttribute("data-target-node-id") || "";
            const referenceLabel = element.getAttribute("data-reference-label") || translate("canvasPage.connection.referenceImage");
            setConnectionReplaceHover({ targetNodeId, referenceLabel, clientX, clientY });
        } else {
            setConnectionReplaceHover(null);
        }
    }, []);

    useLayoutEffect(() => {
        connectingParamsRef.current = connectingParams;
        pendingConnectionCreateRef.current = pendingConnectionCreate;
    }, [connectingParams, pendingConnectionCreate]);

    const updateBatchConnectionPreview = useCallback((next: CanvasBatchConnectionPreview | null) => {
        batchConnectionPreviewRef.current = next;
        setBatchConnectionPreview(next);
        setConnectionApproach((previous) => latchCanvasConnectionApproach(previous, next && next.status !== "invalid" ? next.targetNodeId : null, next?.mouseWorld || { x: 0, y: 0 }));
    }, []);

    const clearBatchConnection = useCallback(() => {
        batchConnectionPointerIdRef.current = null;
        batchConnectionPointerStartRef.current = null;
        updateBatchConnectionPreview(null);
    }, [updateBatchConnectionPreview]);

    const setConnecting = useCallback(
        (next: ConnectionHandle | null) => {
            connectingParamsRef.current = next;
            setConnectingParams(next);
            if (!next) {
                updateConnectionReplaceHover(null);
                setConnectionApproach(null);
                connectingPointerIdRef.current = null;
                connectingPointerStartRef.current = null;
                connectionSessionRef.current = null;
                setConnectionTargetNodeId(null);
            }
        },
        [updateConnectionReplaceHover],
    );

    const closeConnectionCreateMenu = useCallback(() => {
        pendingConnectionCreateRef.current = null;
        setPendingConnectionCreate(null);
    }, []);

    const cancelPendingConnectionCreate = useCallback(() => {
        closeConnectionCreateMenu();
        setConnecting(null);
        clearBatchConnection();
    }, [clearBatchConnection, closeConnectionCreateMenu, setConnecting]);

    const previewBatchConnection = useCallback(
        (sourceNodeIds: string[], targetNodeId: string | null, targetHandleId: string | undefined, targetAnchorRatio: number | undefined, mouseWorld: Position) => {
            const plan = targetNodeId ? planBatchConnections({ sourceNodeIds, targetNodeId, targetHandleId, targetAnchorRatio, nodes: nodesRef.current, connections: connectionsRef.current, config }) : null;
            const eligibleSourceCount = eligibleBatchSourceIds(sourceNodeIds, nodesRef.current).length;
            const status = !targetNodeId || !plan ? "idle" : plan.connections.length === eligibleSourceCount ? "valid" : plan.connections.length ? "partial" : "invalid";
            updateBatchConnectionPreview({ sourceNodeIds, targetNodeId, targetHandleId, targetAnchorRatio, mouseWorld, status });
            return plan;
        },
        [config, connectionsRef, nodesRef, updateBatchConnectionPreview],
    );

    const commitBatchConnection = useCallback(
        (sourceNodeIds: string[], targetNodeId: string, targetHandleId?: string, targetAnchorRatio?: number) => {
            const plan = planBatchConnections({ sourceNodeIds, targetNodeId, targetHandleId, targetAnchorRatio, nodes: nodesRef.current, connections: connectionsRef.current, config });
            const cell = parseBatchCellHandle(targetHandleId);
            if (cell) {
                const error = batchCellSourcesError(nodesRef.current, sourceNodeIds, targetNodeId, targetHandleId);
                if (error) message.warning(error);
                else onBatchCellConnect?.(targetNodeId, cell.rowId, cell.columnId, sourceNodeIds[0]);
                return plan;
            }
            if (!plan.connections.length) {
                const reason = plan.skipped[0]?.reason || translate("canvasPage.connection.noConnections");
                message.warning(reason);
                return plan;
            }
            setNodes((currentNodes) => plan.connections.reduce((current, connection) => attachNodeToStoryboardRow(current, connection), currentNodes));
            setConnections((currentConnections) => [...currentConnections, ...plan.connections]);
            setContextMenu(null);
            const skippedCount = plan.skipped.length;
            const duplicateCount = plan.duplicates.length;
            const suffix = skippedCount || duplicateCount ? translate("canvasPage.connection.skippedSuffix", { count: skippedCount + duplicateCount }) : "";
            if (skippedCount) message.warning(translate("canvasPage.connection.connectedWithReason", { count: plan.connected.length, suffix, reason: plan.skipped[0].reason }));
            else message.success(translate("canvasPage.connection.connected", { count: plan.connected.length, suffix }));
            return plan;
        },
        [config, connectionsRef, message, nodesRef, onBatchCellConnect, setConnections, setContextMenu, setNodes],
    );

    const connectNodes = useCallback(
        (current: ConnectionHandle, targetNodeId: string, targetHandleId?: string, targetAnchorRatio?: number) => {
            if (current.nodeId === targetNodeId) return;
            const connection = normalizeConnection(current.nodeId, targetNodeId, nodesRef.current, current.handleType);
            if (!connection) {
                message.warning(translate("canvasPage.connection.configToConfig"));
                return;
            }
            const { fromNodeId, toNodeId } = connection;
            const fromHandleId = fromNodeId === current.nodeId ? current.handleId : targetHandleId;
            const toHandleId = toNodeId === current.nodeId ? current.handleId : targetHandleId;
            const fromAnchorRatio = fromNodeId === current.nodeId ? current.anchorRatio : targetAnchorRatio;
            const toAnchorRatio = toNodeId === current.nodeId ? current.anchorRatio : targetAnchorRatio;
            const cell = parseBatchCellHandle(toHandleId);
            if (cell) {
                const error = batchCellConnectionError(nodesRef.current, fromNodeId, toNodeId, toHandleId);
                if (error) message.warning(error);
                else onBatchCellConnect?.(toNodeId, cell.rowId, cell.columnId, fromNodeId);
                setContextMenu(null);
                return;
            }
            const policyError = canvasConnectionError(config, nodesRef.current, connectionsRef.current, { fromNodeId, toNodeId });
            if (policyError) {
                message.warning(policyError);
                return;
            }
            const exists = connectionsRef.current.find((item) => item.fromNodeId === fromNodeId && item.toNodeId === toNodeId && item.fromHandleId === fromHandleId && item.toHandleId === toHandleId);
            if (exists) {
                setConnections((currentConnections) => currentConnections.map((item) => (item.id === exists.id ? { ...item, fromAnchorRatio, toAnchorRatio } : item)));
            } else {
                setConnections((currentConnections) => [...currentConnections, { id: `conn-${Date.now()}`, fromNodeId, toNodeId, fromHandleId, toHandleId, fromAnchorRatio, toAnchorRatio }]);
                setNodes((currentNodes) => attachNodeToStoryboardRow(currentNodes, { fromNodeId, toNodeId, fromHandleId, toHandleId }));
            }
            setContextMenu(null);
        },
        [config, connectionsRef, message, nodesRef, onBatchCellConnect, setConnections, setContextMenu, setNodes],
    );

    const createConnectedNode = useCallback(
        async (
            type: CanvasNodeType.Image | CanvasNodeType.Text | CanvasNodeType.Script | CanvasNodeType.BatchTable | CanvasNodeType.Video | CanvasNodeType.Audio | CanvasNodeType.Drawing | CanvasNodeType.Config | CanvasNodeType.MediaConversion,
            pending: PendingConnectionCreate,
            workflowProvider?: "runninghub",
        ) => {
            const nodeType = type;
            if (nodeType === CanvasNodeType.Drawing && !isDrawingEngineAvailable(defaultDrawingEngine, tldrawLicenseKey)) {
                message.error(translate("canvasPage.connection.tldrawLicenseMissing"));
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            const batchSourceNodeIds = pending.batchSourceNodeIds?.length ? Array.from(new Set(pending.batchSourceNodeIds)) : [];
            const batchSourceNodes = batchSourceNodeIds.map((nodeId) => nodesRef.current.find((node) => node.id === nodeId)).filter((node): node is CanvasNodeData => Boolean(node));
            const connectionNode = nodesRef.current.find((node) => node.id === pending.connection.nodeId);
            const storyboardRows = connectionNode?.type === CanvasNodeType.Script ? connectionNode.metadata?.storyboard?.rows || [] : [];
            const storyboardRow = !batchSourceNodeIds.length && nodeType === CanvasNodeType.Video ? storyboardRows.find((row) => `row:${row.id}` === pending.connection.handleId) : undefined;
            const videoDraft = storyboardRow ? storyboardRowMediaDraft(storyboardRow, storyboardRows, "video") : undefined;
            const sourceNode = pending.connection.handleType === "source" ? connectionNode : undefined;
            const batchScriptPrompt = batchSourceNodes
                .filter((node) => node.type === CanvasNodeType.Text)
                .map((node) => (node.metadata?.content || node.metadata?.prompt || "").trim())
                .filter(Boolean)
                .join("\n\n");
            const scriptPrompt = nodeType === CanvasNodeType.Script ? (batchSourceNodeIds.length ? batchScriptPrompt : sourceNode?.type === CanvasNodeType.Text ? (sourceNode.metadata?.content || sourceNode.metadata?.prompt || "").trim() : "") : "";
            const selectedWorkflowProvider = nodeType === CanvasNodeType.Config ? workflowProvider || (workflowProviderPluginEnabled(runtimeStatuses, "runninghub") ? "runninghub" : undefined) : undefined;
            if (selectedWorkflowProvider && !workflowProviderPluginEnabled(runtimeStatuses, selectedWorkflowProvider)) {
                message.error(translate("canvasPage.connection.runningHubDisabled"));
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            const runningHubWorkflow = selectedWorkflowProvider === "runninghub" ? selectRunningHubWorkflow(config) : undefined;
            const workflowCapability = normalizeRunningHubCapability(runningHubWorkflow?.capability, normalizeRunningHubCapability(config.runningHub.capability));
            const metadata = connectedNodeMetadata({
                nodeType,
                selectedWorkflowProvider,
                workflowCapability,
                runningHubWorkflow,
                defaultDrawingEngine,
                scriptPrompt,
                storyboardRow,
                videoDraft,
            });
            const sourceNodeForQuickCreate = pending.quick ? nodesRef.current.find((node) => node.id === pending.connection.nodeId) : undefined;
            const spec = getNodeSpec(nodeType);
            const anchorY = sourceNodeForQuickCreate ? sourceNodeForQuickCreate.position.y + sourceNodeForQuickCreate.height * (pending.connection.anchorRatio ?? 0.5) : pending.position.y;
            const position = sourceNodeForQuickCreate
                ? {
                      x: pending.connection.handleType === "source" ? sourceNodeForQuickCreate.position.x + sourceNodeForQuickCreate.width + 96 + spec.width / 2 : sourceNodeForQuickCreate.position.x - 96 - spec.width / 2,
                      y: anchorY,
                  }
                : batchSourceNodeIds.length
                  ? pending.position
                  : connectedNodeCenterFromEdgeDrop(pending.position, spec, pending.connection.handleType);
            const newNode = createCanvasNode(nodeType, position, metadata);
            // 从图片拖出的新图片节点按来源比例占位；生成时未选尺寸也按这张参考图的比例。
            const referenceSize = nodeType === CanvasNodeType.Image && !batchSourceNodeIds.length ? canvasImageNodeDimensions(sourceNode) : undefined;
            const referenceNodeSize = referenceSize ? imageNodeSizeFromRatio(`${referenceSize.width}:${referenceSize.height}`) : null;
            if (referenceNodeSize) {
                // 新节点在来源右侧，保持靠近来源的左边缘和垂直中心。
                newNode.position = { x: newNode.position.x, y: newNode.position.y + newNode.height / 2 - referenceNodeSize.height / 2 };
                newNode.width = referenceNodeSize.width;
                newNode.height = referenceNodeSize.height;
            }
            newNode.position = resolveNonOverlappingConnectedNodePosition(newNode, nodesRef.current);
            if (nodeType === CanvasNodeType.Audio) {
                const probe = normalizeConnection(pending.connection.nodeId, newNode.id, [...nodesRef.current, newNode], pending.connection.handleType);
                const input = probe ? connectionInputSummary(newNode.id, [...nodesRef.current, newNode], connectionsRef.current, probe) : undefined;
                const model = input ? audioModelForConnectionInput(config, input) : audioModelForConnectionInput(config, { textCount: 0, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 });
                if (model) newNode.metadata = { ...newNode.metadata, model, generationMode: "audio" };
            }
            if (nodeType === CanvasNodeType.Config && selectedWorkflowProvider) newNode.title = translate("canvasPage.connection.runningHubWorkflow");
            if (storyboardRow) newNode.title = translate("canvasPage.storyboard.shotVideoTitle", { shot: storyboardRow.shotNumber });
            if (batchSourceNodeIds.length && nodeType === CanvasNodeType.Drawing) {
                message.error(translate("canvasPage.connection.batchNoDrawing"));
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            const batchPlan = batchSourceNodeIds.length
                ? planBatchConnections({ sourceNodeIds: batchSourceNodeIds, targetNodeId: newNode.id, nodes: [...nodesRef.current, newNode], connections: connectionsRef.current, config, allowCapacityOverflow: true })
                : null;
            if (batchPlan) {
                if (!batchPlan.connections.length) {
                    const detail = batchPlan.skipped
                        .slice(0, 3)
                        .map((item) => item.reason)
                        .join("；");
                    message.warning(detail ? translate("canvasPage.connection.noConnectionsWithReason", { reason: detail }) : translate("canvasPage.connection.noConnections"));
                    closeConnectionCreateMenu();
                    setConnecting(null);
                    return;
                }
                const nextConnections = [...connectionsRef.current, ...batchPlan.connections];
                const nextNodes = batchPlan.connections.reduce((currentNodes, connection) => attachNodeToStoryboardRow(currentNodes, connection), [...nodesRef.current, newNode]);
                nodesRef.current = nextNodes;
                connectionsRef.current = nextConnections;
                setNodes(nextNodes);
                setConnections(nextConnections);
                setSelectedNodeIds(new Set([newNode.id]));
                setSelectedConnectionId(null);
                if (nodeType === CanvasNodeType.Script) setDialogNodeId(null);
                else if (nodeType !== CanvasNodeType.Text && nodeType !== CanvasNodeType.BatchTable && nodeType !== CanvasNodeType.Audio && nodeType !== CanvasNodeType.MediaConversion) setDialogNodeId(newNode.id);
                const skippedCount = batchPlan.skipped.length;
                const duplicateCount = batchPlan.duplicates.length;
                const suffix = skippedCount || duplicateCount ? translate("canvasPage.connection.skippedSuffix", { count: skippedCount + duplicateCount }) : "";
                if (skippedCount) message.warning(translate("canvasPage.connection.createdConnectedWithReason", { count: batchPlan.connections.length, suffix, reason: batchPlan.skipped[0].reason }));
                else message.success(translate("canvasPage.connection.createdConnected", { count: batchPlan.connections.length, suffix }));
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            const connection = normalizeConnection(pending.connection.nodeId, newNode.id, [...nodesRef.current, newNode], pending.connection.handleType);
            if (!connection) {
                message.warning(translate("canvasPage.connection.cannotConnect"));
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            const policyError = canvasConnectionError(config, [...nodesRef.current, newNode], connectionsRef.current, connection);
            if (policyError) {
                message.warning(policyError);
                closeConnectionCreateMenu();
                setConnecting(null);
                return;
            }
            if (nodeType === CanvasNodeType.Drawing) {
                const drawingSourceNode = nodesRef.current.find((node) => node.id === pending.connection.nodeId);
                const sourceUrl = drawingSourceNode?.type === CanvasNodeType.Image ? drawingSourceNode.metadata?.content : "";
                if (pending.connection.handleType !== "source" || !drawingSourceNode || !sourceUrl || !newNode.metadata?.drawingId) {
                    message.error(translate("canvasPage.connection.drawingNeedsImage"));
                    closeConnectionCreateMenu();
                    setConnecting(null);
                    return;
                }
                closeConnectionCreateMenu();
                setConnecting(null);
                try {
                    const saved = await createCanvasDrawingFromImage(projectId, newNode.metadata.drawingId, defaultDrawingEngine, {
                        url: sourceUrl,
                        storageKey: drawingSourceNode.metadata?.storageKey,
                        name: drawingSourceNode.title || translate("canvasPage.connection.sourceImage"),
                        mimeType: drawingSourceNode.metadata?.mimeType,
                    });
                    newNode.title = translate("canvasPage.connection.drawingTitle", { title: drawingSourceNode.title || translate("canvasPage.common.image") });
                    newNode.metadata = {
                        ...newNode.metadata,
                        drawingEngine: saved.engine,
                        drawingRevision: saved.revision,
                        drawingUpdatedAt: saved.updatedAt,
                        drawingShapeCount: saved.shapeCount,
                        drawingPageCount: saved.pageCount,
                    };
                } catch (error) {
                    message.error(error instanceof Error ? translate("canvasPage.connection.drawingFailedWithReason", { error: error.message }) : translate("canvasPage.connection.drawingFailed"));
                    return;
                }
            }
            const fromHandleId = connection.fromNodeId === pending.connection.nodeId ? pending.connection.handleId : undefined;
            const toHandleId = connection.toNodeId === pending.connection.nodeId ? pending.connection.handleId : undefined;
            const fromAnchorRatio = connection.fromNodeId === pending.connection.nodeId ? pending.connection.anchorRatio : 0.5;
            const toAnchorRatio = connection.toNodeId === pending.connection.nodeId ? pending.connection.anchorRatio : 0.5;
            const connected = { ...connection, fromHandleId, toHandleId, fromAnchorRatio, toAnchorRatio };
            setNodes((currentNodes) => attachNodeToStoryboardRow([...currentNodes, newNode], connected));
            setConnections((currentConnections) => [...currentConnections, { id: nanoid(), ...connected }]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (nodeType === CanvasNodeType.Drawing) setDrawingNodeId(newNode.id);
            else if (nodeType === CanvasNodeType.Script) setDialogNodeId(null);
            else if (nodeType !== CanvasNodeType.Text && nodeType !== CanvasNodeType.BatchTable && nodeType !== CanvasNodeType.Audio && nodeType !== CanvasNodeType.MediaConversion) setDialogNodeId(newNode.id);
            closeConnectionCreateMenu();
            setConnecting(null);
        },
        [
            closeConnectionCreateMenu,
            config,
            connectionsRef,
            defaultDrawingEngine,
            message,
            nodesRef,
            projectId,
            runtimeStatuses,
            setConnecting,
            setConnections,
            setDialogNodeId,
            setDrawingNodeId,
            setNodes,
            setSelectedConnectionId,
            setSelectedNodeIds,
            tldrawLicenseKey,
        ],
    );

    const getConnectionCreateDisabledReason = useCallback(
        (
            type: CanvasNodeType.Image | CanvasNodeType.Text | CanvasNodeType.Script | CanvasNodeType.BatchTable | CanvasNodeType.Video | CanvasNodeType.Audio | CanvasNodeType.Drawing | CanvasNodeType.Config | CanvasNodeType.MediaConversion,
            pending: PendingConnectionCreate,
            workflowProvider?: "runninghub",
        ) => {
            const nodeType = type;
            if (nodeType === CanvasNodeType.Config) {
                if (workflowProvider && !workflowProviderPluginEnabled(runtimeStatuses, workflowProvider)) return translate("canvasPage.connection.runningHubDisabled");
            }
            if (pending.batchSourceNodeIds?.length) {
                if (nodeType === CanvasNodeType.Drawing || nodeType === CanvasNodeType.Config) return translate("canvasPage.connection.batchTypeUnsupported");
                const pendingNode: CanvasNodeData = { id: "__pending-connection-node__", type: nodeType, title: "", position: pending.position, width: getNodeSpec(nodeType).width, height: getNodeSpec(nodeType).height };
                const plan = planBatchConnections({ sourceNodeIds: pending.batchSourceNodeIds, targetNodeId: pendingNode.id, nodes: [...nodesRef.current, pendingNode], connections: connectionsRef.current, config, allowCapacityOverflow: true });
                return plan.connections.length ? "" : plan.skipped[0]?.reason || translate("canvasPage.connection.selectionIncompatible");
            }
            const spec = getNodeSpec(nodeType);
            const basePendingNode: CanvasNodeData = { id: "__pending-connection-node__", type: nodeType, title: "", position: pending.position, width: spec.width, height: spec.height };
            const connection = normalizeConnection(pending.connection.nodeId, basePendingNode.id, [...nodesRef.current, basePendingNode], pending.connection.handleType);
            if (!connection) return translate("canvasPage.connection.typeIncompatible");
            // 新建音频节点还没有模型，按这条连线的输入挑一个接得住的音频模型再校验。
            const pendingAudioModel = nodeType === CanvasNodeType.Audio ? audioModelForConnectionInput(config, connectionInputSummary(basePendingNode.id, [...nodesRef.current, basePendingNode], connectionsRef.current, connection)) : "";
            const pendingNode: CanvasNodeData = pendingAudioModel ? { ...basePendingNode, metadata: { model: pendingAudioModel, generationMode: "audio" } } : basePendingNode;
            const pendingNodes = [...nodesRef.current, pendingNode];
            return canvasConnectionError(config, pendingNodes, connectionsRef.current, connection);
        },
        [config, connectionsRef, nodesRef, runtimeStatuses],
    );

    const getConnectionDropTarget = useCallback(
        (clientX: number, clientY: number, current: ConnectionHandle): ConnectionDropTarget => {
            const hit = document.elementFromPoint(clientX, clientY);
            if (hit?.closest(CONNECTION_POPUP_SELECTOR)) return { nodeId: null, isNearNode: true };
            const cell = batchCellAtPoint(hit);
            if (cell && current.handleType === "source") {
                const handleId = batchCellHandle(cell.rowId, cell.columnId);
                const error = batchCellConnectionError(nodesRef.current, current.nodeId, cell.tableId, handleId);
                return { nodeId: error ? null : cell.tableId, handleId, isNearNode: true };
            }
            return resolveCanvasConnectionTarget({
                nodes: nodesRef.current,
                current,
                point: screenToCanvas(clientX, clientY),
                radius: CANVAS_CONNECTION_PORT_RADIUS,
                bodyNodeId: nodeAtPoint(hit),
                allowPortSnap: isConnectionBackground(hit),
                scriptScrollTopById,
                batchScrollById,
                canConnect: (node) => {
                    const normalized = node.id === current.nodeId ? null : normalizeConnection(current.nodeId, node.id, nodesRef.current, current.handleType);
                    return Boolean(normalized && !canvasConnectionError(config, nodesRef.current, connectionsRef.current, normalized));
                },
            });
        },
        [batchScrollById, config, connectionsRef, nodesRef, screenToCanvas, scriptScrollTopById],
    );

    const getBatchConnectionDropTarget = useCallback(
        (clientX: number, clientY: number, sourceNodeIds: string[]): BatchConnectionDropTarget => {
            const hit = document.elementFromPoint(clientX, clientY);
            if (hit?.closest(CONNECTION_POPUP_SELECTOR)) return { nodeId: null, isNearNode: true };
            const cell = batchCellAtPoint(hit);
            if (cell) {
                const handleId = batchCellHandle(cell.rowId, cell.columnId);
                // 连不上时带上表格节点，提交时据此说明原因；悬停只读 nodeId，高亮不变。
                return batchCellSourcesError(nodesRef.current, sourceNodeIds, cell.tableId, handleId) ? { nodeId: null, handleId, isNearNode: true, rejectedNodeId: cell.tableId } : { nodeId: cell.tableId, handleId, isNearNode: true };
            }
            const source = eligibleBatchSourceIds(sourceNodeIds, nodesRef.current)
                .map((id) => nodesRef.current.find((node) => node.id === id))
                .find((node): node is CanvasNodeData => Boolean(node));
            if (!source) return { nodeId: null, isNearNode: false };

            return resolveCanvasConnectionTarget({
                nodes: nodesRef.current,
                current: { nodeId: source.id, handleType: "source" },
                point: screenToCanvas(clientX, clientY),
                radius: CANVAS_CONNECTION_PORT_RADIUS,
                bodyNodeId: nodeAtPoint(hit),
                scriptScrollTopById,
                batchScrollById,
                canConnect: (node) => hasBatchConnectionCandidate(sourceNodeIds, node.id, nodesRef.current),
                allowPortSnap: isConnectionBackground(hit),
            });
        },
        [batchScrollById, nodesRef, screenToCanvas, scriptScrollTopById],
    );

    const startBatchConnection = useCallback(
        (event: ReactPointerEvent, sourceNodeIds: string[]) => {
            // 多选连接手柄同样只允许左键拖动连线。
            if (event.button !== 0) return;
            const eligible = eligibleBatchSourceIds(sourceNodeIds, nodesRef.current);
            if (!eligible.length) {
                message.warning(translate("canvasPage.connection.noSourceInSelection"));
                return;
            }
            event.preventDefault();
            event.stopPropagation();
            batchConnectionPointerIdRef.current = event.pointerId;
            batchConnectionPointerStartRef.current = { x: event.clientX, y: event.clientY };
            setSelectedConnectionId(null);
            const mouseWorld = screenToCanvas(event.clientX, event.clientY);
            previewBatchConnection(eligible, null, undefined, undefined, mouseWorld);
        },
        [message, nodesRef, previewBatchConnection, screenToCanvas, setSelectedConnectionId],
    );

    const beginBatchConnectionMode = useCallback(
        (sourceNodeIds: string[]) => {
            const eligible = eligibleBatchSourceIds(sourceNodeIds, nodesRef.current);
            const source = eligible.map((id) => nodesRef.current.find((node) => node.id === id)).find((node): node is CanvasNodeData => Boolean(node));
            if (!source) {
                message.warning(translate("canvasPage.connection.noSourceInSelection"));
                return;
            }
            previewBatchConnection(eligible, null, undefined, undefined, { x: source.position.x + source.width, y: source.position.y + source.height / 2 });
            setSelectedConnectionId(null);
        },
        [message, nodesRef, previewBatchConnection, setSelectedConnectionId],
    );

    const finishBatchConnection = useCallback(
        (clientX: number, clientY: number) => {
            const batch = batchConnectionPreviewRef.current;
            if (!batch) return false;
            const target = getBatchConnectionDropTarget(clientX, clientY, batch.sourceNodeIds);
            if (!target.nodeId) return false;
            clearBatchConnection();
            commitBatchConnection(batch.sourceNodeIds, target.nodeId, target.handleId, target.anchorRatio);
            return true;
        },
        [clearBatchConnection, commitBatchConnection, getBatchConnectionDropTarget],
    );

    // 两个批量入口共用的提交。命中可连目标就提交；落在连不上的节点上说明原因并结束预览；
    // 什么都没命中交回调用方（拖拽入口打开批量新建菜单）。判定与悬停高亮是同一个 getBatchConnectionDropTarget。
    // 按钮 / Alt+L 入口的预览不绑定指针：连不上时保留预览，用户按提示重新对准即可，不必重新进入批量连接。
    const submitBatchConnection = useCallback(
        (sourceNodeIds: string[], target: BatchConnectionDropTarget, options: { keepPreviewOnReject?: boolean } = {}): "committed" | "rejected" | "none" => {
            if (target.nodeId) {
                clearBatchConnection();
                commitBatchConnection(sourceNodeIds, target.nodeId, target.handleId, target.anchorRatio);
                return "committed";
            }
            if (!target.isNearNode) return "none";
            // 浮层拦截的松手不属于业务拒绝，只有实际命中节点才提示原因。
            if (target.rejectedNodeId) message.warning(batchConnectionRejectReason({ sourceNodeIds, target, nodes: nodesRef.current, connections: connectionsRef.current, config }));
            if (!options.keepPreviewOnReject) clearBatchConnection();
            return "rejected";
        },
        [clearBatchConnection, commitBatchConnection, config, connectionsRef, message, nodesRef],
    );

    const openBatchConnectionCreateMenu = useCallback(
        (clientX: number, clientY: number) => {
            const batch = batchConnectionPreviewRef.current;
            if (!batch) return false;
            const position = screenToCanvas(clientX, clientY);
            const request = buildBatchConnectionCreateRequest(batch.sourceNodeIds, nodesRef.current, position);
            if (!request) {
                clearBatchConnection();
                message.warning(translate("canvasPage.connection.noSourceInSelection"));
                return false;
            }
            const pending: PendingConnectionCreate = request;
            pendingConnectionCreateRef.current = pending;
            setPendingConnectionCreate(pending);
            setMouseWorld(position);
            clearBatchConnection();
            return true;
        },
        [clearBatchConnection, message, nodesRef, screenToCanvas],
    );

    const handleBatchConnectionTargetClick = useCallback(
        (event: ReactPointerEvent | ReactMouseEvent) => {
            if (!batchConnectionPreviewRef.current) return false;
            const completed = finishBatchConnection(event.clientX, event.clientY);
            if (!completed) message.warning(translate("canvasPage.connection.clickTargetInput"));
            return true;
        },
        [finishBatchConnection, message],
    );

    const finishConnection = useCallback(
        (clientX: number, clientY: number, pointerId?: number) => {
            updateConnectionReplaceHover(null);
            if (pendingConnectionCreateRef.current) return;
            const session = connectionSessionRef.current;
            if (pointerId !== undefined && connectingPointerIdRef.current !== pointerId) return;
            if (session && pointerId !== undefined && session.pointerId !== pointerId) return;
            const currentConnection = session?.current ?? connectingParamsRef.current;
            if (!currentConnection) return;
            const start = session?.start ?? connectingPointerStartRef.current;
            if (start && Math.hypot(clientX - start.x, clientY - start.y) <= CANVAS_CONNECTION_DRAG_THRESHOLD) {
                setConnecting(null);
                return;
            }

            // 1. 如果是从输出端（source）拖出的连线，检查是否拖到了参考图卡片或参考区上进行替换
            if (!session && currentConnection.handleType === "source" && typeof document !== "undefined") {
                const hitElement = document.elementFromPoint(clientX, clientY);
                if (hitElement) {
                    const replaceReferenceAt = (chip: HTMLElement) => {
                        const target = readReferenceChipTarget(chip);
                        if (!target || target.targetNodeId === currentConnection.nodeId || !onReplaceReference) return false;
                        if (target.oldNodeId === currentConnection.nodeId) {
                            setConnecting(null);
                            return true;
                        }
                        onReplaceReference(target.targetNodeId, { id: target.oldRefId, nodeId: target.oldNodeId, label: target.oldLabel, title: target.oldTitle }, currentConnection.nodeId);
                        setConnecting(null);
                        return true;
                    };
                    // A) 直接释放在提示词面板的参考图卡片上
                    const refChip = hitElement.closest<HTMLElement>("[data-reference-chip]");
                    if (refChip && replaceReferenceAt(refChip)) return;

                    // B) 释放在提示词参考架容器内（自动就近匹配最近的参考卡片）
                    const refShelf = hitElement.closest<HTMLElement>(".canvas-node-composer-references");
                    if (refShelf) {
                        const closestChip = findNearestReferenceChip(refShelf, clientX);
                        if (closestChip && replaceReferenceAt(closestChip)) return;
                    }
                }
            }

            const dropTarget = getConnectionDropTarget(clientX, clientY, currentConnection);
            if (dropTarget.nodeId) {
                connectNodes(currentConnection, dropTarget.nodeId, dropTarget.handleId, dropTarget.anchorRatio);
                setConnecting(null);
            } else if (dropTarget.isNearNode) {
                setConnecting(null);
            } else {
                const position = screenToCanvas(clientX, clientY);
                setMouseWorld(position);
                if (!start || Math.hypot(clientX - start.x, clientY - start.y) <= CANVAS_CONNECTION_RELEASE_DISTANCE) {
                    setConnecting(null);
                    return;
                }
                const pending = { connection: currentConnection, position };
                pendingConnectionCreateRef.current = pending;
                setPendingConnectionCreate(pending);
            }
        },
        [connectNodes, getConnectionDropTarget, onReplaceReference, screenToCanvas, setConnecting, updateConnectionReplaceHover],
    );

    const handleConnectStart = useCallback(
        (event: ReactPointerEvent, nodeId: string, handleType: "source" | "target", handleId?: string, anchorRatio?: number) => {
            event.preventDefault();
            event.stopPropagation();
            // 连接点（节点左右加号等）只允许左键拖动连线；右键/中键按下不得发起链接。
            if (event.button !== 0) return;
            // A new pin interaction always starts a fresh session. Without this
            // reset, an old quick-create menu can coexist with the new draft line;
            // pointerup then sees the stale pending menu and silently aborts.
            if (pendingConnectionCreateRef.current) closeConnectionCreateMenu();
            if (batchConnectionPreviewRef.current && handleType === "target") {
                commitBatchConnection(batchConnectionPreviewRef.current.sourceNodeIds, nodeId, handleId, anchorRatio);
                clearBatchConnection();
                return;
            }
            // A batch table exposes real target pins inside its content. When a normal
            // image output is dragged onto one, commit that active connection instead
            // of starting a new connection session from the target pin.
            const activeConnection = connectingParamsRef.current;
            if (activeConnection && handleType === "target" && activeConnection.nodeId !== nodeId) {
                connectNodes(activeConnection, nodeId, handleId, anchorRatio);
                setConnecting(null);
                return;
            }
            if (activeConnection) setConnecting(null);
            if (batchConnectionPreviewRef.current) clearBatchConnection();
            connectingParamsRef.current = null;
            connectingPointerIdRef.current = event.pointerId;
            connectingPointerStartRef.current = { x: event.clientX, y: event.clientY };
            connectionSessionRef.current = { pointerId: event.pointerId, current: { nodeId, handleType, handleId, anchorRatio }, start: { x: event.clientX, y: event.clientY }, last: { x: event.clientX, y: event.clientY, inside: false }, moved: false };
            setMouseWorld(screenToCanvas(event.clientX, event.clientY));
            setConnecting({ nodeId, handleType, handleId, anchorRatio });
            setConnectionTargetNodeId(null);
            setSelectedConnectionId(null);
        },
        [clearBatchConnection, closeConnectionCreateMenu, commitBatchConnection, connectNodes, screenToCanvas, setConnecting, setSelectedConnectionId],
    );

    const handleConnectDrop = useCallback(
        (event: ReactPointerEvent, nodeId: string, handleId?: string) => {
            event.preventDefault();
            event.stopPropagation();
            if (batchConnectionPreviewRef.current) {
                commitBatchConnection(batchConnectionPreviewRef.current.sourceNodeIds, nodeId, handleId);
                clearBatchConnection();
                return;
            }
            const current = connectingParamsRef.current;
            if (!current) return;
            if (current.nodeId === nodeId) {
                // 同节点拖放不提交连线，但也要结束会话，否则草稿线继续跟随指针。
                setConnecting(null);
                return;
            }
            connectNodes(current, nodeId, handleId);
            setConnecting(null);
        },
        [clearBatchConnection, commitBatchConnection, connectNodes, setConnecting],
    );

    // 拖连线（加号/连接点/多选手柄）指针进入边缘区时与拖节点一样自动平移，
    // 连线终点随平移跟随指针的世界坐标，能连到屏幕外节点。按钮入口的批量
    // 预览不绑定指针，不平移；新建菜单打开后也不平移。
    const updateConnectionPreviewAt = useCallback(
        (clientX: number, clientY: number, pointerId: number) => {
            const batch = batchConnectionPreviewRef.current;
            if (batch && (batchConnectionPointerIdRef.current === null || batchConnectionPointerIdRef.current === pointerId)) {
                const target = getBatchConnectionDropTarget(clientX, clientY, batch.sourceNodeIds);
                const point = screenToCanvas(clientX, clientY);
                previewBatchConnection(batch.sourceNodeIds, target.nodeId, target.handleId, target.anchorRatio, target.snappedPoint ?? point);
                setConnectionTargetNodeId(target.nodeId);
                setConnectionApproach((previous) => latchCanvasConnectionApproach(previous, target.nodeId, point));
                return;
            }
            const current = connectingParamsRef.current;
            if (!current || connectingPointerIdRef.current !== pointerId || pendingConnectionCreateRef.current) return;
            const point = screenToCanvas(clientX, clientY);
            const dropTarget = getConnectionDropTarget(clientX, clientY, current);
            setMouseWorld(dropTarget.snappedPoint ?? point);
            setConnectionTargetNodeId(dropTarget.nodeId);
            setConnectionApproach((previous) => latchCanvasConnectionApproach(previous, dropTarget.nodeId, point));
            const session = connectionSessionRef.current;
            if (session?.pointerId === pointerId) {
                session.last = { x: clientX, y: clientY, inside: true };
                session.moved ||= Math.hypot(clientX - session.start.x, clientY - session.start.y) > CANVAS_CONNECTION_DRAG_THRESHOLD;
                if (!session.moved) return;
            }
            if (current.handleType === "source" && typeof document !== "undefined") {
                const el = document.elementFromPoint(clientX, clientY);
                let chip = el?.closest<HTMLElement>("[data-batch-reference-cell],[data-reference-chip]");
                if (chip?.hasAttribute("data-batch-reference-cell")) {
                    const tableId = chip.dataset.targetNodeId || "";
                    const handleId = batchCellHandle(chip.dataset.rowId || "", chip.dataset.columnId || "");
                    if (batchCellConnectionError(nodesRef.current, current.nodeId, tableId, handleId)) chip = undefined;
                }
                if (!chip) {
                    const shelf = el?.closest<HTMLElement>(".canvas-node-composer-references");
                    if (shelf) chip = findNearestReferenceChip(shelf, clientX);
                }
                updateConnectionReplaceHover(chip || null, clientX, clientY);
            } else {
                updateConnectionReplaceHover(null);
            }
        },
        [getBatchConnectionDropTarget, getConnectionDropTarget, nodesRef, previewBatchConnection, screenToCanvas, updateConnectionReplaceHover],
    );

    const { startEdgePan, stopEdgePan, takeEdgePanned } = useCanvasEdgePan({
        containerRef,
        viewportRef,
        isActive: () => !pendingConnectionCreateRef.current && ((connectingParamsRef.current !== null && connectingPointerIdRef.current !== null) || (batchConnectionPreviewRef.current !== null && batchConnectionPointerIdRef.current !== null)),
        getPointer: () => lastConnectionPointerRef.current,
        onPan: (pointer) => {
            const pointerId = connectingPointerIdRef.current ?? batchConnectionPointerIdRef.current;
            if (pointerId !== null) updateConnectionPreviewAt(pointer.x, pointer.y, pointerId);
        },
    });

    const finishEdgePan = useCallback(() => {
        stopEdgePan();
        lastConnectionPointerRef.current = null;
        if (takeEdgePanned()) onViewportChange?.({ ...viewportRef.current });
    }, [onViewportChange, stopEdgePan, takeEdgePanned, viewportRef]);

    useEffect(() => {
        const cancelPendingPointerMove = () => {
            latestPointerMoveRef.current = null;
            if (pointerMoveFrameRef.current !== null) window.cancelAnimationFrame(pointerMoveFrameRef.current);
            pointerMoveFrameRef.current = null;
        };
        const flushPointerMove = () => {
            pointerMoveFrameRef.current = null;
            const event = latestPointerMoveRef.current;
            latestPointerMoveRef.current = null;
            if (!event) return;
            updateConnectionPreviewAt(event.clientX, event.clientY, event.pointerId);
        };
        const handlePointerMove = (event: PointerEvent) => {
            const boundPointer = event.pointerId === connectingPointerIdRef.current || event.pointerId === batchConnectionPointerIdRef.current;
            // Button / Alt+L mode previews are pointer-independent; hover still tracks
            // the pointer even though no pointerId is bound to the batch session.
            const hoveringBatch = batchConnectionPreviewRef.current !== null && batchConnectionPointerIdRef.current === null;
            if (!boundPointer && !hoveringBatch) return;
            if (boundPointer) {
                lastConnectionPointerRef.current = { x: event.clientX, y: event.clientY };
            }
            if (event.pointerId === connectingPointerIdRef.current && !pendingConnectionCreateRef.current) {
                const session = connectionSessionRef.current;
                if (session?.pointerId === event.pointerId) {
                    session.moved ||= Math.hypot(event.clientX - session.start.x, event.clientY - session.start.y) > CANVAS_CONNECTION_DRAG_THRESHOLD;
                    if (!session.moved) return;
                }
            }
            if (event.pointerId === connectingPointerIdRef.current || event.pointerId === batchConnectionPointerIdRef.current) startEdgePan();
            // Pointer events can arrive faster than the canvas can paint. Keep
            // only the latest position and update the preview once per frame,
            // which prevents redundant React/Leafer work and visible jitter.
            latestPointerMoveRef.current = event;
            if (pointerMoveFrameRef.current === null) pointerMoveFrameRef.current = window.requestAnimationFrame(flushPointerMove);
        };
        const handlePointerUp = (event: PointerEvent) => {
            latestPointerMoveRef.current = null;
            if (pointerMoveFrameRef.current !== null) {
                window.cancelAnimationFrame(pointerMoveFrameRef.current);
                pointerMoveFrameRef.current = null;
            }
            if (event.pointerId !== connectingPointerIdRef.current && event.pointerId !== batchConnectionPointerIdRef.current) return;
            finishEdgePan();
            if (batchConnectionPointerIdRef.current === event.pointerId) {
                const batch = batchConnectionPreviewRef.current;
                if (!batch) {
                    clearBatchConnection();
                    return;
                }
                // 短按和拖动松手原来是两段相同的判定，合成一次提交；落在连不上的节点上
                // 改为说明原因再结束预览（原来静默清除），什么都没命中才打开批量新建菜单。
                const result = submitBatchConnection(batch.sourceNodeIds, getBatchConnectionDropTarget(event.clientX, event.clientY, batch.sourceNodeIds));
                if (result === "none") openBatchConnectionCreateMenu(event.clientX, event.clientY);
                return;
            }
            if (connectingPointerIdRef.current !== event.pointerId) return;
            cancelPendingPointerMove();
            const start = connectingPointerStartRef.current;
            if (start && Math.hypot(event.clientX - start.x, event.clientY - start.y) <= CANVAS_CONNECTION_DRAG_THRESHOLD) {
                const current = connectingParamsRef.current;
                if (current) {
                    const pending = { connection: current, position: screenToCanvas(event.clientX, event.clientY), quick: true };
                    pendingConnectionCreateRef.current = pending;
                    setPendingConnectionCreate(pending);
                    setConnecting(null);
                    return;
                }
            }
            finishConnection(event.clientX, event.clientY, event.pointerId);
        };
        const handlePointerCancel = (event: PointerEvent) => {
            finishEdgePan();
            cancelPendingPointerMove();
            updateConnectionReplaceHover(null);
            if (batchConnectionPointerIdRef.current === event.pointerId) {
                clearBatchConnection();
                return;
            }
            if (connectingPointerIdRef.current === event.pointerId) setConnecting(null);
        };
        const cancelActive = () => {
            finishEdgePan();
            cancelPendingPointerMove();
            updateConnectionReplaceHover(null);
            if (connectingParamsRef.current || connectionSessionRef.current) setConnecting(null);
            if (batchConnectionPreviewRef.current) clearBatchConnection();
        };
        const handleContainerPinch = () => cancelActive();
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") cancelActive();
        };
        const handleButtonsLost = (event: PointerEvent) => {
            if (event.buttons !== 0) return;
            if (event.pointerId === batchConnectionPointerIdRef.current) {
                const batch = batchConnectionPreviewRef.current;
                const last = lastConnectionPointerRef.current;
                if (!batch || !last) return;
                finishEdgePan();
                cancelPendingPointerMove();
                const result = submitBatchConnection(batch.sourceNodeIds, getBatchConnectionDropTarget(last.x, last.y, batch.sourceNodeIds));
                if (result === "none") openBatchConnectionCreateMenu(last.x, last.y);
                return;
            }
            if (event.pointerId !== connectingPointerIdRef.current) return;
            const session = connectionSessionRef.current;
            if (!session?.moved) return;
            const target = event.target;
            if (session.last.inside && target instanceof Node && containerRef?.current?.contains(target)) {
                finishEdgePan();
                finishConnection(session.last.x, session.last.y, session.pointerId);
            } else {
                cancelActive();
            }
        };
        const container = containerRef?.current ?? null;
        container?.addEventListener("canvas:pinch-start", handleContainerPinch);
        window.addEventListener("keydown", handleKeyDown, true);
        const cancel = () => {
            finishEdgePan();
            cancelPendingPointerMove();
            updateConnectionReplaceHover(null);
            releaseBatchPressGuard();
            if (connectingParamsRef.current) setConnecting(null);
            if (batchConnectionPreviewRef.current) clearBatchConnection();
        };
        // 按钮 / Alt+L 入口的预览不绑定指针，悬停时整个节点都会高亮，提交却原来只认卡面和输入端口。
        // 这里在 document 捕获阶段先接管节点上（含标题行、四角、角标、卡内控件、两侧加号）的主键按下，按悬停同一判定当场连接
        // 或说明原因；子组件拿不到这次按下，不会缩放、改名、开单条线或执行控件动作。挂在 document 而不是 window：
        // document 捕获阶段的其他监听（播放器焦点、浮层点外关闭等）照常运行，同一目标上的监听不受 stopPropagation 影响。
        const handleBatchPressCapture = (event: PointerEvent) => {
            releaseBatchPressGuard();
            const batch = batchConnectionPreviewRef.current;
            if (!batch || batchConnectionPointerIdRef.current !== null || event.button !== 0) return;
            const element = event.target instanceof Element ? event.target : null;
            if (!element?.closest("[data-canvas-viewport]")) return;
            // 节点里弹出的浮层（设置气泡、下拉、颜色选择、新建菜单）照常交给浮层自己处理，不当成连接。
            if (element.closest(CONNECTION_POPUP_SELECTOR)) return;
            const inNode = Boolean(element.closest(".node-element[data-node-id]"));
            // 吸附圈按世界单位计算，底面只在悬停已高亮同一目标时接管。
            const onBackground = !inNode && isConnectionBackground(element);
            if (!inNode && !onBackground) return;
            const target = getBatchConnectionDropTarget(event.clientX, event.clientY, batch.sourceNodeIds);
            if (inNode && !target.nodeId && !target.isNearNode) return;
            if (onBackground && (!target.nodeId || target.nodeId !== batch.targetNodeId)) return;
            event.preventDefault();
            event.stopPropagation();
            cancelPendingPointerMove();
            batchPressGuardRef.current = { pointerId: event.pointerId, timer: null };
            // 右键菜单靠 window 冒泡阶段的 pointerdown 关闭，这次按下到不了那里。
            setContextMenu(null);
            submitBatchConnection(batch.sourceNodeIds, target, { keepPreviewOnReject: true });
        };
        // 同一次操作随后的兼容鼠标事件和 click 也不交给节点，避免改名、点按钮、选图。
        const swallowGuardedMouse = (event: MouseEvent) => {
            if (!batchPressGuardRef.current || !(event.target instanceof Element) || !event.target.closest("[data-canvas-viewport]")) return;
            event.preventDefault();
            event.stopPropagation();
            if (event.type === "click") releaseBatchPressGuard();
        };
        const scheduleBatchPressGuardRelease = (event: PointerEvent) => {
            const guard = batchPressGuardRef.current;
            if (!guard || guard.pointerId !== event.pointerId || guard.timer !== null) return;
            guard.timer = window.setTimeout(() => {
                if (batchPressGuardRef.current === guard) batchPressGuardRef.current = null;
            }, BATCH_PRESS_GUARD_MS);
        };
        const releaseGuardForPointer = (event: PointerEvent) => {
            if (batchPressGuardRef.current?.pointerId === event.pointerId) releaseBatchPressGuard();
        };
        document.addEventListener("pointerdown", handleBatchPressCapture, true);
        document.addEventListener("mousedown", swallowGuardedMouse, true);
        document.addEventListener("mouseup", swallowGuardedMouse, true);
        document.addEventListener("click", swallowGuardedMouse, true);
        document.addEventListener("pointerup", scheduleBatchPressGuardRelease, true);
        document.addEventListener("pointercancel", releaseGuardForPointer, true);
        document.addEventListener("keydown", releaseBatchPressGuard, true);
        window.addEventListener("pointermove", handlePointerMove);
        window.addEventListener("pointerup", handlePointerUp);
        window.addEventListener("pointercancel", handlePointerCancel);
        window.addEventListener("pointermove", handleButtonsLost, true);
        window.addEventListener("lostpointercapture", handleButtonsLost, true);
        window.addEventListener("blur", cancel);
        return () => {
            document.removeEventListener("pointerdown", handleBatchPressCapture, true);
            document.removeEventListener("mousedown", swallowGuardedMouse, true);
            document.removeEventListener("mouseup", swallowGuardedMouse, true);
            document.removeEventListener("click", swallowGuardedMouse, true);
            document.removeEventListener("pointerup", scheduleBatchPressGuardRelease, true);
            document.removeEventListener("pointercancel", releaseGuardForPointer, true);
            document.removeEventListener("keydown", releaseBatchPressGuard, true);
            cancelPendingPointerMove();
            window.removeEventListener("pointermove", handlePointerMove);
            window.removeEventListener("pointerup", handlePointerUp);
            window.removeEventListener("pointercancel", handlePointerCancel);
            window.removeEventListener("pointermove", handleButtonsLost, true);
            window.removeEventListener("lostpointercapture", handleButtonsLost, true);
            window.removeEventListener("blur", cancel);
            container?.removeEventListener("canvas:pinch-start", handleContainerPinch);
            window.removeEventListener("keydown", handleKeyDown, true);
        };
    }, [
        clearBatchConnection,
        containerRef,
        finishConnection,
        finishEdgePan,
        getBatchConnectionDropTarget,
        getConnectionDropTarget,
        openBatchConnectionCreateMenu,
        releaseBatchPressGuard,
        screenToCanvas,
        setConnecting,
        setContextMenu,
        startEdgePan,
        submitBatchConnection,
        updateConnectionPreviewAt,
        updateConnectionReplaceHover,
    ]);

    // 守卫存在 ref 里：上面的 effect 每次渲染都会重新订阅，提交引起的渲染可能落在按下和 click 之间。只在卸载时清掉。
    useEffect(() => releaseBatchPressGuard, [releaseBatchPressGuard]);

    return {
        cancelPendingConnectionCreate,
        closeConnectionCreateMenu,
        connectionTargetNodeId,
        connectionApproach,
        connectionReplaceHover,
        connectingParams,
        createConnectedNode,
        getConnectionCreateDisabledReason,
        handleConnectStart,
        handleConnectDrop,
        handleBatchConnectionTargetClick,
        batchConnectionPreview,
        beginBatchConnectionMode,
        startBatchConnection,
        mouseWorld,
        pendingConnectionCreate,
    };
}

/** 批量连接的来源节点过滤：三处预览/提交入口共用同一规则，避免预览数量与提交不一致。 */
function eligibleBatchSourceIds(sourceNodeIds: string[], nodes: CanvasNodeData[]): string[] {
    return sourceNodeIds.filter((id) => {
        const node = nodes.find((item) => item.id === id);
        return Boolean(node && !batchSourceRestriction(node));
    });
}

function batchCellAtPoint(hit: Element | null) {
    const element = hit?.closest<HTMLElement>("[data-batch-reference-cell]");
    const tableId = element?.dataset.targetNodeId;
    const rowId = element?.dataset.rowId;
    const columnId = element?.dataset.columnId;
    return tableId && rowId && columnId ? { tableId, rowId, columnId } : undefined;
}

function nodeAtPoint(hit: Element | null) {
    return hit?.closest<HTMLElement>(".node-element[data-node-id]")?.dataset.nodeId || null;
}

function isConnectionBackground(hit: Element | null) {
    return Boolean(hit?.matches("[data-canvas-viewport],[data-canvas-world-layer],[data-canvas-world-raster-layer]") || hit?.closest("[data-connection-id]"));
}
