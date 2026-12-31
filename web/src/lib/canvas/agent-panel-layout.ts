export type AgentPanelLayout = { left: number; top: number; width: number; height: number };
export type AgentPanelViewport = { width: number; height: number };
export type AgentPanelGesture = "move" | "north" | "west" | "northwest" | "nwse";

export const AGENT_PANEL_LAYOUT_KEY = "canvas:agent-panel-layout:v3";
export const AGENT_PANEL_GAP = 12;
/** Screen-edge inset used by the floating rectangle; the actual canvas is below the 48px topbar. */
export const AGENT_PANEL_MARGIN = AGENT_PANEL_GAP;
export const AGENT_PANEL_TOPBAR = 48;
export const AGENT_PANEL_MIN_WIDTH = 320;
export const AGENT_PANEL_MIN_HEIGHT = 400;
export const AGENT_PANEL_DRAG_THRESHOLD = 4;
const clamp = (value: number, min: number, max: number) => Math.min(Math.max(value, min), max);

export function clampAgentPanelLayout(layout: AgentPanelLayout, viewport: AgentPanelViewport): AgentPanelLayout {
    const maxWidth = Math.max(1, viewport.width - AGENT_PANEL_MARGIN * 2);
    const maxHeight = Math.max(1, viewport.height - AGENT_PANEL_TOPBAR - AGENT_PANEL_MARGIN * 2);
    const width = Math.round(clamp(layout.width, Math.min(AGENT_PANEL_MIN_WIDTH, maxWidth), maxWidth));
    const height = Math.round(clamp(layout.height, Math.min(AGENT_PANEL_MIN_HEIGHT, maxHeight), maxHeight));
    const side = Math.min(AGENT_PANEL_MARGIN, Math.max(0, viewport.width - width));
    const left = Math.round(clamp(layout.left, side, Math.max(side, viewport.width - width - side)));
    const top = Math.round(clamp(layout.top, AGENT_PANEL_TOPBAR, Math.max(AGENT_PANEL_TOPBAR, viewport.height - height - AGENT_PANEL_MARGIN)));
    return { left, top, width, height };
}

export function restoreAgentPanelLayout(raw: string | null, viewport: AgentPanelViewport): AgentPanelLayout {
    const fallback = defaultAgentPanelLayout(viewport);
    if (!raw) return fallback;
    try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object" && ["left", "top", "width", "height"].every((key) => typeof (parsed as Record<string, unknown>)[key] === "number" && Number.isFinite((parsed as Record<string, unknown>)[key]))) {
            return clampAgentPanelLayout(parsed as AgentPanelLayout, viewport);
        }
    } catch {
        // Invalid geometry resets only the local window, not the conversation.
    }
    return clampAgentPanelLayout(fallback, viewport);
}

export function defaultAgentPanelLayout(viewport: AgentPanelViewport): AgentPanelLayout {
    const width = clamp(400, Math.min(AGENT_PANEL_MIN_WIDTH, viewport.width), Math.max(1, viewport.width - AGENT_PANEL_GAP * 2));
    const height = clamp(640, Math.min(AGENT_PANEL_MIN_HEIGHT, viewport.height - AGENT_PANEL_TOPBAR - AGENT_PANEL_GAP * 2), Math.max(1, viewport.height - AGENT_PANEL_TOPBAR - AGENT_PANEL_GAP * 2));
    return clampAgentPanelLayout({ left: viewport.width - width - AGENT_PANEL_GAP, top: viewport.height - height - AGENT_PANEL_GAP, width, height }, viewport);
}

export function changeAgentPanelLayout(start: AgentPanelLayout, gesture: AgentPanelGesture, dx: number, dy: number, viewport: AgentPanelViewport): AgentPanelLayout {
    if (gesture === "move") {
        if (Math.hypot(dx, dy) < AGENT_PANEL_DRAG_THRESHOLD) return start;
        return clampAgentPanelLayout({ ...start, left: start.left + dx, top: start.top + dy }, viewport);
    }
    if (gesture === "nwse") return clampAgentPanelLayout({ ...start, width: start.width + dx, height: start.height + dy }, viewport);
    const right = start.left + start.width;
    const bottom = start.top + start.height;
    const left = gesture === "north" ? start.left : clamp(start.left + dx, AGENT_PANEL_GAP, right - Math.min(AGENT_PANEL_MIN_WIDTH, start.width));
    const top = gesture === "west" ? start.top : clamp(start.top + dy, AGENT_PANEL_TOPBAR, bottom - Math.min(AGENT_PANEL_MIN_HEIGHT, start.height));
    return clampAgentPanelLayout({ left, top, width: right - left, height: bottom - top }, viewport);
}
