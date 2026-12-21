import { type CSSProperties, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArrowLeftRight, Check, ChevronDown, Image as ImageIcon } from "lucide-react";
import { observeMovablePopupAnchor } from "@/lib/movable-popup-anchor";

import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import type { CanvasNodeMetadata } from "@/types/canvas";
import { useTranslation } from "react-i18next";

type VideoFrameOption = {
    nodeId: string;
    label: string;
    title: string;
    previewUrl?: string;
};

type CompactMenuItem = {
    value: string;
    label: string;
    previewUrl?: string;
};

type CanvasVideoPromptToolsProps = {
    metadata?: CanvasNodeMetadata;
    frameOptions: VideoFrameOption[];
    singleFrame?: boolean;
    onMetadataChange: (patch: Partial<CanvasNodeMetadata>) => void;
    referenceMode?: "frames" | "all";
    referenceSummary?: { imageCount: number; videoCount: number; audioCount: number };
    disabled?: boolean;
};

const EMPTY_FRAME_VALUE = "__none__";
const MENU_GAP = 6;
const MENU_MARGIN = 8;
const MENU_ITEM_HEIGHT = 28;
const CONTROL_TEXT_STYLE: CSSProperties = { fontFamily: "inherit", fontSize: 11, fontWeight: 400, letterSpacing: 0, lineHeight: 1 };

export function CanvasVideoPromptTools({ metadata, frameOptions, onMetadataChange, referenceMode = "frames", referenceSummary, singleFrame, disabled }: CanvasVideoPromptToolsProps) {
    const { t } = useTranslation();
    const theme = canvasThemes[useActiveTheme()];
    const startFrame = metadata?.videoStartFrameNodeId || EMPTY_FRAME_VALUE;
    const endFrame = metadata?.videoEndFrameNodeId || EMPTY_FRAME_VALUE;

    const setFrame = (key: "videoStartFrameNodeId" | "videoEndFrameNodeId", value: string) => {
        const next = value === EMPTY_FRAME_VALUE ? undefined : value;
        onMetadataChange(key === "videoStartFrameNodeId" ? { videoStartFrameNodeId: next } : { videoEndFrameNodeId: next });
    };

    if (referenceMode === "all") {
        const summary = referenceSummary
            ? [
                  referenceSummary.imageCount ? t("canvasC.videoPromptTools.imageCount", { count: referenceSummary.imageCount }) : "",
                  referenceSummary.videoCount ? t("canvasC.videoPromptTools.videoCount", { count: referenceSummary.videoCount }) : "",
                  referenceSummary.audioCount ? t("canvasC.videoPromptTools.audioCount", { count: referenceSummary.audioCount }) : "",
              ]
                  .filter(Boolean)
                  .join(" · ")
            : "";
        return (
            <div
                className="flex min-h-8 min-w-0 items-center gap-2 rounded-md px-2 py-2"
                data-canvas-no-zoom
                style={{ background: theme.toolbar.itemHover, color: theme.node.text }}
                title={t("canvasC.videoPromptTools.workflowReferenceHint")}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                <ImageIcon className="size-3.5 shrink-0 opacity-80" />
                <span className="shrink-0 text-[var(--fs-tiny)] font-medium">{t("canvasC.videoPromptTools.workflowReference")}</span>
                <span className="min-w-0 truncate text-[var(--fs-micro)] opacity-65">{summary || t("canvasC.videoPromptTools.noMedia")}</span>
            </div>
        );
    }

    if (!frameOptions.length) return null;

    return (
        <div className="canvas-video-frame-pair" data-canvas-no-zoom onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
            <FrameMenu
                label={t("canvasC.videoPromptTools.startFrame")}
                value={startFrame}
                options={frameOptions.filter((item) => item.nodeId !== endFrame)}
                theme={theme}
                disabled={disabled}
                onChange={(value) => setFrame("videoStartFrameNodeId", value)}
            />
            {!singleFrame && (
                <button
                    type="button"
                    className="canvas-video-frame-swap"
                    title={t("canvasC.videoPromptTools.swap")}
                    aria-label={t("canvasC.videoPromptTools.swap")}
                    disabled={disabled || !frameOptions.some((item) => item.nodeId === startFrame) || !frameOptions.some((item) => item.nodeId === endFrame)}
                    onClick={() => onMetadataChange({ videoStartFrameNodeId: endFrame, videoEndFrameNodeId: startFrame })}
                >
                    <ArrowLeftRight aria-hidden />
                </button>
            )}
            {(!singleFrame || endFrame !== EMPTY_FRAME_VALUE) && (
                <FrameMenu
                    label={t("canvasC.videoPromptTools.endFrame")}
                    value={endFrame}
                    options={singleFrame ? [] : frameOptions.filter((item) => item.nodeId !== startFrame)}
                    theme={theme}
                    disabled={disabled}
                    onChange={(value) => setFrame("videoEndFrameNodeId", value)}
                />
            )}
        </div>
    );
}

function FrameMenu({ label, value, options, theme, onChange, disabled }: { label: string; value: string; options: VideoFrameOption[]; theme: CanvasTheme; onChange: (value: string) => void; disabled?: boolean }) {
    const { t } = useTranslation();
    const selected = options.find((item) => item.nodeId === value);
    const items = [{ value: EMPTY_FRAME_VALUE, label: t("canvasC.videoPromptTools.none") }, ...options.map((option) => ({ value: option.nodeId, label: `${option.label} · ${option.title}`, previewUrl: option.previewUrl }))];
    return (
        <CompactMenuButton
            theme={theme}
            title={label}
            label={selected?.label || t("canvasC.videoPromptTools.none")}
            icon={selected?.previewUrl ? <img src={selected.previewUrl} alt="" className="size-6 shrink-0 rounded object-cover" /> : <ImageIcon className="size-5 shrink-0 opacity-60" />}
            disabled={disabled}
            value={value}
            previewUrl={selected?.previewUrl}
            items={items}
            menuWidth={220}
            maxMenuHeight={208}
            onSelect={onChange}
        />
    );
}

function CompactMenuButton({
    theme,
    title,
    label,
    icon,
    value,
    previewUrl,
    items,
    menuWidth,
    maxMenuHeight,
    onSelect,
    disabled,
}: {
    theme: CanvasTheme;
    title: string;
    label: string;
    icon: ReactNode;
    value?: string;
    previewUrl?: string;
    items: CompactMenuItem[];
    menuWidth: number;
    maxMenuHeight: number;
    onSelect: (value: string) => void;
    disabled?: boolean;
}) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [hoverPreview, setHoverPreview] = useState(false);
    const [itemPreview, setItemPreview] = useState<{ url: string; label: string; left: number; top: number } | null>(null);
    const [position, setPosition] = useState<{ left: number; top: number; width: number; maxHeight: number } | null>(null);

    const updatePosition = () => {
        const rect = triggerRef.current?.getBoundingClientRect();
        if (!rect) return;
        const menuHeight = Math.min(maxMenuHeight, items.length * MENU_ITEM_HEIGHT + 8);
        const effectiveMenuWidth = Math.max(menuWidth, Math.round(rect.width));
        const openAbove = rect.bottom + MENU_GAP + menuHeight > window.innerHeight && rect.top > menuHeight + MENU_GAP;
        const maxLeft = Math.max(MENU_MARGIN, window.innerWidth - effectiveMenuWidth - MENU_MARGIN);
        const maxTop = Math.max(MENU_MARGIN, window.innerHeight - menuHeight - MENU_MARGIN);
        const left = Math.min(Math.max(MENU_MARGIN, rect.left), maxLeft);
        const top = openAbove ? Math.max(MENU_MARGIN, rect.top - menuHeight - MENU_GAP) : Math.min(Math.max(MENU_MARGIN, rect.bottom + MENU_GAP), maxTop);
        setPosition({ left, top, maxHeight: menuHeight, width: effectiveMenuWidth });
    };

    useLayoutEffect(() => {
        if (open) updatePosition();
    }, [open, items.length, maxMenuHeight, menuWidth]);

    useEffect(() => {
        if (!open) return;
        const close = (event: PointerEvent) => {
            const target = event.target instanceof Node ? event.target : null;
            if (target && (triggerRef.current?.contains(target) || menuRef.current?.contains(target))) return;
            setOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape") setOpen(false);
        };
        const reposition = () => updatePosition();
        const stopMovingAnchor = triggerRef.current ? observeMovablePopupAnchor(triggerRef.current, reposition) : undefined;
        document.addEventListener("pointerdown", close, true);
        document.addEventListener("keydown", closeOnEscape, true);
        window.addEventListener("resize", reposition);
        window.addEventListener("scroll", reposition, true);
        return () => {
            stopMovingAnchor?.();
            document.removeEventListener("pointerdown", close, true);
            document.removeEventListener("keydown", closeOnEscape, true);
            window.removeEventListener("resize", reposition);
            window.removeEventListener("scroll", reposition, true);
        };
    }, [open, items.length, maxMenuHeight, menuWidth]);

    const buttonStyle: CSSProperties = { ...CONTROL_TEXT_STYLE, color: theme.node.text };
    const menuStyle: CSSProperties | undefined = position
        ? {
              left: position.left,
              top: position.top,
              width: position.width,
              maxHeight: position.maxHeight,
              background: theme.toolbar.panel,
              borderColor: theme.toolbar.border,
              color: theme.node.text,
              boxShadow: "0 10px 26px rgba(15,23,42,.14)",
          }
        : undefined;
    const listStyle: CSSProperties | undefined = position ? { maxHeight: Math.max(0, position.maxHeight - 8) } : undefined;

    const menu =
        open && position && typeof document !== "undefined"
            ? createPortal(
                  <div
                      ref={menuRef}
                      data-canvas-no-zoom
                      className="fixed z-[var(--z-dialog-menu)] overflow-hidden rounded-[var(--r-lg)] border p-1 backdrop-blur-xl"
                      style={menuStyle}
                      onMouseDown={(event) => event.stopPropagation()}
                      onPointerDown={(event) => event.stopPropagation()}
                      onWheel={(event) => event.stopPropagation()}
                  >
                      <div className="thin-scrollbar overflow-y-auto" style={listStyle}>
                          {items.map((item) => {
                              const selected = value === item.value;
                              return (
                                  <button
                                      key={item.value}
                                      type="button"
                                      className="flex h-7 w-full min-w-0 items-center gap-2 rounded-lg px-2 text-left transition"
                                      style={{ ...CONTROL_TEXT_STYLE, background: selected ? theme.toolbar.itemHover : "transparent", color: selected ? theme.toolbar.activeText : theme.node.text }}
                                      onMouseEnter={(event) => {
                                          event.currentTarget.style.background = theme.toolbar.itemHover;
                                          if (item.previewUrl) {
                                              const rect = event.currentTarget.getBoundingClientRect();
                                              setItemPreview({ url: item.previewUrl, label: item.label, left: Math.max(8, Math.min(rect.right + 8, window.innerWidth - 248)), top: Math.max(8, Math.min(rect.top - 80, window.innerHeight - 204)) });
                                          }
                                      }}
                                      onMouseLeave={(event) => {
                                          event.currentTarget.style.background = selected ? theme.toolbar.itemHover : "transparent";
                                          setItemPreview(null);
                                      }}
                                      onClick={() => {
                                          onSelect(item.value);
                                          setItemPreview(null);
                                          setOpen(false);
                                      }}
                                  >
                                      {item.previewUrl ? <img src={item.previewUrl} alt="" className="size-4 shrink-0 rounded object-cover" /> : null}
                                      <span className="min-w-0 flex-1 truncate">{item.label}</span>
                                      {selected ? <Check className="size-3.5 shrink-0" /> : null}
                                  </button>
                              );
                          })}
                      </div>
                  </div>,
                  document.body,
              )
            : null;

    return (
        <>
            <button
                ref={triggerRef}
                type="button"
                className="canvas-video-frame-trigger"
                style={buttonStyle}
                title={title}
                aria-label={`${title}：${label}`}
                aria-expanded={open}
                disabled={disabled}
                onClick={() => setOpen((value) => !value)}
                onMouseEnter={() => setHoverPreview(true)}
                onMouseLeave={() => setHoverPreview(false)}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {icon}
                <span className="min-w-0 flex-1 truncate text-left">
                    <span className="canvas-video-frame-label">{title}</span>
                    {label}
                </span>
                <ChevronDown className="size-3 shrink-0 opacity-55" />
            </button>
            {hoverPreview && previewUrl && !open && typeof document !== "undefined"
                ? createPortal(
                      <div
                          aria-hidden
                          className="canvas-mention-hover-preview ra-pop-in"
                          data-frame-hover-preview={title}
                          style={{
                              left: Math.max(8, Math.min(triggerRef.current?.getBoundingClientRect().left ?? 0, window.innerWidth - 248)),
                              // 底边贴小图上方 8px：图片较矮时不再留大段空白偏上。
                              bottom: Math.max(8, window.innerHeight - (triggerRef.current?.getBoundingClientRect().top ?? 0) + 8),
                          }}
                      >
                          <div className="canvas-mention-hover-preview-media">
                              <img src={previewUrl} alt="" draggable={false} />
                          </div>
                          <div className="canvas-mention-hover-preview-caption">
                              <strong>{title}</strong>
                              <span>{label}</span>
                          </div>
                      </div>,
                      document.body,
                  )
                : null}
            {itemPreview && open && typeof document !== "undefined"
                ? createPortal(
                      <div aria-hidden className="canvas-mention-hover-preview ra-pop-in" data-frame-item-hover-preview style={{ left: itemPreview.left, top: itemPreview.top }}>
                          <div className="canvas-mention-hover-preview-media">
                              <img src={itemPreview.url} alt="" draggable={false} />
                          </div>
                          <div className="canvas-mention-hover-preview-caption">
                              <strong>{title}</strong>
                              <span>{itemPreview.label}</span>
                          </div>
                      </div>,
                      document.body,
                  )
                : null}
            {menu}
        </>
    );
}
