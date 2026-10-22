import React, { useState } from "react";
import type { CSSProperties, MouseEvent as ReactMouseEvent } from "react";

import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { STORYBOARD_HEADER_HEIGHT, STORYBOARD_ROW_HEIGHT, storyboardTableHeight } from "@/lib/canvas/canvas-storyboard-layout";
import { batchReferenceHandleY } from "@/lib/canvas/canvas-batch-table";
import { batchCellAnchor, parseBatchCellHandle, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import type { CanvasConnection, CanvasNodeData, ConnectionHandle, Position } from "@/types/canvas";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";

export const ConnectionPath = React.memo(function ConnectionPath({
    connection,
    from: sourceFrom,
    to: sourceTo,
    fromScrollTop = 0,
    toScrollTop = 0,
    fromBatchScroll,
    toBatchScroll,
    active,
    visualMode = "full",
    hideVisual = false,
    onSelect,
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
    visualMode?: "full" | "hover-only";
    hideVisual?: boolean;
    onSelect: () => void;
    onContextMenu?: (event: ReactMouseEvent<SVGPathElement>) => void;
}) {
    const theme = canvasThemes[useActiveTheme()];
    const from = useCanvasVisualNode(sourceFrom);
    const to = useCanvasVisualNode(sourceTo);
    const [hovered, setHovered] = useState(false);
    const { pathD, startX, startY, endX, endY } = canvasConnectionPath(connection, from, to, fromScrollTop, toScrollTop, fromBatchScroll, toBatchScroll);
    const targetCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
    const emphasized = active || hovered;
    const showVisual = !hideVisual && (visualMode === "full" || hovered);
    const showEmphasis = !hideVisual && emphasized;
    if (!pathD) return null;

    return (
        <g>
            {targetCell ? <title>{targetCell.label}{targetCell.clipped ? "（位于表格滚动区域外）" : ""}</title> : null}
            {targetCell?.clipped && !hideVisual && emphasized ? <text x={endX + 8} y={endY - 8} fill={theme.node.text} fontSize={12} style={{ pointerEvents: "none" }}>{targetCell.label} · 滚动查看</text> : null}
            <path
                data-connection-id={connection.id}
                d={pathD}
                stroke="transparent"
                strokeWidth="16"
                vectorEffect="non-scaling-stroke"
                fill="none"
                style={{ cursor: "pointer", pointerEvents: "stroke" }}
                onMouseEnter={() => setHovered(true)}
                onMouseLeave={() => setHovered(false)}
                onClick={(event) => {
                    event.stopPropagation();
                    onSelect();
                }}
                onContextMenu={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    onContextMenu?.(event);
                }}
            />
            {showVisual ? <path
                d={pathD}
                stroke={theme.connection.stroke}
                strokeWidth={CANVAS_CONNECTION_STROKE_WIDTH}
                vectorEffect="non-scaling-stroke"
                strokeOpacity={0.8}
                fill="none"
                strokeLinecap="round"
                strokeLinejoin="round"
                style={{ pointerEvents: "none" }}
            /> : null}
            {showVisual ? <>
                <circle cx={startX} cy={startY} r={2.5} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} vectorEffect="non-scaling-stroke" style={{ pointerEvents: "none" }} />
                <circle cx={endX} cy={endY} r={2.5} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} vectorEffect="non-scaling-stroke" style={{ pointerEvents: "none" }} />
            </> : null}
            {showEmphasis ? <CanvasConnectionGlint pathD={pathD} dual delay={connectionGlintDelay(connection.id)} /> : null}
        </g>
    );
}, (previous, next) => previous.connection === next.connection && previous.from === next.from && previous.to === next.to && previous.active === next.active && previous.visualMode === next.visualMode && previous.hideVisual === next.hideVisual && previous.fromScrollTop === next.fromScrollTop && previous.toScrollTop === next.toScrollTop && previous.fromBatchScroll?.top === next.fromBatchScroll?.top && previous.fromBatchScroll?.left === next.fromBatchScroll?.left && previous.toBatchScroll?.top === next.toBatchScroll?.top && previous.toBatchScroll?.left === next.toBatchScroll?.left);

// LibTV 风格流光：白/冷白细线上跑一段蓝色光带，头部更亮，尾部渐细。
// 路径统一归一化到 300 单位，三条光带共用同一个周期，只有头部相位领先。
export const GLINT_PERIOD = 300;
export const GLINT_TAIL_LENGTH = 40;
export const GLINT_HEAD_LENGTH = 14;
export const GLINT_HEAD_LEAD = GLINT_TAIL_LENGTH - GLINT_HEAD_LENGTH;
export const GLINT_TAIL_COLOR = "#3f9bff";
export const GLINT_HEAD_COLOR = "#eaf8ff";

export function connectionGlintDelay(connectionId: string) {
    let hash = 0;
    for (let index = 0; index < connectionId.length; index += 1) hash = (hash * 31 + connectionId.charCodeAt(index)) | 0;
    return (Math.abs(hash) % 24) / 10;
}

export function CanvasConnectionGlint({ pathD, dual = false, delay = 0 }: { pathD: string; dual?: boolean; delay?: number }) {
    // 两条相位差半个周期：普通连线单光点，选中/悬停升级成双光点。
    const passes = dual ? [0, 1] : [0];
    return <g data-connection-glint aria-hidden="true" style={{ pointerEvents: "none" }}>
        {passes.map((pass) => {
            const style = { animationDelay: `${-(delay + pass * 2.4)}s` } as CSSProperties;
            return <React.Fragment key={pass}>
                <path className="canvas-connection-glint-halo" data-glint-layer="halo" d={pathD} pathLength={300} stroke={GLINT_TAIL_COLOR} strokeWidth={8} strokeOpacity={0.22} strokeDasharray={`${GLINT_TAIL_LENGTH} ${GLINT_PERIOD - GLINT_TAIL_LENGTH}`} strokeLinecap="round" fill="none" style={style} />
                <path className="canvas-connection-glint-tail" data-glint-layer="tail" d={pathD} pathLength={300} stroke={GLINT_TAIL_COLOR} strokeWidth={2.4} strokeOpacity={0.78} strokeDasharray={`${GLINT_TAIL_LENGTH} ${GLINT_PERIOD - GLINT_TAIL_LENGTH}`} strokeLinecap="round" fill="none" style={style} />
                <path className="canvas-connection-glint-head" data-glint-layer="head" d={pathD} pathLength={300} stroke={GLINT_HEAD_COLOR} strokeWidth={1.8} strokeOpacity={1} strokeDasharray={`${GLINT_HEAD_LENGTH} ${GLINT_PERIOD - GLINT_HEAD_LENGTH}`} strokeLinecap="round" fill="none" style={style} />
            </React.Fragment>;
        })}
    </g>;
}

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
    return <g data-connection-beam aria-hidden="true" style={{ pointerEvents: "none" }}>
        {BEAM_LAYERS.map(({ length, offset, width, opacity }) => <path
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
        />)}
    </g>;
}

export function canvasConnectionPath(connection: CanvasConnection, from: CanvasNodeData, to: CanvasNodeData, fromScrollTop = 0, toScrollTop = 0, fromBatchScroll?: BatchScroll, toBatchScroll?: BatchScroll) {
    const fromCell = batchCellAnchor(from, connection.fromHandleId, fromBatchScroll);
    const toCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
    if ((parseBatchCellHandle(connection.fromHandleId) && !fromCell) || (parseBatchCellHandle(connection.toHandleId) && !toCell)) return { pathD: "", length: 0, startX: 0, startY: 0, endX: 0, endY: 0 };
    const startX = fromCell?.x ?? from.position.x + from.width;
    const startY = fromCell?.y ?? connectionHandleY(from, connection.fromHandleId, fromScrollTop);
    const endX = toCell?.x ?? to.position.x;
    const endY = toCell?.y ?? connectionHandleY(to, connection.toHandleId, toScrollTop);
    const dx = Math.abs(endX - startX);
    const curvature = Math.max(dx * 0.5, 50);
    const control1 = { x: startX + curvature, y: startY };
    const control2 = { x: endX - curvature, y: endY };
    return {
        pathD: `M ${startX} ${startY} C ${control1.x} ${control1.y}, ${control2.x} ${control2.y}, ${endX} ${endY}`,
        length: cubicBezierLength({ x: startX, y: startY }, control1, control2, { x: endX, y: endY }),
        startX,
        startY,
        endX,
        endY,
    };
}

// 流光要沿曲线匀速跑，需要按真实弧长推进；20 段折线近似足够（误差 < 0.5%）。
export function cubicBezierLength(p0: Position, p1: Position, p2: Position, p3: Position, samples = 20) {
    let length = 0;
    let previousX = p0.x;
    let previousY = p0.y;
    for (let index = 1; index <= samples; index += 1) {
        const t = index / samples;
        const mt = 1 - t;
        const x = mt ** 3 * p0.x + 3 * mt ** 2 * t * p1.x + 3 * mt * t ** 2 * p2.x + t ** 3 * p3.x;
        const y = mt ** 3 * p0.y + 3 * mt ** 2 * t * p1.y + 3 * mt * t ** 2 * p2.y + t ** 3 * p3.y;
        length += Math.hypot(x - previousX, y - previousY);
        previousX = x;
        previousY = y;
    }
    return Math.round(length);
}

export function activeConnectionPath(node: CanvasNodeData | undefined, handle: ConnectionHandle, mouseWorld: Position, nodeScrollTop = 0, nodeBatchScroll?: BatchScroll) {
    if (!node) return "";
    const nodeCell = batchCellAnchor(node, handle.handleId, nodeBatchScroll);
    if (parseBatchCellHandle(handle.handleId) && !nodeCell) return "";
    const startX = handle.handleType === "source" ? node.position.x + node.width : mouseWorld.x;
    const startY = handle.handleType === "source" ? connectionHandleY(node, handle.handleId, nodeScrollTop) : mouseWorld.y;
    const endX = handle.handleType === "source" ? mouseWorld.x : nodeCell?.x ?? node.position.x;
    const endY = handle.handleType === "source" ? mouseWorld.y : nodeCell?.y ?? connectionHandleY(node, handle.handleId, nodeScrollTop);
    // 悬停目标由卡片反馈；松手前的自由端始终跟随指针。
    const distance = Math.abs(endX - startX);
    return `M ${startX} ${startY} C ${startX + distance * 0.5} ${startY}, ${endX - distance * 0.5} ${endY}, ${endX} ${endY}`;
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
