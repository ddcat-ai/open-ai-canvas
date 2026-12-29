// @ 引用候选菜单：分组列表或画廊网格、侧边大图预览、方向键导航与定位。

import { canvasResourceMentionToken, type CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { type MouseEvent, type PointerEvent, type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";
import { type AssetCategory } from "@/stores/use-asset-store";
import { ASSET_CATEGORY_LABELS } from "@/lib/asset-category";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { ChevronRight, FileText, Folder, Image as ImageIcon, Music2, Pencil, Search, Shapes, UserRound, Video, Workflow } from "lucide-react";
import { CanvasNodeType } from "@/types/canvas";
import { primeVideoPreviewFrame } from "./canvas-mention-chips";
import { pointForOffset } from "./canvas-mention-editable";
import { reportResourcePreviewFailure } from "./use-resolved-canvas-resource-references";
import { observeMovablePopupAnchor } from "@/lib/movable-popup-anchor";
import { moveMentionMenuIndex, type MentionMenuDirection } from "@/lib/canvas/canvas-mention-menu-navigation";
import { getResourceAccess, resolveResourceAccessURL } from "@/services/api/resources";

// 渐进式披露：初始只有窄列，悬停分类才展开二级浮层，悬停二级项才出大预览。
const NARROW_WIDTH = 248;
const SECONDARY_WIDTH = 260;
const PREVIEW_WIDTH = 264;
const FLYOUT_GAP = 6;
const WIDE_PREFERRED_WIDTH = 520;
const LIST_MAX_HEIGHT = 320;
const GALLERY_MAX_HEIGHT = 480;
// 光标下方剩余高度不足该值、且上方更宽裕时，菜单翻到光标上方。
const LIST_COMFORT_HEIGHT = 220;
const GALLERY_COMFORT_HEIGHT = 360;

export type MentionMenuKeyEvent = { key: string; shiftKey: boolean; altKey: boolean; ctrlKey: boolean; metaKey: boolean };

/** 编辑器先把按键交给菜单；返回 true 表示菜单已处理，调用方应阻止默认行为。 */
export type MentionMenuKeyboard = { handleKeyDown: (event: MentionMenuKeyEvent) => boolean };

type MentionMenuEntry = { type: "reference"; key: string; reference: CanvasResourceReference } | { type: "folder"; key: string; category: AssetCategory; label: string; count: number } | { type: "category"; key: string; panel: MentionPanel };

function referenceDisplayLabel(reference: CanvasResourceReference) {
    return reference.displayLabel || reference.title || reference.label;
}

function referenceEntry(reference: CanvasResourceReference): MentionMenuEntry {
    return { type: "reference", key: `reference:${reference.id}`, reference };
}

type MentionKindKey = "image" | "video" | "audio" | "text" | "skill" | "other";
type MentionPanel = { type: "kind"; kind: MentionKindKey } | { type: "assets" };

function mentionKindKey(reference: CanvasResourceReference): MentionKindKey {
    if (reference.kind === "character" || reference.kind === "tool") return "other";
    return reference.kind;
}

// 技能引用默认 active=true（已加入即生效），不能当已引用；只有提示词里真有技能令牌才算已参考。
function isReferenced(reference: CanvasResourceReference, promptValue: string) {
    if (reference.kind !== "skill") return reference.active;
    return Boolean(promptValue) && promptValue.includes(canvasResourceMentionToken(reference));
}

function panelKey(panel: MentionPanel) {
    return panel.type === "assets" ? "assets" : `kind:${panel.kind}`;
}

export function MentionMenu({
    anchor,
    connectedReferences,
    assetReferences,
    filteredReferences,
    promptValue = "",
    query,
    cursorOffset,
    preferredWidth,
    keyboardRef,
    onQueryChange,
    onClose,
    onSelect,
    labels,
}: {
    labels?: { connected?: string; search?: string };
    anchor: HTMLElement;
    connectedReferences: CanvasResourceReference[];
    assetReferences: CanvasResourceReference[];
    filteredReferences: CanvasResourceReference[];
    /** 当前提示词，用于判定技能是否真被引用（技能默认 active 不算）。 */
    promptValue?: string;
    query: string;
    cursorOffset: number;
    preferredWidth: number;
    keyboardRef?: { current: MentionMenuKeyboard | null };
    onQueryChange: (query: string) => void;
    onClose: () => void;
    onSelect: (reference: CanvasResourceReference) => void;
}) {
    const { t } = useTranslation();
    const menuRef = useRef<HTMLDivElement | null>(null);
    const scrollRef = useRef<HTMLDivElement | null>(null);
    const activeElementRef = useRef<HTMLButtonElement | null>(null);
    const selectedRef = useRef(false);
    const [panel, setPanel] = useState<MentionPanel | null>(null);
    const [zone, setZone] = useState<"primary" | "panel">("primary");
    const [active, setActive] = useState<{ key: string; source: "keyboard" | "pointer" } | null>(null);
    const closeTimerRef = useRef<number | undefined>(undefined);
    const [position, setPosition] = useState(() => mentionMenuPosition(anchor, cursorOffset, preferredWidth));

    useLayoutEffect(() => {
        let frame = 0;
        const updatePosition = () => {
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(() => setPosition(mentionMenuPosition(anchor, cursorOffset, preferredWidth)));
        };
        updatePosition();
        const observer = new ResizeObserver(updatePosition);
        observer.observe(anchor);
        const stopMovingAnchor = observeMovablePopupAnchor(anchor, updatePosition);
        window.addEventListener("resize", updatePosition);
        window.addEventListener("scroll", updatePosition, true);
        return () => {
            cancelAnimationFrame(frame);
            observer.disconnect();
            stopMovingAnchor();
            window.removeEventListener("resize", updatePosition);
            window.removeEventListener("scroll", updatePosition, true);
        };
    }, [anchor, cursorOffset, preferredWidth]);

    const searching = Boolean(query.trim());
    const connectedLabel = labels?.connected ?? t("canvasB.mention.canvasNodes");
    // 已参考：当前节点已经引用到的画布素材，置顶竖排。
    const referenced = connectedReferences.filter((item) => isReferenced(item, promptValue));
    const categories: { kind: MentionKindKey; label: string; icon: typeof ImageIcon; items: CanvasResourceReference[] }[] = [
        { kind: "image", label: t("canvasB.mention.kindImage"), icon: ImageIcon, items: connectedReferences.filter((item) => mentionKindKey(item) === "image") },
        { kind: "video", label: t("canvasB.mention.kindVideo"), icon: Video, items: connectedReferences.filter((item) => mentionKindKey(item) === "video") },
        { kind: "audio", label: t("canvasB.mention.kindAudio"), icon: Music2, items: connectedReferences.filter((item) => mentionKindKey(item) === "audio") },
        { kind: "text", label: t("canvasB.mention.kindText"), icon: FileText, items: connectedReferences.filter((item) => mentionKindKey(item) === "text") },
        { kind: "skill", label: t("canvasB.mention.kindSkill"), icon: Workflow, items: connectedReferences.filter((item) => mentionKindKey(item) === "skill") },
        { kind: "other", label: t("canvasB.mention.kindOther"), icon: Shapes, items: connectedReferences.filter((item) => mentionKindKey(item) === "other") },
    ];
    const itemsOfPanel = (target: MentionPanel) => (target.type === "assets" ? assetReferences : (categories.find((item) => item.kind === target.kind)?.items ?? []));
    const panelItems = panel && !searching ? itemsOfPanel(panel) : [];
    const entryOf =
        (zoneName: string) =>
        (reference: CanvasResourceReference): MentionMenuEntry => ({ type: "reference", key: `${zoneName}:${reference.id}`, reference });
    const categoryEntry = (target: MentionPanel): MentionMenuEntry => ({ type: "category", key: `nav:${panelKey(target)}`, panel: target });
    // 搜索跨区平铺，已参考排前，结果只在窄列内竖排。
    const searchEntries = [...filteredReferences].sort((a, b) => Number(isReferenced(b, promptValue)) - Number(isReferenced(a, promptValue))).map(entryOf("search"));
    const primaryEntries: MentionMenuEntry[] = [...referenced.map(entryOf("referenced")), ...categories.map((item) => categoryEntry({ type: "kind", kind: item.kind })), categoryEntry({ type: "assets" })];
    const panelEntries = panelItems.map(entryOf("panel"));
    const allEntries = searching ? searchEntries : [...primaryEntries, ...panelEntries];
    const activeEntry = active ? allEntries.find((entry) => entry.key === active.key) : undefined;
    const activeKey = activeEntry?.key ?? null;
    // 大预览跟二级项和已参考项走：悬停/键盘选中才出现；已参考的预览贴窄列右侧。
    const previewEntry = activeEntry?.key.startsWith("panel:") || activeEntry?.key.startsWith("referenced:") ? activeEntry : undefined;
    const previewBesidePrimary = Boolean(previewEntry?.key.startsWith("referenced:"));
    const isDisabled = (entry: MentionMenuEntry) => entry.type === "reference" && Boolean(entry.reference.generationState);
    // 右侧放不下二级+预览、左侧放得下时，浮层整体翻到左侧，避免预览出现时跳边。
    const flipFlyouts = position.left + position.width + FLYOUT_GAP + SECONDARY_WIDTH + FLYOUT_GAP + PREVIEW_WIDTH > position.boundaryRight - 8 && position.left - FLYOUT_GAP - SECONDARY_WIDTH - FLYOUT_GAP - PREVIEW_WIDTH >= position.boundaryLeft + 8;

    // 已参考与分类在同一滚动区：切换分类不回顶，只在搜索词变化时回顶；搜索时收起二级。
    useLayoutEffect(() => {
        if (scrollRef.current) scrollRef.current.scrollTop = 0;
        if (query.trim()) {
            setPanel(null);
            setZone("primary");
        }
    }, [query]);

    useLayoutEffect(() => () => window.clearTimeout(closeTimerRef.current), []);

    useLayoutEffect(() => {
        if (active?.source !== "keyboard") return;
        activeElementRef.current?.scrollIntoView({ block: "nearest", behavior: prefersReducedMotion() ? "auto" : "smooth" });
    }, [active]);

    useLayoutEffect(() => {
        const closeOnOutsidePointer = (event: globalThis.PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node) || menuRef.current?.contains(target) || anchor.contains(target)) return;
            onClose();
        };
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
    }, [anchor, onClose]);

    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => event.stopPropagation();
    const keepEditorFocus = (event: MouseEvent) => event.preventDefault();
    const selectReference = (reference: CanvasResourceReference) => {
        if (selectedRef.current || reference.generationState) return;
        selectedRef.current = true;
        onSelect(reference);
    };
    const openPanel = (target: MentionPanel) => {
        window.clearTimeout(closeTimerRef.current);
        if (!panel || panelKey(panel) !== panelKey(target)) setActive((prev) => (prev?.key.startsWith("panel:") ? null : prev));
        setPanel(target);
    };
    const scheduleClosePanel = () => {
        window.clearTimeout(closeTimerRef.current);
        closeTimerRef.current = window.setTimeout(() => {
            setPanel(null);
            setZone("primary");
            setActive(null);
        }, 160);
    };
    const enterPanel = (target: MentionPanel) => {
        openPanel(target);
        const first = itemsOfPanel(target)
            .map(entryOf("panel"))
            .find((entry) => !isDisabled(entry));
        setZone("panel");
        if (first) setActive({ key: first.key, source: "keyboard" });
    };
    const moveActive = (direction: "down" | "up") => {
        const list = searching ? searchEntries : zone === "panel" ? panelEntries : primaryEntries;
        if (!list.length) return;
        let index = activeKey ? list.findIndex((entry) => entry.key === activeKey) : -1;
        for (let step = 0; step < list.length; step += 1) {
            index = moveMentionMenuIndex([{ count: list.length, columns: 1 }], index, direction);
            if (index < 0 || !isDisabled(list[index])) break;
        }
        if (index < 0) return;
        const target = list[index];
        // 键盘聚焦分类即展开二级；回到已参考行则收起。
        if (target.type === "category") openPanel(target.panel);
        else if (target.key.startsWith("referenced:")) setPanel(null);
        setActive({ key: target.key, source: "keyboard" });
    };
    const handleKeyDown = (event: MentionMenuKeyEvent) => {
        const modified = event.shiftKey || event.altKey || event.ctrlKey || event.metaKey;
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            if (modified || !allEntries.length) return false;
            moveActive(event.key === "ArrowDown" ? "down" : "up");
            return true;
        }
        if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
            // 搜索时左右键留给输入框移光标；浏览时左右进出二级浮层。
            if (modified || searching) return false;
            if (event.key === "ArrowRight") {
                if (zone === "panel") return true;
                const target =
                    activeEntry?.type === "category" ? activeEntry.panel : (panel ?? (categories.find((item) => item.items.length) ? { type: "kind" as const, kind: categories.find((item) => item.items.length)!.kind } : { type: "assets" as const }));
                enterPanel(target);
                return true;
            }
            if (zone === "panel" && panel) {
                setZone("primary");
                setActive({ key: `nav:${panelKey(panel)}`, source: "keyboard" });
            } else if (panel) {
                setPanel(null);
            } else return false;
            return true;
        }
        if (event.key === "Enter" || (event.key === "Tab" && !event.shiftKey)) {
            const list = searching ? searchEntries : zone === "panel" ? panelEntries : primaryEntries;
            const target = activeEntry && list.some((entry) => entry.key === activeEntry.key) && !isDisabled(activeEntry) ? activeEntry : list.find((entry) => !isDisabled(entry));
            if (!target) return false;
            if (target.type === "category") {
                enterPanel(target.panel);
                return true;
            }
            if (target.type !== "reference") return false;
            selectReference(target.reference);
            return true;
        }
        if (event.key === "Escape") {
            onClose();
            return true;
        }
        return false;
    };

    useLayoutEffect(() => {
        if (!keyboardRef) return;
        const keyboard = { handleKeyDown };
        keyboardRef.current = keyboard;
        return () => {
            if (keyboardRef.current === keyboard) keyboardRef.current = null;
        };
    });

    const hoverEntry = (entry: MentionMenuEntry) => (event: PointerEvent<HTMLButtonElement>) => {
        if (event.pointerType === "touch" || (!event.movementX && !event.movementY)) return;
        window.clearTimeout(closeTimerRef.current);
        // 移到已参考行即离开分类，收起二级；二级行保持展开并出大预览。
        if (entry.key.startsWith("referenced:")) {
            setPanel(null);
            setZone("primary");
        }
        if (entry.key !== activeKey) setActive({ key: entry.key, source: "pointer" });
    };
    const renderRow = (entry: MentionMenuEntry) =>
        entry.type === "reference" ? (
            <MentionReferenceRow
                key={entry.key}
                reference={entry.reference}
                referenced={isReferenced(entry.reference, promptValue)}
                active={entry.key === activeKey}
                activeRef={activeElementRef}
                onPointerMove={hoverEntry(entry)}
                onSelect={selectReference}
            />
        ) : null;

    const renderNavItem = (target: MentionPanel, label: string, count: number, Icon: typeof ImageIcon, className = "") => {
        const key = `nav:${panelKey(target)}`;
        const selected = panel !== null && panelKey(panel) === panelKey(target);
        return (
            <button
                key={key}
                ref={key === activeKey ? activeElementRef : null}
                type="button"
                className={`canvas-resource-mention-nav-item ${className} ${selected || key === activeKey ? "is-active" : ""}`}
                onMouseDown={keepEditorFocus}
                onPointerEnter={() => {
                    setZone("primary");
                    setActive((prev) => (prev?.key.startsWith("referenced:") ? null : prev));
                    openPanel(target);
                }}
                onFocus={() => openPanel(target)}
                onClick={() => openPanel(target)}
            >
                <Icon aria-hidden />
                <span>{label}</span>
                <small>{count}</small>
                <ChevronRight aria-hidden />
            </button>
        );
    };

    return createPortal(
        <div
            ref={menuRef}
            data-canvas-resource-mention-menu="true"
            className={`canvas-resource-mention-menu pointer-events-auto fixed z-[var(--z-tooltip)] ${flipFlyouts ? "is-flipped" : ""}`}
            data-placement={position.showAbove ? "top" : "bottom"}
            style={{ left: position.left, top: position.top, width: position.width, height: position.maxHeight, maxHeight: position.maxHeight, transform: position.showAbove ? "translateY(-100%)" : undefined }}
            onPointerDown={stopCanvasInteraction}
            onMouseDown={stopCanvasInteraction}
            onClick={(event) => event.stopPropagation()}
            onPointerEnter={() => window.clearTimeout(closeTimerRef.current)}
            onPointerLeave={scheduleClosePanel}
        >
            {/* 左窄列：搜索固定顶部，已参考与分类共用一个滚动区，高度固定。 */}
            <div className="canvas-resource-mention-primary">
                <div
                    className="canvas-resource-mention-search"
                    onPointerEnter={() => {
                        setPanel(null);
                        setActive((prev) => (prev?.key.startsWith("referenced:") ? null : prev));
                    }}
                >
                    <Search aria-hidden />
                    <input
                        value={query}
                        placeholder={labels?.search ?? t("canvasB.mention.searchPlaceholder")}
                        aria-label={t("canvasB.mention.searchLabel")}
                        onChange={(event) => onQueryChange(event.target.value)}
                        onPointerDown={(event) => event.stopPropagation()}
                        onKeyDown={(event) => {
                            if (event.nativeEvent.isComposing) return;
                            if (!handleKeyDown(event)) return;
                            event.preventDefault();
                            event.stopPropagation();
                            if (event.key === "Escape") anchor.focus();
                        }}
                    />
                </div>
                <div ref={scrollRef} className="canvas-resource-mention-main-scroll thin-scrollbar">
                    {searching ? (
                        <div className="canvas-resource-mention-panel-list">{searchEntries.length ? searchEntries.map(renderRow) : <div className="canvas-resource-mention-empty">{t("canvasB.mention.noMatches")}</div>}</div>
                    ) : (
                        <>
                            {referenced.length ? (
                                <section className="canvas-resource-mention-referenced">
                                    <h4>
                                        <span>{t("canvasB.mention.referenced")}</span>
                                        <small>{referenced.length}</small>
                                    </h4>
                                    <div className="canvas-resource-mention-referenced-list">{referenced.map(entryOf("referenced")).map(renderRow)}</div>
                                </section>
                            ) : null}
                            <nav className="canvas-resource-mention-nav">
                                <div className="canvas-resource-mention-nav-heading">{connectedLabel}</div>
                                {categories.map((category) => renderNavItem({ type: "kind", kind: category.kind }, category.label, category.items.length, category.icon))}
                                {renderNavItem({ type: "assets" }, t("canvasB.mention.assetLibrary"), assetReferences.length, Folder, "is-assets")}
                            </nav>
                        </>
                    )}
                </div>
            </div>
            {/* 二级独立浮层贴窄列右侧（空间不足翻左）：竖排一行一个，极小缩略图懒加载，自身滚动。 */}
            {panel && !searching ? (
                <div className="canvas-resource-mention-flyout is-secondary">
                    <div className="canvas-resource-mention-flyout-panel canvas-resource-mention-panel-list thin-scrollbar">
                        {panelEntries.length ? panelEntries.map(renderRow) : <div className="canvas-resource-mention-empty">{t("canvasB.mention.noMatches")}</div>}
                    </div>
                </div>
            ) : null}
            {/* 大预览浮层：二级项贴二级右侧，已参考项贴窄列右侧。 */}
            {previewEntry ? (
                <div className={`canvas-resource-mention-flyout is-preview ${previewBesidePrimary ? "is-beside-primary" : ""}`}>
                    <div className="canvas-resource-mention-flyout-panel">
                        <MentionMenuDetail entry={previewEntry} connectedLabel={connectedLabel} keyHint={t("canvasB.mention.keyHint")} />
                    </div>
                </div>
            ) : null}
        </div>,
        anchor.closest(".ant-modal") || document.body,
    );
}

type MentionEntryProps = {
    active: boolean;
    activeRef: RefObject<HTMLButtonElement | null>;
    onPointerMove: (event: PointerEvent<HTMLButtonElement>) => void;
};

function selectOnPress(reference: CanvasResourceReference, onSelect: (reference: CanvasResourceReference) => void) {
    // 按下即选中并阻止默认行为，焦点留在编辑器里，插入后光标位置不丢。
    return (event: PointerEvent | MouseEvent) => {
        event.preventDefault();
        event.stopPropagation();
        onSelect(reference);
    };
}

function MentionReferenceRow({ reference, referenced, active, activeRef, onPointerMove, onSelect }: MentionEntryProps & { reference: CanvasResourceReference; referenced: boolean; onSelect: (reference: CanvasResourceReference) => void }) {
    const { t } = useTranslation();
    const select = selectOnPress(reference, onSelect);
    return (
        <button
            ref={active ? activeRef : null}
            type="button"
            className={`canvas-resource-mention-item is-tiny ${reference.kind === "skill" ? "is-skill" : ""} ${active ? "is-active" : ""} ${reference.generationState ? "is-disabled" : ""}`}
            data-asset-kind={reference.assetKind}
            aria-selected={active}
            onPointerDown={select}
            onClick={select}
            onPointerMove={onPointerMove}
        >
            <ReferencePreview reference={reference} />
            <span className="canvas-resource-mention-copy">
                <span className="canvas-resource-mention-title-row">
                    <strong title={reference.title}>{referenceDisplayLabel(reference)}</strong>
                    {reference.assetKindLabel ? (
                        <span className="canvas-resource-mention-kind" data-asset-kind={reference.assetKind}>
                            {reference.assetKindLabel}
                        </span>
                    ) : null}
                    {reference.kind === "skill" ? <em>{t("canvasB.mention.skill")}</em> : null}
                    {referenced ? <em>{t("canvasB.mention.referencedBadge")}</em> : null}
                    {reference.generationState ? <em>{t(reference.generationState === "generating" ? "canvasB.mention.generating" : "canvasB.mention.ungenerated")}</em> : null}
                </span>
                {reference.kind === "skill" ? (
                    <span className="canvas-resource-mention-meta">
                        <span>{reference.skill?.description || reference.text || t("canvasB.mention.workflowSkill")}</span>
                        <small>
                            {reference.skill?.version ? `v${reference.skill.version}` : ""}
                            {reference.skill?.fileCount ? t("canvasB.mention.fileCount", { count: reference.skill.fileCount }) : ""}
                        </small>
                    </span>
                ) : reference.text && reference.text !== reference.title ? (
                    <span className="canvas-resource-mention-meta">
                        <span>{reference.text}</span>
                    </span>
                ) : null}
            </span>
        </button>
    );
}

/** 画廊右侧：放大显示当前高亮的候选；没有高亮时提示怎么选。 */
function MentionMenuDetail({ entry, connectedLabel, keyHint }: { entry?: MentionMenuEntry; connectedLabel: string; keyHint: string }) {
    const { t } = useTranslation();
    return (
        <aside className="canvas-resource-mention-detail">
            {entry?.type === "reference" ? (
                <MentionReferenceDetail key={entry.key} reference={entry.reference} connectedLabel={connectedLabel} />
            ) : entry?.type === "folder" ? (
                <>
                    <div className="canvas-resource-mention-detail-media">
                        <Folder aria-hidden />
                    </div>
                    <div className="canvas-resource-mention-detail-caption">
                        <strong>{entry.label}</strong>
                        <small>{t("canvasB.mention.folderCount", { count: entry.count })}</small>
                    </div>
                </>
            ) : (
                <>
                    <div className="canvas-resource-mention-detail-media">
                        <ImageIcon aria-hidden />
                    </div>
                    <div className="canvas-resource-mention-detail-caption">
                        <span>{t("canvasB.mention.previewHint")}</span>
                    </div>
                </>
            )}
            <small className="canvas-resource-mention-detail-keys">{keyHint}</small>
        </aside>
    );
}

function MentionReferenceDetail({ reference, connectedLabel }: { reference: CanvasResourceReference; connectedLabel: string }) {
    const { t } = useTranslation();
    const [failedUrl, setFailedUrl] = useState("");
    const imageUrl = reference.kind === "skill" || reference.kind === "text" ? "" : reference.previewUrl || "";
    // 视频大预览静音自动播放：只解析当前高亮这一条的可播放地址，不预加载其他视频。
    const isVideo = reference.kind === "video" && !prefersReducedMotion();
    const [videoUrl, setVideoUrl] = useState("");
    const videoRef = useRef<HTMLVideoElement>(null);
    useEffect(() => {
        if (!isVideo) return;
        let cancelled = false;
        const storageKey = reference.storageKey || "";
        if (storageKey.startsWith("resource:")) {
            void getResourceAccess(storageKey, "display", "playback")
                .then((access) => {
                    if (!cancelled) setVideoUrl(resolveResourceAccessURL(access.url));
                })
                .catch(() => {
                    if (!cancelled && reference.mediaUrl) setVideoUrl(reference.mediaUrl);
                });
        } else if (reference.mediaUrl) {
            setVideoUrl(reference.mediaUrl);
        }
        return () => {
            cancelled = true;
            const video = videoRef.current;
            if (video) {
                video.pause();
                video.removeAttribute("src");
                video.load();
            }
        };
    }, [isVideo, reference.mediaUrl, reference.storageKey]);
    const Icon = referenceFallbackIcon(reference);
    const displayName = referenceDisplayLabel(reference);
    const source = reference.assetId ? `${t("canvasB.mention.assetLibrary")} · ${ASSET_CATEGORY_LABELS[reference.category || "other"]}` : reference.kind === "skill" ? t("canvasB.mention.skillLibrary") : connectedLabel;
    const description =
        reference.kind === "skill"
            ? reference.skill?.description || reference.text || t("canvasB.mention.workflowSkill")
            : reference.title && reference.title !== displayName
              ? reference.title
              : reference.label && reference.label !== displayName
                ? reference.label
                : "";
    return (
        <>
            {reference.kind === "text" && reference.text ? (
                <div className="canvas-resource-mention-detail-media is-text">
                    <p>{reference.text}</p>
                </div>
            ) : (
                <div className="canvas-resource-mention-detail-media">
                    {videoUrl ? (
                        <video ref={videoRef} src={videoUrl} poster={imageUrl && failedUrl !== imageUrl ? imageUrl : undefined} autoPlay muted loop playsInline preload="auto" />
                    ) : imageUrl && failedUrl !== imageUrl ? (
                        <img
                            src={imageUrl}
                            alt=""
                            draggable={false}
                            decoding="async"
                            onError={() => {
                                setFailedUrl(imageUrl);
                                reportResourcePreviewFailure(imageUrl);
                            }}
                        />
                    ) : (
                        <Icon aria-hidden />
                    )}
                </div>
            )}
            <div className="canvas-resource-mention-detail-caption">
                <strong>{displayName}</strong>
                {description ? <span>{description}</span> : null}
                <small>
                    {source}
                    {reference.skill?.version ? ` · v${reference.skill.version}` : ""}
                    {reference.skill?.fileCount ? t("canvasB.mention.fileCount", { count: reference.skill.fileCount }) : ""}
                </small>
            </div>
        </>
    );
}

function referenceFallbackIcon(reference: CanvasResourceReference) {
    if (reference.kind === "skill") return Workflow;
    if (reference.sourceType === CanvasNodeType.Drawing) return Pencil;
    if (reference.kind === "character") return UserRound;
    if (reference.kind === "audio") return Music2;
    if (reference.kind === "video") return Video;
    if (reference.kind === "image") return ImageIcon;
    return FileText;
}

export function ReferencePreview({ reference }: { reference: CanvasResourceReference }) {
    if (reference.kind === "image" && reference.previewUrl) return <img src={reference.previewUrl} alt="" className="canvas-resource-mention-preview is-image" loading="lazy" decoding="async" />;
    if (reference.kind === "video" && reference.previewUrl) return <img src={reference.previewUrl} alt="" className="canvas-resource-mention-preview is-video" loading="lazy" decoding="async" />;
    if (reference.kind === "video" && reference.mediaUrl) {
        return <video src={reference.mediaUrl} aria-hidden="true" muted playsInline preload="metadata" className="canvas-resource-mention-preview is-video" onLoadedMetadata={(event) => primeVideoPreviewFrame(event.currentTarget)} />;
    }
    if (reference.kind === "character" && reference.previewUrl) return <img src={reference.previewUrl} alt="" className="canvas-resource-mention-preview is-character" loading="lazy" decoding="async" />;
    if (reference.kind === "skill") {
        return (
            <span className="canvas-resource-mention-preview is-skill">
                <Workflow aria-hidden />
            </span>
        );
    }
    const Icon = referenceFallbackIcon(reference);
    return (
        <span className="canvas-resource-mention-preview is-fallback">
            <Icon aria-hidden />
        </span>
    );
}

function prefersReducedMotion() {
    return typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export type MentionAnchorRect = Pick<DOMRect, "left" | "right" | "top" | "bottom" | "width" | "height">;

export function mentionMenuPosition(anchor: HTMLElement, cursorOffset: number, preferredWidth: number) {
    const caret = mentionCaretRect(anchor, cursorOffset);
    const boundary = anchor.closest(".ant-modal-container")?.getBoundingClientRect() || { left: 0, top: 0, right: window.innerWidth, bottom: window.innerHeight };
    const inset = 8;
    const gap = 8;
    const availableWidth = Math.max(0, boundary.right - boundary.left - inset * 2);
    // 初始只占窄列宽度；调用方给的宽菜单只决定固定高度档位，二级与预览走浮层不占位。
    const width = Math.min(preferredWidth, NARROW_WIDTH, availableWidth);
    const wide = preferredWidth >= WIDE_PREFERRED_WIDTH;
    const left = clamp(caret.left, boundary.left + inset, boundary.right - width - inset);
    const spaceAbove = Math.max(0, caret.top - boundary.top - gap - inset);
    const spaceBelow = Math.max(0, boundary.bottom - caret.bottom - gap - inset);
    const showAbove = spaceBelow < (wide ? GALLERY_COMFORT_HEIGHT : LIST_COMFORT_HEIGHT) && spaceAbove > spaceBelow;
    const maxHeight = Math.min(wide ? GALLERY_MAX_HEIGHT : LIST_MAX_HEIGHT, showAbove ? spaceAbove : spaceBelow);
    const top = showAbove ? caret.top - gap : caret.bottom + gap;
    return { left, top, width, maxHeight, showAbove, boundaryLeft: boundary.left, boundaryRight: boundary.right };
}

export function mentionCaretRect(anchor: HTMLElement, cursorOffset: number): MentionAnchorRect {
    if (anchor instanceof HTMLTextAreaElement) return textareaCaretRect(anchor, cursorOffset);
    const point = pointForOffset(anchor, cursorOffset);
    const range = document.createRange();
    range.setStart(point.node, point.offset);
    range.collapse(true);
    const rangeRect = range.getClientRects()[0] || range.getBoundingClientRect();
    if (rangeRect && (rangeRect.height || rangeRect.width)) return rangeRect;
    return fallbackCaretRect(anchor);
}

export function textareaCaretRect(textarea: HTMLTextAreaElement, cursorOffset: number): MentionAnchorRect {
    const rect = textarea.getBoundingClientRect();
    const computed = window.getComputedStyle(textarea);
    const mirror = document.createElement("div");
    const marker = document.createElement("span");
    const copiedProperties = [
        "boxSizing",
        "borderTopWidth",
        "borderRightWidth",
        "borderBottomWidth",
        "borderLeftWidth",
        "paddingTop",
        "paddingRight",
        "paddingBottom",
        "paddingLeft",
        "fontFamily",
        "fontSize",
        "fontStyle",
        "fontVariant",
        "fontWeight",
        "fontStretch",
        "lineHeight",
        "letterSpacing",
        "textAlign",
        "textIndent",
        "textTransform",
        "wordSpacing",
        "tabSize",
        "wordBreak",
        "overflowWrap",
    ] as const;
    copiedProperties.forEach((property) => {
        mirror.style[property] = computed[property];
    });
    Object.assign(mirror.style, {
        position: "fixed",
        left: `${rect.left}px`,
        top: `${rect.top}px`,
        width: `${rect.width}px`,
        height: "auto",
        minHeight: "0",
        maxHeight: "none",
        overflow: "hidden",
        visibility: "hidden",
        pointerEvents: "none",
        whiteSpace: "pre-wrap",
        zIndex: "-1",
    });
    mirror.append(document.createTextNode(textarea.value.slice(0, Math.max(0, cursorOffset))));
    marker.textContent = "\u200b";
    mirror.append(marker);
    document.body.append(mirror);
    const markerRect = marker.getBoundingClientRect();
    mirror.remove();

    const lineHeight = Number.parseFloat(computed.lineHeight) || Number.parseFloat(computed.fontSize) * 1.4 || 20;
    const top = clamp(markerRect.top - textarea.scrollTop, rect.top, rect.bottom - lineHeight);
    const left = clamp(markerRect.left - textarea.scrollLeft, rect.left, rect.right);
    return { left, right: left, top, bottom: top + lineHeight, width: 0, height: lineHeight };
}

export function fallbackCaretRect(anchor: HTMLElement): MentionAnchorRect {
    const rect = anchor.getBoundingClientRect();
    const computed = window.getComputedStyle(anchor);
    const lineHeight = Number.parseFloat(computed.lineHeight) || Number.parseFloat(computed.fontSize) * 1.4 || 20;
    const left = rect.left + Number.parseFloat(computed.paddingLeft || "0");
    const top = rect.top + Number.parseFloat(computed.paddingTop || "0");
    return { left, right: left, top, bottom: top + lineHeight, width: 0, height: lineHeight };
}

export function clamp(value: number, min: number, max: number) {
    if (max < min) return min;
    return Math.min(Math.max(value, min), max);
}
