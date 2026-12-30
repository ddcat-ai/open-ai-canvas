import { useLayoutEffect, useRef, useState } from "react";
import type { DropdownProps } from "antd";

const menuInset = 12;

export function useCanvasToolMenu(open: boolean, toolbar = true) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const [maxHeight, setMaxHeight] = useState<number>();
    useLayoutEffect(() => {
        // Dropdown 在退场期间缓存内容，阻止方向键排到下一帧的聚焦在 Esc 后抢回焦点。
        if (menuRef.current) menuRef.current.inert = !open;
        const trigger = triggerRef.current;
        if (!open || !toolbar || !trigger) return;
        // Dropdown 按实测高度翻转、横向避边。两侧都放不下时只滚动列表，留出工具条供切换。
        const measure = () => {
            const { top, bottom } = trigger.getBoundingClientRect();
            const room = Math.max(top, document.documentElement.clientHeight - bottom);
            setMaxHeight(Math.max(0, Math.floor(room) - 2 * menuInset));
        };
        measure();
        window.addEventListener("resize", measure);
        return () => window.removeEventListener("resize", measure);
    }, [open, toolbar]);

    const root = { padding: menuInset, "--canvas-toolbar-menu-height": maxHeight ? `${maxHeight}px` : undefined };
    const toolbarProps = {
        align: { offset: [0, 0], overflow: { adjustY: true, shiftX: true, shiftY: true } },
        styles: { root },
    } satisfies Pick<DropdownProps, "align" | "styles">;
    return { triggerRef, menuRef, toolbarProps };
}
