import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, MouseEvent as ReactMouseEvent } from "react";
import { agentNodeEntranceDelay } from "@/lib/canvas/agent-canvas-entrance";
import { ChevronDown, ChevronRight, Video } from "lucide-react";
import { useTranslation } from "react-i18next";

import { CometCard } from "@/components/ui/aceternity/comet-card";
import { CanvasFolderPreview } from "@/components/canvas/canvas-folder-preview";
import { CanvasVideoPreviewImage } from "@/components/canvas/canvas-video-preview-image";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { FRAME_HEADER_HEIGHT, FRAME_PADDING, isCanvasFolderNode } from "@/lib/canvas/canvas-frame";
import { hasCanvasImageContent } from "@/lib/canvas/canvas-image-source";
import type { CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { CanvasNodeType, type CanvasFolderStyle, type CanvasFolderTheme, type CanvasNodeData, type Position } from "@/types/canvas";

type ResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";

export const CanvasFrameNode = React.memo(function CanvasFrameNode({
    data,
    renderLOD = "full",
    dragOffset,
    childNodes,
    scale,
    isSelected,
    isDropTarget,
    onMouseDown,
    onResize,
    onToggleCollapsed,
    onFolderStyleChange,
    onFolderThemeChange = () => undefined,
    onTitleChange,
    onContextMenu,
    readOnly = false,
    onHoverStart,
    onHoverEnd,
}: {
    data: CanvasNodeData;
    dragOffset?: Position;
    childNodes: CanvasNodeData[];
    renderLOD?: CanvasNodeRenderLOD;
    scale: number;
    isSelected: boolean;
    isDropTarget: boolean;
    onMouseDown: (event: ReactMouseEvent, nodeId: string) => void;
    onResize: (nodeId: string, width: number, height: number, position?: Position) => void;
    onToggleCollapsed: (nodeId: string) => void;
    onFolderStyleChange: (nodeId: string, style: CanvasFolderStyle) => void;
    onFolderThemeChange?: (nodeId: string, theme: CanvasFolderTheme) => void;
    onTitleChange: (nodeId: string, title: string) => void;
    onContextMenu: (event: ReactMouseEvent, nodeId: string) => void;
    readOnly?: boolean;
    onHoverStart?: (nodeId: string) => void;
    onHoverEnd?: (nodeId: string) => void;
}) {
    const theme = canvasThemes[useActiveTheme()];
    const collapsed = Boolean(data.metadata?.frame?.collapsed);
    const folder = isCanvasFolderNode(data);
    const { t } = useTranslation();
    const [editing, setEditing] = useState(false);
    const [hovered, setHovered] = useState(false);
    const [title, setTitle] = useState(data.title);
    const resizeRef = useRef({
        active: false,
        corner: "bottom-right" as ResizeCorner,
        startX: 0,
        startY: 0,
        startLeft: 0,
        startTop: 0,
        startWidth: 0,
        startHeight: 0,
        nodeId: data.id,
        scale,
        childBounds: null as { left: number; top: number; right: number; bottom: number } | null,
        onResize,
    });

    useEffect(() => setTitle(data.title), [data.title]);

    const commitTitle = () => {
        const next = title.trim() || (folder ? t("canvasB.common.untitledFolder") : t("canvasB.common.untitledBoard"));
        setTitle(next);
        setEditing(false);
        onTitleChange(data.id, next);
    };

    const childBounds = useMemo(() => {
        if (!childNodes.length) return null;
        const left = Math.min(...childNodes.map((node) => node.position.x));
        const top = Math.min(...childNodes.map((node) => node.position.y));
        const right = Math.max(...childNodes.map((node) => node.position.x + node.width));
        const bottom = Math.max(...childNodes.map((node) => node.position.y + node.height));
        return { left, top, right, bottom };
    }, [childNodes]);

    const handleResizeMove = useCallback((event: MouseEvent) => {
        const state = resizeRef.current;
        if (!state.active) return;
        const dx = (event.clientX - state.startX) / state.scale;
        const dy = (event.clientY - state.startY) / state.scale;
        const fromLeft = state.corner.includes("left");
        const fromTop = state.corner.includes("top");
        const startRight = state.startLeft + state.startWidth;
        const startBottom = state.startTop + state.startHeight;
        let left = fromLeft ? Math.min(state.startLeft + dx, startRight - 360) : state.startLeft;
        let top = fromTop ? Math.min(state.startTop + dy, startBottom - 240) : state.startTop;
        let right = fromLeft ? startRight : Math.max(state.startLeft + 360, startRight + dx);
        let bottom = fromTop ? startBottom : Math.max(state.startTop + 240, startBottom + dy);

        if (state.childBounds) {
            if (fromLeft) left = Math.min(left, state.childBounds.left - FRAME_PADDING);
            else right = Math.max(right, state.childBounds.right + FRAME_PADDING);
            if (fromTop) top = Math.min(top, state.childBounds.top - FRAME_HEADER_HEIGHT - FRAME_PADDING);
            else bottom = Math.max(bottom, state.childBounds.bottom + FRAME_PADDING);
        }
        state.onResize(state.nodeId, right - left, bottom - top, { x: left, y: top });
    }, []);

    const handleResizeUp = useCallback(() => {
        resizeRef.current.active = false;
        window.removeEventListener("mousemove", handleResizeMove);
        window.removeEventListener("mouseup", handleResizeUp);
    }, [handleResizeMove]);

    useEffect(
        () => () => {
            window.removeEventListener("mousemove", handleResizeMove);
            window.removeEventListener("mouseup", handleResizeUp);
        },
        [handleResizeMove, handleResizeUp],
    );

    const startResize = (event: ReactMouseEvent, corner: ResizeCorner) => {
        event.preventDefault();
        event.stopPropagation();
        resizeRef.current = {
            active: true,
            corner,
            startX: event.clientX,
            startY: event.clientY,
            startLeft: data.position.x,
            startTop: data.position.y,
            startWidth: data.width,
            startHeight: data.height,
            nodeId: data.id,
            scale,
            childBounds,
            onResize,
        };
        window.addEventListener("mousemove", handleResizeMove);
        window.addEventListener("mouseup", handleResizeUp);
    };

    const active = isSelected || isDropTarget;
    const linkedFolder = Boolean(data.metadata?.folder?.assetFolderId);
    const fullDetail = renderLOD === "full" || hovered || editing;
    const [entranceDelay] = useState(() => agentNodeEntranceDelay(data.id));
    // Agent 搭看板时按幕给背板着色；只认语义色名，具体颜色由主题样式决定。
    const frameColor = data.metadata?.frame?.color;

    return (
        <div
            data-node-id={data.id}
            data-node-lod={fullDetail ? "full" : renderLOD}
            data-agent-enter={entranceDelay === null ? undefined : "true"}
            data-frame-color={frameColor || undefined}
            role={folder && collapsed ? "group" : undefined}
            tabIndex={folder && collapsed ? 0 : undefined}
            aria-label={folder && collapsed ? t("canvasB.frameNode.folderAriaLabel", { title: data.title, count: childNodes.length }) : undefined}
            className={`absolute z-0 select-none${folder && collapsed ? " canvas-folder-node" : ""} ${dragOffset ? "cursor-grabbing" : "cursor-default"}`}
            style={
                {
                    transform: `translate(${data.position.x + (dragOffset?.x || 0)}px, ${data.position.y + (dragOffset?.y || 0)}px)`,
                    width: data.width,
                    height: data.height,
                    contain: "layout style",
                    ...(entranceDelay === null ? {} : { "--agent-enter-delay": `${entranceDelay}ms` }),
                } as CSSProperties
            }
            onMouseDown={(event) => onMouseDown(event, data.id)}
            onPointerDown={(event) => {
                if (event.pointerType === "touch") onMouseDown(event, data.id);
            }}
            onDoubleClick={(event) => {
                if (!collapsed || (event.target instanceof Element && event.target.closest("button,input"))) return;
                event.stopPropagation();
                onToggleCollapsed(data.id);
            }}
            onContextMenu={(event) => onContextMenu(event, data.id)}
            onKeyDown={(event) => {
                if (!folder || !collapsed || (event.target instanceof Element && event.target.closest("button,input"))) return;
                if (event.key !== "Enter" && event.key !== " ") return;
                event.preventDefault();
                onToggleCollapsed(data.id);
            }}
            onMouseEnter={() => {
                setHovered(true);
                onHoverStart?.(data.id);
            }}
            onMouseLeave={() => {
                setHovered(false);
                onHoverEnd?.(data.id);
            }}
        >
            {/* 帧节点同样禁用指针跟随 3D 位移，hover 使用 CSS 静态抬升 */}
            <CometCard
                containerClassName="h-full w-full"
                className={folder && collapsed ? "canvas-folder-shell overflow-visible" : `canvas-frame-shell overflow-hidden rounded-[var(--dock-radius)] border${folder ? " canvas-folder-expanded" : ""}`}
                disabled
                data-canvas-frame-hover-locked={!collapsed || editing || Boolean(dragOffset) || scale < 0.32 ? "true" : "false"}
                style={{
                    background: folder && collapsed ? "transparent" : active ? theme.frame.activeFill : theme.frame.fill,
                    borderColor: folder && collapsed ? "transparent" : active ? theme.frame.activeStroke : theme.frame.stroke,
                    borderWidth: folder && collapsed ? 0 : 1 / Math.max(scale, 0.05),
                    boxShadow: !fullDetail || (folder && collapsed) ? "none" : isSelected ? `0 0 0 ${1 / Math.max(scale, 0.05)}px ${theme.frame.activeStroke}33, 0 24px 72px ${theme.spatial.shadow}` : `0 18px 54px ${theme.spatial.shadow}`,
                }}
            >
                {!fullDetail ? (
                    <div className="flex h-full items-center justify-center rounded-[var(--node-radius)]" style={{ background: theme.frame.fill, color: theme.node.text }}>
                        {data.title} · {childNodes.length}
                    </div>
                ) : folder && collapsed ? (
                    // 素材库目录是单一事实源；画布节点只负责浏览和调用，避免本地改名后被同步结果覆盖。
                    <CanvasFolderPreview
                        data={data}
                        childNodes={childNodes}
                        active={active}
                        isDropTarget={isDropTarget}
                        readOnly={readOnly || linkedFolder}
                        onToggleCollapsed={onToggleCollapsed}
                        onTitleChange={onTitleChange}
                        onStyleChange={onFolderStyleChange}
                        onThemeChange={onFolderThemeChange}
                    />
                ) : (
                    <>
                        <div className="pointer-events-auto absolute inset-x-0 top-0 z-10 flex items-center gap-2 px-2" style={{ height: FRAME_HEADER_HEIGHT, color: theme.node.text }}>
                            <button
                                type="button"
                                className="grid size-8 shrink-0 place-items-center rounded-md transition-colors hover:bg-black/5 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-1 dark:hover:bg-white/10"
                                style={{ outlineColor: theme.frame.activeStroke }}
                                aria-label={collapsed ? t("canvasB.frameNode.expandBoard") : t("canvasB.frameNode.collapseBoard")}
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onToggleCollapsed(data.id);
                                }}
                            >
                                {collapsed ? <ChevronRight className="size-4" /> : <ChevronDown className="size-4" />}
                            </button>
                            {editing ? (
                                <input
                                    autoFocus
                                    className="h-7 min-w-0 flex-1 rounded border bg-transparent px-2 text-sm font-semibold outline-none"
                                    style={{ borderColor: theme.frame.activeStroke, color: theme.node.text }}
                                    value={title}
                                    onChange={(event) => setTitle(event.target.value)}
                                    onBlur={commitTitle}
                                    onMouseDown={(event) => event.stopPropagation()}
                                    onKeyDown={(event) => {
                                        if (event.key === "Enter") commitTitle();
                                        if (event.key === "Escape") {
                                            setTitle(data.title);
                                            setEditing(false);
                                        }
                                    }}
                                />
                            ) : (
                                <button
                                    type="button"
                                    className="min-w-0 truncate text-left text-sm font-semibold"
                                    title={data.title}
                                    onDoubleClick={(event) => {
                                        event.stopPropagation();
                                        if (readOnly) return;
                                        setEditing(true);
                                    }}
                                >
                                    {data.title}
                                </button>
                            )}
                            <span className="ml-auto shrink-0 pr-1 text-[var(--fs-label)] tabular-nums" style={{ color: theme.node.muted }}>
                                {childNodes.length}
                            </span>
                        </div>

                        {collapsed ? <FramePreview nodes={childNodes} frame={data} theme={theme} /> : null}
                    </>
                )}
            </CometCard>
            {!readOnly && !collapsed && isSelected && !data.metadata?.locked ? (
                <>
                    <ResizeHandle corner="top-left" scale={scale} theme={theme} onMouseDown={startResize} />
                    <ResizeHandle corner="top-right" scale={scale} theme={theme} onMouseDown={startResize} />
                    <ResizeHandle corner="bottom-left" scale={scale} theme={theme} onMouseDown={startResize} />
                    <ResizeHandle corner="bottom-right" scale={scale} theme={theme} onMouseDown={startResize} />
                </>
            ) : null}
        </div>
    );
});

function FramePreview({ nodes, frame, theme }: { nodes: CanvasNodeData[]; frame: CanvasNodeData; theme: CanvasTheme }) {
    const { t } = useTranslation();
    const layout = useMemo(() => {
        if (!nodes.length) return [];
        const previewNodes = nodes.slice(0, 24);
        const left = Math.min(...previewNodes.map((node) => node.position.x));
        const top = Math.min(...previewNodes.map((node) => node.position.y));
        const right = Math.max(...previewNodes.map((node) => node.position.x + node.width));
        const bottom = Math.max(...previewNodes.map((node) => node.position.y + node.height));
        const width = Math.max(right - left, 1);
        const height = Math.max(bottom - top, 1);
        const previewWidth = Math.max(frame.width - 16, 1);
        const previewHeight = Math.max(frame.height - FRAME_HEADER_HEIGHT - 8, 1);
        const scale = Math.min(previewWidth / width, previewHeight / height);
        const offsetX = (previewWidth - width * scale) / 2;
        const offsetY = (previewHeight - height * scale) / 2;
        return previewNodes.map((node) => ({
            node,
            left: offsetX + (node.position.x - left) * scale,
            top: offsetY + (node.position.y - top) * scale,
            width: Math.max(node.width * scale, 12),
            height: Math.max(node.height * scale, 10),
        }));
    }, [frame.height, frame.width, nodes]);

    return (
        <div className="pointer-events-none absolute inset-x-2 bottom-2 overflow-hidden rounded-md" style={{ top: FRAME_HEADER_HEIGHT, background: theme.frame.preview }}>
            {layout.length ? (
                layout.map(({ node, ...style }) => {
                    return (
                        <div key={node.id} className="absolute overflow-hidden rounded-[var(--r-xs)] border" style={{ ...style, background: theme.node.fill, borderColor: theme.node.stroke }}>
                            {node.type === CanvasNodeType.Image && hasCanvasImageContent(node) ? (
                                <CachedResourceImage
                                    storageKey={node.metadata?.storageKey}
                                    src={node.metadata?.previewContent || node.metadata?.content}
                                    variant="thumbnail"
                                    alt=""
                                    className="h-full w-full object-cover"
                                    loading="lazy"
                                    decoding="async"
                                    draggable={false}
                                    fallback={null}
                                />
                            ) : null}
                            {node.type === CanvasNodeType.Video ? (
                                <CanvasVideoPreviewImage node={node} alt="" className="h-full w-full object-cover" loading="lazy" decoding="async" draggable={false} fallback={<Video className="m-auto size-4 h-full opacity-40" />} />
                            ) : null}
                            {node.type === CanvasNodeType.Text ? (
                                <div className="line-clamp-3 p-1 text-[var(--fs-nano)] leading-[9px]" style={{ color: theme.node.text }}>
                                    {node.metadata?.content || node.title}
                                </div>
                            ) : null}
                            {node.type === CanvasNodeType.Script ? (
                                <div className="p-1 text-[var(--fs-nano)] leading-[9px]" style={{ color: theme.node.text }}>
                                    {t("canvasB.frameNode.scriptSummary", { count: node.metadata?.storyboard?.rows.length || 0 })}
                                </div>
                            ) : null}
                        </div>
                    );
                })
            ) : (
                <div className="grid h-full place-items-center text-[var(--fs-label)]" style={{ color: theme.node.faint }}>
                    {t("canvasB.frameNode.emptyBoard")}
                </div>
            )}
        </div>
    );
}

function ResizeHandle({ corner, scale, theme, onMouseDown }: { corner: ResizeCorner; scale: number; theme: CanvasTheme; onMouseDown: (event: ReactMouseEvent, corner: ResizeCorner) => void }) {
    const { t } = useTranslation();
    const inverseScale = 1 / Math.max(scale, 0.05);
    const size = 14 * inverseScale;
    const offset = -size / 2;
    const fromTop = corner.includes("top");
    const fromLeft = corner.includes("left");
    const cursor = corner === "top-left" || corner === "bottom-right" ? "nwse-resize" : "nesw-resize";

    return (
        <button
            type="button"
            aria-label={t("canvasB.frameNode.resizeBoard")}
            className="pointer-events-auto absolute z-20 rounded-sm shadow-sm"
            style={{
                top: fromTop ? offset : undefined,
                bottom: fromTop ? undefined : offset,
                left: fromLeft ? offset : undefined,
                right: fromLeft ? undefined : offset,
                width: size,
                height: size,
                cursor,
                background: theme.frame.activeStroke,
                border: `${2 * inverseScale}px solid ${theme.canvas.background}`,
            }}
            onMouseDown={(event) => onMouseDown(event, corner)}
        />
    );
}
