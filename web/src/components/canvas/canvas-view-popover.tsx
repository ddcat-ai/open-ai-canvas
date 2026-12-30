import { useLayoutEffect, useRef, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { motion, useIsPresent, useReducedMotion } from "motion/react";
import { createPortal } from "react-dom";
import { CANVAS_VIEW_MENU_EASING, CANVAS_VIEW_MENU_MS, placeCanvasDockPopover, resolveCanvasZoomInputCommit, sanitizeCanvasZoomInput, type CanvasZoomScaleMode } from "@/lib/canvas/canvas-view-controls";

type PopoverProps = {
    id: string;
    anchor: HTMLButtonElement;
    label: string;
    width: number;
    placement?: "above" | "below";
    className?: string;
    onClose: () => void;
    children: ReactNode;
};

export function CanvasViewPopover({ id, anchor, label, width, placement = "above", className = "canvas-zoom-menu", onClose, children }: PopoverProps) {
    const ref = useRef<HTMLDivElement>(null);
    const present = useIsPresent();
    const reduced = useReducedMotion();
    const closeRef = useRef(onClose);
    closeRef.current = onClose;
    useLayoutEffect(() => {
        const element = ref.current;
        if (!element || !present) return;
        const doc = anchor.ownerDocument;
        const place = () => {
            const rect = anchor.getBoundingClientRect();
            if (placement === "below") {
                const size = Math.min(width, window.innerWidth - 16);
                const left = Math.max(8, Math.min(rect.left, window.innerWidth - size - 8));
                const top = Math.max(8, rect.bottom + 6);
                Object.assign(element.style, { left: `${left}px`, top: `${top}px`, width: `${size}px`, maxHeight: `${Math.max(0, window.innerHeight - top - 8)}px`, transformOrigin: "left top" });
                return;
            }
            const position = placeCanvasDockPopover(rect, { preferredWidth: width, viewportWidth: window.innerWidth, viewportHeight: window.innerHeight });
            Object.assign(element.style, { left: `${position.left}px`, bottom: `${position.bottom}px`, width: `${position.width}px`, maxHeight: `${position.maxHeight}px`, transformOrigin: `${position.transformOriginX}px bottom` });
        };
        place();
        const observer = new ResizeObserver(place);
        observer.observe(anchor);
        if (anchor.parentElement) observer.observe(anchor.parentElement);
        if (placement === "below") doc.addEventListener("scroll", place, true);
        window.addEventListener("resize", place);
        const dismiss = (event: Event) => {
            const target = event.target;
            if (!(target instanceof Node) || element.contains(target)) return;
            if (event.type === "pointerdown" && doc.activeElement instanceof HTMLInputElement && element.contains(doc.activeElement)) {
                const input = doc.activeElement;
                // 只有画布接管这一次按下时才必须同步应用输入值，避免取到旧世界坐标。
                if (target instanceof Element && target.closest("[data-canvas-viewport]") && !target.closest("[data-canvas-no-zoom]")) input.dataset.handoff = "true";
                input.blur();
                delete input.dataset.handoff;
            }
            if (anchor.contains(target)) return;
            closeRef.current();
        };
        const escape = (event: globalThis.KeyboardEvent) => {
            if (event.key !== "Escape" || event.isComposing || event.repeat) return;
            event.stopPropagation();
            event.preventDefault();
            const input = element.querySelector("input");
            if (input) delete input.dataset.edited;
            closeRef.current();
            anchor.focus({ preventScroll: true });
        };
        doc.addEventListener("pointerdown", dismiss, true);
        doc.addEventListener("focusin", dismiss, true);
        doc.addEventListener("keydown", escape, true);
        element.querySelector<HTMLElement>("input,button:not(:disabled)")?.focus({ preventScroll: true });
        return () => {
            observer.disconnect();
            doc.removeEventListener("scroll", place, true);
            doc.removeEventListener("pointerdown", dismiss, true);
            doc.removeEventListener("focusin", dismiss, true);
            doc.removeEventListener("keydown", escape, true);
            window.removeEventListener("resize", place);
        };
    }, [anchor, width, present, placement]);

    function moveFocus(event: KeyboardEvent<HTMLDivElement>) {
        event.stopPropagation();
        if (event.nativeEvent.isComposing || !["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        if (event.target instanceof HTMLInputElement && ["Home", "End"].includes(event.key)) return;
        const items = Array.from(event.currentTarget.querySelectorAll<HTMLElement>("input,button:not(:disabled)"));
        const current = items.indexOf(event.target as HTMLElement);
        const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1 : (current + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
        event.preventDefault();
        items[next]?.focus();
    }

    return createPortal(
        <motion.div
            ref={ref}
            className={className}
            data-canvas-wheel-scroll
            data-canvas-no-zoom
            id={present ? id : undefined}
            role="dialog"
            inert={!present}
            aria-hidden={!present}
            aria-label={label}
            onKeyDown={moveFocus}
            onWheel={(event) => event.stopPropagation()}
            initial={reduced ? false : { opacity: 0, scale: 0.98 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={{ opacity: 0, scale: reduced ? 1 : 0.98 }}
            transition={{ duration: reduced ? 0 : CANVAS_VIEW_MENU_MS / 1000, ease: CANVAS_VIEW_MENU_EASING }}
        >
            {children}
        </motion.div>,
        anchor.closest(".app-user-workspace") ?? anchor.ownerDocument.body,
    );
}

export function CanvasZoomInput({ inputRef, liveScale, onChange }: { inputRef: RefObject<HTMLInputElement | null>; liveScale: RefObject<number>; onChange: (value: number, mode: CanvasZoomScaleMode) => void }) {
    const submit = (input: HTMLInputElement, mode: CanvasZoomScaleMode) => {
        const percent = Math.round(liveScale.current * 100);
        const scale = input.dataset.edited ? resolveCanvasZoomInputCommit(input.value, percent) : null;
        delete input.dataset.edited;
        input.value = String(scale === null ? percent : Math.round(scale * 100));
        if (scale !== null) onChange(scale, mode);
    };
    return (
        <label className="canvas-zoom-input">
            <input
                ref={inputRef}
                type="text"
                inputMode="numeric"
                aria-label="缩放百分比"
                defaultValue={Math.round(liveScale.current * 100)}
                onFocus={(event) => event.currentTarget.select()}
                onInput={(event) => {
                    event.currentTarget.value = sanitizeCanvasZoomInput(event.currentTarget.value);
                    event.currentTarget.dataset.edited = "true";
                }}
                onBlur={(event) => submit(event.currentTarget, event.currentTarget.dataset.handoff ? "live" : "step")}
                onKeyDown={(event) => {
                    if (event.key !== "Enter" || event.nativeEvent.isComposing || event.repeat) return;
                    event.preventDefault();
                    submit(event.currentTarget, "step");
                    event.currentTarget.select();
                }}
            />
            <span aria-hidden="true">%</span>
        </label>
    );
}
