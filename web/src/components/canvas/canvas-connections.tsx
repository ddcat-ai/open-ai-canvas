import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { MouseEvent as ReactMouseEvent } from "react";
import { useTranslation } from "react-i18next";
import "./canvas-connections.css";

import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { batchCellAnchor, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import type { CanvasConnection, CanvasNodeData, Position } from "@/types/canvas";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";
import { activeConnectionPath, canvasConnectionPath } from "@/lib/canvas/canvas-connection-path";
import { CANVAS_SCREEN_CONTROL_SCALE, canvasScreenStrokeWidth } from "@/lib/canvas/canvas-live-viewport";
import { CANVAS_CONNECTION_HIT_WIDTH, connectionHandleY, nearestPointOnCubicBezier } from "@/lib/canvas/canvas-connection-geometry";
export { activeConnectionPath, canvasConnectionPath, connectionHandleY };

const SCISSORS_EXIT_DELAY = 120;
const SCISSORS_EXIT_DURATION = 150;

function useReducedConnectionMotion() {
    const [reduced, setReduced] = useState(() => typeof window !== "undefined" && Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)").matches));
    useEffect(() => {
        const query = window.matchMedia?.("(prefers-reduced-motion: reduce)");
        if (!query) return;
        const sync = () => setReduced(query.matches);
        sync();
        query.addEventListener("change", sync);
        return () => query.removeEventListener("change", sync);
    }, []);
    return reduced;
}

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
        visualMode?: "full" | "hover-only" | "bulk";
        hideVisual?: boolean;
        onSelect: (connectionId: string) => void;
        onDelete?: (connectionId: string) => void;
        onContextMenu?: (event: ReactMouseEvent<SVGPathElement>, connectionId: string) => void;
    }) {
        const { t } = useTranslation();
        const theme = canvasThemes[useActiveTheme()];
        const from = useCanvasVisualNode(sourceFrom);
        const to = useCanvasVisualNode(sourceTo);
        const [hovered, setHovered] = useState(false);
        const [scissorsPoint, setScissorsPoint] = useState<Position | null>(null);
        const [scissorsExit, setScissorsExit] = useState<"hidden" | "enter" | "exit">("hidden");
        const [scissorsReleaseBlocked, setScissorsReleaseBlocked] = useState(false);
        const [connectionHovered, setConnectionHovered] = useState(false);
        const scissorsRef = useRef<SVGGElement>(null);
        const scissorsGate = useRef(false);
        const scissorsInside = useRef(false);
        const scissorsTimers = useRef<{ exit: number | null; remove: number | null; enter: number | null }>({ exit: null, remove: null, enter: null });
        const reduced = useReducedConnectionMotion();
        const path = canvasConnectionPath(connection, from, to, fromScrollTop, toScrollTop, fromBatchScroll, toBatchScroll);
        const { pathD } = path;
        // 剪刀跟手：把指针换算到世界坐标，投影到贝塞尔曲线最近点，剪刀始终贴在线段上。
        const clearScissorsTimers = () => {
            for (const key of ["exit", "remove", "enter"] as const) {
                if (scissorsTimers.current[key] !== null) window.clearTimeout(scissorsTimers.current[key]!);
                scissorsTimers.current[key] = null;
            }
        };
        const hideScissors = () => {
            clearScissorsTimers();
            scissorsInside.current = false;
            setScissorsReleaseBlocked(false);
            setScissorsPoint(null);
            setScissorsExit("hidden");
        };
        const retractScissors = () => {
            clearScissorsTimers();
            scissorsGate.current = false;
            scissorsInside.current = false;
            if (reduced) {
                hideScissors();
                return;
            }
            setHovered(false);
            setScissorsReleaseBlocked(true);
            scissorsTimers.current.exit = window.setTimeout(() => {
                scissorsTimers.current.exit = null;
                setScissorsExit("exit");
                scissorsTimers.current.remove = window.setTimeout(() => hideScissors(), SCISSORS_EXIT_DURATION);
            }, SCISSORS_EXIT_DELAY);
        };
        const revealScissors = (point?: Position) => {
            if (!onDelete || !selected) return;
            clearScissorsTimers();
            scissorsGate.current = true;
            scissorsInside.current = true;
            setHovered(true);
            setScissorsReleaseBlocked(false);
            if (point) setScissorsPoint(point);
            setScissorsExit("enter");
        };
        const updateScissors = (event: { currentTarget: SVGGElement | SVGPathElement; clientX: number; clientY: number }) => {
            if (!onDelete) return;
            const svg = event.currentTarget.ownerSVGElement;
            const matrix = svg?.getScreenCTM()?.inverse();
            if (!svg || !matrix || typeof event.clientX !== "number" || typeof event.clientY !== "number") return;
            const pointer = typeof DOMPoint !== "undefined" ? new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix) : { x: event.clientX - svg.getBoundingClientRect().left, y: event.clientY - svg.getBoundingClientRect().top };
            const point = nearestPointOnCubicBezier({ p0: { x: path.startX, y: path.startY }, p1: { x: path.control1X, y: path.control1Y }, p2: { x: path.control2X, y: path.control2Y }, p3: { x: path.endX, y: path.endY } }, pointer);
            if (selected) revealScissors(point);
            else setScissorsPoint(point);
        };
        useLayoutEffect(() => {
            if (!selected || !onDelete) hideScissors();
            else if (scissorsPoint && scissorsExit === "hidden") revealScissors();
        }, [selected, onDelete, connection.id]);
        useLayoutEffect(() => {
            const scissors = scissorsRef.current;
            if (!scissors) return;
            const hidden = scissorsExit === "hidden";
            const exiting = scissorsExit === "exit";
            scissors.style.pointerEvents = hidden || exiting ? "none" : "all";
            scissors.style.opacity = hidden || exiting ? "0" : "1";
            scissors.style.display = hidden ? "none" : "";
        }, [scissorsPoint, scissorsExit, selected, reduced]);
        useEffect(() => () => clearScissorsTimers(), [connection.id]);
        useEffect(() => {
            const clearHover = () => {
                setHovered(false);
                setConnectionHovered(false);
            };
            window.addEventListener("blur", clearHover);
            return () => window.removeEventListener("blur", clearHover);
        }, []);
        useEffect(() => {
            if (!scissorsReleaseBlocked) return;
            const release = () => setScissorsReleaseBlocked(false);
            window.addEventListener("pointerup", release, true);
            window.addEventListener("pointercancel", release, true);
            window.addEventListener("blur", release);
            return () => {
                window.removeEventListener("pointerup", release, true);
                window.removeEventListener("pointercancel", release, true);
                window.removeEventListener("blur", release);
            };
        }, [scissorsReleaseBlocked]);
        const targetCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
        const emphasized = !hideVisual && (active || hovered || selected);
        const showVisual = !hideVisual && (visualMode === "full" || hovered || selected || (active && reduced));
        // 大选集保留静态选中描边，只有指针所在的连线运行流光动画。
        const showEmphasis = emphasized && (visualMode !== "bulk" || hovered);
        if (!pathD) return null;

        return (
            <g
                onMouseMove={(event) => updateScissors(event)}
                onPointerMove={(event) => updateScissors(event)}
                onPointerEnter={(event) => {
                    if (event.pointerType === "mouse" && (scissorsGate.current || scissorsExit !== "hidden")) revealScissors();
                }}
                onPointerLeave={(event) => {
                    if (event.pointerType === "mouse" && selected && scissorsGate.current) retractScissors();
                }}
                onMouseLeave={() => {
                    setHovered(false);
                    setConnectionHovered(false);
                }}
            >
                {targetCell ? <title>{targetCell.clipped ? t("canvasA.connections.clippedHint", { label: targetCell.label }) : targetCell.label}</title> : null}
                {targetCell?.clipped && !hideVisual && emphasized ? (
                    <text x={path.endX + 8} y={path.endY - 8} fill={theme.node.text} fontSize={12} style={{ pointerEvents: "none" }}>
                        {t("canvasA.connections.scrollToView", { label: targetCell.label })}
                    </text>
                ) : null}
                <path
                    data-connection-id={connection.id}
                    d={pathD}
                    stroke="transparent"
                    strokeWidth={2 * CANVAS_CONNECTION_HIT_WIDTH}
                    fill="none"
                    style={{ cursor: "pointer", pointerEvents: "stroke", strokeWidth: canvasScreenStrokeWidth(2 * CANVAS_CONNECTION_HIT_WIDTH) }}
                    onMouseEnter={() => {
                        setHovered(true);
                        setConnectionHovered(true);
                    }}
                    onMouseLeave={() => setConnectionHovered(false)}
                    onClick={(event) => {
                        event.stopPropagation();
                        // 已选中时在任意位置点击线段即断开；未选中时先选中，并立即在点击处显示剪刀。
                        if (selected && onDelete) onDelete(connection.id);
                        else {
                            updateScissors(event);
                            onSelect(connection.id);
                        }
                    }}
                    onContextMenu={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                        onContextMenu?.(event, connection.id);
                    }}
                />
                {showVisual ? (
                    <path
                        className="canvas-connection-visible"
                        d={pathD}
                        stroke={emphasized ? theme.connection.beam : theme.connection.stroke}
                        strokeWidth={canvasScreenStrokeWidth(hovered || selected ? 1.5 : CANVAS_CONNECTION_STROKE_WIDTH)}
                        strokeOpacity={emphasized ? 0.56 : 0.8}
                        fill="none"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        style={{ pointerEvents: "none" }}
                    />
                ) : null}
                {showVisual ? (
                    <>
                        <circle cx={path.startX} cy={path.startY} r={canvasScreenStrokeWidth(2)} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                        <circle cx={path.endX} cy={path.endY} r={canvasScreenStrokeWidth(2)} fill={emphasized ? theme.connection.beam : theme.connection.stroke} fillOpacity={0.8} style={{ pointerEvents: "none" }} />
                    </>
                ) : null}
                {showEmphasis ? <CanvasConnectionBeam pathD={pathD} color={theme.connection.beam} reducedMotion={reduced} persistent={connectionHovered} /> : null}
                {selected && onDelete && !hideVisual && scissorsPoint ? (
                    <g
                        ref={scissorsRef}
                        data-connection-scissors={connection.id}
                        data-connection-scissors-exit={scissorsExit}
                        role="button"
                        aria-label={t("canvasA.connections.cut")}
                        style={{
                            cursor: "pointer",
                            transform: `translate(${scissorsPoint.x}px, ${scissorsPoint.y}px) ${CANVAS_SCREEN_CONTROL_SCALE}`,
                            transformOrigin: "0 0",
                        }}
                        onPointerEnter={() => revealScissors()}
                        onPointerLeave={(event) => {
                            if (event.pointerType === "mouse") retractScissors();
                        }}
                        onPointerMove={() => {
                            if (!scissorsGate.current) revealScissors();
                        }}
                        onPointerDown={(event) => {
                            event.stopPropagation();
                            if (event.pointerType === "mouse" && reduced) event.currentTarget.style.pointerEvents = "none";
                        }}
                        onMouseDown={(event) => event.stopPropagation()}
                        onClick={(event) => {
                            event.stopPropagation();
                            if (!scissorsGate.current || scissorsExit !== "enter" || event.currentTarget.style.pointerEvents === "none" || event.currentTarget.style.display === "none") return;
                            onDelete(connection.id);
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
        previous.onSelect === next.onSelect &&
        previous.onDelete === next.onDelete &&
        previous.onContextMenu === next.onContextMenu &&
        previous.visualMode === next.visualMode &&
        previous.hideVisual === next.hideVisual &&
        previous.fromScrollTop === next.fromScrollTop &&
        previous.toScrollTop === next.toScrollTop &&
        previous.fromBatchScroll?.top === next.fromBatchScroll?.top &&
        previous.fromBatchScroll?.left === next.fromBatchScroll?.left &&
        previous.toBatchScroll?.top === next.toBatchScroll?.top &&
        previous.toBatchScroll?.left === next.toBatchScroll?.left,
);

export function CanvasConnectionBeam({ pathD, color, persistent = false, reducedMotion }: { pathD: string; color: string; /** Keep flow running during canvas gestures. */ persistent?: boolean; reducedMotion?: boolean }) {
    if (reducedMotion) return null;
    // A gap longer than the path keeps only one highlight in view, even on short edges.
    return (
        <g data-connection-beam aria-hidden="true" style={{ pointerEvents: "none" }} className={persistent ? "canvas-connection-flow canvas-connection-flow-persistent" : "canvas-connection-flow"}>
            <path d={pathD} pathLength={300} stroke={color} strokeWidth={canvasScreenStrokeWidth(1.25)} strokeOpacity={0.54} strokeDasharray="42 342" strokeLinecap="round" fill="none" />
        </g>
    );
}
