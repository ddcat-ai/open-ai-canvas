import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Popover } from "antd";
import { ChevronDown } from "lucide-react";

export function StudioPopover({
    label,
    detail,
    icon,
    value,
    iconOnly,
    summary,
    wide,
    open,
    onOpen,
    children,
}: {
    label: string;
    detail: string;
    icon?: ReactNode;
    value?: string;
    iconOnly?: boolean;
    summary?: string;
    wide?: boolean | "library";
    open: boolean;
    onOpen: (open: boolean) => void;
    children: ReactNode;
}) {
    const trigger = useRef<HTMLButtonElement>(null);
    const hintId = useId();
    const [dock, setDock] = useState<{ placement: "top" | "bottom"; height: number }>({ placement: "bottom", height: 400 });
    useLayoutEffect(() => {
        if (!wide || !open) return;
        const fit = () => {
            const anchor = trigger.current?.getBoundingClientRect();
            if (!anchor) return;
            const below = window.innerHeight - anchor.bottom - 16;
            const above = anchor.top - 72;
            const placement = below >= (wide === "library" ? 450 : 360) || below >= above ? "bottom" : "top";
            const height = Math.max(112, Math.min(wide === "library" ? 496 : 440, Math.floor(placement === "bottom" ? below : above)));
            setDock((current) => (current.placement === placement && current.height === height ? current : { placement, height }));
        };
        const scroller = trigger.current?.closest(".studio-page");
        fit();
        window.addEventListener("resize", fit);
        scroller?.addEventListener("scroll", fit, { passive: true });
        return () => {
            window.removeEventListener("resize", fit);
            scroller?.removeEventListener("scroll", fit);
        };
    }, [open, wide]);
    useEffect(() => {
        if (!open) return;
        const onKey = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            onOpen(false);
            trigger.current?.focus();
        };
        document.addEventListener("keydown", onKey);
        return () => document.removeEventListener("keydown", onKey);
    }, [open, onOpen]);
    return (
        <Popover
            trigger="click"
            placement={wide ? dock.placement : "bottom"}
            align={wide ? { overflow: { adjustX: false, adjustY: false, shiftX: true, shiftY: false } } : undefined}
            arrow={false}
            destroyOnHidden={false}
            open={open}
            onOpenChange={onOpen}
            classNames={{ root: wide ? "studio-popover mk-wide-popup app-user-overlays" : "studio-popover app-user-overlays", container: wide === "library" ? "mk-popover-wide mk-library-surface" : wide ? "mk-popover-wide" : "mk-popover-surface" }}
            content={
                <div role="region" aria-label={`${label}选项`} style={wide ? { maxHeight: dock.height } : undefined}>
                    {children}
                </div>
            }
        >
            <button ref={trigger} type="button" className="mk-control" data-icon={iconOnly || undefined} data-chosen={Boolean(value) || undefined} aria-label={label} aria-describedby={hintId} aria-expanded={open}>
                {icon}
                {!iconOnly && (
                    <span className="mk-control-copy">
                        {summary && (
                            <span className="mk-control-summary" title={summary}>
                                {summary}
                            </span>
                        )}
                        {label}
                    </span>
                )}
                {!iconOnly && <ChevronDown className="mk-caret" size={14} strokeWidth={1.8} aria-hidden />}
                <span className="mk-control-hint" id={hintId} role="tooltip">
                    <b>{label}</b>
                    <small>{value ? `已选 ${value}` : detail}</small>
                </span>
            </button>
        </Popover>
    );
}
