import { useCallback, useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import {
    ArrowLeft,
    AtSign,
    Check,
    CircleCheckBig,
    Clapperboard,
    Clipboard,
    CloudUpload,
    Copy,
    Download,
    FolderOpen,
    FolderPlus,
    History,
    Image as ImageIcon,
    Layers3,
    LayoutTemplate,
    Link2,
    Maximize2,
    PanelTop,
    Pencil,
    Plus,
    Redo2,
    Tags,
    Trash2,
    Undo2,
    Upload,
    UserRound,
} from "lucide-react";

import { CanvasCreateMenu, type CanvasCreateCommand } from "@/components/canvas/canvas-create-menu";
import { CANVAS_MENU_WIDTH, CanvasFloatingLayer, CanvasMenuItem, CanvasMenuSeparator, canvasMenuItems, canvasOverlayPoint, type CanvasOverlayAnchor } from "@/components/canvas/canvas-command-menu";
import { ASSET_ASSIGNABLE_CATEGORY_OPTIONS } from "@/lib/asset-category";
import { canvasThemes } from "@/lib/canvas-theme";
import { canvasNodeAssetCategory } from "@/lib/canvas/canvas-node-asset";
import { isCanvasFolderNode } from "@/lib/canvas/canvas-frame";
import { subscribeCanvasGraphicsViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { currentMediaVersion, hasMediaVersionHistory, listMediaVersions } from "@/lib/canvas/canvas-media-versions";
import { formatRelativeTime } from "@/lib/relative-time";
import { resolveAddNodeMenuCommands, type AddNodeMenuContext } from "@/lib/canvas/tool-registry";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { usePluginStore } from "@/stores/use-plugin-store";
import { SpotlightSurface } from "@/components/ui/aceternity/spotlight-surface";
import { CanvasNodeType, type CanvasFrameColor, type CanvasNodeData, type CanvasNodeTypeId, type CanvasWorkspaceMode, type ContextMenuState, type Position } from "@/types/canvas";
import "./canvas-context-menu.css";

type CanvasAssetCategory = NonNullable<NonNullable<CanvasNodeData["metadata"]>["assetCategory"]>;
const assetCategoryOptions: Array<{ value: CanvasAssetCategory; label: string }> = ASSET_ASSIGNABLE_CATEGORY_OPTIONS;

type CanvasNodeContextMenuProps = {
    menu: ContextMenuState;
    node?: CanvasNodeData | null;
    workspaceMode?: CanvasWorkspaceMode;
    isProjectLinked?: boolean;
    canUndo: boolean;
    canRedo: boolean;
    canPaste: boolean;
    selectedCount?: number;
    onClose: () => void;
    onAddNode: (type: CanvasNodeTypeId) => void;
    onAddFolder: () => void;
    onChooseStyle: () => void;
    onOpenPrevis: (position: Position) => void;
    onUpload: () => void;
    onOpenAssets: () => void;
    onOpenProjectCharacters: () => void;
    onOpenPoseLibrary?: () => void;
    onUndo: () => void;
    onRedo: () => void;
    onPaste: () => void;
    onCopyNode: () => void;
    onCreateGenerationCopy: () => void;
    onDuplicate: () => void;
    onDelete: () => void;
    onSaveAsset: () => void;
    onViewMedia: () => void;
    onOpenVersions?: () => void;
    onEditText: () => void;
    onOpenDrawing: () => void;
    onGenerateImage: () => void;
    onCopyContent: () => void;
    onCopyMediaUrl: () => void;
    onUploadToArkPrivateAsset: () => void;
    onSetAssetCategory: (category: CanvasAssetCategory) => void;
    onToggleFrame: () => void;
    onSetFrameColor: (color?: CanvasFrameColor) => void;
    onSpreadSelection?: () => void;
    onCopySelection?: () => void;
    onDeleteSelection?: () => void;
    onSendToAgent?: () => void;
    /** 选区中可下载的图片、视频、音频节点数。 */
    downloadableSelectionCount?: number;
    onDownloadSelection?: () => void;
    /** 关联短剧的精修画布：把图片或视频采用到短剧。 */
    onAdoptToDrama?: () => void;
    /** 分镜脚本节点：交给短剧自动制作。 */
    onCreateDramaFromStoryboard?: () => void;
    /** 画布视口；右键菜单用它把保存的世界锚点重投影到屏幕。 */
    containerRef?: RefObject<HTMLDivElement | null>;
};

/** 相机在交互预览期只存在于世界层的内联合成变换里；折算回有效倍率。 */
export function readCanvasLiveCamera(container: HTMLElement) {
    const world = container.querySelector<HTMLElement>("[data-canvas-world-layer]");
    const transform = world?.style.transform ?? "";
    const translate = transform.match(/translate(?:3d|X)?\(\s*([-\d.eE]+)px(?:\s*,\s*([-\d.eE]+)px)?/);
    const scale = transform.match(/scale(?:3d)?\(\s*([-\d.eE]+)/);
    const committed = Number(container.style.getPropertyValue("--canvas-committed-scale"));
    const preview = scale ? Number(scale[1]) : 1;
    return {
        x: translate ? Number(translate[1]) || 0 : 0,
        y: translate && translate[2] !== undefined ? Number(translate[2]) || 0 : 0,
        k: Math.max(0.05, committed ? preview * committed : Number(container.style.getPropertyValue("--canvas-live-scale")) || preview),
    };
}

export function CanvasNodeContextMenu({
    menu,
    node,
    workspaceMode = "professional",
    isProjectLinked = false,
    canUndo,
    canRedo,
    canPaste,
    selectedCount = 0,
    onClose,
    onAddNode,
    onAddFolder,
    onChooseStyle,
    onOpenPrevis,
    onUpload,
    onOpenAssets,
    onOpenProjectCharacters,
    onOpenPoseLibrary,
    onUndo,
    onRedo,
    onPaste,
    onCopyNode,
    onCreateGenerationCopy,
    onDuplicate,
    onDelete,
    onSaveAsset,
    onViewMedia,
    onOpenVersions,
    onEditText,
    onOpenDrawing,
    onGenerateImage,
    onCopyContent,
    onCopyMediaUrl,
    onUploadToArkPrivateAsset,
    onSetAssetCategory,
    onToggleFrame,
    onSetFrameColor,
    onSpreadSelection,
    onCopySelection,
    onDeleteSelection,
    onSendToAgent,
    downloadableSelectionCount = 0,
    onDownloadSelection,
    onAdoptToDrama,
    onCreateDramaFromStoryboard,
    containerRef,
}: CanvasNodeContextMenuProps) {
    const theme = canvasThemes[useActiveTheme()];
    const uid = useId().replace(/:/g, "");
    const rootLayerId = `canvas-context-root-${uid}`;
    const addLayerId = `canvas-context-add-${uid}`;
    const rootRef = useRef<HTMLDivElement | null>(null);
    const [panel, setPanel] = useState<"root" | "add">("root");
    const [categoryOpen, setCategoryOpen] = useState(false);
    const [frameColorOpen, setFrameColorOpen] = useState(false);
    const worldAnchor = menu.type === "canvas" && Boolean(menu.createOpen);
    const rootVisible = !worldAnchor;
    const addVisible = worldAnchor || (menu.type === "canvas" && panel === "add");

    useEffect(() => {
        setPanel(menu.type === "canvas" && menu.createOpen ? "add" : "root");
        setCategoryOpen(false);
        setFrameColorOpen(false);
    }, [menu]);

    const closeAdd = useCallback(
        (restoreFocus = true) => {
            if (worldAnchor) {
                onClose();
                if (restoreFocus) containerRef?.current?.focus({ preventScroll: true });
                return;
            }
            setPanel("root");
            if (!restoreFocus) return;
            requestAnimationFrame(() => {
                const root = rootRef.current;
                const trigger = root?.querySelector<HTMLElement>("[data-add-node-trigger]");
                const first = root ? canvasMenuItems(root)[0] : undefined;
                (trigger ?? first)?.focus({ preventScroll: true });
            });
        },
        [containerRef, onClose, worldAnchor],
    );

    useEffect(() => {
        const doc = containerRef?.current?.ownerDocument ?? rootRef.current?.ownerDocument ?? document;
        const onKeyDown = (event: globalThis.KeyboardEvent) => {
            if (event.key !== "Escape" || event.isComposing || event.defaultPrevented) return;
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("input,textarea,select,[contenteditable]:not([contenteditable='false'])")) return;
            if (!target?.closest("[data-canvas-command-layer]") && target?.closest("[role='dialog'],.ant-modal-wrap")) return;
            if (addVisible) {
                event.preventDefault();
                event.stopPropagation();
                closeAdd(true);
                return;
            }
            if (!rootVisible) return;
            event.preventDefault();
            event.stopPropagation();
            if (categoryOpen || frameColorOpen) {
                setCategoryOpen(false);
                setFrameColorOpen(false);
                requestAnimationFrame(() => rootRef.current && canvasMenuItems(rootRef.current)[0]?.focus({ preventScroll: true }));
            } else {
                onClose();
                containerRef?.current?.focus({ preventScroll: true });
            }
        };
        doc.addEventListener("keydown", onKeyDown, true);
        return () => doc.removeEventListener("keydown", onKeyDown, true);
    }, [addVisible, rootVisible, closeAdd, categoryOpen, frameColorOpen, containerRef, onClose]);

    const getViewport = useCallback(() => {
        return containerRef?.current ?? rootRef.current?.closest<HTMLDivElement>("[data-canvas-viewport]") ?? document.querySelector<HTMLDivElement>("[data-canvas-viewport]");
    }, [containerRef]);

    const projectWorldPoint = useCallback(() => {
        if (menu.type !== "canvas" || !menu.position) return { x: menu.x, y: menu.y };
        const container = getViewport();
        if (!container) return { x: menu.x, y: menu.y };
        const camera = readCanvasLiveCamera(container);
        return canvasOverlayPoint(menu.position.x, menu.position.y, container.getBoundingClientRect(), camera);
    }, [getViewport, menu]);

    const getRootPoint = useCallback(() => {
        if (menu.type === "canvas") return projectWorldPoint();
        return { x: menu.x, y: menu.y };
    }, [menu.type, projectWorldPoint]);

    const getAddPoint = useCallback(() => {
        if (worldAnchor) return projectWorldPoint();
        const root = document.querySelector<HTMLElement>(`[data-canvas-command-layer="${rootLayerId}"]`);
        if (!root) return { x: menu.x, y: menu.y };
        const addWidth = Math.min(360, Math.max(0, innerWidth - 16));
        const rect = root.getBoundingClientRect();
        const toRight = rect.right + 8 + addWidth <= innerWidth - 8;
        return { x: toRight ? rect.right + 8 : rect.left - addWidth - 8, y: rect.top };
    }, [menu.x, menu.y, projectWorldPoint, rootLayerId, worldAnchor]);

    const subscribeRootPosition = useCallback(
        (update: () => void) => {
            if (menu.type !== "canvas") return () => {};
            const container = getViewport();
            if (!container) return () => {};
            const stop = subscribeCanvasGraphicsViewportPreview(container, update);
            const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(update);
            observer?.observe(container);
            return () => {
                stop();
                observer?.disconnect();
            };
        },
        [getViewport, menu.type],
    );

    const subscribeAddPosition = useCallback(
        (update: () => void) => {
            if (worldAnchor) return subscribeRootPosition(update);
            const root = document.querySelector<HTMLElement>(`[data-canvas-command-layer="${rootLayerId}"]`);
            if (!root) return () => {};
            const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
            observer?.observe(root);
            // 父层跟随相机时只改屏幕位置，尺寸观察器不会收到通知。
            const position = typeof MutationObserver !== "undefined" ? new MutationObserver(update) : null;
            position?.observe(root, { attributes: true, attributeFilter: ["style"] });
            return () => {
                observer?.disconnect();
                position?.disconnect();
            };
        },
        [subscribeRootPosition, rootLayerId, worldAnchor],
    );

    const getRootAnchor = useCallback((): CanvasOverlayAnchor | null => {
        if (!rootRef.current) return null;
        const rect = rootRef.current.getBoundingClientRect();
        return { left: rect.left, top: rect.top, bottom: rect.bottom };
    }, []);

    const getAddAnchor = useCallback((): CanvasOverlayAnchor | null => {
        if (worldAnchor) {
            const point = projectWorldPoint();
            return { left: point.x, top: point.y, bottom: point.y };
        }
        const root = document.querySelector<HTMLElement>(`[data-canvas-command-layer="${rootLayerId}"]`);
        const rect = root?.getBoundingClientRect();
        return rect ? { left: rect.left + rect.width, top: rect.top, bottom: rect.bottom } : null;
    }, [projectWorldPoint, rootLayerId, worldAnchor]);

    const runAction = (action: () => void) => {
        action();
        onClose();
    };
    const nodeContent = typeof node?.metadata?.content === "string" ? node.metadata.content : "";
    const isImage = node?.type === CanvasNodeType.Image;
    const isText = node?.type === CanvasNodeType.Text;
    const isCharacterReference = Boolean(isText && node?.metadata?.workflowKind === "character" && node.metadata.characterAssetId);
    const isDrawing = node?.type === CanvasNodeType.Drawing;
    const isVideo = node?.type === CanvasNodeType.Video;
    const isMedia = isImage || isVideo;
    const isAudio = node?.type === CanvasNodeType.Audio;
    const isFrame = node?.type === CanvasNodeType.Frame;
    const isFolder = isCanvasFolderNode(node);
    const hasNodeContent = isText ? Boolean(nodeContent.trim()) : Boolean(nodeContent);
    const canSaveAsset = Boolean(node && !isCharacterReference && (isText ? hasNodeContent : hasNodeContent && (isImage || isVideo || isAudio)));
    const canOpenPreview = Boolean(isMedia && hasNodeContent);
    const canGenerateFromText = Boolean(isText && !isCharacterReference && hasNodeContent);
    const canCopyMediaUrl = Boolean(isMedia && hasNodeContent);
    const assetCategory = node ? canvasNodeAssetCategory(node) : "other";
    const hasMultiSelection = selectedCount >= 2;
    const versionCount = listMediaVersions(node).length;
    const versionCurrent = currentMediaVersion(node);
    const canOpenVersions = Boolean(onOpenVersions && hasMediaVersionHistory(node));
    const versionDetail = canOpenVersions ? (versionCurrent ? `当前 V${versionCurrent.number} · ${formatRelativeTime(versionCurrent.createdAt)}` : "当前内容未在历史中，可切回旧版本") : "重新生成或替换后保留旧版本";
    const versionMenuButton = onOpenVersions ? (
        <MenuButton icon={<History />} label="版本历史" badge={versionCount > 1 ? String(versionCount) : undefined} detail={versionDetail} disabled={!canOpenVersions} onClick={() => runAction(onOpenVersions)} />
    ) : null;
    const skippedDownloadCount = Math.max(0, selectedCount - downloadableSelectionCount);
    const downloadSelectionButton = hasMultiSelection ? (
        <MenuButton
            icon={<Download />}
            label={downloadableSelectionCount ? `下载 ${downloadableSelectionCount} 个资源` : "下载资源"}
            detail={!downloadableSelectionCount ? "选区内没有图片、视频或音频" : skippedDownloadCount ? `逐个下载，跳过 ${skippedDownloadCount} 个非媒体节点` : "逐个下载为独立文件"}
            disabled={!onDownloadSelection || !downloadableSelectionCount}
            onClick={() => onDownloadSelection && runAction(onDownloadSelection)}
        />
    ) : null;
    const contextSurface = {
        "--canvas-context-surface": theme.spatial.elevated,
        "--canvas-context-text": theme.node.text,
        "--canvas-context-hover-surface": theme.toolbar.itemHover,
        "--canvas-context-border": theme.toolbar.border,
        "--canvas-context-danger": theme.accent.danger,
    } as CSSProperties;

    const focusAddFirst = () => {
        requestAnimationFrame(() => {
            const menu = document.querySelector<HTMLElement>(`[data-canvas-command-layer="${addLayerId}"] [role="menu"]`);
            if (menu) {
                const items = canvasMenuItems(menu);
                (items.find((item) => item.hasAttribute("data-menu-primary")) ?? items[0] ?? menu).focus({ preventScroll: true });
            }
        });
    };
    const onRootKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "ArrowRight" && menu.type === "canvas" && event.target instanceof HTMLElement && event.target.closest("[data-add-node-trigger]")) {
            event.preventDefault();
            setPanel("add");
            focusAddFirst();
        }
    };
    const onAddKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (!worldAnchor && event.key === "ArrowLeft" && !(event.target instanceof Element && event.target.matches("input,textarea"))) {
            event.preventDefault();
            event.stopPropagation();
            closeAdd(true);
        }
    };
    const rootLabel = menu.type === "canvas" ? "画布操作" : menu.type === "node" ? (isFrame && frameColorOpen ? "设置背板颜色" : isMedia && categoryOpen ? "设置资产分类" : "节点操作") : "连接操作";

    return (
        <>
            {rootVisible ? (
                <CanvasFloatingLayer
                    kind="command"
                    contextual
                    layerId={rootLayerId}
                    width={CANVAS_MENU_WIDTH}
                    placement="pointer"
                    label={rootLabel}
                    getPoint={getRootPoint}
                    getAnchor={getRootAnchor}
                    subscribePosition={subscribeRootPosition}
                    vars={contextSurface}
                    autoFocus
                    initialFocus="first"
                    onKeyDown={onRootKeyDown}
                    onDismiss={() => {
                        if (categoryOpen || frameColorOpen) {
                            setCategoryOpen(false);
                            setFrameColorOpen(false);
                        } else onClose();
                    }}
                >
                    <SpotlightSurface ref={rootRef} spotlightColor={theme.toolbar.itemHover} className="canvas-context-spotlight" contentClassName="canvas-context-scroll thin-scrollbar">
                        {menu.type === "node" && isFrame && frameColorOpen ? (
                            <>
                                <MenuHeader title="设置背板颜色" description={node?.title} onBack={() => setFrameColorOpen(false)} />
                                <MenuSection label="颜色" />
                                <div className="grid grid-cols-4 gap-2 px-2 pb-2">
                                    {FRAME_COLOR_OPTIONS.map((option) => (
                                        <button
                                            key={option.value}
                                            type="button"
                                            role="menuitemradio"
                                            aria-checked={node?.metadata?.frame?.color === option.value}
                                            tabIndex={-1}
                                            className="grid size-8 place-items-center rounded-full border focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
                                            style={{ background: option.swatch, borderColor: theme.toolbar.border, color: "white", outlineColor: theme.frame.activeStroke }}
                                            aria-label={option.label}
                                            title={option.label}
                                            onClick={() => runAction(() => onSetFrameColor(option.value))}
                                        >
                                            {node?.metadata?.frame?.color === option.value ? <Check className="size-4" /> : null}
                                        </button>
                                    ))}
                                </div>
                                <MenuButton icon={<PanelTop />} label="恢复默认颜色" onClick={() => runAction(() => onSetFrameColor(undefined))} />
                            </>
                        ) : menu.type === "node" && isMedia && categoryOpen ? (
                            <>
                                <MenuHeader title="设置资产分类" description={node?.title || nodeTypeLabel(node)} onBack={() => setCategoryOpen(false)} />
                                <MenuSection label="项目用途" />
                                {assetCategoryOptions.map((option) => (
                                    <MenuButton
                                        key={option.value}
                                        icon={assetCategory === option.value ? <Check /> : <Tags />}
                                        label={option.label}
                                        active={assetCategory === option.value}
                                        onClick={() => runAction(() => onSetAssetCategory(option.value))}
                                    />
                                ))}
                            </>
                        ) : menu.type === "canvas" ? (
                            <>
                                {hasMultiSelection ? (
                                    <>
                                        <MenuButton icon={<LayoutTemplate className="size-4" />} label="自适应整理画布" detail="保持相对布局并加大边距" disabled={!onSpreadSelection} onClick={() => onSpreadSelection && runAction(onSpreadSelection)} />
                                        {downloadSelectionButton}
                                        <MenuDivider />
                                    </>
                                ) : null}
                                <MenuButton
                                    icon={<Plus className="size-4" />}
                                    label="添加节点"
                                    expanded={panel === "add"}
                                    addTrigger
                                    onClick={() => {
                                        if (panel === "add") {
                                            closeAdd(true);
                                        } else {
                                            setPanel("add");
                                        }
                                    }}
                                    onFocus={() => {
                                        if (panel === "add") focusAddFirst();
                                    }}
                                />
                                <MenuButton icon={<Upload className="size-4" />} label="上传到这里" onClick={() => runAction(onUpload)} />
                                {!isProjectLinked ? <MenuButton icon={<FolderOpen className="size-4" />} label="从素材库插入" onClick={() => runAction(onOpenAssets)} /> : null}
                                <MenuDivider />
                                <MenuButton icon={<Undo2 className="size-4" />} label="撤销" shortcut="⌘Z" disabled={!canUndo} onClick={() => runAction(onUndo)} />
                                <MenuButton icon={<Redo2 className="size-4" />} label="重做" shortcut="⇧⌘Z" disabled={!canRedo} onClick={() => runAction(onRedo)} />
                                <MenuButton icon={<Clipboard className="size-4" />} label="粘贴" shortcut="⌘V" disabled={!canPaste} onClick={() => runAction(onPaste)} />
                            </>
                        ) : menu.type === "node" && hasMultiSelection ? (
                            <>
                                <MenuHeader title={`已选 ${selectedCount} 个节点`} />
                                <MenuSection label="选区" />
                                <MenuButton icon={<LayoutTemplate />} label="自适应整理画布" detail="保持相对布局并加大边距" disabled={!onSpreadSelection} onClick={() => onSpreadSelection && runAction(onSpreadSelection)} />
                                <MenuDivider />
                                <MenuButton icon={<Copy />} label={`复制 ${selectedCount} 个节点`} shortcut="⌘C" disabled={!onCopySelection} onClick={() => onCopySelection && runAction(onCopySelection)} />
                                {downloadSelectionButton}
                                <MenuButton icon={<AtSign />} label="发送到 Agent" disabled={!onSendToAgent} onClick={() => onSendToAgent && runAction(onSendToAgent)} />
                                <MenuButton icon={<Trash2 />} label={`删除 ${selectedCount} 个节点`} danger disabled={!onDeleteSelection} onClick={() => onDeleteSelection && runAction(onDeleteSelection)} />
                            </>
                        ) : menu.type === "node" ? (
                            <>
                                {isCharacterReference ? (
                                    <>
                                        <MenuHeader title="角色卡" description={node?.metadata?.characterName || node?.title} />
                                        <MenuSection label="角色引用" />
                                        <MenuButton icon={<UserRound />} label="查看角色详情" onClick={() => runAction(onEditText)} />
                                        <MenuDivider />
                                        <MenuSection label="节点" />
                                        <MenuButton icon={<AtSign />} label="发送到 Agent" disabled={!onSendToAgent} onClick={() => onSendToAgent && runAction(onSendToAgent)} />
                                        <MenuButton icon={<Copy />} label="复制角色引用" shortcut="⌘C" onClick={() => runAction(onCopyNode)} />
                                        <MenuButton icon={<Layers3 />} label="创建引用副本" shortcut="⌘D" onClick={() => runAction(onDuplicate)} />
                                        <MenuButton icon={<Trash2 />} label="删除节点" danger onClick={() => runAction(onDelete)} />
                                    </>
                                ) : isMedia ? (
                                    <>
                                        <MenuHeader title={isImage ? "图片" : "视频"} description={node?.title || nodeTypeLabel(node)} />
                                        <MenuSection label="查看与归档" />
                                        <MenuButton icon={<Maximize2 />} label="进入全景预览" disabled={!canOpenPreview} onClick={() => runAction(onViewMedia)} />
                                        {onAdoptToDrama ? <MenuButton icon={<CircleCheckBig />} label="采用到短剧" detail={isImage ? "设为设定参考图" : "设为剧情段视频"} disabled={!hasNodeContent} onClick={() => runAction(onAdoptToDrama)} /> : null}
                                        {versionMenuButton}
                                        <MenuButton icon={<Tags />} label="设置资产分类" chevron onClick={() => setCategoryOpen(true)} />
                                        {isImage ? <MenuButton icon={<CloudUpload />} label="上传到方舟素材库" onClick={() => runAction(onUploadToArkPrivateAsset)} /> : null}
                                        <MenuDivider />
                                        <MenuSection label="节点" />
                                        <MenuButton icon={<AtSign />} label="发送到 Agent" disabled={!onSendToAgent} onClick={() => onSendToAgent && runAction(onSendToAgent)} />
                                        <MenuButton icon={<Copy />} label="复制节点" shortcut="⌘C" onClick={() => runAction(onCopyNode)} />
                                        {isImage ? <MenuButton icon={<Clipboard />} label="复制为图片" disabled={!hasNodeContent} onClick={() => runAction(onCopyContent)} /> : null}
                                        <MenuButton icon={<Link2 />} label={isImage ? "复制图片地址" : "复制视频地址"} disabled={!canCopyMediaUrl} onClick={() => runAction(onCopyMediaUrl)} />
                                        <MenuButton icon={<Copy />} label="创建生成副本" onClick={() => runAction(onCreateGenerationCopy)} />
                                        <MenuButton icon={<Layers3 />} label="创建参数变体" shortcut="⌘D" onClick={() => runAction(onDuplicate)} />
                                        <MenuButton icon={<Trash2 />} label="删除节点" danger onClick={() => runAction(onDelete)} />
                                    </>
                                ) : (
                                    <>
                                        <MenuHeader title={node?.title || nodeTypeLabel(node)} />
                                        <MenuSection label="节点操作" />
                                        {isFrame ? (
                                            <>
                                                <MenuButton
                                                    icon={isFolder ? <FolderOpen /> : <PanelTop />}
                                                    label={node?.metadata?.frame?.collapsed ? `展开${isFolder ? "文件夹" : "背板"}` : `折叠${isFolder ? "文件夹" : "背板"}`}
                                                    onClick={() => runAction(onToggleFrame)}
                                                />
                                                {!isFolder ? <MenuButton icon={<PanelTop />} label="设置背板颜色" chevron onClick={() => setFrameColorOpen(true)} /> : null}
                                            </>
                                        ) : (
                                            <MenuButton icon={<FolderPlus />} label="保存到我的素材" disabled={!canSaveAsset} onClick={() => runAction(onSaveAsset)} />
                                        )}
                                        {isText ? <MenuButton icon={<Maximize2 />} label="放大编辑" onClick={() => runAction(onEditText)} /> : null}
                                        {isDrawing ? <MenuButton icon={<Pencil />} label="打开绘图" onClick={() => runAction(onOpenDrawing)} /> : null}
                                        {isAudio ? versionMenuButton : null}
                                        {isText ? <MenuButton icon={<ImageIcon />} label="用文本生图" disabled={!canGenerateFromText} onClick={() => runAction(onGenerateImage)} /> : null}
                                        {onCreateDramaFromStoryboard ? <MenuButton icon={<Clapperboard />} label="交给短剧自动制作" detail="按分镜原样转录，生成参考图与视频" onClick={() => runAction(onCreateDramaFromStoryboard)} /> : null}
                                        <MenuDivider />
                                        <MenuSection label="副本与内容" />
                                        <MenuButton icon={<AtSign />} label="发送到 Agent" disabled={!onSendToAgent} onClick={() => onSendToAgent && runAction(onSendToAgent)} />
                                        <MenuButton icon={<Copy />} label={isFrame ? `复制${isFolder ? "文件夹" : "背板"}及内容` : "复制节点"} shortcut="⌘C" onClick={() => runAction(onCopyNode)} />
                                        {isText ? <MenuButton icon={<Clipboard />} label="复制文本" disabled={!hasNodeContent} onClick={() => runAction(onCopyContent)} /> : null}
                                        <MenuButton icon={<Copy />} label={isFrame ? `创建${isFolder ? "文件夹" : "背板"}副本` : "创建参数变体"} shortcut="⌘D" onClick={() => runAction(onDuplicate)} />
                                        <MenuButton icon={<Clipboard />} label="粘贴" shortcut="⌘V" disabled={!canPaste} onClick={() => runAction(onPaste)} />
                                        <MenuButton icon={<Trash2 />} label={isFrame ? `删除${isFolder ? "文件夹" : "背板"}` : "删除节点"} danger onClick={() => runAction(onDelete)} />
                                    </>
                                )}
                            </>
                        ) : (
                            <>
                                <MenuHeader title="连接" />
                                <MenuButton icon={<Trash2 className="size-4" />} label="删除连接" danger onClick={() => runAction(onDelete)} />
                            </>
                        )}
                    </SpotlightSurface>
                </CanvasFloatingLayer>
            ) : null}
            {addVisible ? (
                <CanvasFloatingLayer
                    kind="create"
                    contextual
                    layerId={addLayerId}
                    parentLayer={worldAnchor ? undefined : rootLayerId}
                    autoFlip={false}
                    width={360}
                    placement="pointer"
                    autoFocus
                    initialFocus={worldAnchor ? "first" : "active"}
                    label="添加节点"
                    getPoint={getAddPoint}
                    getAnchor={getAddAnchor}
                    subscribePosition={subscribeAddPosition}
                    vars={contextSurface}
                    onDismiss={() => closeAdd(false)}
                >
                    <AddNodeContextMenu
                        workspaceMode={workspaceMode}
                        isProjectLinked={isProjectLinked}
                        returnFocusTo={rootRef.current?.querySelector<HTMLElement>("[data-add-node-trigger]") ?? undefined}
                        worldAnchor={worldAnchor}
                        onKeyDown={onAddKeyDown}
                        onDismiss={() => closeAdd(true)}
                        onAddNode={(type) => runAction(() => onAddNode(type))}
                        onAddFolder={() => runAction(onAddFolder)}
                        onChooseStyle={() => runAction(onChooseStyle)}
                        onOpenPrevis={() => runAction(() => onOpenPrevis(menu.position))}
                        onUpload={() => runAction(onUpload)}
                        onOpenAssets={() => runAction(onOpenAssets)}
                        onOpenProjectCharacters={() => runAction(onOpenProjectCharacters)}
                        onOpenPoseLibrary={onOpenPoseLibrary ? () => runAction(onOpenPoseLibrary) : undefined}
                    />
                </CanvasFloatingLayer>
            ) : null}
        </>
    );
}

function AddNodeContextMenu({
    workspaceMode,
    isProjectLinked,
    returnFocusTo,
    worldAnchor,
    onKeyDown,
    onDismiss,
    onAddNode,
    onAddFolder,
    onChooseStyle,
    onOpenPrevis,
    onUpload,
    onOpenAssets,
    onOpenProjectCharacters,
    onOpenPoseLibrary,
}: {
    workspaceMode: CanvasWorkspaceMode;
    isProjectLinked: boolean;
    returnFocusTo?: HTMLElement;
    worldAnchor: boolean;
    onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => void;
    onDismiss: () => void;
    onAddNode: (type: CanvasNodeTypeId) => void;
    onAddFolder: () => void;
    onChooseStyle: () => void;
    onOpenPrevis: () => void;
    onUpload: () => void;
    onOpenAssets: () => void;
    onOpenProjectCharacters: () => void;
    onOpenPoseLibrary?: () => void;
}) {
    const installations = usePluginStore((state) => state.installations);
    const pluginStates = usePluginStore((state) => state.pluginStates);
    const createContext: AddNodeMenuContext = {
        workspaceMode,
        isProjectLinked,
        enabledPluginIds: new Set(installations.filter((item) => pluginStates[item.manifest.id]?.effectiveEnabled ?? item.enabled).map((item) => item.manifest.id)),
        handlers: {
            onAddText: () => onAddNode(CanvasNodeType.Text),
            onAddImage: () => onAddNode(CanvasNodeType.Image),
            onAddVideo: () => onAddNode(CanvasNodeType.Video),
            onAddAudio: () => onAddNode(CanvasNodeType.Audio),
            onAddScript: () => onAddNode(CanvasNodeType.Script),
            onAddFrame: () => onAddNode(CanvasNodeType.Frame),
            onAddFolder,
            onAddDrawing: () => onAddNode(CanvasNodeType.Drawing),
            onAddExtensionNode: onAddNode,
            onAddWorkflow: () => onAddNode(CanvasNodeType.Config),
            onChooseStyle,
            onOpenPrevis,
            onUpload,
            onOpenMyAssets: onOpenAssets,
            onOpenProjectCharacters,
            onOpenPoseLibrary,
        },
    };
    const commands: CanvasCreateCommand[] = resolveAddNodeMenuCommands(createContext).map((command) => ({
        id: command.id,
        label: command.label,
        icon: command.icon,
        badge: command.badge,
        section: command.section,
        onClick: () => command.run(createContext),
    }));
    return <CanvasCreateMenu commands={commands} returnFocusTo={returnFocusTo} initialFocus={worldAnchor ? "first" : "active"} onDismiss={onDismiss} onKeyDown={onKeyDown} />;
}

function MenuHeader({ title, description, onBack }: { title: string; description?: string; onBack?: () => void }) {
    return (
        <div className="canvas-command-menu__heading">
            {onBack ? (
                <button type="button" onClick={onBack} className="canvas-context-go-back" aria-label="返回媒体操作">
                    <ArrowLeft />
                </button>
            ) : null}
            <span className="canvas-command-menu__body">
                <span className="canvas-command-menu__label">{title}</span>
                {description && description !== title ? <span className="canvas-command-menu__detail">{description}</span> : null}
            </span>
        </div>
    );
}

const FRAME_COLOR_OPTIONS: Array<{ value: CanvasFrameColor; label: string; swatch: string }> = [
    { value: "blue", label: "蓝色", swatch: "#5b8def" },
    { value: "green", label: "绿色", swatch: "#56a978" },
    { value: "violet", label: "紫色", swatch: "#9b68d0" },
    { value: "amber", label: "琥珀色", swatch: "#d99a36" },
    { value: "rose", label: "玫瑰色", swatch: "#d96976" },
    { value: "teal", label: "青色", swatch: "#42a6a0" },
    { value: "slate", label: "灰色", swatch: "#7c8492" },
];

function MenuSection({ label }: { label: string }) {
    return (
        <div className="canvas-command-menu__heading canvas-context-section" role="presentation">
            {label}
        </div>
    );
}

function MenuButton({
    icon,
    label,
    detail,
    shortcut,
    badge,
    chevron = false,
    expanded,
    active = false,
    disabled = false,
    danger = false,
    addTrigger = false,
    onClick,
    onFocus,
}: {
    icon: ReactNode;
    label: string;
    detail?: string;
    shortcut?: string;
    badge?: string;
    chevron?: boolean;
    expanded?: boolean;
    active?: boolean;
    disabled?: boolean;
    danger?: boolean;
    addTrigger?: boolean;
    onClick?: () => void;
    onFocus?: () => void;
}) {
    return (
        <CanvasMenuItem
            icon={icon}
            label={label}
            detail={detail}
            shortcut={shortcut}
            badge={badge}
            chevron={chevron}
            expanded={expanded}
            checked={active || undefined}
            danger={danger}
            disabled={disabled}
            className={active ? "is-active" : undefined}
            addTrigger={addTrigger}
            onClick={onClick}
            onFocus={onFocus}
        />
    );
}

function MenuDivider() {
    return <CanvasMenuSeparator />;
}

function nodeTypeLabel(node?: CanvasNodeData | null) {
    if (!node) return "节点";
    if (node.type === CanvasNodeType.Image) return "图片节点";
    if (node.type === CanvasNodeType.Text) return "文本节点";
    if (node.type === CanvasNodeType.Script) return "分镜脚本节点";
    if (node.type === CanvasNodeType.Skill) return "技能节点";
    if (node.type === CanvasNodeType.Video) return "视频节点";
    if (node.type === CanvasNodeType.Audio) return "音频节点";
    if (node.type === CanvasNodeType.Drawing) return "绘图节点";
    if (node.type === CanvasNodeType.Frame) return isCanvasFolderNode(node) ? "文件夹" : "背板";
    return "生成配置节点";
}
