import { useTranslation } from "react-i18next";
import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode, type RefObject } from "react";
import { Link2 } from "lucide-react";
import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";

import { canvasConnectionPath, CanvasConnectionBeam, ConnectionPath, useReducedConnectionMotion } from "@/components/canvas/canvas-connections";
import { CanvasFrameNode } from "@/components/canvas/canvas-frame-node";
import { CanvasNode } from "@/components/canvas/canvas-node";
import { useCanvasNodeEvent } from "@/components/canvas/canvas-node-action-context";
import type { CanvasReferencePickState } from "@/components/canvas/canvas-reference-picker";
import { useCanvasVisualNode } from "@/components/canvas/canvas-node-resize-motion";
import { planCanvasConnectionFlow, type GenerationFlow } from "@/lib/canvas/canvas-connection-flow";
import type { CanvasConnectionApproach } from "@/lib/canvas/canvas-connection-tilt";
import { CANVAS_SCREEN_CONTROL_SCALE, canvasScreenStrokeWidth, registerCanvasScreenControl, subscribeCanvasEdgeSelectionPreview } from "@/lib/canvas/canvas-live-viewport";
import type { CanvasBatchConnectionPreview } from "@/lib/canvas/canvas-batch-connection";
import { batchCellAnchor, BATCH_COLUMN_HEADER_HEIGHT, BATCH_TABLE_HEADER_HEIGHT, parseBatchCellHandle, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import { inCanvasPaintOrder, sortCanvasNodesByStackOrder, type CanvasNodeStackOrder } from "@/lib/canvas/canvas-node-stack-order";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { isFrameNode } from "@/lib/canvas/canvas-frame";
import { canvasDragDimKeepNodeIds } from "@/lib/canvas/canvas-drag-dim";
import { canvasNodeHasCommittedContent } from "@/lib/canvas/canvas-node-prompt";
import { getNodeDefinition } from "@/lib/canvas/node-registry/node-registry";
import { CANVAS_BATCH_PREVIEW_LIMIT, type CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import type { CanvasSpatialBounds } from "@/lib/canvas/canvas-spatial-index";
import { useCanvasProgressiveDetail, useCanvasProgressiveNodeMount } from "./use-canvas-progressive-node-mount";
import { CanvasNodeType, type CanvasDisplayConnection, type CanvasFolderStyle, type CanvasFolderTheme, type CanvasNodeData, type Position, type SelectionBox } from "@/types/canvas";

type DragPreview = { x: number; y: number; nodeIds: Set<string> } | null;
type NodeBounds = { left: number; top: number; width: number; height: number; count: number } | null;

type CanvasProjectWorldLayersProps = {
    containerRef: RefObject<HTMLDivElement | null>;
    projectId: string;
    viewportScale: number;
    connectionLayerBounds: { left: number; top: number; width: number; height: number };
    displayConnections: CanvasDisplayConnection[];
    selectedConnectionId: string | null;
    selectedConnectionIds?: Set<string>;
    relatedConnectionIds: Set<string>;
    scriptScrollTopById: Record<string, number>;
    batchScrollById?: Record<string, BatchScroll>;
    connectionTargetNodeId: string | null;
    isConnecting: boolean;
    connectionApproach: CanvasConnectionApproach;
    nodeById: Map<string, CanvasNodeData>;
    /** 视口内与缓冲区候选节点；屏外部分由本层分帧挂载。 */
    candidateNodes: CanvasNodeData[];
    gestureNodes: CanvasNodeData[];
    immediateRenderNodeIds: Set<string>;
    renderViewBounds: CanvasSpatialBounds;
    nodeRenderLODById: Map<string, CanvasNodeRenderLOD>;
    nodeRank: ReadonlyMap<string, number>;
    priorityIds: ReadonlySet<string>;
    nodeStackOrder: CanvasNodeStackOrder;
    frameChildrenById: Map<string, CanvasNodeData[]>;
    linkedFolderPreviewNodesById: Map<string, CanvasNodeData[]>;
    dragPreview: DragPreview;
    selectedNodeIds: Set<string>;
    frameDropTargetId: string | null;
    relatedNodeIds: Set<string>;
    activeNodeId: string | null;
    selectionBox: SelectionBox | null;
    batchChildCountById: Map<string, number>;
    collapsingBatchIds: Set<string>;
    openingBatchIds: Set<string>;
    batchMotionById: Map<string, { x: number; y: number; index: number }>;
    showImageInfo: boolean;
    resourceReferenceByNodeId: Map<string, CanvasResourceReference>;
    referencePickStates?: ReadonlyMap<string, CanvasReferencePickState>;
    onPickReference?: (nodeId: string) => void;
    mentionReferencesByNodeId: Map<string, CanvasResourceReference[]>;
    mediaEffectsDisabledNodeId?: string | null;
    selectedNodeBounds: NodeBounds;
    batchSourceNodeIds: string[];
    batchConnectionPreview: CanvasBatchConnectionPreview | null;
    isNodeDragging: boolean;
    /** 拖连线的源节点。 */
    connectingNodeId: string | null;
    selectionBoundsElementRef: RefObject<HTMLDivElement | null>;
    renderCanvasNodeContent: (node: CanvasNodeData) => ReactNode;
    onConnectionSelect: (connectionId: string) => void;
    onConnectionDelete: (connectionId: string) => void;
    onConnectionContextMenu: (event: ReactMouseEvent<SVGPathElement>, connectionId: string) => void;
    onNodeMouseDown: (event: ReactMouseEvent, nodeId: string) => void;
    onNodeHoverStart: (nodeId: string) => void;
    onNodeHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: ReactPointerEvent, nodeId: string, handleType: "source" | "target", handleId?: string, anchorRatio?: number) => void;
    onNodeResize: (nodeId: string, width: number, height: number, position?: Position) => void;
    onToggleFrame: (nodeId: string) => void;
    onFolderStyleChange: (nodeId: string, style: CanvasFolderStyle) => void;
    onFolderThemeChange: (nodeId: string, theme: CanvasFolderTheme) => void;
    onNodeTitleChange: (nodeId: string, title: string) => void;
    onNodeContextMenu: (event: ReactMouseEvent, nodeId: string) => void;
    onNodeContentChange: (nodeId: string, content: string) => void;
    onToggleBatch: (nodeId: string) => void;
    onSetBatchPrimary: (node: CanvasNodeData) => void;
    onRetry: (node: CanvasNodeData) => void;
    onReloadResource: (node: CanvasNodeData) => void;
    onOpenTaskDetails: (node: CanvasNodeData) => void;
    onViewImage: (node: CanvasNodeData) => void;
    onReplaceMedia: (node: CanvasNodeData) => void;
    onOpenTextEditor: (node: CanvasNodeData) => void;
    onOpenPrevis: (node: CanvasNodeData) => void;
    onOpenDrawing: (node: CanvasNodeData) => void;
    onStartBatchConnection: (event: ReactPointerEvent, sourceNodeIds: string[]) => void;
};

const EMPTY_RESOURCE_REFERENCES: CanvasResourceReference[] = [];
const EMPTY_CANVAS_NODES: CanvasNodeData[] = [];

export const CanvasProjectWorldLayers = memo(function CanvasProjectWorldLayers(props: CanvasProjectWorldLayersProps) {
    const { viewportScale } = props;
    const connectionFlow = useMemo(
        () => (props.isNodeDragging || props.referencePickStates ? null : planCanvasConnectionFlow(props)),
        [props.isNodeDragging, props.referencePickStates, props.displayConnections, props.nodeById, props.relatedConnectionIds, props.selectedConnectionIds, props.selectedConnectionId],
    );
    const onRetry = useCanvasNodeEvent(props.onRetry);
    const onReloadResource = useCanvasNodeEvent(props.onReloadResource);
    const onOpenPrevis = useCanvasNodeEvent(props.onOpenPrevis);
    const [activeMediaNodeId, setActiveMediaNodeId] = useState<string | null>(null);
    useEffect(() => {
        if (activeMediaNodeId && !props.nodeById.has(activeMediaNodeId)) setActiveMediaNodeId(null);
    }, [activeMediaNodeId, props.nodeById]);
    const mountedNodes = useCanvasProgressiveNodeMount(props.candidateNodes, props.immediateRenderNodeIds, props.renderViewBounds, props.containerRef);
    const detail = useCanvasProgressiveDetail(props.candidateNodes, props.nodeRenderLODById, props.priorityIds, props.renderViewBounds, props.containerRef, Boolean(props.selectionBox));
    const gestureIds = useMemo(() => new Set(props.gestureNodes.map((node) => node.id)), [props.gestureNodes]);
    const visibleNodes = useMemo(() => {
        if (!props.gestureNodes.length) return mountedNodes;
        const mountedIds = new Set(mountedNodes.map((node) => node.id));
        return [...mountedNodes, ...props.gestureNodes.filter((node) => !mountedIds.has(node.id))];
    }, [mountedNodes, props.gestureNodes]);
    const orderedVisibleNodes = useMemo(() => {
        const ordered = inCanvasPaintOrder(visibleNodes, props.nodeRank, (node) => node.id);
        return [
            ...ordered.filter(isFrameNode),
            ...sortCanvasNodesByStackOrder(
                ordered.filter((node) => !isFrameNode(node)),
                props.nodeStackOrder,
            ),
        ];
    }, [props.nodeRank, props.nodeStackOrder, visibleNodes]);
    const batchPreviewsRef = useRef(new Map<string, CanvasNodeData[]>());
    const batchPreviews = useMemo(() => {
        const previous = batchPreviewsRef.current;
        const next = new Map(
            visibleNodes
                .filter((node) => node.metadata?.isBatchRoot)
                .map((node): [string, CanvasNodeData[]] => {
                    const children: CanvasNodeData[] = [];
                    for (const id of node.metadata?.batchChildIds || []) {
                        if (id === node.metadata?.primaryImageId) continue;
                        const child = props.nodeById.get(id);
                        if (child?.metadata?.batchRootId === node.id) children.push(child);
                        if (children.length === CANVAS_BATCH_PREVIEW_LIMIT) break;
                    }
                    // 子图对象未变时沿用旧数组，避免挂载/视口变化让所有批次封面重渲染。
                    const current = previous.get(node.id);
                    return [node.id, current && current.length === children.length && children.every((child, index) => child === current[index]) ? current : children];
                }),
        );
        batchPreviewsRef.current = next;
        return next;
    }, [visibleNodes, props.nodeById]);
    // 拖拽灰罩：有操作对象时其余节点变灰（有引用的也灰），只保持操作对象本身
    // 与落点目标正常。框选时先按已选中集合算，框选预览标记由 CSS 实时覆盖。
    const dragDimKeepNodeIds = useMemo<Set<string> | null>(() => {
        if (props.referencePickStates) return null;
        if (props.isNodeDragging && props.dragPreview?.nodeIds.size) {
            return canvasDragDimKeepNodeIds({ activeNodeIds: props.dragPreview.nodeIds, extraKeepNodeIds: [props.frameDropTargetId] });
        }
        if (props.isConnecting) {
            const activeNodeIds = props.connectingNodeId ? [props.connectingNodeId] : props.batchSourceNodeIds;
            if (activeNodeIds.length) {
                return canvasDragDimKeepNodeIds({ activeNodeIds, extraKeepNodeIds: [props.connectionTargetNodeId, props.batchConnectionPreview?.targetNodeId] });
            }
        }
        if (props.selectionBox) return props.selectedNodeIds;
        return null;
    }, [
        props.referencePickStates,
        props.isNodeDragging,
        props.dragPreview,
        props.frameDropTargetId,
        props.isConnecting,
        props.connectingNodeId,
        props.batchSourceNodeIds,
        props.connectionTargetNodeId,
        props.batchConnectionPreview,
        props.selectionBox,
        props.selectedNodeIds,
    ]);
    // 空白节点（空图片/视频/文本等）：类型定义了素材口径但尚无已提交内容。
    // 拖拽时与其他节点一致变暗，常驻细描边。批量表 resourceKind 恒为 null 是「不是素材」
    // 而非「没内容」，排除；配置/背板/脚本等无素材口径的类型也不算空白。
    const blankNodeIds = useMemo(() => {
        const ids = new Set<string>();
        for (const node of orderedVisibleNodes) {
            if (node.type === CanvasNodeType.BatchTable) continue;
            if (getNodeDefinition(node.type)?.resourceKind && !canvasNodeHasCommittedContent(node)) ids.add(node.id);
        }
        return ids;
    }, [orderedVisibleNodes]);
    const framePreviewNodes = (node: CanvasNodeData) => {
        const assetFolderId = node.metadata?.folder?.assetFolderId;
        if (assetFolderId) return props.linkedFolderPreviewNodesById.get(assetFolderId) || EMPTY_CANVAS_NODES;
        const localChildren = props.frameChildrenById.get(node.id) || EMPTY_CANVAS_NODES;
        if (localChildren.length) return localChildren;
        return EMPTY_CANVAS_NODES;
    };
    return (
        <>
            <svg
                ref={registerCanvasScreenControl}
                className="absolute overflow-visible"
                viewBox={`${props.connectionLayerBounds.left} ${props.connectionLayerBounds.top} ${props.connectionLayerBounds.width} ${props.connectionLayerBounds.height}`}
                style={{ left: props.connectionLayerBounds.left, top: props.connectionLayerBounds.top, width: props.connectionLayerBounds.width, height: props.connectionLayerBounds.height, pointerEvents: "none", zIndex: 0 }}
            >
                {!props.referencePickStates &&
                    props.displayConnections.map(({ connection, from, to }) => (
                        <ConnectionPath
                            key={connection.id}
                            connection={connection}
                            from={from}
                            to={to}
                            fromScrollTop={props.scriptScrollTopById[from.id] || 0}
                            toScrollTop={props.scriptScrollTopById[to.id] || 0}
                            fromBatchScroll={props.batchScrollById?.[from.id]}
                            toBatchScroll={props.batchScrollById?.[to.id]}
                            active={props.relatedConnectionIds.has(connection.id) || (!props.selectionBox && (props.selectedConnectionId === connection.id || Boolean(props.selectedConnectionIds?.has(connection.id))))}
                            selected={!props.selectionBox && (props.selectedConnectionId === connection.id || props.selectedConnectionIds?.has(connection.id))}
                            visualMode={connectionFlow?.bulk ? "bulk" : "hover-only"}
                            generationFlow={connectionFlow?.generation.get(connection.id) ?? null}
                            // 拖动预览由 Leafer 图形层逐帧同步；隐藏这层静态 SVG 描边，避免两套位置叠出残影。
                            hideVisual={props.isNodeDragging}
                            onSelect={props.onConnectionSelect}
                            onDelete={props.onConnectionDelete}
                            onContextMenu={props.onConnectionContextMenu}
                        />
                    ))}
            </svg>

            {orderedVisibleNodes.map((node) =>
                isFrameNode(node) ? (
                    <CanvasFrameNode
                        key={node.id}
                        data={node}
                        renderLOD={gestureIds.has(node.id) ? "preview" : detail.get(node.id) || "full"}
                        dragOffset={props.dragPreview?.nodeIds.has(node.id) ? props.dragPreview : undefined}
                        childNodes={framePreviewNodes(node)}
                        scale={viewportScale}
                        isSelected={props.selectedNodeIds.has(node.id)}
                        isDimmed={Boolean(dragDimKeepNodeIds && !dragDimKeepNodeIds.has(node.id))}
                        isDropTarget={props.frameDropTargetId === node.id}
                        onMouseDown={props.onNodeMouseDown}
                        onResize={props.onNodeResize}
                        onToggleCollapsed={props.onToggleFrame}
                        onFolderStyleChange={props.onFolderStyleChange}
                        onFolderThemeChange={props.onFolderThemeChange}
                        onTitleChange={props.onNodeTitleChange}
                        onContextMenu={props.onNodeContextMenu}
                    />
                ) : (
                    <CanvasNode
                        key={node.id}
                        data={node}
                        renderLOD={gestureIds.has(node.id) ? "preview" : detail.get(node.id) || "full"}
                        dragOffset={props.dragPreview?.nodeIds.has(node.id) ? props.dragPreview : undefined}
                        scale={viewportScale}
                        isSelected={props.selectedNodeIds.has(node.id)}
                        isBlank={blankNodeIds.has(node.id)}
                        isDimmed={Boolean(dragDimKeepNodeIds && !dragDimKeepNodeIds.has(node.id))}
                        mediaActive={activeMediaNodeId === node.id}
                        onMediaPlayRequest={setActiveMediaNodeId}
                        isRelated={props.relatedNodeIds.has(node.id)}
                        isFocusRelated={props.activeNodeId === node.id}
                        isConnectionTarget={props.connectionTargetNodeId === node.id || props.batchConnectionPreview?.targetNodeId === node.id}
                        isConnecting={props.isConnecting}
                        hideConnectionRails={props.selectedNodeIds.size > 1}
                        connectionApproach={props.connectionApproach?.nodeId === node.id ? props.connectionApproach.point : undefined}
                        forceInputMounted={Boolean(props.batchConnectionPreview)}
                        batchCount={props.batchChildCountById.get(node.id) || 0}
                        batchExpanded={Boolean(node.metadata?.imageBatchExpanded)}
                        batchPreviewNodes={batchPreviews.get(node.id)}
                        batchClosing={Boolean(node.metadata?.batchRootId && props.collapsingBatchIds.has(node.metadata.batchRootId))}
                        batchOpening={props.openingBatchIds.has(node.metadata?.batchRootId || node.id)}
                        batchRecovering={props.collapsingBatchIds.has(node.id)}
                        batchPrimary={Boolean(node.metadata?.batchRootId && props.nodeById.get(node.metadata.batchRootId)?.metadata?.primaryImageId === node.id)}
                        batchMotion={props.batchMotionById.get(node.id)}
                        showImageInfo={props.showImageInfo}
                        disableMediaEffects={props.mediaEffectsDisabledNodeId === node.id}
                        resourceLabel={props.resourceReferenceByNodeId.get(node.id)}
                        referencePickState={props.referencePickStates?.get(node.id)}
                        onPickReference={props.onPickReference}
                        mentionReferences={props.mentionReferencesByNodeId.get(node.id) || EMPTY_RESOURCE_REFERENCES}
                        renderNodeContent={props.renderCanvasNodeContent}
                        drawingProjectId={props.projectId}
                        onMouseDown={props.onNodeMouseDown}
                        onHoverStart={props.onNodeHoverStart}
                        onHoverEnd={props.onNodeHoverEnd}
                        onConnectStart={props.onConnectStart}
                        onResize={props.onNodeResize}
                        onTitleChange={props.onNodeTitleChange}
                        onContentChange={props.onNodeContentChange}
                        onToggleBatch={props.onToggleBatch}
                        onSetBatchPrimary={props.onSetBatchPrimary}
                        onRetry={onRetry}
                        onReloadResource={onReloadResource}
                        onOpenTaskDetails={props.onOpenTaskDetails}
                        onViewImage={props.onViewImage}
                        onReplaceMedia={props.onReplaceMedia}
                        onOpenTextEditor={props.onOpenTextEditor}
                        onOpenPrevis={onOpenPrevis}
                        onOpenDrawing={props.onOpenDrawing}
                        onContextMenu={props.onNodeContextMenu}
                    />
                ),
            )}

            {connectionFlow ? <BatchConnectionTails {...props} connectionFlow={connectionFlow} /> : null}

            {!props.referencePickStates && props.selectedNodeBounds && !props.selectionBox ? (
                <div
                    ref={props.selectionBoundsElementRef}
                    data-canvas-selection-bounds
                    className="pointer-events-none absolute z-[var(--z-panel-floating)] rounded-xl"
                    style={{
                        left: props.selectedNodeBounds.left - 12 / viewportScale,
                        top: props.selectedNodeBounds.top - 12 / viewportScale,
                        width: props.selectedNodeBounds.width + 24 / viewportScale,
                        height: props.selectedNodeBounds.height + 24 / viewportScale,
                    }}
                >
                    {props.batchSourceNodeIds.length > 0 ? (
                        <BatchConnectionHandle count={props.batchSourceNodeIds.length} active={Boolean(props.batchConnectionPreview)} onPointerDown={(event) => props.onStartBatchConnection(event, props.batchSourceNodeIds)} />
                    ) : null}
                </div>
            ) : null}
        </>
    );
});

/** 表内终段覆盖节点底色，但不接收鼠标，避免细线阻挡格子与提示词。 */
const BatchConnectionTails = memo(function BatchConnectionTails(props: CanvasProjectWorldLayersProps & { connectionFlow: ReturnType<typeof planCanvasConnectionFlow> }) {
    const [preview, setPreview] = useState<ReadonlySet<string> | null>(null);
    const reduced = useReducedConnectionMotion();
    const groups = useMemo(() => {
        const result = new Map<string, CanvasDisplayConnection[]>();
        for (const item of props.displayConnections) {
            if (!parseBatchCellHandle(item.connection.toHandleId)) continue;
            const items = result.get(item.to.id) || [];
            items.push(item);
            result.set(item.to.id, items);
        }
        return result;
    }, [props.displayConnections]);
    // 批量表格的终段在节点上方，不能被底层描边覆盖。只刷新这些终段。
    useLayoutEffect(() => {
        const container = props.containerRef.current;
        if (!container || !groups.size) return;
        return subscribeCanvasEdgeSelectionPreview(container, (ids) => {
            setPreview((previous) => {
                if (!ids) return null;
                for (const items of groups.values()) {
                    if (items.some(({ connection }) => ids.has(connection.id) !== Boolean(previous?.has(connection.id)))) return ids;
                }
                return previous;
            });
        });
    }, [props.containerRef, groups]);
    return (
        <>
            {Array.from(groups, ([tableId, items]) => {
                const node = props.nodeById.get(tableId);
                if (!node) return null;
                const top = node.position.y + BATCH_TABLE_HEADER_HEIGHT + BATCH_COLUMN_HEADER_HEIGHT;
                const height = Math.max(0, node.height - BATCH_TABLE_HEADER_HEIGHT - BATCH_COLUMN_HEADER_HEIGHT);
                const scroll = props.batchScrollById?.[tableId];
                return (
                    <svg
                        key={tableId}
                        ref={registerCanvasScreenControl}
                        data-batch-cell-connections={tableId}
                        className="pointer-events-none absolute overflow-hidden"
                        viewBox={`${node.position.x} ${top} ${node.width} ${height}`}
                        style={{ left: node.position.x, top, width: node.width, height, zIndex: "var(--z-node-active)" }}
                    >
                        {items.map((item) => (
                            <BatchConnectionTail
                                key={item.connection.id}
                                item={item}
                                top={top}
                                scroll={scroll}
                                fromScrollTop={props.scriptScrollTopById[item.from.id] || 0}
                                fromBatchScroll={props.batchScrollById?.[item.from.id]}
                                active={
                                    props.relatedConnectionIds.has(item.connection.id) ||
                                    (props.selectionBox ? Boolean(preview?.has(item.connection.id)) : props.selectedConnectionId === item.connection.id || Boolean(props.selectedConnectionIds?.has(item.connection.id)))
                                }
                                generationFlow={props.connectionFlow.generation.get(item.connection.id)}
                                staticHighlight={Boolean(props.selectionBox) || props.connectionFlow.bulk}
                                reduced={reduced}
                            />
                        ))}
                    </svg>
                );
            })}
        </>
    );
});

function BatchConnectionTail({
    item,
    top,
    scroll,
    fromScrollTop,
    fromBatchScroll,
    active,
    generationFlow,
    staticHighlight,
    reduced,
}: {
    item: CanvasDisplayConnection;
    top: number;
    scroll?: BatchScroll;
    fromScrollTop: number;
    fromBatchScroll?: BatchScroll;
    active: boolean;
    generationFlow?: GenerationFlow;
    staticHighlight: boolean;
    reduced: boolean;
}) {
    const { t } = useTranslation();
    const theme = canvasThemes[useActiveTheme()];
    const from = useCanvasVisualNode(item.from);
    const to = useCanvasVisualNode(item.to);
    const cell = batchCellAnchor(to, item.connection.toHandleId, scroll);
    if (!cell) return null;
    const path = canvasConnectionPath(item.connection, from, to, fromScrollTop, 0, fromBatchScroll, scroll);
    const emphasized = active || Boolean(generationFlow);
    const showEmphasis = !reduced && (generationFlow ? generationFlow.mode === "animated" : active && !staticHighlight);
    return (
        <g>
            <path d={path.pathD} fill="none" stroke={emphasized && !showEmphasis ? theme.connection.beam : theme.connection.stroke} strokeWidth={canvasScreenStrokeWidth(CANVAS_CONNECTION_STROKE_WIDTH)} strokeOpacity={0.8} />
            {showEmphasis ? <CanvasConnectionBeam path={path} color={theme.connection.beam} generationFlow={generationFlow} /> : null}
            <circle cx={cell.x} cy={cell.y} r={3} fill={theme.connection.beam} fillOpacity={emphasized ? 1 : 0.65} />
            {active && cell.clipped ? (
                <text x={cell.x + 8} y={cell.y <= top + 8 ? cell.y + 15 : cell.y - 8} fill="var(--foreground)" fontSize={12}>
                    {t("canvasPage.worldLayers.scrollToView", { label: cell.label })}
                </text>
            ) : null}
        </g>
    );
}

function BatchConnectionHandle({ count, active, onPointerDown }: { count: number; active: boolean; onPointerDown: (event: ReactPointerEvent) => void }) {
    const { t } = useTranslation();
    const buttonStyle: CSSProperties = {
        right: 0,
        top: "50%",
        width: 30,
        height: 30,
        transform: `${CANVAS_SCREEN_CONTROL_SCALE} translateX(18px)`,
        background: active ? "var(--workspace-accent)" : "var(--workspace-surface-strong)",
        borderColor: active ? "var(--workspace-accent)" : "var(--workspace-border)",
        color: active ? "var(--workspace-accent-foreground)" : "var(--foreground)",
    };
    return (
        <button
            ref={registerCanvasScreenControl}
            type="button"
            data-canvas-no-zoom
            data-icon-only
            className="pointer-events-auto absolute grid -translate-y-1/2 translate-x-1/2 place-items-center rounded-full border shadow-md transition-opacity duration-150 hover:opacity-85 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
            style={buttonStyle}
            title={t("canvasPage.worldLayers.batchConnect", { count })}
            aria-label={t("canvasPage.worldLayers.batchConnect", { count })}
            onPointerDown={onPointerDown}
        >
            <Link2 size={14} strokeWidth={2} />
            <span className="sr-only">{t("canvasPage.worldLayers.connectNodes", { count })}</span>
        </button>
    );
}
