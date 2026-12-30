import { useId, useState, type ReactNode } from "react";
import { Button, Popover } from "antd";
import { Settings2 } from "lucide-react";
import { canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";

export type CanvasSettingsPlacement = "topLeft" | "top" | "topRight" | "bottomLeft" | "bottom" | "bottomRight";
const SETTINGS_POPOVER_VIEWPORT_GAP = 12;
type SettingsPopoverProps = {
    label: string;
    summary: string;
    children: ReactNode;
    placement?: CanvasSettingsPlacement;
    buttonClassName?: string;
    width?: number;
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
    getPopupContainer?: (trigger: HTMLElement) => HTMLElement;
    autoAdjustOverflow?: boolean;
};

export function CanvasSettingsPopover({ label, summary, children, placement = "topLeft", buttonClassName, width = 356, open: controlledOpen, onOpenChange, getPopupContainer, autoAdjustOverflow = true }: SettingsPopoverProps) {
    const [localOpen, setOpen] = useState(false);
    const open = controlledOpen ?? localOpen;
    const popoverRef = usePopoverAnchorAlign(open);
    const id = useId();
    const theme = canvasThemes[useActiveTheme()];
    const change = (next: boolean) => {
        setOpen(next);
        onOpenChange?.(next);
    };
    return (
        <Popover
            ref={popoverRef}
            open={open}
            onOpenChange={change}
            trigger="click"
            placement={placement}
            getPopupContainer={getPopupContainer}
            autoAdjustOverflow={autoAdjustOverflow}
            // 无箭头时不保留 placement 的负间距；固定模式下不翻转/移位，允许超出屏幕。
            align={autoAdjustOverflow ? { offset: [0, 0], overflow: { shiftX: true, shiftY: true } } : { offset: [0, 0], overflow: { adjustX: false, adjustY: false, shiftX: false, shiftY: false } }}
            arrow={false}
            destroyOnHidden
            // shift 只会把浮层推到视口边缘；外层上下留 12px 透明内边距作为与视口、触发按钮的间距，内边距不接收指针。
            styles={{ root: { zIndex: "var(--z-dialog-popover)", paddingBlock: SETTINGS_POPOVER_VIEWPORT_GAP, pointerEvents: "none" }, container: { background: theme.canvas.background, color: theme.node.text, padding: 12, pointerEvents: "auto" } }}
            content={
                <section
                    id={id}
                    aria-label={label}
                    data-canvas-no-zoom
                    data-canvas-wheel-scroll
                    className="canvas-image-settings-popover overflow-y-auto overscroll-contain"
                    // 100px 已覆盖外层上下间距与容器内边距（共 48px），整体始终落在视口内。
                    style={{ width: `min(${width}px, calc(100vw - 48px))`, maxHeight: "min(360px, calc(100dvh - 100px))" }}
                    onPointerDown={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onClick={(event) => event.stopPropagation()}
                    onKeyDown={(event) => {
                        event.stopPropagation();
                        if (event.key === "Escape") change(false);
                    }}
                >
                    {children}
                </section>
            }
        >
            <Button
                type="text"
                size="small"
                aria-expanded={open}
                aria-controls={open ? id : undefined}
                aria-label={`${label}：${summary}`}
                title={`${label} · ${summary}`}
                className={`canvas-generation-settings-trigger ${buttonClassName || "!h-8 !max-w-[180px] !justify-start !rounded-full !px-2"}`}
                icon={<Settings2 className="size-3.5" />}
            >
                <span className="truncate">{summary}</span>
            </Button>
        </Popover>
    );
}
