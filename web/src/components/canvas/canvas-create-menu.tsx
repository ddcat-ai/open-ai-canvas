import { ChevronDown, GripHorizontal, Search, X } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState, type CSSProperties, type DragEvent, type KeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { CANVAS_CREATE_NODE_DND_TYPE, isCanvasCreateCommandDraggable } from "@/lib/canvas/canvas-create-node-drag";
import { canvasThemes } from "@/lib/canvas-theme";
import { cn } from "@/lib/utils";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { canvasMenuItems } from "./canvas-command-menu";

import "./canvas-command-menu.css";
import "./canvas-create-menu.css";

export type CanvasCreateCommand = {
    id: string;
    label: string;
    icon: ReactNode;
    badge?: string;
    section: "node" | "workflow" | "project" | "resource";
    onClick: () => void;
};

/** All registry entries remain reachable: the pinned set is a view, never a replacement for it. */
export const CANVAS_CREATE_DEFAULT_PINNED = ["text", "image", "video", "audio"] as const;

export function resolveCanvasCreateGroups(commands: readonly CanvasCreateCommand[], pinned: readonly string[] | undefined, query: string) {
    const needle = query.trim().toLocaleLowerCase();
    const note = (command: CanvasCreateCommand) => `${command.label} ${command.badge ?? ""}`.toLocaleLowerCase();
    const matches = (command: CanvasCreateCommand) => !needle || note(command).includes(needle);
    const nodeCommands = commands.filter((command) => command.section === "node");
    const byId = new Map(nodeCommands.map((command) => [command.id, command]));
    const keys = pinned ?? CANVAS_CREATE_DEFAULT_PINNED;
    const preferred = keys.flatMap((id) => (byId.has(id) ? [byId.get(id)!] : []));
    const primary = (preferred.length ? preferred : nodeCommands.slice(0, 4)).filter(matches);
    const primaryIds = new Set(primary.map((command) => command.id));
    return {
        primary,
        nodeCommands,
        nodeMatches: nodeCommands.filter(matches),
        moreNodes: nodeCommands.filter((command) => matches(command) && !primaryIds.has(command.id)),
        secondary: commands.filter((command) => command.section !== "node" && !primaryIds.has(command.id) && matches(command)),
    };
}

export function CanvasCreateMenu({
    commands,
    pinned,
    returnFocusTo,
    initialFocus,
    onKeyDown,
    onDismiss,
    onHeaderPointerDown,
    isMoved = false,
}: {
    commands: CanvasCreateCommand[];
    pinned?: readonly string[];
    onDismiss?: () => void;
    returnFocusTo?: HTMLElement | null;
    initialFocus?: "active" | "first" | "last";
    onKeyDown?: (event: KeyboardEvent<HTMLDivElement>) => void;
    onHeaderPointerDown?: (event: ReactPointerEvent<HTMLElement>) => void;
    isMoved?: boolean;
}) {
    const { t } = useTranslation();
    const themeKey = useActiveTheme();
    const isDark = themeKey === "dark";
    const theme = canvasThemes[themeKey];
    const rootRef = useRef<HTMLDivElement>(null);
    const searchRef = useRef<HTMLInputElement>(null);
    const commandsId = useId();
    const moreId = useId();
    const [searchOpen, setSearchOpen] = useState(false);
    const [query, setQuery] = useState("");
    const [moreOpen, setMoreOpen] = useState(false);
    const [initialPins] = useState(() => resolveCanvasCreateGroups(commands, pinned, "").primary.map((command) => command.id));
    const matches = useMemo(() => resolveCanvasCreateGroups(commands, initialPins, query), [commands, initialPins, query]);
    const hasOverflow = commands.some((command) => !initialPins.includes(command.id));
    const expanded = hasOverflow && (moreOpen || searchOpen);
    const projectCommands = commands.filter((command) => command.section === "project");

    useEffect(() => {
        if (!searchOpen) return;
        searchRef.current?.focus({ preventScroll: true });
    }, [searchOpen]);
    useEffect(() => {
        const root = rootRef.current;
        if (!root || initialFocus !== "active") return;
        const items = canvasMenuItems(root);
        const first = items.find((item) => item.hasAttribute("data-menu-primary")) ?? items.find((item) => item.getAttribute("role") === "menuitem");
        first?.focus({ preventScroll: true });
    }, [initialFocus]);

    const vars = {
        "--canvas-menu-surface": isDark ? "#1f1f1f" : "#ffffff",
        "--canvas-menu-text": theme.node.text,
        "--canvas-menu-hover": theme.toolbar.itemHover,
        "--canvas-menu-border": theme.toolbar.border,
        "--create-track": theme.toolbar.itemHover,
        "--create-chip-hover": theme.toolbar.activeBg,
        "--create-track-hover": isDark ? theme.toolbar.activeBg : theme.spatial.elevated,
        "--create-track-hover-shadow": isDark ? "none" : "var(--shadow-xs)",
        color: theme.node.text,
    } as CSSProperties;

    return (
        <div
            ref={rootRef}
            className="canvas-create-menu"
            style={vars}
            onKeyDown={(event) => {
                onKeyDown?.(event);
                if (event.defaultPrevented || event.nativeEvent.isComposing) return;
                if (event.key === "Escape") {
                    event.preventDefault();
                    event.stopPropagation();
                    onDismiss?.();
                    if (returnFocusTo?.isConnected) returnFocusTo.focus({ preventScroll: true });
                }
            }}
            role="presentation"
        >
            <header
                className={cn("canvas-create-menu__header", onHeaderPointerDown && "cursor-grab select-none active:cursor-grabbing")}
                title={onHeaderPointerDown ? "按住可拖动面板；按住下方节点图标可拖入画布指定位置" : undefined}
                onPointerDown={onHeaderPointerDown}
            >
                <h2 className="inline-flex items-center gap-1.5">
                    {onHeaderPointerDown ? <GripHorizontal className="size-3.5 opacity-45" aria-hidden="true" /> : null}
                    <span>{t("canvasA.createMenu.title")}</span>
                </h2>
                <div className="canvas-create-menu__tools" onPointerDown={(event) => event.stopPropagation()}>
                    {projectCommands.map((command) => (
                        <button key={command.id} type="button" role="menuitem" tabIndex={-1} className="canvas-create-menu__tool" title={command.label} aria-label={command.label} onMouseDown={(event) => event.stopPropagation()} onClick={command.onClick}>
                            {command.icon}
                            <span>{command.label}</span>
                        </button>
                    ))}
                    {hasOverflow ? (
                        <button
                            type="button"
                            role="menuitem"
                            tabIndex={-1}
                            className="canvas-create-menu__tool canvas-create-menu__search-toggle"
                            aria-label="搜索添加节点"
                            aria-expanded={searchOpen || Boolean(query)}
                            aria-controls={commandsId}
                            title="搜索添加节点"
                            onMouseDown={(event) => event.stopPropagation()}
                            onClick={() => {
                                if (searchOpen) setQuery("");
                                setSearchOpen((open) => !open);
                            }}
                        >
                            <Search aria-hidden="true" />
                        </button>
                    ) : null}
                    {isMoved && onDismiss ? (
                        <button type="button" className="canvas-create-menu__tool" aria-label="关闭添加节点面板" title="关闭面板" onMouseDown={(event) => event.stopPropagation()} onClick={onDismiss}>
                            <X aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
            </header>
            <div className="canvas-create-menu__search" hidden={!searchOpen}>
                <Search aria-hidden="true" />
                <input
                    ref={searchRef}
                    type="search"
                    role="combobox"
                    aria-label="搜索添加节点"
                    aria-autocomplete="list"
                    aria-controls={commandsId}
                    aria-expanded={expanded}
                    value={query}
                    placeholder="搜索节点、资源或命令"
                    onKeyDown={(event) => {
                        if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                        if (event.key === "ArrowDown") {
                            event.preventDefault();
                            rootRef.current?.querySelector<HTMLElement>(".canvas-command-menu__item:not(:disabled)")?.focus();
                        } else if (event.key === "Escape") {
                            event.preventDefault();
                            event.stopPropagation();
                            if (query) setQuery("");
                            else if (searchOpen) {
                                setSearchOpen(false);
                                rootRef.current?.querySelector<HTMLElement>(".canvas-create-menu__search-toggle")?.focus({ preventScroll: true });
                            } else onDismiss?.();
                        }
                    }}
                    onChange={(event) => setQuery(event.target.value)}
                />
                {query ? (
                    <button
                        type="button"
                        tabIndex={-1}
                        aria-label="清除搜索"
                        onMouseDown={(event) => event.preventDefault()}
                        onClick={() => {
                            setQuery("");
                            searchRef.current?.focus({ preventScroll: true });
                        }}
                    >
                        <X aria-hidden="true" />
                    </button>
                ) : null}
            </div>
            <div role="group" aria-label={t("canvasA.createMenu.nodesGroup")} className="canvas-create-menu__pinned grid grid-cols-4">
                {matches.primary.map((command, index) => {
                    const draggable = isCanvasCreateCommandDraggable(command);
                    const baseTitle = command.badge ? t("canvasA.createMenu.commandWithBadge", { label: command.label, badge: command.badge }) : command.label;
                    return (
                        <button
                            key={command.id}
                            type="button"
                            role="menuitem"
                            tabIndex={-1}
                            data-menu-primary="true"
                            draggable={draggable}
                            className={cn("canvas-command-menu__item canvas-create-pinned", draggable && "cursor-grab active:cursor-grabbing")}
                            style={{ "--create-index": index } as CSSProperties}
                            title={draggable ? `${baseTitle}（点击添加，或拖入画布指定位置）` : baseTitle}
                            onMouseDown={(event) => event.stopPropagation()}
                            onDragStart={
                                draggable
                                    ? (event: DragEvent<HTMLButtonElement>) => {
                                          event.dataTransfer.setData(CANVAS_CREATE_NODE_DND_TYPE, command.id);
                                          event.dataTransfer.effectAllowed = "copy";
                                      }
                                    : undefined
                            }
                            onDragEnd={
                                draggable
                                    ? (event: DragEvent<HTMLButtonElement>) => {
                                          if (!isMoved && event.dataTransfer.dropEffect !== "none") onDismiss?.();
                                      }
                                    : undefined
                            }
                            onClick={command.onClick}
                        >
                            <span className="canvas-create-pinned__icon size-9 shrink-0">{command.icon}</span>
                            <span className="canvas-create-pinned__label">{command.label}</span>
                        </button>
                    );
                })}
            </div>
            {hasOverflow ? (
                <div id={commandsId} className="canvas-create-menu__more" data-expanded={expanded}>
                    <button
                        type="button"
                        role="menuitem"
                        tabIndex={-1}
                        className="canvas-create-menu__more-toggle"
                        aria-expanded={expanded}
                        aria-controls={moreId}
                        onMouseDown={(event) => event.stopPropagation()}
                        onClick={() => {
                            if (expanded) {
                                setMoreOpen(false);
                                setQuery("");
                                setSearchOpen(false);
                            } else setMoreOpen(true);
                        }}
                    >
                        <span>{expanded ? "收起更多" : "更多节点与资源"}</span>
                        <ChevronDown aria-hidden="true" />
                    </button>
                    <div id={moreId} className="canvas-create-menu__more-clip" hidden={!expanded}>
                        <div className="canvas-create-menu__more-content">
                            {matches.moreNodes.length ? (
                                <div className="canvas-create-menu__section" role="group" aria-label={query.trim() ? "搜索结果" : "全部节点"}>
                                    {matches.moreNodes.map((command) => (
                                        <CanvasCreateSubItem key={command.id} command={command} isMoved={isMoved} onDismiss={onDismiss} />
                                    ))}
                                </div>
                            ) : null}
                            {matches.secondary.length ? (
                                <div className="canvas-create-menu__section canvas-create-menu__resources" role="group" aria-label={t("canvasA.createMenu.footerGroup")}>
                                    {matches.secondary.map((command) => (
                                        <CanvasCreateSubItem key={command.id} command={command} isMoved={isMoved} onDismiss={onDismiss} />
                                    ))}
                                </div>
                            ) : null}
                            {matches.nodeMatches.length + matches.secondary.length === 0 ? (
                                <p role="status" className="canvas-create-menu__empty">
                                    没有匹配的节点或资源
                                </p>
                            ) : null}
                        </div>
                    </div>
                </div>
            ) : null}
        </div>
    );
}

function CanvasCreateSubItem({ command, isMoved, onDismiss }: { command: CanvasCreateCommand; isMoved?: boolean; onDismiss?: () => void }) {
    const draggable = isCanvasCreateCommandDraggable(command);
    return (
        <button
            type="button"
            role="menuitem"
            tabIndex={-1}
            draggable={draggable}
            className={cn("canvas-command-menu__item", draggable && "cursor-grab active:cursor-grabbing")}
            title={draggable ? `${command.label}（点击添加，或拖入画布指定位置）` : command.label}
            onMouseDown={(event) => event.stopPropagation()}
            onDragStart={
                draggable
                    ? (event: DragEvent<HTMLButtonElement>) => {
                          event.dataTransfer.setData(CANVAS_CREATE_NODE_DND_TYPE, command.id);
                          event.dataTransfer.effectAllowed = "copy";
                      }
                    : undefined
            }
            onDragEnd={
                draggable
                    ? (event: DragEvent<HTMLButtonElement>) => {
                          if (!isMoved && event.dataTransfer.dropEffect !== "none") onDismiss?.();
                      }
                    : undefined
            }
            onClick={command.onClick}
        >
            <span className="canvas-command-menu__icon">{command.icon}</span>
            <span className="canvas-command-menu__label">{command.label}</span>
            {command.badge ? <span className="canvas-command-menu__shortcut">{command.badge}</span> : null}
        </button>
    );
}
