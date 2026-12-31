import { useEffect, useRef, useState, type CSSProperties, type PointerEvent, type KeyboardEvent } from "react";
import {
    AGENT_PANEL_DRAG_THRESHOLD,
    AGENT_PANEL_LAYOUT_KEY,
    AGENT_PANEL_MARGIN,
    changeAgentPanelLayout,
    clampAgentPanelLayout,
    defaultAgentPanelLayout,
    restoreAgentPanelLayout,
    type AgentPanelGesture,
    type AgentPanelLayout,
} from "@/lib/canvas/agent-panel-layout";
import { AGENT_DOCK_DEFAULT_WIDTH, clampAgentDockWidth } from "@/lib/canvas/agent-panel-dock";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";

// A floating panel is relative to the viewport even while the shell reserves space for a docked column.
const viewport = () => ({ width: window.innerWidth, height: window.innerHeight });
const visibleViewport = () => ({ top: window.visualViewport?.offsetTop ?? 0, height: window.visualViewport?.height ?? window.innerHeight });

/** 停靠时只能拖左边缘调宽；浮动时可移动和从左上三个方向调整大小。 */
type PanelGesture = AgentPanelGesture | "dock" | "nwse";

export function useAgentPanelLayout(dock: { active: boolean; width: number; workspaceMinWidth?: number } = { active: false, width: AGENT_DOCK_DEFAULT_WIDTH }) {
    const [compact, setCompact] = useState(() => window.innerWidth < 640);
    const [visible, setVisible] = useState(visibleViewport);
    const [layout, setLayout] = useState(() => {
        try {
            return restoreAgentPanelLayout(localStorage.getItem(AGENT_PANEL_LAYOUT_KEY), viewport());
        } catch (error) {
            console.warn("Agent 窗口偏好无法读取", error);
            return restoreAgentPanelLayout(null, viewport());
        }
    });
    const setDockWidth = useGlobalAgentStore((state) => state.setDockWidth);
    const resizeDock = (requested: number) => {
        const next = clampAgentDockWidth(requested, window.innerWidth, dock.workspaceMinWidth);
        if (next !== dock.width) setDockWidth(next);
    };
    const gestureRef = useRef<{ pointerId: number; kind: PanelGesture; x: number; y: number; start: AgentPanelLayout; dockWidth: number; moved: boolean } | null>(null);

    useEffect(() => {
        const resize = () => {
            setCompact(window.innerWidth < 640);
            setVisible(visibleViewport());
            if (window.innerWidth >= 640) setLayout((current) => clampAgentPanelLayout(current, viewport()));
        };
        window.addEventListener("resize", resize);
        const visual = window.visualViewport;
        visual?.addEventListener("resize", resize);
        visual?.addEventListener("scroll", resize);
        return () => {
            window.removeEventListener("resize", resize);
            visual?.removeEventListener("resize", resize);
            visual?.removeEventListener("scroll", resize);
        };
    }, []);

    useEffect(() => {
        if (compact) return;
        const timer = window.setTimeout(() => {
            try {
                localStorage.setItem(AGENT_PANEL_LAYOUT_KEY, JSON.stringify(layout));
            } catch (error) {
                console.warn("Agent 窗口偏好无法保存", error);
            }
        }, 120);
        return () => window.clearTimeout(timer);
    }, [compact, layout]);

    const onPointerDown = (event: PointerEvent<HTMLElement>) => {
        if (compact || event.button !== 0 || !event.isPrimary) return;
        const target = event.target as HTMLElement;
        const resize = target.closest<HTMLElement>("[data-agent-resize]");
        const kind = resize?.dataset.agentResize as PanelGesture | undefined;
        if (dock.active) {
            if (kind !== "dock") return;
        } else {
            const header = target.closest("[data-agent-drag-handle]");
            if (kind === "dock" || (!resize && (!header || target.closest("button, input, textarea, a, [role=button]")))) return;
        }
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.setPointerCapture(event.pointerId);
        gestureRef.current = { pointerId: event.pointerId, kind: kind || "move", x: event.clientX, y: event.clientY, start: kind === "dock" ? layout : clampAgentPanelLayout(layout, viewport()), dockWidth: dock.width, moved: false };
    };
    const onPointerMove = (event: PointerEvent<HTMLElement>) => {
        const gesture = gestureRef.current;
        if (!gesture || gesture.pointerId !== event.pointerId) return;
        event.stopPropagation();
        if (gesture.kind === "dock") {
            // 面板贴在右侧：左边缘往左拖是变宽。
            gesture.moved = true;
            resizeDock(gesture.dockWidth - (event.clientX - gesture.x));
            return;
        }
        const dx = event.clientX - gesture.x;
        const dy = event.clientY - gesture.y;
        if (!gesture.moved && Math.hypot(dx, dy) < AGENT_PANEL_DRAG_THRESHOLD) return;
        gesture.moved = true;
        if (gesture.kind === "nwse")
            setLayout(
                clampAgentPanelLayout(
                    { ...gesture.start, width: gesture.start.width + dx, height: gesture.start.height + dy },
                    { ...viewport(), width: Math.max(gesture.start.left + gesture.start.width + AGENT_PANEL_MARGIN, gesture.start.width + 2 * AGENT_PANEL_MARGIN), height: gesture.start.top + gesture.start.height + AGENT_PANEL_MARGIN },
                ),
            );
        else setLayout(changeAgentPanelLayout(gesture.start, gesture.kind, dx, dy, viewport()));
    };
    const onPointerUp = (event: PointerEvent<HTMLElement>) => {
        if (gestureRef.current?.pointerId !== event.pointerId) return;
        gestureRef.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    const onResizeKeyDown = (event: KeyboardEvent<HTMLElement>) => {
        const kind = event.currentTarget.dataset.agentResize as PanelGesture;
        const delta = event.shiftKey ? 40 : 10;
        if (!["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) return;
        event.preventDefault();
        event.stopPropagation();
        if (kind === "dock") {
            if (event.key === "ArrowLeft" || event.key === "ArrowRight") resizeDock(dock.width + (event.key === "ArrowLeft" ? delta : -delta));
            return;
        }
        setLayout((current) => changeAgentPanelLayout(current, kind, event.key === "ArrowLeft" ? -delta : event.key === "ArrowRight" ? delta : 0, event.key === "ArrowUp" ? -delta : event.key === "ArrowDown" ? delta : 0, viewport()));
    };

    const style: CSSProperties = compact
        ? { left: 0, top: visible.top + 8, width: "100%", height: Math.max(0, visible.height - 8) }
        : dock.active
          ? // Let `.canvas-agent-panel.is-docked` own top/right/bottom/height so the dock sits below the 48px topbar instead of covering it.
            ({ "--agent-dock-width": `${dock.width}px` } as CSSProperties)
          : { left: layout.left, top: layout.top, width: layout.width, height: layout.height };

    return {
        style,
        reset: () => (dock.active ? setDockWidth(AGENT_DOCK_DEFAULT_WIDTH) : setLayout(defaultAgentPanelLayout(viewport()))),
        onResizeKeyDown,
        pointerHandlers: {
            onPointerDown,
            onPointerMove,
            onPointerUp,
            onPointerCancel: onPointerUp,
            onLostPointerCapture: () => {
                gestureRef.current = null;
            },
        },
    };
}
