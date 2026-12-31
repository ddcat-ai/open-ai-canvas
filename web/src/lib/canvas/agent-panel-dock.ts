/**
 * Agent 面板“停靠在画布右侧”的本机偏好。停靠时面板与画布并排：工作区让出面板宽度，
 * 画布不被遮挡；浮动窗口的位置和大小另存（见 agent-panel-layout.ts），两者互不覆盖。
 */

export type AgentPanelDockPreference = { docked: boolean; width: number };

export const AGENT_PANEL_DOCK_KEY = "canvas:agent-panel-dock:v1";
/** 视口窄于这个宽度时并排会把画布挤得太小，自动回到浮动窗口。 */
export const AGENT_DOCK_MIN_VIEWPORT = 768;
export const AGENT_DOCK_DEFAULT_WIDTH = 400;
const AGENT_DOCK_MIN_WIDTH = 320;
const AGENT_DOCK_MAX_WIDTH = 600;
export const AGENT_PANEL_FLOAT_ANCHOR = { width: 400, height: 640, right: 12, bottom: 12 } as const;

export function agentDockWidthBounds(viewportWidth: number, workspaceMinWidth = 0) {
    const reserved = Math.max(64, Math.min(workspaceMinWidth, viewportWidth - AGENT_DOCK_MIN_WIDTH));
    const max = Math.max(0, Math.min(AGENT_DOCK_MAX_WIDTH, Math.floor(viewportWidth - reserved)));
    return { min: Math.min(AGENT_DOCK_MIN_WIDTH, max), max };
}

export function clampAgentDockWidth(width: number, viewportWidth: number, workspaceMinWidth = 0) {
    const { min, max } = agentDockWidthBounds(viewportWidth, workspaceMinWidth);
    const value = Number.isFinite(width) ? width : AGENT_DOCK_DEFAULT_WIDTH;
    return Math.round(Math.min(Math.max(value, min), max));
}

export function restoreAgentPanelDock(raw: string | null): AgentPanelDockPreference {
    const fallback = { docked: false, width: AGENT_DOCK_DEFAULT_WIDTH };
    if (!raw) return fallback;
    try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === "object") {
            const { docked, width } = parsed as Record<string, unknown>;
            if (typeof docked === "boolean" && typeof width === "number" && Number.isFinite(width)) return { docked, width };
        }
    } catch {
        // Corrupt preferences fall back to the corner float, never the conversation.
    }
    return fallback;
}
