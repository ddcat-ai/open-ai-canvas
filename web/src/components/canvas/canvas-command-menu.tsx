import { forwardRef, useEffect, useLayoutEffect, useRef, useState, type ButtonHTMLAttributes, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { cn } from "@/lib/utils";
import { ChevronRight } from "lucide-react";

export const CANVAS_COMMAND_MENU_SELECTOR = "[data-canvas-command-menu]";
export const CANVAS_MENU_INSET = 8;
export const CANVAS_MENU_GAP = 8;
export const CANVAS_MENU_WIDTH = 220;

export type CanvasOverlayPoint = { x: number; y: number };
export type CanvasOverlayAnchor = { left: number; top: number; bottom: number };

export function clampCanvasOverlayPoint(x: number, y: number, width: number, height: number, viewportWidth: number, viewportHeight: number): CanvasOverlayPoint {
    const horizontal = Math.max(CANVAS_MENU_INSET, viewportWidth - width - CANVAS_MENU_INSET);
    const vertical = Math.max(CANVAS_MENU_INSET, viewportHeight - height - CANVAS_MENU_INSET);
    return { x: Math.min(Math.max(x, CANVAS_MENU_INSET), horizontal), y: Math.min(Math.max(y, CANVAS_MENU_INSET), vertical) };
}

/** The screen position of a world point; never carries the camera transform into the overlay. */
export function canvasOverlayPoint(worldX: number, worldY: number, rect: Pick<DOMRect, "left" | "top">, camera: { x: number; y: number; k: number }): CanvasOverlayPoint {
    return {
        x: rect.left + camera.x + worldX * camera.k,
        y: rect.top + camera.y + worldY * camera.k,
    };
}

export function canvasMenuItems(root: HTMLElement) {
    return Array.from(root.querySelectorAll<HTMLElement>("[role='menuitem']:not(:disabled),[role='menuitemradio']:not(:disabled),input:not(:disabled)")).filter(
        (item) => !item.hasAttribute("hidden") && !item.closest("[hidden]") && item.getAttribute("aria-disabled") !== "true",
    );
}

/** One roving tab stop and an explicit DOM focus target for each menu level. */
export function CanvasCommandMenu({
    children,
    label,
    className,
    onDismiss,
    autoFocus = false,
    initialFocus,
    onKeyDown,
    layer = "root",
    style,
    ...props
}: {
    children: ReactNode;
    label: string;
    className?: string;
    onDismiss: () => void;
    autoFocus?: boolean;
    initialFocus?: "active" | "first" | "last";
    onKeyDown?: (event: KeyboardEvent<HTMLDivElement>) => void;
    layer?: "root" | "sub";
    style?: CSSProperties;
} & Omit<React.HTMLAttributes<HTMLDivElement>, "role" | "onKeyDown">) {
    const ref = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        if (!autoFocus) return;
        const root = ref.current;
        if (!root) return;
        const items = canvasMenuItems(root);
        (initialFocus === "last" ? items.at(-1) : (items.find((item) => item.hasAttribute("data-menu-primary")) ?? items[0]))?.focus({ preventScroll: true });
    }, [autoFocus, initialFocus]);
    return (
        <div
            {...props}
            ref={ref}
            role="menu"
            aria-orientation="vertical"
            aria-label={label}
            data-canvas-command-menu={layer}
            data-canvas-no-zoom
            data-canvas-wheel-scroll
            className={cn("canvas-command-menu", className)}
            style={style}
            onContextMenu={(event) => event.preventDefault()}
            onFocus={(event) => {
                if (event.target === event.currentTarget) canvasMenuItems(event.currentTarget)[0]?.focus({ preventScroll: true });
            }}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
            onKeyDown={(event) => {
                if (event.defaultPrevented || event.nativeEvent.isComposing) return;
                if (event.target instanceof Element && event.target.matches("input,textarea") && !["ArrowDown", "ArrowUp", "Tab", "Escape"].includes(event.key)) return;
                const items = canvasMenuItems(event.currentTarget);
                const index = items.indexOf(event.target instanceof HTMLElement ? event.target : items[0]);
                let next = -1;
                if (event.key === "ArrowDown") next = (index + 1) % items.length;
                else if (event.key === "ArrowUp") next = (index - 1 + items.length) % items.length;
                else if (event.key === "Home") next = 0;
                else if (event.key === "End") next = items.length - 1;
                else if (event.key === "Tab") next = (index + (event.shiftKey ? -1 : 1) + items.length) % items.length;
                else if (event.key === "Escape") {
                    event.preventDefault();
                    event.stopPropagation();
                    onDismiss();
                    return;
                }
                if (next >= 0) {
                    event.preventDefault();
                    items[next]?.focus();
                    return;
                }
                onKeyDown?.(event);
            }}
        >
            {children}
        </div>
    );
}

export const CanvasMenuItem = forwardRef<
    HTMLButtonElement,
    {
        icon?: ReactNode;
        label: ReactNode;
        detail?: ReactNode;
        shortcut?: ReactNode;
        badge?: ReactNode;
        checked?: boolean;
        chevron?: boolean;
        danger?: boolean;
        className?: string;
        expanded?: boolean;
        onDismiss?: () => void;
        addTrigger?: boolean;
    } & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children" | "onClick"> & { onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void }
>(function CanvasMenuItem({ icon, label, detail, shortcut, badge, checked, chevron, danger, className, expanded, onDismiss, addTrigger, onClick, ...props }, ref) {
    return (
        <button
            {...props}
            ref={ref}
            type="button"
            role={checked === undefined ? "menuitem" : "menuitemradio"}
            aria-checked={checked}
            aria-haspopup={expanded === undefined ? undefined : "menu"}
            aria-expanded={expanded}
            tabIndex={-1}
            data-menu-danger={danger || undefined}
            data-add-node-trigger={addTrigger ? "true" : undefined}
            className={cn("canvas-command-menu__item", className)}
            onClick={(event) => {
                if (props.disabled) return;
                onClick?.(event);
                onDismiss?.();
            }}
        >
            {icon ? <span className="canvas-command-menu__icon">{icon}</span> : null}
            <span className="canvas-command-menu__body">
                <span className="canvas-command-menu__label">
                    {label}
                    {badge ? <span className="canvas-command-menu__badge">{badge}</span> : null}
                </span>
                {detail ? <span className="canvas-command-menu__detail">{detail}</span> : null}
            </span>
            {shortcut ? <kbd className="canvas-command-menu__shortcut">{shortcut}</kbd> : null}
            {chevron ? (
                <span className="canvas-command-menu__chevron" aria-hidden="true">
                    <ChevronRight />
                </span>
            ) : null}
            {checked ? (
                <span className="canvas-command-menu__check" aria-hidden="true">
                    ✓
                </span>
            ) : null}
        </button>
    );
});

export function CanvasMenuSeparator() {
    return <div className="canvas-command-menu__separator" role="separator" aria-hidden="true" />;
}

/** Collision with the real browser viewport. Layout is read before paint on each live-camera callback. */
export function CanvasFloatingLayer({
    children,
    getPoint,
    subscribePosition,
    kind = "command",
    onDismiss,
    placement = "pointer",
    width = CANVAS_MENU_WIDTH,
    label,
    onKeyDown,
    autoFocus,
    initialFocus,
    origin,
    getAnchor,
    layerId,
    parentLayer,
    vars,
    contextual,
    className,
    autoFlip = true,
}: {
    children: ReactNode;
    getPoint: () => CanvasOverlayPoint;
    subscribePosition?: (update: () => void) => () => void;
    kind?: "command" | "create";
    onDismiss: () => void;
    placement?: "pointer" | "below" | "above";
    width?: number;
    label: string;
    onKeyDown?: (event: KeyboardEvent<HTMLDivElement>) => void;
    autoFocus?: boolean;
    initialFocus?: "active" | "first" | "last";
    origin?: { x: number; y: number };
    getAnchor?: () => CanvasOverlayAnchor | null;
    layerId?: string;
    parentLayer?: string;
    vars?: CSSProperties;
    contextual?: boolean;
    className?: string;
    autoFlip?: boolean;
}) {
    const ref = useRef<HTMLDivElement>(null);
    const [position, setPosition] = useState<CanvasOverlayPoint | null>(null);
    const originRef = useRef(origin);
    const [animationOrigin, setAnimationOrigin] = useState("0% 0%");
    const dismissRef = useRef(onDismiss);
    dismissRef.current = onDismiss;
    const getPointRef = useRef(getPoint);
    getPointRef.current = getPoint;
    const getAnchorRef = useRef(getAnchor);
    getAnchorRef.current = getAnchor;
    useLayoutEffect(() => {
        let frame = 0;
        const place = () => {
            const element = ref.current;
            if (!element) return;
            const bounds = element.getBoundingClientRect();
            const viewportWidth = element.ownerDocument.defaultView?.innerWidth ?? window.innerWidth;
            const viewportHeight = element.ownerDocument.defaultView?.innerHeight ?? window.innerHeight;
            const point = getPointRef.current();
            const root = element.querySelector<HTMLElement>(".canvas-command-menu");
            if (root) {
                root.style.setProperty("--canvas-menu-available-width", `${Math.max(0, viewportWidth - CANVAS_MENU_INSET * 2)}px`);
                root.style.setProperty("--canvas-menu-available-height", `${Math.max(0, viewportHeight - CANVAS_MENU_INSET * 2)}px`);
            }
            const menuWidth = Math.min(width, Math.max(0, viewportWidth - 2 * CANVAS_MENU_INSET));
            const height = Math.max(1, Math.min(bounds.height || 196, viewportHeight - 2 * CANVAS_MENU_INSET));
            let x = point.x;
            const y = placement === "pointer" ? point.y : placement === "above" ? point.y - height - CANVAS_MENU_GAP : point.y + CANVAS_MENU_GAP;
            if (placement !== "pointer") x -= Math.min(bounds.width || width, menuWidth) / 2;
            // Open away from the right edge, even when there are just a few pixels to spare.
            if (autoFlip && placement === "pointer" && point.x + width > viewportWidth - CANVAS_MENU_INSET && point.x - width - CANVAS_MENU_GAP >= CANVAS_MENU_INSET) x = point.x - width - CANVAS_MENU_GAP;
            const next = clampCanvasOverlayPoint(x, y, menuWidth, height, viewportWidth, viewportHeight);
            const anchor = getAnchorRef.current?.() ?? originRef.current;
            const originX = anchor ? ("left" in anchor ? anchor.left : anchor.x) - next.x : CANVAS_MENU_INSET;
            const originY = anchor ? ("top" in anchor ? anchor.top : anchor.y) - next.y : CANVAS_MENU_INSET;
            setAnimationOrigin(`${Math.round(originX)}px ${Math.round(originY)}px`);
            setPosition((current) => (current && Math.abs(current.x - next.x) < 0.01 && Math.abs(current.y - next.y) < 0.01 ? current : next));
        };
        const schedulePlace = () => {
            if (frame) return;
            frame = requestAnimationFrame(() => {
                frame = 0;
                place();
            });
        };
        place();
        const element = ref.current;
        const owner = element?.ownerDocument;
        if (!element || !owner) return;
        const stopPosition = subscribePosition?.(place);
        const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(place);
        observer?.observe(element);
        const menu = element.querySelector<HTMLElement>(".canvas-command-menu");
        if (menu) observer?.observe(menu);
        owner.defaultView?.addEventListener("resize", schedulePlace);
        const onPointerDown = (event: PointerEvent) => {
            if (event.target instanceof Element) {
                if (element.contains(event.target)) return;
                if (event.target.closest(`[data-canvas-command-parent="${layerId ?? "create"}"]`)) return;
                // 父级触发按钮在 click 时切换子菜单，不能在 pointerdown 时先把它关掉。
                if (parentLayer && event.target.closest(`[data-canvas-command-layer="${parentLayer}"] [data-add-node-trigger]`)) return;
            }
            dismissRef.current();
        };
        // 工具栏会拦截冒泡，需在它处理按下事件前收起外部菜单。
        owner.addEventListener("pointerdown", onPointerDown, true);
        const onVisibility = () => {
            if (!owner.hidden) schedulePlace();
        };
        owner.addEventListener("visibilitychange", onVisibility);
        return () => {
            if (frame) cancelAnimationFrame(frame);
            observer?.disconnect();
            stopPosition?.();
            owner.defaultView?.removeEventListener("resize", schedulePlace);
            owner.removeEventListener("pointerdown", onPointerDown, true);
            owner.removeEventListener("visibilitychange", onVisibility);
        };
    }, [width, placement, subscribePosition, layerId, parentLayer, autoFlip]);
    if (typeof document === "undefined") return null;
    return createPortal(
        <div
            ref={ref}
            data-canvas-floating-layer
            data-canvas-no-zoom
            data-canvas-command-layer={layerId ?? "create"}
            data-canvas-command-parent={parentLayer}
            data-canvas-context-menu={contextual || undefined}
            className={cn("canvas-command-menu-layer", kind === "create" && "canvas-command-menu-layer--create", contextual && "canvas-context-panel", position && "is-positioned", className)}
            style={{ ...vars, ...(position ? { left: position.x, top: position.y } : undefined) }}
        >
            <CanvasCommandMenu
                label={label}
                onDismiss={onDismiss}
                autoFocus={autoFocus && position !== null}
                layer={parentLayer ? "sub" : "root"}
                initialFocus={initialFocus}
                onKeyDown={onKeyDown}
                style={{ "--canvas-menu-preferred-width": `${width}px`, "--canvas-menu-transform-origin": animationOrigin } as CSSProperties}
            >
                {children}
            </CanvasCommandMenu>
        </div>,
        document.body,
    );
}

/** Escape is consumed in the capture phase before canvas shortcuts see a floating menu. */
export function useCanvasMenuEscape(open: boolean, onDismiss: () => void, owner?: { current: HTMLElement | null }, capture = true) {
    const dismissRef = useRef(onDismiss);
    const dismiss = () => dismissRef.current();
    dismissRef.current = onDismiss;
    useEffect(() => {
        if (!open) return;
        const doc = owner?.current?.ownerDocument ?? document;
        const onKeyDown = (event: globalThis.KeyboardEvent) => {
            if (event.key !== "Escape" || event.isComposing || event.defaultPrevented) return;
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("input,textarea,select,[contenteditable]:not([contenteditable='false'])")) return;
            const fromMenu = target?.closest(CANVAS_COMMAND_MENU_SELECTOR) ?? null;
            if (!fromMenu && target?.closest("[role='dialog'], .ant-modal-wrap")) return;
            if (fromMenu && capture) return;
            event.preventDefault();
            event.stopPropagation();
            dismiss();
        };
        doc.addEventListener("keydown", onKeyDown, capture);
        return () => doc.removeEventListener("keydown", onKeyDown, capture);
    }, [open, owner, capture]);
}
