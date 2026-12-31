import React, { useEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { agentNodeEntranceDelay } from "@/lib/canvas/agent-canvas-entrance";
import {
    AlertCircle,
    ArrowRightLeft,
    BookOpenCheck,
    Check,
    ChevronRight,
    Clapperboard,
    Copy,
    Download,
    History,
    Image as ImageIcon,
    Lock,
    Maximize2,
    Music2,
    Pencil,
    Plus,
    RefreshCw,
    RotateCcw,
    ScanSearch,
    Settings2,
    ShieldAlert,
    ShieldCheck,
    Star,
    Trash2,
    Type,
    UserRound,
    Video,
} from "lucide-react";
import { translate } from "@/i18n";
import { arkAssetMatchesImage, arkCertificationBadgeKey, arkCertificationExpired } from "@/lib/ark-assets";
import { useAssetStore } from "@/stores/use-asset-store";

import { useCanvasNodeActions } from "./canvas-node-action-context";
import { CanvasImageLayerControls } from "./canvas-image-layer-controls";

import { canvasThemes } from "@/lib/canvas-theme";
import { CANVAS_THUMBNAIL_WIDTH, type CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import { canvasConnectionTilt } from "@/lib/canvas/canvas-connection-tilt";
import { CANVAS_SCREEN_CONTROL_SCALE, registerCanvasScreenControl, registerCanvasTitle, registerActiveCanvasTitle } from "@/lib/canvas/canvas-live-viewport";
import { canvasNodePalette, canvasNodePreservesMediaSize, canvasNodeTitleMetrics, isCanvasNodeMediaInteractiveTarget } from "@/lib/canvas/canvas-node-presentation";
import { storyboardMinNodeHeight } from "@/lib/canvas/canvas-storyboard-layout";
import { currentMediaVersion, hasMediaVersionHistory } from "@/lib/canvas/canvas-media-versions";
import { resourceStorageLabel, resourceStorageLocation, resourceStorageTitle } from "@/lib/canvas/resource-storage-status";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeTypeId, type Position } from "@/types/canvas";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { ART_CRITIQUE_NODE_TYPE } from "@/lib/art-critique/contracts";
import { getNodeDefinition } from "@/lib/canvas/node-registry";
import type { NodeResizeCorner } from "@/lib/canvas/node-resize-geometry";
import { useCanvasNodeResize } from "./use-canvas-node-resize";
import { useCanvasConnectionTilt } from "./use-canvas-connection-tilt";
import { useCanvasNodeResizeStyle } from "./canvas-node-resize-motion";
import { canvasNodeRendersStatusContent, canvasNodeUsesCustomContent, CanvasNodeContent, CanvasNodeImageInfo, CanvasNodeProducedModel } from "./canvas-node-content";
import { canvasNodeCanResyncTask } from "@/lib/canvas/canvas-task-state";
import { CanvasReferenceNodeAction, type CanvasReferencePickState } from "./canvas-reference-picker";
import "./canvas-node-fidelity.css";

type CanvasTheme = (typeof canvasThemes)[keyof typeof canvasThemes];

type CanvasNodeProps = {
    data: CanvasNodeData;
    renderLOD?: CanvasNodeRenderLOD;
    dragOffset?: Position;
    scale: number;
    isSelected: boolean;
    /** 拖拽变暗：非操作对象时变暗。 */
    isDimmed?: boolean;
    /** 空白节点（无内容）：常驻细描边；拖拽变暗与其他节点一致。 */
    isBlank?: boolean;
    mediaActive?: boolean;
    isRelated: boolean;
    isFocusRelated: boolean;
    isConnectionTarget: boolean;
    isConnecting?: boolean;
    /** 多选时隐藏单个节点加号。 */
    hideConnectionRails?: boolean;
    connectionApproach?: Position;
    forceInputMounted?: boolean;
    showImageInfo: boolean;
    disableMediaEffects?: boolean;
    readOnly?: boolean;
    resourceLabel?: CanvasResourceReference;
    referencePickState?: CanvasReferencePickState;
    onPickReference?: (nodeId: string) => void;
    mentionReferences?: CanvasResourceReference[];
    renderNodeContent?: (node: CanvasNodeData) => ReactNode;
    drawingProjectId?: string;
    batchCount?: number;
    batchPreviewNodes?: CanvasNodeData[];
    batchExpanded?: boolean;
    batchClosing?: boolean;
    batchOpening?: boolean;
    batchRecovering?: boolean;
    batchPrimary?: boolean;
    batchMotion?: { x: number; y: number; index: number };
    onMouseDown: (event: React.MouseEvent, nodeId: string) => void;
    onHoverStart: (nodeId: string) => void;
    onHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: React.PointerEvent, nodeId: string, handleType: "source" | "target", handleId?: string, anchorRatio?: number) => void;
    onResize: (nodeId: string, width: number, height: number, position?: Position) => void;
    onTitleChange?: (nodeId: string, title: string) => void;
    onContentChange: (nodeId: string, content: string) => void;
    onToggleBatch?: (nodeId: string) => void;
    onSetBatchPrimary?: (node: CanvasNodeData) => void;
    onRetry?: (node: CanvasNodeData) => void;
    onReloadResource?: (node: CanvasNodeData) => void;
    onOpenTaskDetails?: (node: CanvasNodeData) => void;
    onOpenMediaHistory?: (node: CanvasNodeData) => void;
    onViewImage?: (node: CanvasNodeData) => void;
    onReplaceMedia?: (node: CanvasNodeData) => void;
    onOpenTextEditor?: (node: CanvasNodeData) => void;
    onOpenPrevis?: (node: CanvasNodeData) => void;
    onOpenDrawing?: (node: CanvasNodeData) => void;
    onMediaPlayRequest?: (nodeId: string) => void;
    onContextMenu: (event: React.MouseEvent, nodeId: string) => void;
};

export const CanvasNode = React.memo(function CanvasNode({
    data,
    renderLOD = "full",
    dragOffset,
    scale,
    isSelected,
    isDimmed = false,
    isBlank = false,
    mediaActive = false,
    isRelated,
    isFocusRelated,
    isConnectionTarget,
    isConnecting = false,
    hideConnectionRails = false,
    connectionApproach,
    forceInputMounted = false,
    showImageInfo,
    disableMediaEffects = false,
    readOnly = false,
    resourceLabel,
    mentionReferences = [],
    renderNodeContent,
    drawingProjectId,
    batchCount = 0,
    batchPreviewNodes,
    batchExpanded = false,
    batchClosing = false,
    batchOpening = false,
    batchRecovering = false,
    batchPrimary = false,
    batchMotion,
    referencePickState,
    onPickReference,
    onMouseDown,
    onHoverStart,
    onHoverEnd,
    onConnectStart,
    onResize,
    onTitleChange,
    onContentChange,
    onToggleBatch,
    onSetBatchPrimary,
    onRetry,
    onReloadResource,
    onReplaceMedia,
    onOpenTaskDetails,
    onOpenMediaHistory,
    onViewImage,
    onOpenTextEditor,
    onOpenPrevis,
    onOpenDrawing,
    onMediaPlayRequest,
    onContextMenu,
}: CanvasNodeProps) {
    const themeName = useActiveTheme();
    const theme = canvasThemes[themeName];
    const palette = canvasNodePalette(themeName);
    const preservesMediaSize = canvasNodePreservesMediaSize(data);
    const [hovered, setHovered] = useState(false);
    const [focusWithin, setFocusWithin] = useState(false);
    const hoverTimer = useRef<number | undefined>(undefined);
    const [isEditingContent, setIsEditingContent] = useState(false);
    const [titleDraft, setTitleDraft] = useState<string | null>(null);
    const titleEditSettledRef = useRef(false);
    const isEditingTitle = titleDraft !== null;
    const { download: downloadNode, duplicate: duplicateNode, deleteNode, openMediaVersions, dramaStaleNodeIds, refreshFromDrama } = useCanvasNodeActions();
    const hasImageContent = data.type === CanvasNodeType.Image && Boolean(data.metadata?.content);
    const hasVideoContent = data.type === CanvasNodeType.Video && Boolean(data.metadata?.content);
    const hasAudioContent = data.type === CanvasNodeType.Audio && Boolean(data.metadata?.content || data.metadata?.storageKey);
    const mediaDimensionLabel = formatMediaDimensionLabel(data, data.type === CanvasNodeType.Image ? preservesMediaSize : hasVideoContent);
    const isComposerNode = data.type === CanvasNodeType.Config;
    const hasMediaContent = hasImageContent || hasVideoContent || hasAudioContent;
    const producedModelStored = data.metadata?.producedModel;
    const showProducedModel = showImageInfo && hasMediaContent && Boolean(producedModelStored);
    const isBatchRoot = data.type === CanvasNodeType.Image && Boolean(data.metadata?.isBatchRoot) && (batchCount > 1 || Boolean(data.metadata?.imageLayerGroup));
    const isBatchChild = data.type === CanvasNodeType.Image && Boolean(data.metadata?.batchRootId);
    const showVersionBadge = !readOnly && Boolean(openMediaVersions) && hasMediaVersionHistory(data);
    const dramaStale = !readOnly && Boolean(dramaStaleNodeIds?.has(data.id));
    const mediaHistoryCount = !readOnly && onOpenMediaHistory ? (data.metadata?.mediaHistory?.length ?? 0) : 0;
    const showStatusTrack = Boolean(resourceLabel || data.metadata?.locked || isBatchRoot || (isBatchChild && !readOnly) || (hasMediaContent && !readOnly) || showVersionBadge || dramaStale || mediaHistoryCount);
    const isActive = isConnectionTarget || isSelected || isFocusRelated;
    const showConnectionRails = !isConnecting && !hideConnectionRails && (hovered || isSelected || isFocusRelated);
    const effectiveRenderLOD: CanvasNodeRenderLOD = hovered || focusWithin || isEditingContent || isEditingTitle || mediaActive || isConnectionTarget || isFocusRelated || (isSelected && !hideConnectionRails) ? "full" : renderLOD;
    const showChrome = effectiveRenderLOD === "full";
    const showMediaLabels = showChrome || effectiveRenderLOD === "compact";
    const thumbnail = data.width * scale < CANVAS_THUMBNAIL_WIDTH;
    const compactPort = data.type === CanvasNodeType.Image ? data.width * scale < 320 : thumbnail;
    const nodeState = isFocusRelated ? "focus" : isConnectionTarget ? "target" : isSelected ? "selected" : isRelated && !isBatchChild ? "related" : "idle";
    const showOutputConnection = getNodeDefinition(data.type)?.showOutputConnection !== false;
    const assetTags = data.metadata?.assetTags?.filter((tag) => tag.trim()) || [];
    const scriptMinHeight = data.type === CanvasNodeType.Script ? storyboardMinNodeHeight(data.metadata?.storyboardComposerHeight) : null;
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const nodeRef = useRef<HTMLDivElement>(null);
    const shellRef = useRef<HTMLDivElement>(null);
    const resizeMotion = useCanvasNodeResizeStyle(nodeRef, data, dragOffset);
    const handleResizePointerDown = useCanvasNodeResize(data, scale, scriptMinHeight, onResize, readOnly);
    const generationStatus = data.metadata?.status;
    const imageActions = hasImageContent && !readOnly && !thumbnail && !isBatchRoot && !isBatchChild && !data.metadata?.imageLayer && !data.metadata?.imageLayerGroup && !data.metadata?.layerExtraction;
    const canReplace = imageActions && !onPickReference && !isConnecting && !data.metadata?.locked && generationStatus !== "loading" && data.metadata?.fileUpload !== "uploading" && onReplaceMedia;
    const generationRevealing = useGenerationReveal(generationStatus, disableMediaEffects);
    const statusShownInContent = canvasNodeRendersStatusContent(data, { isBatchRoot, isEditingContent, hasCustomRenderer: Boolean(renderNodeContent) });
    const statusBadge = generationStatus === "success" ? (generationRevealing ? generationStatus : undefined) : (generationStatus === "loading" || generationStatus === "error") && !statusShownInContent ? generationStatus : undefined;
    const canResyncTask = canvasNodeCanResyncTask(data.metadata, data.type);

    useEffect(() => {
        const textarea = textareaRef.current;
        if (!textarea) return;

        const handleWheel = (event: WheelEvent) => event.stopPropagation();
        textarea.addEventListener("wheel", handleWheel, { passive: false });
        return () => textarea.removeEventListener("wheel", handleWheel);
    }, [data.type, isEditingContent]);

    useEffect(() => {
        if (!isEditingContent) return;
        const textarea = textareaRef.current;
        textarea?.focus();
        textarea?.setSelectionRange(textarea.value.length, textarea.value.length);
    }, [isEditingContent]);

    useEffect(() => () => window.clearTimeout(hoverTimer.current), []);

    useEffect(() => {
        if (!isEditingContent) return;

        const handleOutsidePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (isEditingContent && textareaRef.current?.contains(target)) return;

            setIsEditingContent(false);
        };

        window.addEventListener("pointerdown", handleOutsidePointerDown, true);
        return () => window.removeEventListener("pointerdown", handleOutsidePointerDown, true);
    }, [isEditingContent]);

    const startTitleEdit = () => {
        titleEditSettledRef.current = false;
        setTitleDraft(data.title);
    };

    const commitTitle = () => {
        if (titleEditSettledRef.current) return;
        titleEditSettledRef.current = true;
        const next = titleDraft?.trim();
        setTitleDraft(null);
        if (next && next !== data.title) onTitleChange?.(data.id, next);
    };

    const cancelTitle = () => {
        titleEditSettledRef.current = true;
        setTitleDraft(null);
    };

    const connectionTilt = isConnectionTarget && !disableMediaEffects && !dragOffset ? canvasConnectionTilt(data, connectionApproach) : undefined;
    useCanvasConnectionTilt(nodeRef, shellRef, connectionTilt);
    // 只在挂载时读一次：Agent 刚建的节点带着错开的延迟入场，之后的重渲染不再重放。
    const [entranceDelay] = useState(() => agentNodeEntranceDelay(data.id));

    return (
        <div
            ref={nodeRef}
            data-node-id={data.id}
            data-canvas-dimmed={isDimmed || undefined}
            data-canvas-blank={isBlank || undefined}
            data-canvas-reference-state={referencePickState}
            data-node-kind={data.metadata?.workflowKind === "character" ? "character" : data.type}
            data-popover-anchor-container
            data-node-lod={effectiveRenderLOD}
            onFocusCapture={() => setFocusWithin(true)}
            onBlurCapture={(event) => {
                if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) setFocusWithin(false);
            }}
            data-thumbnail={thumbnail || undefined}
            data-agent-enter={entranceDelay === null ? undefined : "true"}
            className={`node-element canvas-node-fidelity absolute flex select-none flex-col ${dragOffset ? "cursor-grabbing" : data.type === CanvasNodeType.Drawing ? "cursor-pointer" : "cursor-default"} ${isSelected && data.type === CanvasNodeType.Video ? "z-[var(--z-node-toolbar)]" : isSelected || isFocusRelated || isConnectionTarget ? "z-[var(--z-node-active)]" : "z-[var(--z-node)]"}`}
            style={
                {
                    transform: `translate(${data.position.x + (dragOffset?.x || 0)}px, ${data.position.y + (dragOffset?.y || 0)}px)`,
                    width: data.width,
                    height: data.height,
                    contain: "layout style",
                    "--node-radius": "12px",
                    "--canvas-node-surface": palette.surface,
                    "--canvas-node-reserved-surface": palette.reservedSurface,
                    "--canvas-node-border-color": palette.border,
                    "--canvas-node-divider-color": palette.divider,
                    "--canvas-node-selected-border": data.type === CanvasNodeType.Image && preservesMediaSize ? (themeName === "dark" ? "#e2e2e2" : "#303030") : palette.selectedBorder,
                    "--canvas-node-title-color": theme.node.label,
                    "--canvas-node-title-active": theme.node.text,
                    "--canvas-node-muted-color": theme.node.muted,
                    "--canvas-node-panel-color": themeName === "dark" ? "#171717" : "#ffffff",
                    "--canvas-node-loading-surface": themeName === "dark" ? "#2a2a2a" : "#ffffff",
                    "--canvas-node-sweep-dot": themeName === "dark" ? "rgba(255, 255, 255, .3)" : "rgba(0, 0, 0, .22)",
                    "--canvas-node-error-ink": themeName === "dark" ? "#f87171" : "#ef4444",
                    "--canvas-handle-border": themeName === "dark" ? "#86909c" : "#919191",
                    "--canvas-handle-bg": themeName === "dark" ? "#1e1e1ee6" : "transparent",
                    "--canvas-script-surface": palette.surface,
                    "--canvas-node-toolbar-focus": theme.node.activeStroke,
                    ...(entranceDelay === null ? {} : { "--agent-enter-delay": `${entranceDelay}ms` }),
                } as CSSProperties
            }
            onMouseEnter={(event) => {
                if (onPickReference) return;
                onHoverStart(data.id);
                // 扫过缩略图时只画轮廓，停留后再加载编辑器。单选和连线不等计时器。
                if (renderLOD === "full" || isConnecting) setHovered(true);
                else {
                    const element = event.currentTarget;
                    hoverTimer.current = window.setTimeout(() => {
                        if (!element.closest('[data-canvas-viewport-interacting="true"], [data-canvas-node-dragging="true"]')) setHovered(true);
                    }, 110);
                }
            }}
            onMouseLeave={() => {
                window.clearTimeout(hoverTimer.current);
                setHovered(false);
                onHoverEnd(data.id);
            }}
            onContextMenu={(event) => {
                if (onPickReference) {
                    event.preventDefault();
                    return;
                }
                onContextMenu(event, data.id);
            }}
            onPointerDownCapture={() => resizeMotion?.finishAll()}
        >
            {showMediaLabels ? (
                <NodeExternalHeader
                    node={data}
                    scale={scale}
                    themeName={themeName}
                    dimensionLabel={mediaDimensionLabel}
                    active={isSelected || isFocusRelated || hovered}
                    editable={!onPickReference && !readOnly && !data.metadata?.locked && Boolean(onTitleChange)}
                    editing={!onPickReference && isEditingTitle}
                    draft={titleDraft ?? data.title}
                    theme={theme}
                    onDraftChange={setTitleDraft}
                    onEdit={startTitleEdit}
                    onCommit={commitTitle}
                    onCancel={cancelTitle}
                />
            ) : null}
            <div
                ref={shellRef}
                inert={Boolean(onPickReference)}
                className={`canvas-node-shell relative h-full w-full overflow-visible ${showChrome ? "canvas-interactive-shell" : ""}`}
                data-node-state={nodeState}
                data-selected={isSelected || isFocusRelated ? "true" : undefined}
                data-preserve-media-size={preservesMediaSize ? "true" : undefined}
                data-generation-reveal={generationRevealing ? "true" : undefined}
                data-connection-tilt={connectionTilt ? "true" : undefined}
                data-state={data.metadata?.status || (isActive ? "active" : isRelated ? "related" : "idle")}
                style={
                    {
                        background: preservesMediaSize ? "transparent" : palette.surface,
                        border: preservesMediaSize || isComposerNode ? "0" : `1px solid ${isSelected || isFocusRelated ? palette.selectedBorder : palette.border}`,
                        borderRadius: "var(--node-radius)",
                        boxShadow: "none",
                        outline: "none",
                        outlineOffset: 0,
                        "--node-focus": theme.node.activeStroke,
                    } as React.CSSProperties
                }
                onMouseDown={(event) => onMouseDown(event, data.id)}
                onPointerDown={(event) => {
                    if (event.pointerType === "touch") onMouseDown(event, data.id);
                }}
                onDoubleClick={(event) => {
                    if (isCanvasNodeMediaInteractiveTarget(event.target)) return;
                    if (isBatchRoot) {
                        event.stopPropagation();
                        onToggleBatch?.(data.id);
                        return;
                    }
                    if (data.type === CanvasNodeType.Image) {
                        event.stopPropagation();
                        onViewImage?.(data);
                        return;
                    }
                    if (data.metadata?.previsSceneId) {
                        event.stopPropagation();
                        onOpenPrevis?.(data);
                        return;
                    }
                    if (data.type === CanvasNodeType.Drawing) {
                        event.stopPropagation();
                        onOpenDrawing?.(data);
                        return;
                    }
                    if (!readOnly && data.type === CanvasNodeType.Text && data.metadata?.workflowKind === "character" && (data.metadata.characterAssetId || data.metadata.officialAssetId)) {
                        event.stopPropagation();
                        onOpenTextEditor?.(data);
                        return;
                    }
                    if (readOnly || data.metadata?.locked || data.type !== CanvasNodeType.Text) return;
                    event.stopPropagation();
                    setIsEditingContent(true);
                }}
            >
                {preservesMediaSize ? <div aria-hidden="true" className="canvas-node-backdrop" style={{ background: palette.surface }} /> : null}
                <div
                    className={`canvas-node-content-surface flex h-full w-full items-center justify-center ${isBatchRoot || data.type === CanvasNodeType.Script || data.type === CanvasNodeType.BatchTable || isComposerNode ? "overflow-visible" : "overflow-hidden"}`}
                    style={
                        {
                            background: preservesMediaSize ? "transparent" : palette.surface,
                            borderRadius: "calc(var(--node-radius) - 1px)",
                            "--batch-from-x": `${batchMotion?.x || 0}px`,
                            "--batch-from-y": `${batchMotion?.y || 0}px`,
                            "--batch-from-rotate": `${6 + (batchMotion?.index || 0) * 4}deg`,
                            animation:
                                isBatchChild && (batchClosing || batchOpening)
                                    ? batchClosing
                                        ? `canvas-batch-child-out var(--motion-dur-base-calc) var(--motion-ease-in-out) both`
                                        : `canvas-batch-child-in var(--motion-dur-slow-calc) var(--motion-ease-out) both`
                                    : undefined,
                            animationDelay: isBatchChild && (batchClosing || batchOpening) ? `${batchClosing ? 0 : 45 + (batchMotion?.index || 0) * 24}ms` : undefined,
                        } as React.CSSProperties
                    }
                >
                    {/* 节点状态徽章（对应 #97 决策2）：内容区已展示生成中/失败时不重复；完成徽章只在本次刚生成完时短暂出现。 */}
                    {showMediaLabels && statusBadge && data.type !== CanvasNodeType.Frame ? <NodeStatusBadge status={statusBadge} /> : null}
                    <CanvasNodeContent
                        node={data}
                        theme={theme}
                        renderLOD={effectiveRenderLOD}
                        isEditingContent={isEditingContent}
                        contentReadOnly={readOnly || Boolean(data.metadata?.locked)}
                        textareaRef={textareaRef}
                        isBatchRoot={isBatchRoot}
                        batchCount={batchCount}
                        batchPreviewNodes={batchPreviewNodes}
                        batchExpanded={batchExpanded}
                        batchOpening={batchOpening}
                        batchRecovering={batchRecovering}
                        renderNodeContent={renderNodeContent}
                        drawingProjectId={drawingProjectId}
                        mentionReferences={mentionReferences}
                        onContentChange={onContentChange}
                        onStopEditing={() => setIsEditingContent(false)}
                        onRetry={onRetry}
                        onReloadResource={onReloadResource}
                        onOpenTaskDetails={onOpenTaskDetails}
                        onToggleBatch={() => onToggleBatch?.(data.id)}
                        disableMediaEffects={disableMediaEffects}
                        mediaActive={mediaActive}
                        onMediaPlayRequest={onMediaPlayRequest}
                    />
                </div>

                {showChrome && data.type === CanvasNodeType.Text && data.metadata?.workflowKind !== "character" && !readOnly ? (
                    <div
                        className={`absolute bottom-[10%] left-1/2 z-[var(--node-z-overlay)] -translate-x-1/2 motion-safe:transition motion-safe:duration-200 ${isSelected ? "translate-y-0 opacity-100" : "pointer-events-none translate-y-3 opacity-0"}`}
                        onMouseDown={(event) => event.stopPropagation()}
                        onPointerDown={(event) => event.stopPropagation()}
                    >
                        <button
                            type="button"
                            className="canvas-node-inline-action inline-flex h-9 items-center gap-2 px-3 text-xs font-medium backdrop-blur-xl transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
                            style={{ outlineColor: theme.accent.primary }}
                            onClick={(event) => {
                                event.stopPropagation();
                                onOpenTextEditor?.(data);
                            }}
                            aria-label="放大编辑文本"
                        >
                            <Maximize2 className="size-3.5" />
                            放大编辑
                        </button>
                    </div>
                ) : null}

                {showMediaLabels && showStatusTrack ? (
                    <div className="canvas-node-badges absolute z-[var(--node-z-overlay)] flex min-w-0 items-center justify-end gap-1" data-compact={thumbnail || undefined} data-image-actions={imageActions || undefined}>
                        {resourceLabel && data.type !== CanvasNodeType.Image ? <ResourceLabelBadge reference={resourceLabel} /> : null}
                        {data.type === CanvasNodeType.Image && hasImageContent && data.metadata?.assetId ? <ArkCertificationBadge assetId={data.metadata.assetId} storageKey={data.metadata.storageKey} /> : null}
                        {hasMediaContent && !readOnly ? <ResourceStorageBadge storageKey={data.metadata?.storageKey} active={isActive} theme={theme} subtle={imageActions} /> : null}
                        {isBatchRoot ? <BatchToggleBadge count={batchCount} expanded={batchExpanded} theme={theme} onToggle={() => onToggleBatch?.(data.id)} /> : null}
                        {data.metadata?.imageLayerGroup && !readOnly ? <CanvasImageLayerControls node={data} /> : null}
                        {isBatchChild && !data.metadata?.imageLayer && !data.metadata?.layerExtraction && !readOnly ? (
                            <BatchPrimaryBadge visible={batchPrimary || hovered || isSelected} selected={batchPrimary} theme={theme} onSelect={() => onSetBatchPrimary?.(data)} />
                        ) : null}
                        {dramaStale ? <DramaStaleBadge theme={theme} onRefresh={refreshFromDrama ? () => refreshFromDrama(data) : undefined} /> : null}
                        {canReplace && (hovered || isSelected) ? (
                            <button
                                type="button"
                                className="canvas-image-quick-action"
                                aria-label="替换图片"
                                title="替换图片"
                                onPointerDown={(event) => event.stopPropagation()}
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onReplaceMedia(data);
                                }}
                            >
                                <ArrowRightLeft className="size-4" strokeWidth={1.6} aria-hidden />
                            </button>
                        ) : null}
                        {showVersionBadge ? <MediaVersionBadge node={data} iconOnly={imageActions} onOpen={() => openMediaVersions?.(data)} /> : null}
                        {mediaHistoryCount > 0 ? (
                            <button
                                type="button"
                                className="pointer-events-auto inline-flex h-5 shrink-0 items-center gap-1 rounded-md px-1.5 text-[length:var(--node-badge-fs)] font-medium leading-none"
                                title={`查看历史记录，共 ${mediaHistoryCount + 1} 个结果`}
                                aria-label={`查看历史记录，共 ${mediaHistoryCount + 1} 个结果`}
                                onPointerDown={(event) => event.stopPropagation()}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onOpenMediaHistory?.(data);
                                }}
                            >
                                历史 {mediaHistoryCount}
                            </button>
                        ) : null}
                        {data.metadata?.locked ? <NodeLockBadge theme={theme} /> : null}
                    </div>
                ) : null}
                {/* 批次子图操作条：成功子项提供下载/副本/设为主图，失败子项提供重试/删除 */}
                {showChrome && isBatchChild && !readOnly && (hasImageContent || data.metadata?.status === "error") && (hovered || isSelected) ? (
                    <div className="absolute inset-x-0 bottom-2 z-[var(--node-z-overlay)] flex justify-center" data-canvas-node-toolbar onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
                        <div className="flex items-center gap-0.5 rounded-[var(--r-md)] border px-1 py-1" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border }}>
                            {hasImageContent ? <BatchChildActionButton theme={theme} label="下载图片" icon={<Download className="size-3.5" />} onClick={() => downloadNode?.(data)} /> : null}
                            {hasImageContent ? <BatchChildActionButton theme={theme} label="创建副本" icon={<Copy className="size-3.5" />} onClick={() => duplicateNode?.(data)} /> : null}
                            {hasImageContent && !data.metadata?.imageLayer && !data.metadata?.layerExtraction ? (
                                <BatchChildActionButton
                                    theme={theme}
                                    label={batchPrimary ? "当前主图" : "设为主图"}
                                    icon={<Star className={`size-3.5 ${batchPrimary ? "fill-current" : ""}`} style={{ color: theme.accent.primary }} />}
                                    onClick={() => onSetBatchPrimary?.(data)}
                                />
                            ) : null}
                            {data.metadata?.status === "error" && canResyncTask ? <BatchChildActionButton theme={theme} label="重新获取结果" icon={<RefreshCw className="size-3.5" />} onClick={() => onReloadResource?.(data)} /> : null}
                            {data.metadata?.status === "error" ? (
                                <BatchChildActionButton theme={theme} label={data.metadata?.taskCanRecoverMedia ? "重新保存" : "重新生成"} icon={<RotateCcw className="size-3.5" />} onClick={() => onRetry?.(data)} />
                            ) : null}
                            {data.metadata?.status === "error" ? <BatchChildActionButton theme={theme} label="删除" icon={<Trash2 className="size-3.5" />} danger onClick={() => deleteNode?.(data)} /> : null}
                        </div>
                    </div>
                ) : null}
                {/* 批次主图位（折叠根节点封面）常驻下载按钮 */}
                {showChrome && isBatchRoot && hasImageContent && !readOnly && (!data.metadata?.imageLayerGroup?.compositeStatus || data.metadata.imageLayerGroup.compositeStatus === "ready") ? (
                    <div className="canvas-node-batch-download absolute bottom-2 right-2 z-[var(--node-z-overlay)]" onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
                        <BatchChildActionButton theme={theme} label={data.metadata?.imageLayerGroup ? "下载合成图" : "下载主图"} icon={<Download className="size-3.5" />} onClick={() => downloadNode?.(data)} />
                    </div>
                ) : null}
                {showChrome && (assetTags.length || showProducedModel || (showImageInfo && hasImageContent)) ? (
                    <div className={`pointer-events-none absolute inset-x-3 z-[var(--node-z-overlay)] flex items-end justify-between gap-2 ${mediaActive && hasVideoContent ? "bottom-16" : "bottom-3"}`}>
                        <div className="flex min-w-0 items-end gap-1">
                            {assetTags.length ? <AssetTagBadges tags={assetTags} theme={theme} /> : null}
                            {showProducedModel ? <CanvasNodeProducedModel stored={producedModelStored!} /> : null}
                        </div>
                        {showImageInfo && hasImageContent ? <CanvasNodeImageInfo node={data} /> : null}
                    </div>
                ) : null}

                {showChrome && !readOnly && !data.metadata?.locked && (isSelected || hovered) ? (
                    <>
                        <ResizeHandle corner="top-left" onPointerDown={handleResizePointerDown} />
                        <ResizeHandle corner="top-right" onPointerDown={handleResizePointerDown} />
                        <ResizeHandle corner="bottom-left" onPointerDown={handleResizePointerDown} />
                        <ResizeHandle corner="bottom-right" onPointerDown={handleResizePointerDown} />
                    </>
                ) : null}
            </div>

            {!onPickReference && !hideConnectionRails && (showChrome || forceInputMounted) && !readOnly && data.type !== CanvasNodeType.Script && data.type !== CanvasNodeType.BatchTable ? (
                <ConnectionSideRail side="left" image={data.type === CanvasNodeType.Image} compact={compactPort} visible={showConnectionRails} onPointerDown={(event, anchorRatio) => onConnectStart(event, data.id, "target", undefined, anchorRatio)} />
            ) : null}
            {!onPickReference && !hideConnectionRails && showChrome && !readOnly && data.type !== CanvasNodeType.Script && data.type !== CanvasNodeType.Config && showOutputConnection ? (
                <ConnectionSideRail side="right" image={data.type === CanvasNodeType.Image} compact={compactPort} visible={showConnectionRails} onPointerDown={(event, anchorRatio) => onConnectStart(event, data.id, "source", undefined, anchorRatio)} />
            ) : null}
            {onPickReference && (referencePickState === "available" || referencePickState === "selected") ? (
                <CanvasReferenceNodeAction title={resourceLabel?.title || resourceLabel?.label || data.title} selected={referencePickState === "selected"} onClick={() => onPickReference(data.id)} />
            ) : null}
        </div>
    );
}, areCanvasNodePropsEqual);

function areCanvasNodePropsEqual(previous: CanvasNodeProps, next: CanvasNodeProps) {
    return (
        previous.data === next.data &&
        previous.renderLOD === next.renderLOD &&
        previous.dragOffset?.x === next.dragOffset?.x &&
        previous.dragOffset?.y === next.dragOffset?.y &&
        previous.scale === next.scale &&
        previous.isSelected === next.isSelected &&
        previous.isDimmed === next.isDimmed &&
        previous.isBlank === next.isBlank &&
        previous.mediaActive === next.mediaActive &&
        previous.isRelated === next.isRelated &&
        previous.isFocusRelated === next.isFocusRelated &&
        previous.isConnectionTarget === next.isConnectionTarget &&
        previous.isConnecting === next.isConnecting &&
        previous.hideConnectionRails === next.hideConnectionRails &&
        previous.connectionApproach?.x === next.connectionApproach?.x &&
        previous.connectionApproach?.y === next.connectionApproach?.y &&
        previous.forceInputMounted === next.forceInputMounted &&
        previous.showImageInfo === next.showImageInfo &&
        previous.disableMediaEffects === next.disableMediaEffects &&
        previous.readOnly === next.readOnly &&
        previous.resourceLabel === next.resourceLabel &&
        previous.mentionReferences === next.mentionReferences &&
        // 页面级 renderNodeContent 随任意业务状态重建；图片/视频/文本节点不调用它，比较它会让整屏节点陪跑重渲染。
        (previous.renderNodeContent === next.renderNodeContent || !canvasNodeUsesCustomContent(next.data)) &&
        previous.drawingProjectId === next.drawingProjectId &&
        previous.batchCount === next.batchCount &&
        previous.batchPreviewNodes === next.batchPreviewNodes &&
        previous.batchExpanded === next.batchExpanded &&
        previous.batchClosing === next.batchClosing &&
        previous.batchOpening === next.batchOpening &&
        previous.batchRecovering === next.batchRecovering &&
        previous.batchPrimary === next.batchPrimary &&
        previous.batchMotion?.x === next.batchMotion?.x &&
        previous.batchMotion?.y === next.batchMotion?.y &&
        previous.batchMotion?.index === next.batchMotion?.index &&
        previous.onMouseDown === next.onMouseDown &&
        previous.referencePickState === next.referencePickState &&
        previous.onPickReference === next.onPickReference &&
        previous.onHoverStart === next.onHoverStart &&
        previous.onHoverEnd === next.onHoverEnd &&
        previous.onConnectStart === next.onConnectStart &&
        previous.onResize === next.onResize &&
        previous.onTitleChange === next.onTitleChange &&
        previous.onContentChange === next.onContentChange &&
        previous.onToggleBatch === next.onToggleBatch &&
        previous.onSetBatchPrimary === next.onSetBatchPrimary &&
        previous.onRetry === next.onRetry &&
        previous.onReloadResource === next.onReloadResource &&
        previous.onOpenTaskDetails === next.onOpenTaskDetails &&
        previous.onOpenMediaHistory === next.onOpenMediaHistory &&
        previous.onViewImage === next.onViewImage &&
        previous.onReplaceMedia === next.onReplaceMedia &&
        previous.onOpenTextEditor === next.onOpenTextEditor &&
        previous.onOpenPrevis === next.onOpenPrevis &&
        previous.onOpenDrawing === next.onOpenDrawing &&
        previous.onContextMenu === next.onContextMenu
    );
}

function ResourceLabelBadge({ reference }: { reference: CanvasResourceReference }) {
    return (
        <span className="canvas-node-resource-label pointer-events-none min-w-0 max-w-28 truncate rounded-md px-2 py-1 text-[var(--fs-tiny)] font-medium leading-none" title={reference.title || reference.label}>
            {reference.label}
        </span>
    );
}

/** 图片节点绑定的素材库图片已通过方舟认证时显示【方舟真人认证】等标识；节点换过图片后认证不再对应，标识随之消失。 */
function ArkCertificationBadge({ assetId, storageKey }: { assetId: string; storageKey?: string }) {
    const asset = useAssetStore((state) => state.assets.find((item) => item.id === assetId));
    const certification = asset?.arkCertification;
    if (!asset || asset.kind !== "image" || !certification || !asset.arkAssetId || !arkAssetMatchesImage(asset, storageKey)) return null;
    const expired = arkCertificationExpired(certification);
    const title = `${translate("library.ark.canvas.tooltip", { group: certification.groupName || "", id: asset.arkAssetId })}\n${translate("library.ark.canvas.usage")}`;
    return (
        <span className="pointer-events-auto inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-1 text-[var(--fs-tiny)] font-medium leading-none" style={{ background: "rgba(0,0,0,.55)", color: "#ffffff" }} title={title}>
            {expired ? <ShieldAlert aria-hidden className="size-3" style={{ color: "var(--status-warning)" }} /> : <ShieldCheck aria-hidden className="size-3" style={{ color: "var(--status-success)" }} />}
            {translate(arkCertificationBadgeKey(certification))}
        </span>
    );
}

function ResourceStorageBadge({ storageKey, active, theme, subtle }: { storageKey?: string; active: boolean; theme: CanvasTheme; subtle?: boolean }) {
    const location = resourceStorageLocation(storageKey);
    const background = active && location !== "local" ? theme.accent.primary : "var(--canvas-node-media-label-bg)";
    return (
        <span
            className={`pointer-events-auto inline-flex h-5 shrink-0 items-center gap-1 rounded-md px-1.5 text-[length:var(--node-badge-fs)] font-medium leading-none ${subtle && location === "oss" ? "canvas-image-uploaded" : ""}`}
            style={{ background, color: active && location !== "local" ? theme.accent.onPrimary : "var(--canvas-node-media-label-ink)" }}
            title={resourceStorageTitle(storageKey)}
        >
            {location === "local" ? <span className="size-1.5 rounded-full bg-[var(--status-warning)]" aria-hidden /> : null}
            {resourceStorageLabel(storageKey)}
        </span>
    );
}

function MediaVersionBadge({ node, onOpen, iconOnly }: { node: CanvasNodeData; onOpen: () => void; iconOnly?: boolean }) {
    const total = node.metadata?.mediaVersions?.length || 0;
    const current = currentMediaVersion(node);
    const label = current ? `当前 V${current.number}，共 ${total} 个版本，打开版本历史` : `共 ${total} 个历史版本，打开版本历史`;
    return (
        <button
            type="button"
            className={iconOnly ? "canvas-image-quick-action" : "canvas-node-tool-button canvas-node-resource-label inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[length:var(--fs-tiny)] font-semibold tabular-nums"}
            title={label}
            aria-label={label}
            onClick={(event) => {
                event.stopPropagation();
                onOpen();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <History className={iconOnly ? "size-4" : "size-3"} strokeWidth={1.6} aria-hidden />
            {!iconOnly && (
                <span className="leading-none">
                    {current ? `V${current.number}` : "V–"}/{total}
                </span>
            )}
        </button>
    );
}

// 精修画布：短剧侧已有更新的版本（例如流水线重新生成或在制作台上传），点击换成短剧当前的媒体。
function DramaStaleBadge({ theme, onRefresh }: { theme: CanvasTheme; onRefresh?: () => void }) {
    const label = "短剧侧已更新，点击同步最新版本";
    return (
        <button
            type="button"
            className="canvas-node-tool-button inline-flex h-6 shrink-0 items-center gap-1 rounded-md border px-2 text-[length:var(--fs-tiny)] font-semibold disabled:cursor-default"
            style={{ background: theme.toolbar.panel, borderColor: "color-mix(in srgb, var(--status-warning) 45%, transparent)", color: theme.node.text }}
            title={label}
            aria-label={label}
            disabled={!onRefresh}
            onClick={(event) => {
                event.stopPropagation();
                onRefresh?.();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <span className="size-1.5 rounded-full" style={{ background: "var(--status-warning)" }} aria-hidden />
            <span className="leading-none">短剧已更新</span>
        </button>
    );
}

function NodeLockBadge({ theme }: { theme: CanvasTheme }) {
    return (
        <span className="pointer-events-none grid size-7 shrink-0 place-items-center rounded-md border backdrop-blur" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.muted }} title="节点已锁定">
            <Lock className="size-3.5" />
        </span>
    );
}

function BatchToggleBadge({ count, expanded, theme, onToggle }: { count: number; expanded: boolean; theme: CanvasTheme; onToggle: () => void }) {
    return (
        <button
            type="button"
            className="canvas-node-tool-button inline-flex h-6 shrink-0 items-center gap-1 rounded-md border px-1.5 text-[length:var(--fs-tiny)] font-semibold"
            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
            aria-expanded={expanded}
            aria-label={`${expanded ? "收起" : "展开"}图片组，共 ${count} 张`}
            onClick={(event) => {
                event.stopPropagation();
                onToggle();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <span className="leading-none" style={{ color: theme.accent.primary }}>
                {count}
            </span>
            <ChevronRight className={`size-3 opacity-55 motion-safe:transition-transform ${expanded ? "rotate-90" : ""}`} />
        </button>
    );
}

function BatchPrimaryBadge({ visible, selected, theme, onSelect }: { visible: boolean; selected: boolean; theme: CanvasTheme; onSelect: () => void }) {
    return (
        <button
            type="button"
            className={`canvas-node-tool-button inline-flex h-7 shrink-0 items-center gap-1 rounded-md border px-2 text-[var(--fs-tiny)] font-medium backdrop-blur-md transition-opacity ${visible ? "opacity-100" : "pointer-events-none opacity-0"}`}
            style={{ background: theme.toolbar.panel, borderColor: selected ? theme.accent.primary : theme.toolbar.border, color: selected ? theme.accent.primary : theme.node.text }}
            aria-label={selected ? "当前主图" : "设置为主图"}
            aria-pressed={selected}
            onClick={(event) => {
                event.stopPropagation();
                onSelect();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <Star className={`size-3 ${selected ? "fill-current" : ""}`} style={{ color: theme.accent.primary }} />
            {selected ? "当前主图" : "主图"}
        </button>
    );
}

function BatchChildActionButton({ theme, label, icon, onClick, danger = false }: { theme: CanvasTheme; label: string; icon: ReactNode; onClick: () => void; danger?: boolean }) {
    return (
        <button
            type="button"
            data-canvas-no-zoom
            className="canvas-node-inline-action grid size-8 place-items-center rounded-[var(--r-sm)] p-0 backdrop-blur-xl transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
            style={{ color: danger ? theme.accent.danger : theme.node.text, outlineColor: theme.accent.primary }}
            title={label}
            aria-label={label}
            onClick={(event) => {
                event.stopPropagation();
                onClick();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {icon}
        </button>
    );
}

function AssetTagBadges({ tags, theme }: { tags: string[]; theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    return (
        <div className="flex min-w-0 flex-1 flex-wrap items-end gap-1">
            {tags.map((tag, index) => (
                <span
                    key={`${tag}-${index}`}
                    className="max-w-full truncate rounded-md border px-2 py-1 text-[var(--fs-tiny)] font-medium leading-none backdrop-blur-sm"
                    style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
                >
                    {tag.trim()}
                </span>
            ))}
        </div>
    );
}

function ResizeHandle({ corner, onPointerDown }: { corner: NodeResizeCorner; onPointerDown: (event: React.PointerEvent<HTMLDivElement>, corner: NodeResizeCorner) => void }) {
    const positionClass = {
        "top-left": "-left-[14px] -top-[14px] cursor-nwse-resize",
        "top-right": "-right-[14px] -top-[14px] cursor-nesw-resize",
        "bottom-left": "-bottom-[14px] -left-[14px] cursor-nesw-resize",
        "bottom-right": "-bottom-[14px] -right-[14px] cursor-nwse-resize",
    }[corner];

    return <div data-resize-corner={corner} className={`absolute z-[var(--node-z-handle)] size-7 touch-none ${positionClass}`} onPointerDown={(event) => onPointerDown(event, corner)} onMouseDown={(event) => event.stopPropagation()} />;
}

function formatMediaDimensionLabel(node: CanvasNodeData, hasVisualMediaContent: boolean) {
    const width = node.metadata?.naturalWidth;
    const height = node.metadata?.naturalHeight;
    if (!hasVisualMediaContent || !Number.isFinite(width) || !Number.isFinite(height) || !width || !height || width <= 0 || height <= 0) return null;
    return `${Math.round(width)} × ${Math.round(height)}`;
}

function NodeExternalHeader({
    node,
    scale,
    themeName,
    dimensionLabel,
    active,
    editable,
    editing,
    draft,
    theme,
    onDraftChange,
    onEdit,
    onCommit,
    onCancel,
}: {
    node: CanvasNodeData;
    scale: number;
    themeName: "light" | "dark";
    dimensionLabel: string | null;
    active: boolean;
    editable: boolean;
    editing: boolean;
    draft: string;
    theme: CanvasTheme;
    onDraftChange: (value: string) => void;
    onEdit: () => void;
    onCommit: () => void;
    onCancel: () => void;
}) {
    // 活动标题逐帧补偿，其余标题在精化时更新。宽度使用同一系数，避免越过卡片右侧。
    const metrics = canvasNodeTitleMetrics(node.width, scale);
    const titleScale = metrics.scale;
    const titleWidth = `calc(100% / var(--canvas-title-scale, ${titleScale}))`;
    const textMaxWidth = `calc(${Math.max(0, node.width - 20)}px / var(--canvas-title-scale, ${titleScale}))`;
    const Icon = nodeTypeIcon(node);
    // 图片用补偿后的标题容器宽度决定显隐，预览缩放时无需等 React 提交倍率。
    const image = node.type === CanvasNodeType.Image;
    const showIcon = image || metrics.showIcon;
    const showDimensions = Boolean(dimensionLabel) && (image || metrics.showDimensions) && !editing;
    const palette = canvasNodePalette(themeName);

    return (
        <div
            ref={active ? registerActiveCanvasTitle : registerCanvasTitle}
            data-node-kind={node.metadata?.workflowKind === "character" ? "character" : node.type}
            data-image-title={image || undefined}
            data-title-active={active ? "true" : undefined}
            className="canvas-node-external-header"
            style={
                {
                    width: titleWidth,
                    maxWidth: titleWidth,
                    "--canvas-title-scale": titleScale,
                    color: image ? `var(--canvas-image-label, ${theme.node.label})` : active ? theme.node.text : theme.node.label,
                    transform: `scale(var(--canvas-title-scale, ${titleScale}))`,
                    transformOrigin: "left bottom",
                    borderRadius: "var(--r-sm)",
                } as React.CSSProperties
            }
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onDoubleClick={(event) => event.stopPropagation()}
        >
            <div className="canvas-node-title-row">
                {showIcon &&
                    (Icon === ImageIcon ? (
                        <svg className="canvas-node-title-icon" aria-hidden="true" viewBox="0 0 16 16">
                            <path fill="currentColor" fillRule="evenodd" d="M2 0h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H2a2 2 0 0 1-2-2V2a2 2 0 0 1 2-2Zm.3 13h11.4L10 7.3 7.7 10.4 5.6 8Zm2-8.1a1.45 1.45 0 1 0 2.9 0 1.45 1.45 0 0 0-2.9 0Z" />
                        </svg>
                    ) : (
                        <Icon className="canvas-node-title-icon" strokeWidth={1.8} aria-hidden="true" />
                    ))}
                {editing ? (
                    <input
                        autoFocus
                        aria-label="节点名称"
                        value={draft}
                        readOnly={!editable}
                        className="canvas-node-title-input"
                        style={{ maxWidth: textMaxWidth, background: palette.surface, color: theme.node.text }}
                        onChange={(event) => onDraftChange(event.target.value)}
                        onFocus={(event) => event.currentTarget.select()}
                        onBlur={onCommit}
                        onKeyDown={(event) => {
                            event.stopPropagation();
                            if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                            if (event.key === "Enter") {
                                event.preventDefault();
                                event.currentTarget.blur();
                            }
                            if (event.key === "Escape") {
                                event.preventDefault();
                                onCancel();
                            }
                        }}
                    />
                ) : editable ? (
                    <button type="button" className="canvas-node-title-button" onClick={onEdit} aria-label={`编辑节点名称：${node.title}`}>
                        <span className="canvas-node-title-text" style={{ maxWidth: textMaxWidth }} title={node.title}>
                            {node.title}
                        </span>
                        <Pencil className="canvas-node-title-pencil" aria-hidden="true" />
                    </button>
                ) : (
                    <span className="canvas-node-title-static">
                        <span className="canvas-node-title-text" style={{ maxWidth: textMaxWidth }} title={node.title}>
                            {node.title}
                        </span>
                    </span>
                )}
            </div>
            {showDimensions ? <span className="canvas-node-title-dimensions">{dimensionLabel}</span> : null}
        </div>
    );
}

function nodeTypeIcon(node: CanvasNodeData) {
    if (node.metadata?.workflowKind === "character") return UserRound;
    const type = node.type;
    if (type === CanvasNodeType.Image) return ImageIcon;
    if (type === CanvasNodeType.Video) return Video;
    if (type === CanvasNodeType.Audio) return Music2;
    if (type === CanvasNodeType.Drawing) return Pencil;
    if (type === CanvasNodeType.Script) return Clapperboard;
    if (type === CanvasNodeType.Config) return Settings2;
    if (type === CanvasNodeType.Skill) return BookOpenCheck;
    if (type === ART_CRITIQUE_NODE_TYPE) return ScanSearch;
    return Type;
}

// 刚生成完成的出现动画窗口：覆盖图片解码等待和完成徽章的停留，过后撤掉标记，避免重复播放。
const GENERATION_REVEAL_MS = 2600;

/**
 * 只有本次挂载期间亲眼看到“生成中 → 完成”的节点才播放出现动画与完成徽章；
 * 刷新页面、滚动回视口或切换 LOD 重新挂载的已完成节点保持静止。
 */
function useGenerationReveal(status: string | undefined, disabled: boolean) {
    const [observedStatus, setObservedStatus] = useState(status);
    const [revealing, setRevealing] = useState(false);
    if (observedStatus !== status) {
        setObservedStatus(status);
        if (observedStatus === "loading" && status === "success" && !disabled) setRevealing(true);
    }
    useEffect(() => {
        if (!revealing) return;
        const timer = window.setTimeout(() => setRevealing(false), GENERATION_REVEAL_MS);
        return () => window.clearTimeout(timer);
    }, [revealing]);
    return revealing;
}

// 节点状态徽章（对应 #97 决策2：左上角状态指示）。生成中/失败只用于内容区不自带状态的节点。
function NodeStatusBadge({ status }: { status: "loading" | "success" | "error" }) {
    if (status === "loading") {
        return (
            <div className="canvas-node-status-chip" data-tone="loading" role="status">
                <span className="canvas-node-status-chip-dot" aria-hidden="true" />
                生成中
            </div>
        );
    }
    if (status === "error") {
        return (
            <div className="canvas-node-status-chip" data-tone="error">
                <AlertCircle aria-hidden="true" strokeWidth={2} />
                生成失败
            </div>
        );
    }
    return (
        <div className="canvas-node-status-chip" data-tone="success" role="status">
            <Check aria-hidden="true" strokeWidth={2.5} />
            已完成
        </div>
    );
}

function ConnectionSideRail({ side, image, compact, visible, onPointerDown }: { side: "left" | "right"; image: boolean; compact: boolean; visible: boolean; onPointerDown: (event: React.PointerEvent, anchorRatio: number) => void }) {
    const [railHovered, setRailHovered] = useState(false);
    // 点击区与加号一起外移。先在屏幕单位下平移，再反向缩放，避免透明按钮盖住图片正文。
    const railSize = image ? (compact ? 28 : 40) : compact ? 24 : 48;
    const outward = (side === "left" ? -1 : 1) * (compact ? 12 : 18);

    return (
        <button
            ref={visible || railHovered ? registerCanvasScreenControl : undefined}
            type="button"
            data-canvas-connection-rail={side}
            data-image-port={image ? (visible || railHovered ? "active" : "idle") : undefined}
            className={`canvas-node-connection-rail group pointer-events-auto absolute z-[var(--node-z-overlay)] flex items-center justify-center touch-none cursor-crosshair rounded-full outline-none transition-opacity duration-150 focus-visible:opacity-100 ${visible || railHovered ? "opacity-100" : "opacity-0"}`}
            style={{
                width: railSize,
                height: railSize,
                top: "50%",
                marginTop: -railSize / 2,
                ...(side === "left" ? { left: -railSize / 2 } : { right: -railSize / 2 }),
                transform: image ? `${CANVAS_SCREEN_CONTROL_SCALE} translateX(${outward}px)` : CANVAS_SCREEN_CONTROL_SCALE,
                transformOrigin: "center",
            }}
            onPointerEnter={() => setRailHovered(true)}
            onPointerLeave={() => setRailHovered(false)}
            onPointerDown={(event) => onPointerDown(event, 0.5)}
            aria-label={`${side === "left" ? "输入" : "输出"}连接点，单击创建节点或拖动连线`}
        >
            {image ? (
                <span aria-hidden="true" className="canvas-node-connection-dot canvas-node-connection-plus">
                    <Plus size={compact ? 12 : 16} strokeWidth={2} />
                </span>
            ) : (
                <span aria-hidden="true" className="canvas-node-connection-dot" />
            )}
        </button>
    );
}
