import React, { useState } from "react";
import type { CSSProperties, MouseEvent as ReactMouseEvent } from "react";
import { useTranslation } from "react-i18next";

import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { STORYBOARD_HEADER_HEIGHT, STORYBOARD_ROW_HEIGHT, storyboardTableHeight } from "@/lib/canvas/canvas-storyboard-layout";
import { batchReferenceHandleY } from "@/lib/canvas/canvas-batch-table";
import { batchCellAnchor, parseBatchCellHandle, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import type { CanvasConnection, CanvasNodeData, ConnectionHandle, Position } from "@/types/canvas";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";

export const ConnectionPath = React.memo(
    function ConnectionPath({
        connection,
        from: sourceFrom,
        to: sourceTo,
        fromScrollTop = 0,
        toScrollTop = 0,
        fromBatchScroll,
        toBatchScroll,
        active,
        selected = false,
        visualMode = "full",
        hideVisual = false,
        onSelect,
        onDelete,
        onContextMenu,
    }: {
        connection: CanvasConnection;
        from: CanvasNodeData;
        to: CanvasNodeData;
        fromScrollTop?: number;
        toScrollTop?: number;
        fromBatchScroll?: BatchScroll;
        toBatchScroll?: BatchScroll;
        active: boolean;
        /** 仅真正选中（非相关高亮）时显示剪刀，剪刀跟随鼠标投影到曲线最近点。 */
        selected?: boolean;
        visualMode?: "full" | "hover-only";
        hideVisual?: boolean;
        onSelect: () => void;
        onDelete?: () => void;
        onContextMenu?: (event: ReactMouseEvent<SVGPathElement>) => void;
    }) {
        const { t } = useTranslation();
        const theme = canvasThemes[useActiveTheme()];
        const from = useCanvasVisualNode(sourceFrom);
        const to = useCanvasVisualNode(sourceTo);
        const [hovered, setHovered] = useState(false);
        const [scissorsPoint, setScissorsPoint] = useState<Position | null>(null);
        const { pathD, startX, startY, endX, endY, control1X, control1Y, control2X, control2Y } = canvasConnectionPath(connection, from, to, fromScrollTop, toScrollTop, fromBatchScroll, toBatchScroll);
        // 剪刀跟手：把指针换算到世界坐标，投影到贝塞尔曲线最近点，剪刀始终贴在线段上。
        const trackScissors = (event: ReactMouseEvent<SVGGElement | SVGPathElement>) => {
            if (!onDelete) return;
            const svg = event.currentTarget.ownerSVGElement;
            const matrix = svg?.getScreenCTM()?.inverse();
            if (!svg || !matrix) return;
            const pointer = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix);
            setScissorsPoint(nearestPointOnCubicBezier(pointer, { x: startX, y: startY }, { x: control1X, y: control1Y }, { x: control2X, y: control2Y }, { x: endX, y: endY }));
        };
        const targetCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
        const emphasized = active || hovered;
        const showVisual = !hideVisual && (visualMode === "full" || hovered);
        const showEmphasis = !hideVisual && emphasized;
        if (!pathD) return null;

        return (
            <g
                onMouseMove={trackScissors}
                onMouseLeave={() => {
                    setHovered(false);
                    setScissorsPoint(null);
                }}
            >
                {targetCell ? <title>{targetCell.clipped ? t("canvasA.connections.clippedHint", { label: targetCell.label }) : targetCell.label}</title> : null}
                {targetCell?.clipped && !hideVisual && emphasized ? (
                    <text x={endX + 8} y={endY - 8} fill={theme.node.text} fontSize={12} style={{ pointerEvents: "none" }}>
                        {t("canvasA.connections.scrollToView", { label: targetCell.label })}
                    </text>
                ) : null}
                <path
                    data-connection-id={connection.id}
                    d={pathD}
                    stroke="transparent"
                    strokeWidth="16"
                    vectorEffect="non-scaling-stroke"
                    fill="none"
                    style={{ cursor: "pointer", pointerEvents: "stroke" }}
                    onMouseEnter={() => setHovered(true)}
                    onClick={(event) => {
                        event.stopPropagation();
                        // 已选中时在任意位置点击线段即断开；未选中时先选中，并立即在点击处显示剪刀。
                        if (selected && onDelete) onDelete();
                        else {
                            trackScissors(event);
                            onSelect();
                        }
                    }}
                    onContextMenu={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        onContextMenu?.(event);
                    }}
                />
                {showVisual ? (
                    <path
                        d={pathD}
                        stroke={theme.connection.stroke}
                        strokeWidth={CANVAS_CONNECTION_STROKE_WIDTH}
                        vectorEffect="non-scaling-stroke"
                        strokeOpacity={0.8}
                        fill="none"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        style={{ pointerEvents: "none" }}
                    />
                ) : null}
                {showVisual ? (
                    <>
                        <circle cx={startX} cy={startY} r={2.5} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} vectorEffect="non-scaling-stroke" style={{ pointerEvents: "none" }} />
                        <circle cx={endX} cy={endY} r={2.5} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} vectorEffect="non-scaling-stroke" style={{ pointerEvents: "none" }} />
                    </>
                ) : null}
                {showEmphasis ? <CanvasConnectionBeam pathD={pathD} color={theme.connection.beam} /> : null}
                {selected && onDelete && !hideVisual && scissorsPoint ? (
                    <g
                        data-connection-scissors={connection.id}
                        role="button"
                        aria-label={t("canvasA.connections.cut")}
                        style={{
                            cursor: "pointer",
                            pointerEvents: "all",
                            transform: `translate(${scissorsPoint.x}px, ${scissorsPoint.y}px) scale(calc(1 / var(--canvas-committed-scale, 1)))`,
                            transformOrigin: "0 0",
                        }}
                        onPointerDown={(event) => event.stopPropagation()}
                        onMouseDown={(event) => event.stopPropagation()}
                        onClick={(event) => {
                            event.stopPropagation();
                            onDelete();
                        }}
                    >
                        <title>{t("canvasA.connections.cut")}</title>
                        <circle r={11} fill={theme.spatial.elevated} stroke={theme.connection.beam} strokeWidth={1.2} />
                        {/* 剪刀：两刃交叉 + 双环手柄 */}
                        <g stroke={theme.connection.beam} strokeWidth={1.4} strokeLinecap="round" fill="none">
                            <path d="M-4.5 -4.5 L4 3.5" />
                            <path d="M-4.5 4.5 L4 -3.5" />
                            <circle cx={-5.5} cy={-5.5} r={1.9} />
                            <circle cx={-5.5} cy={5.5} r={1.9} />
                        </g>
                    </g>
                ) : null}
            </g>
        );
    },
    (previous, next) =>
        previous.connection === next.connection &&
        previous.from === next.from &&
        previous.to === next.to &&
        previous.active === next.active &&
        previous.selected === next.selected &&
        previous.onDelete === next.onDelete &&
        previous.visualMode === next.visualMode &&
        previous.hideVisual === next.hideVisual &&
        previous.fromScrollTop === next.fromScrollTop &&
        previous.toScrollTop === next.toScrollTop &&
        previous.fromBatchScroll?.top === next.fromBatchScroll?.top &&
        previous.fromBatchScroll?.left === next.fromBatchScroll?.left &&
        previous.toBatchScroll?.top === next.toBatchScroll?.top &&
        previous.toBatchScroll?.left === next.toBatchScroll?.left,
);

const BEAM_LAYERS = [0.35, 0.6, 0.9, 1.2, CANVAS_CONNECTION_STROKE_WIDTH, 1.65, 1.9, 2.1].map((width, index) => ({
    length: 36 - index * 4,
    offset: -index * 4,
    width,
    opacity: 0.14 + index * 0.07,
}));

export function CanvasConnectionBeam({ pathD, color }: { pathD: string; color: string }) {
    // 前缘对齐，靠近头部的短层逐渐加宽、加深，形成圆头细尾的水滴轮廓。
    // 各层都沿原曲线行进，转弯时尾部自然贴线，底线宽度不受影响。
    // 统一周期为路径的三分之一，循环无跳帧；动画由 CSS 驱动，不逐帧更新 React。
    return (
        <g data-connection-beam aria-hidden="true" style={{ pointerEvents: "none" }}>
            {BEAM_LAYERS.map(({ length, offset, width, opacity }) => (
                <path
                    key={length}
                    className="canvas-connection-comet"
                    d={pathD}
                    pathLength={300}
                    stroke={color}
                    strokeWidth={width}
                    strokeOpacity={opacity}
                    strokeDasharray={`${length} ${100 - length}`}
                    strokeDashoffset={offset}
                    strokeLinecap="round"
                    fill="none"
                    style={{ "--canvas-beam-offset": `${offset}px`, strokeWidth: `calc(${width}px / var(--canvas-committed-scale, 1))` } as CSSProperties}
                />
            ))}
        </g>
    );
}

export function canvasConnectionPath(connection: CanvasConnection, from: CanvasNodeData, to: CanvasNodeData, fromScrollTop = 0, toScrollTop = 0, fromBatchScroll?: BatchScroll, toBatchScroll?: BatchScroll) {
    const fromCell = batchCellAnchor(from, connection.fromHandleId, fromBatchScroll);
    const toCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
    if ((parseBatchCellHandle(connection.fromHandleId) && !fromCell) || (parseBatchCellHandle(connection.toHandleId) && !toCell)) return { pathD: "", startX: 0, startY: 0, endX: 0, endY: 0, control1X: 0, control1Y: 0, control2X: 0, control2Y: 0 };
    const startX = fromCell?.x ?? from.position.x + from.width;
    const startY = fromCell?.y ?? connectionHandleY(from, connection.fromHandleId, fromScrollTop);
    const endX = toCell?.x ?? to.position.x;
    const endY = toCell?.y ?? connectionHandleY(to, connection.toHandleId, toScrollTop);
    const controlOffset = connectionCurveControlOffset(startX, endX);
    return {
        pathD: bezierConnectionPath(startX, startY, endX, endY),
        startX,
        startY,
        endX,
        endY,
        control1X: startX + controlOffset,
        control1Y: startY,
        control2X: endX - controlOffset,
        control2Y: endY,
    };
}

function bezierConnectionPath(startX: number, startY: number, endX: number, endY: number) {
    const controlOffset = connectionCurveControlOffset(startX, endX);
    return `M ${startX} ${startY} C ${startX + controlOffset} ${startY}, ${endX - controlOffset} ${endY}, ${endX} ${endY}`;
}

/** 指针到三次贝塞尔曲线的最近点：粗采样定位区间，再二分细化，跟手不抖动。 */
function nearestPointOnCubicBezier(pointer: Position, p0: Position, p1: Position, p2: Position, p3: Position): Position {
    const pointAt = (t: number): Position => {
        const u = 1 - t;
        return {
            x: u * u * u * p0.x + 3 * u * u * t * p1.x + 3 * u * t * t * p2.x + t * t * t * p3.x,
            y: u * u * u * p0.y + 3 * u * u * t * p1.y + 3 * u * t * t * p2.y + t * t * t * p3.y,
        };
    };
    const distanceSq = (t: number) => {
        const point = pointAt(t);
        return (point.x - pointer.x) ** 2 + (point.y - pointer.y) ** 2;
    };
    const samples = 48;
    let bestT = 0;
    let bestDistance = Infinity;
    for (let index = 0; index <= samples; index++) {
        const t = index / samples;
        const distance = distanceSq(t);
        if (distance < bestDistance) {
            bestDistance = distance;
            bestT = t;
        }
    }
    let low = Math.max(0, bestT - 1 / samples);
    let high = Math.min(1, bestT + 1 / samples);
    for (let iteration = 0; iteration < 24; iteration++) {
        const left = low + (high - low) / 3;
        const right = high - (high - low) / 3;
        if (distanceSq(left) < distanceSq(right)) high = right;
        else low = left;
    }
    return pointAt((low + high) / 2);
}

function connectionCurveControlOffset(startX: number, endX: number) {
    const distance = Math.abs(endX - startX);
    const direction = endX < startX ? -1 : 1;
    return direction * Math.max(distance * 0.5, 50);
}

export function activeConnectionPath(node: CanvasNodeData | undefined, handle: ConnectionHandle, mouseWorld: Position, nodeScrollTop = 0, nodeBatchScroll?: BatchScroll) {
    if (!node) return "";
    const nodeCell = batchCellAnchor(node, handle.handleId, nodeBatchScroll);
    if (parseBatchCellHandle(handle.handleId) && !nodeCell) return "";
    const startX = handle.handleType === "source" ? node.position.x + node.width : mouseWorld.x;
    const startY = handle.handleType === "source" ? connectionHandleY(node, handle.handleId, nodeScrollTop) : mouseWorld.y;
    const endX = handle.handleType === "source" ? mouseWorld.x : (nodeCell?.x ?? node.position.x);
    const endY = handle.handleType === "source" ? mouseWorld.y : (nodeCell?.y ?? connectionHandleY(node, handle.handleId, nodeScrollTop));
    // 悬停目标由卡片反馈；松手前的自由端始终跟随指针。
    return bezierConnectionPath(startX, startY, endX, endY);
}

/**
 * 连线在节点上的接入 Y。
 *
 * 单端口的一侧（左右各一个出入口，除分镜脚本外都是）**永远取边的正中**：
 * 之前按鼠标落点比例取 Y，多条线接同一个端口就会沿着边散开，视觉上像节点有很多端口。
 * 真正的多端口只存在于分镜脚本的 `row:` 句柄；普通节点始终连接到边缘
 * 垂直中心，避免同一个节点因鼠标落点产生漂移的“伪端口”。
 */
export function connectionHandleY(node: CanvasNodeData, handleId?: string, scrollTop = 0) {
    const batchY = batchReferenceHandleY(node, handleId);
    if (batchY !== undefined) return batchY;
    if (handleId === "storyboard:context") return node.position.y + node.height - (node.metadata?.storyboardComposerHeight || 104) / 2;
    if (!handleId?.startsWith("row:")) return node.position.y + node.height / 2;
    const rowId = handleId.slice(4);
    const index = (node.metadata?.storyboard?.rows || []).findIndex((row) => row.id === rowId);
    if (index < 0) return node.position.y + node.height / 2;
    const tableHeight = storyboardTableHeight(node.height, node.metadata?.storyboardComposerHeight);
    const localY = Math.min(Math.max(index * STORYBOARD_ROW_HEIGHT + STORYBOARD_ROW_HEIGHT / 2 - scrollTop, 4), tableHeight - 4);
    return node.position.y + STORYBOARD_HEADER_HEIGHT + localY;
}
