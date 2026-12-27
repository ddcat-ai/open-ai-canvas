import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from "react";
import { App, Button, Input, Modal, Tag } from "antd";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { CanvasAnchoredDropdown as Dropdown } from "./canvas-anchored-dropdown";
import type { MenuProps } from "antd";
import { Camera, Check, ChevronDown, ChevronRight, Ellipsis, Palette, Plus, SlidersHorizontal, Wrench } from "lucide-react";

import { CANVAS_THUMBNAIL_WIDTH } from "@/lib/canvas/canvas-node-lod";
import { canvasNodeTitleScale } from "@/lib/canvas/canvas-node-presentation";
import { canvasNodePanelBounds, canvasOverlayBounds, canvasToolbarLayoutLevel, observeCanvasOverlayBounds, placeCanvasNodeToolbar, subscribeCanvasNodePanelBounds } from "@/lib/canvas/canvas-overlay-layout";
import { ASSET_ASSIGNABLE_CATEGORY_OPTIONS } from "@/lib/asset-category";
import { canvasThemes } from "@/lib/canvas-theme";
import { resolveNodeToolbarPlacement, resolveToolbarTools, type NodeToolbarGroup, type ToolContext, type ToolbarHandlers } from "@/lib/canvas/tool-registry";
import { subscribeCanvasGraphicsViewportPreview, subscribeCanvasNodeDragPreview } from "@/lib/canvas/canvas-live-viewport";
import { canvasNodeAssetCategory } from "@/lib/canvas/canvas-node-asset";
import type { ImageSplitParams } from "@/lib/canvas/canvas-image-data";
import { formatBytes, getDataUrlByteSize } from "@/lib/image-utils";
import { generationErrorMessage } from "@/lib/generation-error";
import { useCopyText } from "@/hooks/use-copy-text";
import { producedModelLabel } from "@/lib/canvas/produced-model";
import { nodeGenerationPrompt } from "@/lib/canvas/generation-contract";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type CanvasWorkspaceMode, type Position, type ViewportTransform } from "@/types/canvas";
import { buildImageToolbarTools } from "./canvas-image-toolbar-tools";
import { CanvasGridSplitPicker } from "./canvas-grid-split-picker";
import { CanvasNineGridPicker } from "./canvas-nine-grid-picker";
import { CanvasToolMenuOption, CanvasToolMenuSurface } from "./canvas-tool-menu";
import { useCanvasNodeResizeMotion } from "./canvas-node-resize-motion";
import { useCanvasToolMenu } from "./use-canvas-tool-menu";

type CanvasNodeToolbarProps = {
    node: CanvasNodeData | null;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    /** 只读画布按悬停显示，编辑画布由单选状态控制。 */
    onKeep?: (nodeId: string) => void;
    onLeave?: () => void;
    onInfo: (node: CanvasNodeData) => void;
    onEditText: (node: CanvasNodeData) => void;
    onDecreaseFont: (node: CanvasNodeData) => void;
    onIncreaseFont: (node: CanvasNodeData) => void;
    onToggleDialog: (node: CanvasNodeData) => void;
    onAnnotate: (node: CanvasNodeData) => void;
    onAnnotationEdit: (node: CanvasNodeData) => void;
    onTextEdit: (node: CanvasNodeData) => void;
    onGenerateImage: (node: CanvasNodeData) => void;
    onUpload: (node: CanvasNodeData) => void;
    onDownload: (node: CanvasNodeData) => void;
    onDownloadSubtitles?: (node: CanvasNodeData) => void;
    onSaveAsset: (node: CanvasNodeData) => void;
    onRegionEdit: (node: CanvasNodeData) => void;
    onRemoveBackground: (node: CanvasNodeData) => void;
    onLayerDecomposition: (node: CanvasNodeData) => void;
    onEmotion: (node: CanvasNodeData) => void;
    onPortraitTexture: (node: CanvasNodeData) => void;
    onCrop: (node: CanvasNodeData) => void;
    onCreateEditCopy?: (node: CanvasNodeData) => void;
    onRotateImage?: (node: CanvasNodeData, direction: -1 | 0 | 1) => void;
    rotatingImage?: boolean;
    onSplit: (node: CanvasNodeData, params: ImageSplitParams) => void;
    onUpscale: (node: CanvasNodeData) => void;
    onSuperResolve: (node: CanvasNodeData) => void;
    onAngle: (node: CanvasNodeData) => void;
    onLighting: (node: CanvasNodeData) => void;
    onPanorama: (node: CanvasNodeData) => void;
    onPrevis: (node: CanvasNodeData) => void;
    onViewImage: (node: CanvasNodeData) => void;
    onExtractVideoFrames: (node: CanvasNodeData) => void;
    onExtractAudioFromVideo: (node: CanvasNodeData) => void;
    onSeparateAudio?: (node: CanvasNodeData) => void;
    onUpgradeVideoDraft?: (node: CanvasNodeData) => void;
    onRemakeVideo?: (node: CanvasNodeData) => void;
    onTrimVideoSegments: (node: CanvasNodeData) => void;
    onEnhanceVideo?: (node: CanvasNodeData) => void;
    onDepthVideo?: (node: CanvasNodeData) => void;
    onVersions?: (node: CanvasNodeData) => void;
    onAdoptToDrama?: (node: CanvasNodeData) => void;
    onRefreshFromDrama?: (node: CanvasNodeData) => void;
    extractingVideoFrames: boolean;
    extractingAudio: boolean;
    trimmingVideo: boolean;
    onReversePrompt: (node: CanvasNodeData) => void;
    onRetry: (node: CanvasNodeData) => void;
    onToggleFreeResize: (node: CanvasNodeData) => void;
    onToggleLocked: (node: CanvasNodeData) => void;
    onDelete: (node: CanvasNodeData) => void;
    onNineGrid: (node: CanvasNodeData, toolId: number, label: string, icon: string) => void;
    workspaceMode?: CanvasWorkspaceMode;
};

type CanvasAssetCategory = NonNullable<NonNullable<CanvasNodeData["metadata"]>["assetCategory"]>;

const assetCategoryOptions: Array<{ value: CanvasAssetCategory; label: string }> = ASSET_ASSIGNABLE_CATEGORY_OPTIONS;

type ToolbarTool = {
    section?: string;
    description?: string;
    id: string;
    label: string;
    icon: ReactNode;
    onClick: () => void;
    group: NodeToolbarGroup;
    order: number;
    active?: boolean;
    danger?: boolean;
    disabled?: boolean;
};

export function CanvasNodeToolbar({
    node,
    viewport,
    containerRef,
    onKeep,
    onLeave,
    onInfo,
    onEditText,
    onDecreaseFont,
    onIncreaseFont,
    onToggleDialog,
    onAnnotate,
    onAnnotationEdit,
    onTextEdit,
    onGenerateImage,
    onUpload,
    onDownload,
    onDownloadSubtitles,
    onSaveAsset,
    onRegionEdit,
    onRemoveBackground,
    onLayerDecomposition,
    onEmotion,
    onPortraitTexture,
    onCrop,
    onCreateEditCopy,
    onRotateImage,
    rotatingImage = false,
    onSplit,
    onUpscale,
    onSuperResolve,
    onAngle,
    onLighting,
    onPanorama,
    onPrevis,
    onViewImage,
    onExtractVideoFrames,
    onExtractAudioFromVideo,
    onSeparateAudio,
    onUpgradeVideoDraft,
    onRemakeVideo,
    onTrimVideoSegments,
    onEnhanceVideo,
    onDepthVideo,
    onVersions,
    onAdoptToDrama,
    onRefreshFromDrama,
    extractingVideoFrames,
    extractingAudio,
    trimmingVideo,
    onReversePrompt,
    onRetry,
    onToggleFreeResize,
    onToggleLocked,
    onDelete,
    onNineGrid,
    workspaceMode = "professional",
}: CanvasNodeToolbarProps) {
    const [openMenuId, setOpenMenuId] = useState<string | null>(null);
    const [containerWidth, setContainerWidth] = useState(1000);
    // 小图即使在宽屏上也只展开常用工具，按提交后的缩放比例切档。
    const imageWidth = node?.type === CanvasNodeType.Image ? node.width * viewport.k : Infinity;
    const minimumLevel = imageWidth < CANVAS_THUMBNAIL_WIDTH ? 2 : imageWidth < 320 ? 1 : 0;
    const [fitLevel, setFitLevel] = useState(0);
    const layoutLevel = Math.max(minimumLevel, fitLevel);
    const measuredToolbarWidths = useRef<number[]>([0, 0, 0]);
    const [anchor, setAnchor] = useState<{ left: number; top: number } | null>(null);
    const toolbarRef = useRef<HTMLDivElement>(null);
    const { message } = App.useApp();
    const copyText = useCopyText();
    const themeName = useActiveTheme();
    const theme = canvasThemes[themeName];
    const darkTheme = themeName === "dark";
    const simpleMode = workspaceMode === "simple";
    const resizeMotion = useCanvasNodeResizeMotion();

    useEffect(() => {
        setOpenMenuId(null);
    }, [node?.id]);

    useLayoutEffect(() => {
        measuredToolbarWidths.current = [0, 0, 0];
        setFitLevel(0);
    }, [node?.id, workspaceMode, minimumLevel]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!node || !container) {
            setAnchor(null);
            return;
        }
        const element = container.querySelector<HTMLElement>(`[data-node-id="${CSS.escape(node.id)}"]`);
        if (!element) {
            setAnchor(null);
            return;
        }
        let disposed = false;
        let liveViewport = viewport;
        let liveDragOffset: Position | null = null;
        let containerRect = container.getBoundingClientRect();
        let availableBounds = canvasOverlayBounds(containerRect);
        let toolbarSize = { width: 0, height: 0 };
        let titleHeight = 0;
        let titleGap = 0;
        const update = (nextViewport?: ViewportTransform) => {
            if (nextViewport) liveViewport = nextViewport;
            // 视口预览帧已经修改了世界层 transform；直接用节点世界坐标计算，
            // 避免随后读取 getBoundingClientRect() 强制同步布局。
            const scale = Math.max(liveViewport.k, 0.05);
            const offsetX = liveDragOffset?.x || 0;
            const offsetY = liveDragOffset?.y || 0;
            const visualNode = resizeMotion?.resolveNode(node) || node;
            const nodeLeft = liveViewport.x + (visualNode.position.x + offsetX) * scale;
            const nodeTop = liveViewport.y + (visualNode.position.y + offsetY) * scale;
            const nodeWidth = visualNode.width * scale;
            const nodeHeight = visualNode.height * scale;
            // 标题以左下角为缩放原点，只有行高参与补偿。用实时倍率换算上缘，翻到下方时仍以图片底边为准。
            const titleTop = nodeTop - (titleGap + titleHeight * canvasNodeTitleScale(scale)) * scale;
            const nodeBounds = { left: nodeLeft, top: titleTop, right: nodeLeft + nodeWidth, bottom: nodeTop + nodeHeight };
            const panels = canvasNodePanelBounds(container);
            const gap = titleHeight ? 4 : undefined;
            // 贴近画布上沿时，下方的提示词面板可能把工具条推回图片。两者之间放不下工具条时一并避让。
            if (gap && titleTop - gap - toolbarSize.height < availableBounds.top) {
                for (const [index, panel] of panels.entries()) {
                    if (panel.top >= nodeBounds.bottom && panel.top < nodeBounds.bottom + gap + toolbarSize.height && panel.left < nodeBounds.right && panel.right > nodeBounds.left) {
                        panels[index] = { ...panel, top: titleTop };
                    }
                }
            }
            const placement = placeCanvasNodeToolbar(nodeBounds, toolbarSize, availableBounds, panels, gap);
            const root = toolbarRef.current;
            if (root) {
                const transform = `translate3d(${placement.left}px, ${placement.top}px, 0)`;
                if (root.style.transform !== transform) root.style.transform = transform;
                if (root.dataset.placement !== placement.placement) root.dataset.placement = placement.placement;
                return;
            }
            setAnchor((current) => (current?.left === placement.left && current.top === placement.top ? current : { left: placement.left, top: placement.top }));
        };
        const measure = () => {
            if (disposed) return;
            containerRect = container.getBoundingClientRect();
            const title = node.type === CanvasNodeType.Image ? element.querySelector<HTMLElement>(":scope > .canvas-node-external-header") : null;
            titleHeight = title?.offsetHeight ?? 0;
            titleGap = title ? Math.max(0, -title.offsetTop - titleHeight) : 0;
            const measuredRoot = toolbarRef.current?.getBoundingClientRect();
            if (measuredRoot && measuredRoot.width > 0 && measuredRoot.height > 0) {
                toolbarSize = { width: measuredRoot.width, height: measuredRoot.height };
            }
            const availableWidth = Math.max(0, availableBounds.right - availableBounds.left);
            const dock = toolbarRef.current?.firstElementChild as HTMLElement | null;
            if (dock) {
                measuredToolbarWidths.current[layoutLevel] = dock.scrollWidth;
                const widths = measuredToolbarWidths.current;
                const nextLevel = widths[minimumLevel] ? canvasToolbarLayoutLevel(availableWidth, widths, layoutLevel) : minimumLevel;
                setFitLevel((current) => (current === nextLevel ? current : nextLevel));
            }
            setContainerWidth((current) => (current === availableWidth ? current : availableWidth));
            update();
        };
        measure();
        const resizeObserver = new ResizeObserver(measure);
        resizeObserver.observe(element);
        resizeObserver.observe(container);
        if (toolbarRef.current) resizeObserver.observe(toolbarRef.current);
        const stopBounds = observeCanvasOverlayBounds(container, (bounds) => {
            availableBounds = bounds;
            measure();
        });
        const unsubscribeViewport = subscribeCanvasGraphicsViewportPreview(container, (nextViewport) => update(nextViewport));
        const unsubscribePanels = subscribeCanvasNodePanelBounds(container, () => update(liveViewport));
        const unsubscribeResize = resizeMotion?.subscribeNode(node.id, () => update(liveViewport));
        const unsubscribeDrag = subscribeCanvasNodeDragPreview(container, (preview) => {
            liveDragOffset = preview?.nodeIds.has(node.id) ? { x: preview.x, y: preview.y } : null;
            update(liveViewport);
        });
        window.addEventListener("resize", measure);
        return () => {
            disposed = true;
            resizeObserver.disconnect();
            stopBounds();
            unsubscribeViewport();
            unsubscribePanels();
            unsubscribeResize?.();
            unsubscribeDrag();
            window.removeEventListener("resize", measure);
        };
    }, [anchor === null, containerRef, containerWidth, layoutLevel, minimumLevel, node, resizeMotion, viewport.k, viewport.x, viewport.y]);

    if (!node || !anchor) return null;

    const isImage = node.type === CanvasNodeType.Image;
    const isVideo = node.type === CanvasNodeType.Video;
    const isAudio = node.type === CanvasNodeType.Audio;
    const hasImage = isImage && Boolean(node.metadata?.content);
    const copyImagePrompt = (target: CanvasNodeData) => {
        const prompt = nodeGenerationPrompt(target).trim();
        if (!prompt) {
            message.warning("暂无可复制的提示词");
            return;
        }
        copyText(prompt, "提示词已复制");
    };
    const imageTools = buildImageToolbarTools(node, {
        onUpload,
        onToggleFreeResize,
        onAnnotate,
        onAnnotationEdit,
        onTextEdit,
        onRegionEdit,
        onRemoveBackground,
        onLayerDecomposition,
        onEmotion,
        onPortraitTexture,
        onCrop,
        onUpscale,
        onSuperResolve,
        onAngle,
        onLighting,
        onPanorama,
        onPrevis,
        onViewImage,
        onCopyPrompt: copyImagePrompt,
        onReversePrompt,
    });

    // 构建 ToolContext——供注册表解析工具
    const nodeHoverHandlers = {
        onNodeInfo: onInfo,
        onNodeDelete: onDelete,
        onNodeRetry: onRetry,
        onNodeEditText: onEditText,
        onNodeDecreaseFont: onDecreaseFont,
        onNodeIncreaseFont: onIncreaseFont,
        onNodeToggleDialog: onToggleDialog,
        onNodeAnnotate: onAnnotate,
        onNodeGenerateImage: onGenerateImage,
        onNodeUpload: onUpload,
        onNodeDownload: onDownload,
        onNodeSaveAsset: onSaveAsset,
        onNodeRegionEdit: onRegionEdit,
        onNodeRemoveBackground: onRemoveBackground,
        onNodeEmotion: onEmotion,
        onNodePortraitTexture: onPortraitTexture,
        onNodeCrop: onCrop,
        onNodeCreateEditCopy: onCreateEditCopy,
        onNodeRotateImage: onRotateImage,
        onNodeSplit: (target) => onSplit(target, { rows: 2, columns: 2 }),
        onNodeUpscale: onUpscale,
        onNodeSuperResolve: onSuperResolve,
        onNodeAngle: onAngle,
        onNodeViewImage: onViewImage,
        onNodeExtractVideoFrames: onExtractVideoFrames,
        onNodeExtractAudioFromVideo: onExtractAudioFromVideo,
        onNodeSeparateAudio: onSeparateAudio,
        onNodeUpgradeVideoDraft: onUpgradeVideoDraft,
        onNodeRemakeVideo: onRemakeVideo,
        onNodeTrimVideoSegments: onTrimVideoSegments,
        onNodeEnhanceVideo: onEnhanceVideo,
        onNodeDepthVideo: onDepthVideo,
        onNodeReversePrompt: onReversePrompt,
        onNodeToggleFreeResize: onToggleFreeResize,
        onNodeDownloadSubtitles: onDownloadSubtitles,
        onNodeVersions: onVersions,
        onNodeToggleLocked: onToggleLocked,
        onNodeCopyPrompt: copyImagePrompt,
        onNodeAdoptToDrama: onAdoptToDrama,
        onNodeRefreshFromDrama: onRefreshFromDrama,
    } as Partial<ToolbarHandlers> as ToolbarHandlers;

    const nodeHoverCtx: ToolContext = {
        selectedCount: 0,
        selectedNodeTypes: new Set(),
        selectedVideoCount: 0,
        canvasTool: "move",
        workspaceMode: workspaceMode || "professional",
        isProjectLinked: false,
        canUndo: false,
        canRedo: false,
        node,
        nodeMetadata: node.metadata,
        extractingVideoFrames,
        extractingAudio,
        trimmingVideo,
        rotatingImage,
        mergingVideos: false,
        addPanelOpen: false,
        appearancePanelOpen: false,
        settingsPanelOpen: false,
        handlers: nodeHoverHandlers,
    };

    // 注册表统一提供动作合同、适用性和节点 Dock 层级。
    const registryTools = resolveToolbarTools("node-hover", nodeHoverCtx, null);
    const registryToolbarTools: ToolbarTool[] = registryTools.map((tool) => {
        const placement = resolveNodeToolbarPlacement(tool, nodeHoverCtx);
        return {
            id: tool.id,
            label: tool.displayLabel ? (typeof tool.displayLabel === "function" ? tool.displayLabel(nodeHoverCtx) : tool.displayLabel) : typeof tool.label === "function" ? tool.label(nodeHoverCtx) : tool.label,
            icon: typeof tool.icon === "function" ? tool.icon(nodeHoverCtx) : tool.icon,
            group: placement.group,
            order: placement.order,
            section: tool.nodeToolbar?.section,
            description: tool.nodeToolbar?.description,
            active: tool.active?.(nodeHoverCtx),
            danger: tool.danger,
            disabled: tool.disabled?.(nodeHoverCtx),
            onClick: () => tool.run(nodeHoverCtx),
        };
    });
    const allTools: ToolbarTool[] = hasImage && !simpleMode ? [...registryToolbarTools, ...imageTools] : registryToolbarTools;
    const compact = layoutLevel >= 1;
    const narrow = layoutLevel >= 2;
    const inGroup = (group: NodeToolbarGroup) => allTools.filter((tool) => tool.group === group).sort(compareToolbarTools);
    const primary = inGroup("primary");
    const primaryTools = narrow ? primary.filter((tool, index) => index === 0 || tool.id === "rotateClockwise" || tool.id === "rotateCounterclockwise" || tool.id === "remakeVideo" || tool.id === "trimRegenerate") : primary;
    const adjustTools = compact ? [] : inGroup("adjust");
    const cameraTools = compact ? [] : inGroup("camera");
    const showImagePresets = hasImage && !simpleMode;
    const processTools = compact ? [...inGroup("adjust"), ...inGroup("camera"), ...inGroup("process")] : inGroup("process");
    const workspaceTools = narrow ? [] : inGroup("workspace");
    const utilityTools = narrow ? [] : inGroup("utility");
    const moreTools = [...(narrow ? [...primary.filter((tool) => !primaryTools.includes(tool)), ...inGroup("workspace"), ...inGroup("utility")] : []), ...inGroup("more")];
    const processMenuLabel = compact ? "工具" : isVideo ? "视频工具" : isImage ? "图片工具" : isAudio ? "音频处理" : "文本调整";
    const handleMenuOpenChange = (menuId: string, open: boolean) => {
        setOpenMenuId((current) => (open ? menuId : current === menuId ? null : current));
        if (open) onKeep?.(node.id);
        else if (!toolbarRef.current?.contains(document.activeElement)) onLeave?.();
    };
    const toolbarBg = isImage ? (darkTheme ? "#222222" : "#ffffff") : darkTheme ? "rgba(31, 31, 31, .75)" : "rgba(255, 255, 255, .8)";
    const toolbarHoverBg = isImage ? toolbarBg : darkTheme ? "rgba(31, 31, 31, .9)" : "rgba(255, 255, 255, .94)";
    const toolbarBorder = darkTheme ? "rgba(255, 255, 255, .12)" : "rgba(17, 17, 17, .08)";
    const toolbarInk = darkTheme ? "#ffffff" : "#262626";
    const toolbarItemHover = darkTheme ? "rgba(255, 255, 255, .1)" : "rgba(0, 0, 0, .06)";
    const toolbarDanger = darkTheme ? "#f87171" : "#ef4444";
    const dockStyle = {
        background: "var(--canvas-node-toolbar-bg)",
        borderColor: toolbarBorder,
        color: toolbarInk,
        "--dock-command-bg": toolbarBg,
        "--dock-command-hover": toolbarItemHover,
        "--dock-command-active": toolbarItemHover,
        "--dock-command-active-text": toolbarInk,
        "--dock-command-danger": toolbarDanger,
        "--dock-tooltip-bg": theme.spatial.elevated,
        "--dock-tooltip-border": theme.toolbar.border,
    } as CSSProperties;

    return (
        <div
            ref={toolbarRef}
            data-popover-anchor-container
            data-canvas-color-theme={themeName}
            data-image-toolbar={isImage || undefined}
            className="canvas-node-toolbar canvas-node-fidelity absolute z-[var(--z-node-toolbar)] -translate-x-1/2 -translate-y-full"
            style={
                {
                    left: 0,
                    top: 0,
                    transform: `translate3d(${anchor.left}px, ${anchor.top}px, 0)`,
                    width: "max-content",
                    maxWidth: containerWidth,
                    color: toolbarInk,
                    "--node-toolbar-bg-base": toolbarBg,
                    "--node-toolbar-bg-hover": toolbarHoverBg,
                    "--canvas-node-toolbar-hover-bg": toolbarHoverBg,
                    "--canvas-node-toolbar-border": toolbarBorder,
                    "--canvas-node-toolbar-ink": toolbarInk,
                    "--canvas-node-toolbar-item-hover": toolbarItemHover,
                    "--canvas-node-toolbar-danger": toolbarDanger,
                    "--canvas-node-toolbar-focus": theme.node.activeStroke,
                } as CSSProperties
            }
            onMouseEnter={() => onKeep?.(node.id)}
            onMouseLeave={() => {
                if (!openMenuId) onLeave?.();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            data-canvas-no-zoom
            data-canvas-node-toolbar
            onKeyDown={(event) => event.stopPropagation()}
            onFocus={() => onKeep?.(node.id)}
            onBlur={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget) && !openMenuId) onLeave?.();
            }}
        >
            <div role="toolbar" aria-label="节点快捷工具" className="canvas-node-toolbar-dock flex max-w-full items-center overflow-visible border" style={dockStyle}>
                {primaryTools.map((tool) => (
                    <NodeDockToolButton key={tool.id} tool={tool} iconOnly={narrow} />
                ))}
                {/* 直接编辑类（primary）与生成/调整菜单分组，长工具条更易扫读。 */}
                {primaryTools.length > 0 && (adjustTools.length || cameraTools.length || showImagePresets || processTools.length) ? <span aria-hidden className="aceternity-dock-separator mx-1 h-5 w-px shrink-0" /> : null}
                {adjustTools.length ? <NodeDockMenuButton mediaMenu menuId="adjust" label="画面调整" icon={<Palette className="size-3.5" />} tools={adjustTools} openMenuId={openMenuId} onOpenChange={handleMenuOpenChange} /> : null}
                {cameraTools.length ? <NodeDockMenuButton mediaMenu menuId="camera" label="镜头" icon={<Camera className="size-3.5" />} tools={cameraTools} openMenuId={openMenuId} onOpenChange={handleMenuOpenChange} /> : null}
                {showImagePresets ? <CanvasNineGridPicker toolbar iconOnly={compact} open={openMenuId === "sheet"} onOpenChange={(open) => handleMenuOpenChange("sheet", open)} onSelect={(id, label, icon) => onNineGrid(node, id, label, icon)} /> : null}
                {processTools.length ? (
                    <NodeDockMenuButton
                        menuId="process"
                        mediaMenu={isImage || isVideo}
                        label={processMenuLabel}
                        icon={isVideo ? <Wrench className="size-3.5" /> : <SlidersHorizontal className="size-3.5" />}
                        tools={processTools}
                        openMenuId={openMenuId}
                        onOpenChange={handleMenuOpenChange}
                        split={hasImage && !simpleMode ? { node, onSplit } : undefined}
                    />
                ) : null}
                {workspaceTools.length ? <span aria-hidden className="aceternity-dock-separator mx-1 h-5 w-px shrink-0" /> : null}
                {workspaceTools.map((tool) => (
                    <NodeDockToolButton key={tool.id} tool={tool} />
                ))}
                {utilityTools.length || moreTools.length ? <span aria-hidden className="aceternity-dock-separator mx-1 h-5 w-px shrink-0" /> : null}
                {utilityTools.map((tool) => (
                    <NodeDockToolButton key={tool.id} tool={tool} iconOnly />
                ))}
                {moreTools.length ? (
                    <NodeDockMenuButton mediaMenu={isImage || isVideo} menuId="more" label="更多" icon={<Ellipsis className="size-3.5" />} tools={moreTools} openMenuId={openMenuId} onOpenChange={handleMenuOpenChange} placement="bottomRight" iconOnly />
                ) : null}
            </div>
        </div>
    );
}

function NodeDockToolButton({ tool, iconOnly = false }: { tool: ToolbarTool; iconOnly?: boolean }) {
    return (
        // 默认 250px 宽度会把“名称：说明”折成两行，放宽到 360px 让常见说明单行显示。
        <Tooltip title={tool.description ? `${tool.label}：${tool.description}` : tool.label} styles={{ root: { maxWidth: 360 } }}>
            <button
                type="button"
                className={`aceternity-dock-command is-labeled pointer-events-auto inline-flex h-8 shrink-0 items-center justify-center gap-2 rounded-[var(--dock-item-radius)] outline-none ${iconOnly ? "w-8 px-0" : "px-2"} ${tool.active ? "is-active" : ""} ${tool.danger ? "is-danger" : ""}`}
                aria-label={tool.label}
                aria-pressed={tool.active}
                disabled={tool.disabled}
                onClick={tool.onClick}
            >
                <span className="grid size-3.5 shrink-0 place-items-center">{tool.icon}</span>
                {!iconOnly ? <span className="inline-flex h-4 items-center whitespace-nowrap text-[var(--fs-label)] font-medium leading-none">{tool.label}</span> : null}
            </button>
        </Tooltip>
    );
}

function compareToolbarTools(left: ToolbarTool, right: ToolbarTool) {
    if (left.danger !== right.danger) return left.danger ? 1 : -1;
    return left.order - right.order;
}

const firstEnabledMenuItem = '[role^="menuitem"]:not([aria-disabled="true"])';

function NodeDockMenuButton({
    menuId,
    label,
    icon,
    tools,
    openMenuId,
    onOpenChange,
    mediaMenu,
    placement = "bottom",
    iconOnly = false,
    split,
}: {
    menuId: string;
    label: string;
    icon: ReactNode;
    tools: ToolbarTool[];
    openMenuId: string | null;
    onOpenChange: (menuId: string, open: boolean) => void;
    mediaMenu: boolean;
    placement?: "bottom" | "bottomRight";
    iconOnly?: boolean;
    split?: { node: CanvasNodeData; onSplit: (node: CanvasNodeData, params: ImageSplitParams) => void };
}) {
    const open = openMenuId === menuId;
    const { triggerRef, menuRef, toolbarProps } = useCanvasToolMenu(open);
    const keyboardOpen = useRef(false);
    const [inspectedId, setInspectedId] = useState<string>();
    const [splitPanelOpen, setSplitPanelOpen] = useState(false);
    useEffect(() => {
        if (!open) {
            setSplitPanelOpen(false);
            setInspectedId(undefined);
            return;
        }
        const frame = requestAnimationFrame(() => {
            if (keyboardOpen.current) menuRef.current?.querySelector<HTMLElement>(firstEnabledMenuItem)?.focus();
            else triggerRef.current?.focus();
            keyboardOpen.current = false;
        });
        return () => cancelAnimationFrame(frame);
    }, [open]);
    useLayoutEffect(() => {
        if (!open || !splitPanelOpen) return;
        const menu = menuRef.current;
        const picker = menu?.querySelector<HTMLElement>(".canvas-grid-split-picker");
        if (!menu || !picker) return;
        let frame = 0;
        const placePicker = () => {
            frame = 0;
            const anchor = menu.getBoundingClientRect();
            const width = picker.offsetWidth;
            const height = picker.offsetHeight;
            const gap = 4;
            const inset = 12;
            const preferredLeft = anchor.right + gap + width <= window.innerWidth - inset ? anchor.right + gap : anchor.left - width - gap;
            const left = Math.max(inset, Math.min(preferredLeft, window.innerWidth - width - inset));
            const top = Math.max(inset, Math.min(anchor.top, window.innerHeight - height - inset));
            picker.style.left = `${left - anchor.left}px`;
            picker.style.top = `${top - anchor.top}px`;
        };
        const schedule = () => {
            if (!frame) frame = requestAnimationFrame(placePicker);
        };
        const resizeObserver = new ResizeObserver(schedule);
        resizeObserver.observe(menu);
        resizeObserver.observe(picker);
        const popup = menu.closest(".ant-dropdown");
        const positionObserver = new MutationObserver(schedule);
        if (popup) positionObserver.observe(popup, { attributes: true, attributeFilter: ["style"] });
        window.addEventListener("resize", schedule);
        window.addEventListener("scroll", schedule, true);
        placePicker();
        picker.querySelector("button")?.focus({ preventScroll: true });
        return () => {
            if (frame) cancelAnimationFrame(frame);
            resizeObserver.disconnect();
            positionObserver.disconnect();
            window.removeEventListener("resize", schedule);
            window.removeEventListener("scroll", schedule, true);
        };
    }, [open, splitPanelOpen]);
    const inspected = tools.find((tool) => tool.id === inspectedId) ?? tools.find((tool) => !tool.disabled) ?? tools[0];
    const sections = new Map<string, ToolbarTool[]>();
    for (const tool of tools) {
        const section = tool.danger ? "危险操作" : tool.section || "常用操作";
        const group = sections.get(section);
        if (group) group.push(tool);
        else sections.set(section, [tool]);
    }
    const spreadGroup = sections.size === 1 && tools.length > 1;
    const columns = spreadGroup || sections.size === 4 ? 2 : Math.min(sections.size, 3);
    const items: MenuProps["items"] = [...sections]
        .sort(([left], [right]) => Number(left === "危险操作") - Number(right === "危险操作"))
        .map(([section, entries]) => ({
            type: "group",
            key: section,
            label: section,
            children: entries.map((tool) => {
                const isSplit = Boolean(split && tool.id === "split");
                const inspect = mediaMenu ? () => setInspectedId(tool.id) : undefined;
                return {
                    key: tool.id,
                    icon: mediaMenu ? undefined : tool.icon,
                    role: tool.active === undefined ? "menuitem" : "menuitemcheckbox",
                    "aria-checked": tool.active,
                    "aria-description": tool.description,
                    "aria-haspopup": isSplit ? "dialog" : undefined,
                    "aria-expanded": isSplit ? splitPanelOpen : undefined,
                    onPointerEnter: inspect,
                    onFocus: inspect,
                    label: mediaMenu ? (
                        <CanvasToolMenuOption icon={tool.icon} label={tool.label} checked={tool.active} endIcon={isSplit ? <ChevronRight aria-hidden className="canvas-grid-split-chevron" /> : undefined} />
                    ) : (
                        <div className="canvas-node-toolbar-menu-label" title={tool.description ? `${tool.label}：${tool.description}` : tool.label}>
                            <span className="canvas-node-toolbar-menu-name">
                                {tool.label}
                                {tool.active ? <Check className="size-3.5 shrink-0" /> : null}
                            </span>
                            {tool.description ? <div className="canvas-node-toolbar-menu-description">{tool.description}</div> : null}
                        </div>
                    ),
                    disabled: tool.disabled,
                    danger: tool.danger,
                    onClick: (info) => {
                        if (isSplit) {
                            info.domEvent.preventDefault();
                            info.domEvent.stopPropagation();
                            setSplitPanelOpen((current) => !current);
                            return;
                        }
                        onOpenChange(menuId, false);
                        tool.onClick();
                    },
                };
            }),
        }));
    return (
        <Dropdown
            open={open}
            trigger={["click"]}
            placement={placement}
            {...toolbarProps}
            onOpenChange={(nextOpen, info) => {
                if (info.source === "trigger") onOpenChange(menuId, nextOpen);
            }}
            menu={{ items, "aria-label": label }}
            autoFocus
            popupRender={(menu) => (
                <div
                    ref={menuRef}
                    className={`canvas-node-toolbar-menu${mediaMenu ? "" : " canvas-node-toolbar-menu-actions"}${split ? " canvas-node-toolbar-menu-split" : ""}`}
                    data-canvas-no-zoom
                    data-canvas-wheel-scroll
                    onPointerDown={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onWheel={(event) => event.stopPropagation()}
                    onKeyDownCapture={(event) => {
                        if (event.key === "Escape") {
                            event.preventDefault();
                            event.stopPropagation();
                            if (splitPanelOpen) {
                                setSplitPanelOpen(false);
                                menuRef.current?.querySelector<HTMLElement>('[aria-haspopup="dialog"]')?.focus({ preventScroll: true });
                                return;
                            }
                            triggerRef.current?.focus();
                            onOpenChange(menuId, false);
                        }
                    }}
                    onKeyDown={(event) => event.stopPropagation()}
                >
                    {mediaMenu ? (
                        <CanvasToolMenuSurface columns={columns} spreadGroup={spreadGroup} description={inspected.description ?? inspected.label}>
                            {menu}
                        </CanvasToolMenuSurface>
                    ) : (
                        <div className="canvas-node-toolbar-menu-stack">{menu}</div>
                    )}
                    {splitPanelOpen && split ? (
                        <CanvasGridSplitPicker
                            onPick={(params) => {
                                setSplitPanelOpen(false);
                                onOpenChange(menuId, false);
                                split.onSplit(split.node, params);
                            }}
                        />
                    ) : null}
                </div>
            )}
        >
            <button
                ref={triggerRef}
                type="button"
                className={`aceternity-dock-command is-labeled pointer-events-auto inline-flex h-8 shrink-0 items-center justify-center rounded-[var(--dock-item-radius)] outline-none ${iconOnly ? "w-8 gap-2 px-0" : "gap-1 pl-2 pr-2"}`}
                aria-label={label}
                aria-expanded={open}
                aria-haspopup="menu"
                title={label}
                onKeyDown={(event) => {
                    if (event.key === "ArrowDown") {
                        event.preventDefault();
                        if (open) menuRef.current?.querySelector<HTMLElement>(firstEnabledMenuItem)?.focus();
                        else {
                            keyboardOpen.current = true;
                            onOpenChange(menuId, true);
                        }
                    }
                    if (event.key === "Escape" && open) {
                        event.preventDefault();
                        event.stopPropagation();
                        onOpenChange(menuId, false);
                    }
                }}
            >
                <span className="grid size-3.5 shrink-0 place-items-center">{icon}</span>
                {!iconOnly ? (
                    <>
                        <span className="ml-0.5 inline-flex h-4 items-center whitespace-nowrap text-[var(--fs-label)] font-medium leading-none">{label}</span>
                        <ChevronDown className="canvas-node-toolbar-chevron size-3 shrink-0" aria-hidden />
                    </>
                ) : null}
            </button>
        </Dropdown>
    );
}

export function CanvasNodeInfoModal({
    node,
    open,
    onClose,
    onMetadataChange,
    readOnly = false,
    onUnauthorized,
}: {
    node: CanvasNodeData | null;
    open: boolean;
    onClose: () => void;
    onMetadataChange?: (nodeId: string, metadata: Partial<CanvasNodeMetadata>) => void;
    readOnly?: boolean;
    onUnauthorized?: () => void;
}) {
    const theme = canvasThemes[useActiveTheme()];
    const config = useEffectiveConfig();
    const [assetTags, setAssetTags] = useState<string[]>([]);
    const [assetTagInput, setAssetTagInput] = useState("");
    const [assetCategory, setAssetCategory] = useState<CanvasAssetCategory>("other");
    const imageBytes = node?.type === CanvasNodeType.Image && node.metadata?.content ? getDataUrlByteSize(node.metadata.content) : 0;
    const batchCount = node?.type === CanvasNodeType.Image ? node.metadata?.batchChildIds?.length || 0 : 0;
    const nodeTypeLabel =
        node?.type === CanvasNodeType.Text
            ? "文本"
            : node?.type === CanvasNodeType.Script
              ? "分镜脚本"
              : node?.type === CanvasNodeType.Skill
                ? "技能"
                : node?.type === CanvasNodeType.Image
                  ? "图片"
                  : node?.type === CanvasNodeType.Video
                    ? "视频"
                    : node?.type === CanvasNodeType.Audio
                      ? "音频"
                      : node?.type === CanvasNodeType.Drawing
                        ? "绘图"
                        : node?.type === CanvasNodeType.Frame
                          ? "背板"
                          : "生成配置";
    useEffect(() => {
        setAssetTags(node?.metadata?.assetTags || []);
        setAssetTagInput("");
        setAssetCategory(node ? canvasNodeAssetCategory(node) : "other");
    }, [node?.id, node?.metadata?.assetCategory, node?.metadata?.assetTags]);

    const saveAssetCategory = (category: CanvasAssetCategory) => {
        if (!node || node.type !== CanvasNodeType.Image) return;
        setAssetCategory(category);
        onMetadataChange?.(node.id, { assetCategory: category });
    };

    const saveAssetTags = (nextTags: string[]) => {
        if (!node || node.type !== CanvasNodeType.Image) return;
        const tags = Array.from(new Set(nextTags.map((item) => item.trim()).filter(Boolean)));
        setAssetTags(tags);
        onMetadataChange?.(node.id, { assetTags: tags });
    };

    const addAssetTag = () => {
        const tags = assetTagInput
            .split(/\n|,|，/)
            .map((item) => item.trim())
            .filter(Boolean);
        if (!tags.length) return;
        saveAssetTags([...assetTags, ...tags]);
        setAssetTagInput("");
    };

    const removeAssetTag = (tag: string) => {
        saveAssetTags(assetTags.filter((item) => item !== tag));
    };

    const title = (
        <div className="canvas-node-inspector-title">
            <div className="min-w-0">
                <div className="text-[var(--fs-heading-lg)] font-semibold">节点信息</div>
                {node ? <div className="canvas-node-inspector-id">{node.id}</div> : null}
            </div>
        </div>
    );

    return (
        <Modal className="workspace-modal canvas-node-info-modal" title={title} open={open && Boolean(node)} centered footer={null} onCancel={onClose} width="min(920px, calc(100vw - 32px))" styles={{ body: { paddingTop: 4 } }}>
            {node ? (
                <div className="canvas-node-inspector" style={{ color: theme.node.text }}>
                    <div className="thin-scrollbar canvas-node-inspector-scroll">
                        <section className="canvas-node-inspector-section">
                            <div className="canvas-node-inspector-section-heading">
                                <span>基础信息</span>
                                <em>{node.metadata?.status || "idle"}</em>
                            </div>
                            <div className="canvas-node-inspector-facts">
                                <InfoRow label="类型" value={nodeTypeLabel} />
                                <InfoRow label="尺寸" value={`${Math.round(node.width)} x ${Math.round(node.height)}`} />
                                <InfoRow label="位置" value={`${Math.round(node.position.x)}, ${Math.round(node.position.y)}`} />
                                {batchCount > 1 ? <InfoRow label="图片组" value={`${batchCount} 张`} /> : null}
                                {imageBytes ? <InfoRow label="图片大小" value={formatBytes(imageBytes)} /> : null}
                            </div>
                        </section>

                        {node.type === CanvasNodeType.Image ? (
                            <section className="canvas-node-inspector-section">
                                <div className="canvas-node-inspector-section-heading">
                                    <span>项目资产分类</span>
                                </div>
                                <div className="canvas-node-inspector-options">
                                    {assetCategoryOptions.map((option) => {
                                        const active = assetCategory === option.value;
                                        return (
                                            <button key={option.value} type="button" disabled={readOnly} aria-pressed={active} onClick={() => saveAssetCategory(option.value)} className={active ? "is-active" : ""}>
                                                {option.label}
                                            </button>
                                        );
                                    })}
                                </div>
                                <p className="canvas-node-inspector-help">生成后会按此分类进入项目资产；角色、场景和画风工作流会自动预填。</p>
                            </section>
                        ) : null}

                        {nodeGenerationPrompt(node) ? (
                            <section className="canvas-node-inspector-section">
                                <div className="canvas-node-inspector-section-heading">
                                    <span>提示词</span>
                                </div>
                                <div className="canvas-node-inspector-copy canvas-node-inspector-prompt">{nodeGenerationPrompt(node)}</div>
                            </section>
                        ) : null}

                        {nodeGenerationRows(node, producedModelLabel(config, node.metadata?.producedModel)).length ? (
                            <section className="canvas-node-inspector-section">
                                <div className="canvas-node-inspector-section-heading">
                                    <span>生成信息</span>
                                </div>
                                <div className="canvas-node-inspector-facts">
                                    {nodeGenerationRows(node, producedModelLabel(config, node.metadata?.producedModel)).map((item) => (
                                        <InfoRow key={item.label} label={item.label} value={item.value} />
                                    ))}
                                </div>
                            </section>
                        ) : null}

                        {node.type === CanvasNodeType.Skill && node.metadata?.skillSnapshot ? (
                            <section className="canvas-node-inspector-section">
                                <div className="canvas-node-inspector-section-heading">
                                    <span>技能模板</span>
                                </div>
                                <div className="canvas-node-inspector-copy">{node.metadata.skillSnapshot.template}</div>
                                {node.metadata.skillSnapshot.outputContract ? (
                                    <>
                                        <div className="canvas-node-inspector-subheading">输出约束</div>
                                        <div className="canvas-node-inspector-copy">{node.metadata.skillSnapshot.outputContract}</div>
                                    </>
                                ) : null}
                            </section>
                        ) : null}

                        {node.type === CanvasNodeType.Image ? (
                            <section className="canvas-node-inspector-section">
                                <div className="canvas-node-inspector-section-heading">
                                    <div>
                                        <span>资产标签</span>
                                        <p>一条标签描述一个角色、环境、道具或镜头用途。</p>
                                    </div>
                                    <em>{assetTags.length} 条</em>
                                </div>
                                {readOnly ? (
                                    <div className="canvas-node-inspector-notice">分享画布为只读，标签无法编辑。</div>
                                ) : (
                                    <div className="canvas-node-inspector-tag-editor">
                                        <Input value={assetTagInput} placeholder="例如：角色: 张三" onChange={(event) => setAssetTagInput(event.target.value)} onPressEnter={addAssetTag} />
                                        <Button type="primary" icon={<Plus className="size-4" />} disabled={!assetTagInput.trim()} onClick={addAssetTag}>
                                            加入
                                        </Button>
                                    </div>
                                )}
                                <div className="canvas-node-inspector-tags">
                                    {assetTags.length ? (
                                        assetTags.map((tag) => (
                                            <Tag key={tag} closable={!readOnly} onClose={() => (readOnly ? onUnauthorized?.() : removeAssetTag(tag))} className="!m-0 !rounded-lg !px-2 !py-1 !text-sm">
                                                {tag}
                                            </Tag>
                                        ))
                                    ) : (
                                        <span className="canvas-node-inspector-empty-label">{readOnly ? "暂无标签" : "还没有标签，输入后点击“加入”或按 Enter。"}</span>
                                    )}
                                </div>
                            </section>
                        ) : null}

                        {node.metadata?.errorDetails ? <section className="canvas-node-inspector-error">{generationErrorMessage(node.metadata.errorDetails)}</section> : null}
                    </div>
                </div>
            ) : null}
        </Modal>
    );
}

function InfoRow({ label, value }: { label: string; value: ReactNode }) {
    return (
        <div className="canvas-node-inspector-fact">
            <div>{label}</div>
            <strong>{value}</strong>
        </div>
    );
}

function nodeGenerationRows(node: CanvasNodeData, producedModelText: string) {
    const metadata = node.metadata;
    if (!metadata) return [] as Array<{ label: string; value: string }>;
    const rows: Array<{ label: string; value: string }> = [];
    const add = (label: string, value: unknown) => {
        if (value === undefined || value === null || value === "") return;
        rows.push({ label, value: String(value) });
    };
    const addTime = (label: string, value?: string) => {
        if (!value) return;
        const timestamp = Date.parse(value);
        add(label, Number.isFinite(timestamp) ? new Date(timestamp).toLocaleString() : value);
    };
    const addDuration = (value?: number) => {
        if (typeof value !== "number" || !Number.isFinite(value)) return;
        const totalSeconds = Math.max(0, Math.round(value / 1000));
        const minutes = Math.floor(totalSeconds / 60);
        const seconds = totalSeconds % 60;
        add("耗时", minutes ? `${minutes}分 ${seconds}秒` : `${seconds}秒`);
    };

    add("产出模型", producedModelText);
    add("生成尺寸", metadata.size);
    add("分辨率", metadata.vquality || metadata.quality);
    add("秒数", metadata.seconds ? `${metadata.seconds} 秒` : undefined);
    add("生成声音", metadata.generateAudio === undefined ? undefined : metadata.generateAudio === "true" ? "开启" : "关闭");
    add("水印", metadata.watermark === undefined ? undefined : metadata.watermark === "true" ? "开启" : "关闭");
    if (metadata.references?.length) {
        const referenceNames = metadata.references
            .slice(0, 3)
            .map((reference) => reference.split("/").pop() || reference)
            .join("、");
        add("引用素材", `${metadata.references.length} 个${referenceNames ? `（${referenceNames}${metadata.references.length > 3 ? "…" : ""}）` : ""}`);
    }
    addTime("创建时间", metadata.taskCreatedAt);
    addTime("开始时间", metadata.taskStartedAt);
    addTime("完成时间", metadata.taskCompletedAt);
    addDuration(metadata.taskDurationMs);
    return rows;
}
