import React, { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { MouseEvent as ReactMouseEvent } from "react";
import { useTranslation } from "react-i18next";
import "./canvas-connections.css";

import { CANVAS_CONNECTION_STROKE_WIDTH, canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { batchCellAnchor, type BatchScroll } from "@/lib/canvas/canvas-batch-references";
import type { CanvasConnection, CanvasNodeData, Position } from "@/types/canvas";
import { useCanvasVisualNode } from "./canvas-node-resize-motion";
import { GENERATION_FLOW_DURATION_MS, type GenerationFlow } from "@/lib/canvas/canvas-connection-flow";
import { activeConnectionPath, canvasConnectionPath, type CanvasConnectionPath } from "@/lib/canvas/canvas-connection-path";
import { isCanvasNodeGenerating } from "@/lib/canvas/canvas-node-task-state";
import { CANVAS_SCREEN_CONTROL_SCALE, canvasScreenStrokeWidth } from "@/lib/canvas/canvas-live-viewport";
import { CANVAS_CONNECTION_HIT_WIDTH, connectionHandleY, nearestPointOnCubicBezier } from "@/lib/canvas/canvas-connection-geometry";
export { activeConnectionPath, canvasConnectionPath, connectionHandleY };

const SCISSORS_EXIT_DELAY = 120;
const SCISSORS_EXIT_DURATION = 150;

export function useReducedConnectionMotion() {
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
        generationFlow = isCanvasNodeGenerating(sourceTo) ? { mode: "animated", delayMs: 0 } : null,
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
        generationFlow?: GenerationFlow | null;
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
        const emphasized = !hideVisual && (active || hovered || selected || Boolean(generationFlow));
        const showEmphasis = emphasized && (hovered || (generationFlow ? generationFlow.mode === "animated" : visualMode !== "bulk"));
        const showVisual = !hideVisual && (visualMode === "full" || hovered || selected || (emphasized && reduced));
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
                {showVisual || (emphasized && !showEmphasis) ? (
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
                {showEmphasis ? <CanvasConnectionBeam path={path} color={theme.connection.beam} generationFlow={generationFlow} reducedMotion={reduced} persistent={connectionHovered} /> : null}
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
        previous.generationFlow?.mode === next.generationFlow?.mode &&
        previous.generationFlow?.delayMs === next.generationFlow?.delayMs &&
        previous.hideVisual === next.hideVisual &&
        previous.fromScrollTop === next.fromScrollTop &&
        previous.toScrollTop === next.toScrollTop &&
        previous.fromBatchScroll?.top === next.fromBatchScroll?.top &&
        previous.fromBatchScroll?.left === next.fromBatchScroll?.left &&
        previous.toBatchScroll?.top === next.toBatchScroll?.top &&
        previous.toBatchScroll?.left === next.toBatchScroll?.left,
);

const BEAM_PATH_LENGTH = 300;
const GENERATION_LAYERS = [
    { length: 132, inset: 0, width: 0.7, opacity: 0.26 },
    { length: 88, inset: 4, width: 1.1, opacity: 0.52 },
    { length: 54, inset: 8, width: 1.5, opacity: 1 },
];

function GeneratingBeamLayers({ path, color }: { path: CanvasConnectionPath; color: string }) {
    const gradientId = useId();
    const deltaX = path.endX - path.startX;
    const deltaY = path.endY - path.startY;
    const angle = (Math.atan2(deltaY, deltaX) * 180) / Math.PI;
    const scale = Math.hypot(deltaX, deltaY) / BEAM_PATH_LENGTH;
    const patternTransform = `translate(${path.startX} ${path.startY}) rotate(${angle}) scale(${scale} 1)`;
    return (
        <>
            <defs>
                <linearGradient id={gradientId}>
                    <stop offset="0" stopColor={color} stopOpacity="0" />
                    <stop offset="0.18" stopColor={color} stopOpacity="0.08" />
                    <stop offset="0.52" stopColor={color} stopOpacity="0.6" />
                    <stop offset="0.72" stopColor={color} stopOpacity="1" />
                    <stop offset="0.9" stopColor={color} stopOpacity="0.25" />
                    <stop offset="1" stopColor={color} stopOpacity="0" />
                </linearGradient>
                {GENERATION_LAYERS.map(({ length, inset }) => (
                    <pattern key={length} id={`${gradientId}-${length}`} patternUnits="userSpaceOnUse" patternTransform={patternTransform} width={BEAM_PATH_LENGTH} height={8}>
                        <g fill={`url(#${gradientId})`}>
                            <rect x={-length - inset} width={length} height={8} />
                            <rect x={BEAM_PATH_LENGTH - length - inset} width={length} height={8} />
                        </g>
                    </pattern>
                ))}
            </defs>
            {GENERATION_LAYERS.map(({ length, inset, width, opacity }) => (
                <path
                    key={length}
                    d={path.pathD}
                    pathLength={BEAM_PATH_LENGTH}
                    fill="none"
                    stroke={`url(#${gradientId}-${length})`}
                    strokeWidth={canvasScreenStrokeWidth(width)}
                    strokeOpacity={opacity}
                    strokeDasharray={`${length} ${BEAM_PATH_LENGTH - length}`}
                    strokeDashoffset={`calc(${length + inset}px - var(--canvas-beam-travel))`}
                />
            ))}
        </>
    );
}

type ConnectionBeamProps = { color: string; persistent?: boolean; reducedMotion?: boolean } & ({ pathD: string } | { path: CanvasConnectionPath; generationFlow?: GenerationFlow | null });

export function CanvasConnectionBeam(props: ConnectionBeamProps) {
    if (props.reducedMotion) return null;
    const flow = "path" in props ? props.generationFlow : null;
    const generating = flow?.mode === "animated";
    return (
        <g
            data-connection-beam
            data-generating={generating || undefined}
            aria-hidden="true"
            style={{ pointerEvents: "none", animationDuration: generating ? `${GENERATION_FLOW_DURATION_MS}ms` : undefined, animationDelay: generating ? `${flow.delayMs}ms` : undefined }}
            className={props.persistent ? "canvas-connection-flow canvas-connection-flow-persistent" : "canvas-connection-flow"}
        >
            {generating && "path" in props ? (
                <GeneratingBeamLayers path={props.path} color={props.color} />
            ) : (
                <path d={"path" in props ? props.path.pathD : props.pathD} pathLength={BEAM_PATH_LENGTH} stroke={props.color} strokeDasharray="42 342" strokeLinecap="round" fill="none" strokeWidth={canvasScreenStrokeWidth(1.25)} strokeOpacity={0.54} />
            )}
        </g>
    );
}
