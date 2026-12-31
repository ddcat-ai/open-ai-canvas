import { memo, useEffect, useState, type CSSProperties } from "react";
import { ArrowUp } from "lucide-react";
import type { CanvasTheme } from "@/lib/canvas-theme";
import { AgentOrb } from "@/components/ui/agent-orb";
import { useAgentLauncherPosition } from "./use-agent-launcher-position";

const prompts = ["描述你想创作的短剧", "把想法变成分镜", "为角色生成参考图", "整理剪辑素材"];

export const EmptyCanvasAgentLauncher = memo(function EmptyCanvasAgentLauncher({ theme, onOpen }: { theme: CanvasTheme; onOpen: () => void }) {
    const { position, handlers } = useAgentLauncherPosition(onOpen, 332, 48);
    const [promptIndex, setPromptIndex] = useState(0);
    const [focused, setFocused] = useState(false);
    useEffect(() => {
        if (focused || document.visibilityState === "hidden") return;
        const timer = window.setInterval(() => setPromptIndex((index) => (index + 1) % prompts.length), 3000);
        return () => window.clearInterval(timer);
    }, [focused]);
    const onMouseEnter = () => setFocused(true);
    const onMouseLeave = () => setFocused(false);
    return (
        <button
            type="button"
            className="canvas-agent-empty-entry"
            style={{ ...position, "--agent-surface-base": theme.node.panel, "--agent-ink": theme.node.text, "--agent-accent": theme.accent.primary } as CSSProperties}
            data-canvas-no-zoom
            aria-label="打开 Agent"
            onClick={handlers.onClick}
            onMouseEnter={onMouseEnter}
            onMouseLeave={onMouseLeave}
            onFocus={onMouseEnter}
            onBlur={onMouseLeave}
        >
            <span className="canvas-agent-empty-orb">
                <AgentOrb size={27} />
            </span>
            <span className="canvas-agent-empty-copy">{prompts[promptIndex]}</span>
            <span className="canvas-agent-empty-arrow" aria-hidden="true">
                <ArrowUp size={16} />
            </span>
        </button>
    );
});
