import { useSkillLibraryAccess } from "@/lib/skill-access";
// 画布 Agent 面板的展示组件：悬浮入口、标题栏、上下文用量环、历史会话、对话区、
// 输入区控件与审批卡片。
//
// 这些组件只接收 props、不直接访问 Agent API；状态与副作用集中在 CanvasCloudAgentPanel。

import type { CanvasTheme } from "@/lib/canvas-theme";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useEffectiveCanvasAppearance, usePersonalAppearancePreferences } from "@/stores/use-appearance-preferences-store";
import { agentAvatarClipForState, agentAvatarStateForRunStatus, agentCopy, isAgentAvatarBundleManifest, type AgentAvatarBundleManifest } from "@/lib/canvas/agent-appearance";
import { type CSSProperties, memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";
import { useAgentLauncherPosition } from "./use-agent-launcher-position";
import { resolveAgentLauncherAvatarHeight } from "@/lib/canvas/agent-launcher-position";
import { matchPath, useLocation } from "react-router";
import { workspacePagePath } from "@/lib/workspace-routes";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { cn } from "@/lib/utils";
import { Live2DAvatar } from "./live2d-avatar";
import { agentAvatarBundleFileURL, live2DModelURL } from "@/services/api/appearance";
import { AgentAvatarVideo } from "@/components/canvas/agent-avatar-video";
import { useThemePack } from "@/themes/use-theme-pack";
import { AgentOrb, agentOrbStateForAvatar } from "@/components/ui/agent-orb";
import { ArrowDown, Brain, Check, ChevronDown, Clapperboard, Download, Ellipsis, LoaderCircle, Maximize2, MessageSquarePlus, Minus, PanelRight, PictureInPicture2, Scaling, Settings2, ShieldCheck, X, Blocks } from "lucide-react";
import { agentModifierShortcut } from "@/lib/canvas/agent-outbox";
import { Button, Input, Popover } from "antd";
import { CanvasAnchoredDropdown as Dropdown } from "./canvas-anchored-dropdown";
import type { AgentContextPhase, AgentContextUsageView } from "@/lib/canvas/agent-context-usage";
import { AgentActivityFeed, AgentChatMessage, AgentWorkingMessage, type CloudAgentChatMessage } from "./canvas-cloud-agent-chat-ui";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import type { CanvasNodeData } from "@/types/canvas";
import type { AgentCanvasUndoState, AgentCanvasUndoTarget } from "@/lib/canvas/agent-canvas-undo";
import type { AgentMediaSettings, AgentPermissionMode, AgentReasoningMode, AgentTeamState } from "@/services/api/agent";
import { buildAgentFeedSegments } from "@/lib/canvas/agent-operation-feed";
import { AgentWelcome } from "./canvas-agent-welcome";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { agentPermissionLabel, agentPermissionMenuItems, agentPermissionShortLabel, agentPermissionVisual } from "./canvas-cloud-agent-settings";
import { Kbd } from "@/components/ui/base/kbd";
import { ThinkingLevelSlider } from "@/components/thinking-level-slider";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { LEGACY_TEXT_THINKING_CONFIG, THINKING_LEVEL_LABELS, resolveThinkingLevel, thinkingLevelsFor } from "@/lib/text-thinking";
import { agentImageApproval, agentVideoApproval, agentApprovalModel } from "@/lib/canvas/agent-media-approval";
import { mediaSettingIssues } from "@/lib/media-settings";
import { agentApprovalPresentation } from "@/lib/canvas/agent-approval-presentation";
import { CanvasAgentImageApprovalSettings } from "./canvas-agent-image-approval-settings";
import { CanvasAgentVideoApprovalSettings } from "./canvas-agent-video-approval-settings";
import { extractAgentReplyOptions, type AgentReplyOptions } from "@/lib/canvas/agent-reply-options";
import type { ApprovalState } from "./canvas-cloud-agent-events";

// hidden 为 true 时入口保持挂载但不显示：Live2D 模型加载开销大，面板开合不能卸载它，
// 否则每次重新挂载都要重新下载模型并重建渲染上下文。隐藏期间形象动画暂停。
// props 都是基本值或稳定回调，memo 后面板输入、流式输出都不会带着它重渲染。
export const AgentLauncher = memo(function AgentLauncher({
    theme,
    statusColor,
    approvalPending,
    reducedMotion,
    status,
    hidden = false,
    onOpen,
}: {
    theme: CanvasTheme;
    statusColor: string;
    approvalPending: boolean;
    reducedMotion: boolean;
    status: string;
    hidden?: boolean;
    onOpen: () => void;
}) {
    const appearance = useEffectiveCanvasAppearance();
    const appearanceResolved = useAppearanceStore((state) => state.resolved);
    const appearanceRevision = useAppearanceStore((state) => state.appearance.revision);
    const pack = useThemePack();
    const { avatar: avatarPreference } = usePersonalAppearancePreferences();
    const themeCapsule = avatarPreference === "site" && pack?.launcher?.defaultForm === "capsule" && appearance.avatarType === "bundle" && !appearance.avatarBundleResourceId && appearance.avatarAssetScope !== "personal";
    const live = appearance.avatarType === "live2d" && Boolean(appearance.live2dResourceId && appearance.live2dEntry);
    const avatarState = agentAvatarStateForRunStatus(status);
    const assetScope = appearance.avatarAssetScope ?? "public";
    const bundleManifestURL = appearance.avatarBundleResourceId ? agentAvatarBundleFileURL(appearance.avatarBundleResourceId, "avatar.json", assetScope, appearanceRevision) : "/doll/avatar.json";
    const [bundleManifestState, setBundleManifestState] = useState<{ url: string; manifest: AgentAvatarBundleManifest | null } | null>(null);
    useEffect(() => {
        if (themeCapsule || appearance.avatarType !== "bundle") {
            setBundleManifestState(null);
            return;
        }
        const controller = new AbortController();
        void (async () => {
            try {
                const response = await fetch(bundleManifestURL, { credentials: "include", signal: controller.signal });
                if (!response.ok) throw new Error(`无法读取 Agent 动画包（HTTP ${response.status}）`);
                const manifest: unknown = await response.json();
                if (!isAgentAvatarBundleManifest(manifest)) throw new Error("avatar.json 格式无效");
                setBundleManifestState({ url: bundleManifestURL, manifest });
            } catch {
                if (!controller.signal.aborted) setBundleManifestState({ url: bundleManifestURL, manifest: null });
            }
        })();
        return () => controller.abort();
    }, [appearance.avatarType, bundleManifestURL, themeCapsule]);
    const currentBundleManifestState = bundleManifestState?.url === bundleManifestURL ? bundleManifestState : null;
    const bundleManifest = currentBundleManifestState?.manifest ?? null;
    const bundleManifestLoading = !themeCapsule && appearance.avatarType === "bundle" && currentBundleManifestState === null;
    const clip = bundleManifest ? agentAvatarClipForState(appearance, avatarState, bundleManifest) : "";
    const clipFile = bundleManifest?.clips[clip] || "";
    const mediaURL =
        !themeCapsule && appearance.avatarType === "bundle" && clipFile
            ? appearance.avatarBundleResourceId
                ? agentAvatarBundleFileURL(appearance.avatarBundleResourceId, clipFile, assetScope, appearanceRevision)
                : `/doll/${encodeURIComponent(clipFile)}`
            : "";
    const [mediaError, setMediaError] = useState(false);
    const [readyBundleURL, setReadyBundleURL] = useState("");
    useEffect(() => setMediaError(false), [mediaURL]);
    const [live2DError, setLive2DError] = useState("");
    const [viewport, setViewport] = useState(() => ({ width: window.innerWidth, height: window.innerHeight }));
    useEffect(() => {
        const resize = () => setViewport({ width: window.innerWidth, height: window.innerHeight });
        window.addEventListener("resize", resize);
        return () => window.removeEventListener("resize", resize);
    }, []);
    const [collapsed, setCollapsed] = useState(readAgentLauncherCollapsed);
    const toggleCollapsed = () => {
        const next = !collapsed;
        setCollapsed(next);
        if (next) setReadyBundleURL("");
        try {
            if (next) localStorage.setItem(AGENT_LAUNCHER_COLLAPSED_KEY, "1");
            else localStorage.removeItem(AGENT_LAUNCHER_COLLAPSED_KEY);
        } catch (error) {
            console.warn("Agent 形象收起状态无法保存", error);
        }
    };
    const media = Boolean(mediaURL && !mediaError);
    // 动作切换保留上一帧，只在首次加载或更换动画包时展示占位。
    const avatarLoading = !collapsed && (bundleManifestLoading || !appearanceResolved || (media && readyBundleURL !== bundleManifestURL));
    const showBuiltinPoster = appearanceResolved && !collapsed && appearance.avatarType === "bundle" && !appearance.avatarBundleResourceId && (bundleManifestLoading || media);
    const aspectRatio = live ? 0.75 : bundleManifest ? bundleManifest.width / bundleManifest.height : appearance.avatarType === "bundle" ? 480 / 432 : 1;
    const largeAvatar = live || media || bundleManifestLoading;
    const pathname = workspacePagePath(useLocation().pathname);
    const inCanvasEditor = Boolean(matchPath("/canvas/:id", pathname));
    // 正文距右边缘 20px，额外留出滚动条和拖动热区。
    const capsule = themeCapsule && !inCanvasEditor && !collapsed && viewport.width >= 640;
    const compactOrb = themeCapsule && !capsule;
    const capsuleText = `问${appearance.agentName}`;
    const minRight = matchPath("/admin/channels", pathname) ? 44 : 0;
    // 收起后只留小圆球入口：不加载 Live2D / 动画，也不挡画布。位置以右下角为锚点，收起展开不跳位。
    const keepsAvatarSize = largeAvatar && !collapsed;
    const height = capsule ? 40 : compactOrb ? 48 : collapsed ? AGENT_LAUNCHER_COLLAPSED_SIZE : keepsAvatarSize ? resolveAgentLauncherAvatarHeight(appearance.avatarHeight, aspectRatio, viewport, inCanvasEditor) : 76;
    const width = capsule ? Math.min(180, 52 + Array.from(capsuleText).length * 14) : compactOrb ? 48 : collapsed ? AGENT_LAUNCHER_COLLAPSED_SIZE : keepsAvatarSize ? Math.round(height * aspectRatio) : 76;
    const { position, dragging, handlers } = useAgentLauncherPosition(onOpen, width, height, inCanvasEditor, minRight);
    const { onClick, onKeyDown, onDoubleClick, ...pointerHandlers } = handlers;
    // 大形象的外框大多是透明像素：外框不接收指针，只有身体热区可点、可拖，透明处的点击落到下面的页面。
    // 键盘聚焦与激活仍在按钮上；小圆球和默认 76px 入口整块可点。
    const bodyHitOnly = keepsAvatarSize;
    const hitInset = bodyHitOnly && (!avatarLoading || showBuiltinPoster) ? AGENT_LAUNCHER_HIT_INSET : null;
    const showToggle = !hidden && (largeAvatar || collapsed) && (!avatarLoading || showBuiltinPoster);
    return (
        <>
            <motion.button
                type="button"
                aria-label={`打开${appearance.agentName}`}
                title={live && live2DError ? live2DError : `${approvalPending ? "Agent 等待你的审批" : "打开 Agent 助手"} · 拖动可调整位置，聚焦后可用方向键移动`}
                className={cn(
                    "canvas-agent-launcher fixed z-[var(--z-panel-floating)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/35",
                    dragging && "is-dragging",
                    collapsed && "is-collapsed",
                    capsule && "is-capsule",
                    compactOrb && "is-orb",
                    avatarLoading && "is-loading",
                    reducedMotion && "is-reduced-motion",
                    bodyHitOnly && "is-body-hit",
                    keepsAvatarSize && live && "canvas-agent-launcher-live2d",
                    keepsAvatarSize && (media || bundleManifestLoading) && "canvas-agent-launcher-media",
                )}
                style={{ ...position, width, height, color: theme.node.text, "--canvas-agent-launcher-shadow": theme.spatial.shadow, ...(hidden ? { display: "none" } : null) } as CSSProperties}
                aria-hidden={hidden || undefined}
                tabIndex={hidden ? -1 : undefined}
                data-canvas-no-zoom
                onDragStart={(event) => event.preventDefault()}
                {...(bodyHitOnly ? null : pointerHandlers)}
                onClick={onClick}
                onKeyDown={onKeyDown}
                onDoubleClick={onDoubleClick}
                whileHover={reducedMotion || dragging ? undefined : { scale: 1.035 }}
                whileTap={reducedMotion || dragging ? undefined : { scale: 0.96 }}
                transition={{ duration: reducedMotion ? 0 : 0.18 }}
            >
                {hitInset ? <span className="canvas-agent-launcher-hit" aria-hidden="true" style={{ inset: `${hitInset.top * 100}% ${hitInset.side * 100}% ${hitInset.bottom * 100}%` }} {...pointerHandlers} /> : null}
                {showBuiltinPoster ? <img src="/doll/mascot-idle.webp" className="canvas-agent-launcher-poster" alt="" aria-hidden="true" draggable={false} width={320} height={288} /> : null}
                {capsule ? (
                    <>
                        <AgentOrb state={agentOrbStateForAvatar(avatarState)} size={22} />
                        <span className="canvas-agent-launcher-capsule-text">{capsuleText}</span>
                    </>
                ) : collapsed || compactOrb ? (
                    <AgentOrb state={agentOrbStateForAvatar(avatarState)} size={30} color="#7164f6" />
                ) : !appearanceResolved ? null : live ? (
                    <Live2DAvatar
                        url={live2DModelURL(appearance.live2dResourceId, appearance.live2dEntry, assetScope)}
                        width={width}
                        height={height}
                        reducedMotion={reducedMotion}
                        fallback={<AgentOrb state={agentOrbStateForAvatar(avatarState)} size={60} color="#7164f6" />}
                        onReady={() => setLive2DError("")}
                        onError={setLive2DError}
                    />
                ) : mediaURL && !mediaError ? (
                    <AgentAvatarVideo
                        src={mediaURL}
                        loop={!["completed", "failed", "cancelled", "rejected"].includes(avatarState)}
                        paused={hidden}
                        pauseDuringCanvasGesture
                        onReady={() => setReadyBundleURL(bundleManifestURL)}
                        onError={() => setMediaError(true)}
                    />
                ) : bundleManifestLoading ? null : (
                    <AgentOrb state={agentOrbStateForAvatar(avatarState)} size={60} color="#7164f6" />
                )}
                {avatarLoading ? (
                    <span className="canvas-agent-launcher-label canvas-agent-launcher-loading" role="status" aria-busy="true" {...pointerHandlers}>
                        <span className="canvas-agent-launcher-loading-dots" aria-hidden="true">
                            <span />
                            <span />
                            <span />
                        </span>
                        <span aria-hidden="true">正在唤醒…</span>
                        <span className="sr-only">正在加载助手形象</span>
                    </span>
                ) : !themeCapsule && appearance.launcherLabel && !collapsed ? (
                    <span className="canvas-agent-launcher-label">{appearance.launcherLabel}</span>
                ) : null}
                {live && live2DError ? (
                    <span className="sr-only" role="status">
                        {live2DError}
                    </span>
                ) : null}
                {!avatarLoading ? <span className={cn("canvas-agent-launcher-status", approvalPending && "is-pending")} style={{ "--canvas-agent-status-color": statusColor } as CSSProperties} /> : null}
                {approvalPending ? <span className="canvas-agent-launcher-badge">待审批</span> : null}
            </motion.button>
            {showToggle ? (
                <button
                    type="button"
                    className="canvas-agent-launcher-toggle fixed z-[calc(var(--z-panel-floating)+1)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/35"
                    // 只有身体热区可点时，按钮贴在热区左上角，而不是悬在透明外框的角上。
                    style={{ right: position.right + width * (1 - (hitInset?.side ?? 0)) - 14, bottom: position.bottom + height * (1 - (hitInset?.top ?? 0)) - 14, color: theme.node.text } as CSSProperties}
                    aria-label={collapsed ? `展开${appearance.agentName}形象` : `收起${appearance.agentName}形象`}
                    aria-pressed={collapsed}
                    title={collapsed ? "展开形象" : "收起形象，只保留小入口"}
                    data-canvas-no-zoom
                    onPointerDown={(event) => event.stopPropagation()}
                    onClick={(event) => {
                        event.stopPropagation();
                        toggleCollapsed();
                    }}
                >
                    {collapsed ? <Maximize2 className="size-3" aria-hidden="true" /> : <Minus className="size-3" aria-hidden="true" />}
                </button>
            ) : null}
        </>
    );
});

const AGENT_LAUNCHER_COLLAPSED_KEY = "canvas:agent-launcher-collapsed:v1";
const AGENT_LAUNCHER_COLLAPSED_SIZE = 48;
/** 大形象身体热区相对外框的内缩比例（上 / 左右 / 下），大致覆盖人物躯干与头部。 */
const AGENT_LAUNCHER_HIT_INSET = { top: 0.15, side: 0.22, bottom: 0.04 };

function readAgentLauncherCollapsed() {
    try {
        return localStorage.getItem(AGENT_LAUNCHER_COLLAPSED_KEY) === "1";
    } catch {
        return false;
    }
}

export function AgentHeader({
    theme,
    hasMessages,
    statusLabel,
    statusColor,
    live = false,
    conversationTitle,
    onNew,
    onHistory,
    onSettings,
    onResetLayout,
    docked = false,
    onToggleDock,
    onCollapse,
    onExport,
    exporting,
}: {
    theme: CanvasTheme;
    hasMessages: boolean;
    statusLabel: string;
    statusColor: string;
    /** 本轮正在运行：状态圆点呼吸。 */
    live?: boolean;
    conversationTitle?: string;
    onNew: () => void;
    onHistory: () => void;
    onSettings: () => void;
    onResetLayout: () => void;
    docked?: boolean;
    /** 只在画布里、视口够宽时提供：在“停靠右侧”和“浮动窗口”之间切换。 */
    onToggleDock?: () => void;
    onCollapse: () => void;
    onExport: () => void;
    exporting: boolean;
}) {
    const appearance = useEffectiveCanvasAppearance();
    const modifierJ = agentModifierShortcut("J");
    const modifierEnter = agentModifierShortcut("Enter");
    const title = hasMessages ? conversationTitle || agentCopy(appearance.panelTitle, appearance.agentName) : "新对话";
    const moreItems = [
        ...(onToggleDock ? [{ key: "dock", icon: docked ? <PictureInPicture2 className="size-3.5" /> : <PanelRight className="size-3.5" />, label: docked ? "改为浮动窗口" : "停靠到画布右侧", onClick: onToggleDock }] : []),
        { key: "settings", icon: <Settings2 className="size-3.5" />, label: "Agent 设置", onClick: onSettings },
        { key: "layout", icon: <Scaling className="size-3.5" />, label: docked ? "恢复默认宽度" : "恢复默认大小和位置", onClick: onResetLayout },
        { key: "export", icon: <Download className="size-3.5" />, label: exporting ? "正在导出调试记录…" : "导出调试记录（分享前请检查隐私）", disabled: exporting, onClick: onExport },
        { type: "divider" as const },
        {
            key: "shortcuts",
            type: "group" as const,
            label: "快捷键",
            // 只是说明，不可点：左边是动作，右边是按键。
            children: [
                ["toggle", "打开或收起 Agent", [modifierJ]],
                ["send", "发送", ["Enter"]],
                ["newline", "换行", ["Shift+Enter"]],
                ["queue", "运行中排队", ["Enter"]],
                ["interject", "运行中插话", [modifierEnter]],
                ["stop", "停止本轮", ["Esc", "Esc"]],
            ].map(([key, action, keys]) => ({
                key: `shortcut-${key as string}`,
                disabled: true,
                label: (
                    <span className="agent-menu-shortcut">
                        <span>{action as string}</span>
                        <span className="agent-menu-shortcut-keys">
                            {(keys as string[]).map((item, index) => (
                                <Kbd key={`${item}-${index}`}>{item}</Kbd>
                            ))}
                        </span>
                    </span>
                ),
            })),
        },
    ];
    return (
        <header data-agent-drag-handle className="agent-panel-header flex shrink-0 items-center gap-3">
            <div className="min-w-0 flex-1">
                <button type="button" className="agent-panel-title-button" onClick={onHistory} aria-label={`历史对话，当前：${title}`} title="切换历史对话">
                    <span className="agent-panel-mark" aria-hidden="true">
                        <Clapperboard className="size-4" />
                    </span>
                    <span className="agent-panel-title">{title}</span>
                    <ChevronDown className="size-3.5 shrink-0" aria-hidden="true" />
                </button>
            </div>
            <span className="agent-panel-status" role="status">
                <span className="agent-panel-status-dot" style={{ color: statusColor }} data-live={live ? "" : undefined} aria-hidden="true" />
                {statusLabel}
            </span>
            <div className="agent-header-actions flex items-center gap-0.5" style={{ color: theme.node.muted }}>
                <Button type="text" shape="circle" icon={<MessageSquarePlus className="size-4" />} onClick={onNew} aria-label="新建对话" title="新建对话" />
                {/* 不常用的入口收进「更多」：设置、恢复默认大小、导出调试记录，以及快捷键说明。 */}
                <Dropdown trigger={["click"]} placement="bottomRight" menu={{ items: moreItems }}>
                    <Button type="text" shape="circle" icon={exporting ? <LoaderCircle className="size-4 animate-spin" /> : <Ellipsis className="size-4" />} aria-label="更多" title="更多：Agent 设置、恢复默认大小、导出调试记录、快捷键" />
                </Dropdown>
                <Button type="text" shape="circle" icon={<X className="size-4" />} onClick={onCollapse} aria-label="收起 Agent" title={`收起（${modifierJ}）`} />
            </div>
        </header>
    );
}

export const CONTEXT_PHASE_LABEL: Record<AgentContextPhase, string> = {
    idle: "尚未测量",
    unknown: "窗口未知",
    ok: "上下文充足",
    watch: "接近压缩",
    compress: "即将压缩",
    compacting: "正在压缩",
    stale: "压缩后待刷新",
};

export function formatContextCount(tokens: number | undefined) {
    if (tokens === undefined) return "—";
    if (tokens >= 1_000_000) return `${Math.round(tokens / 100_000) / 10}M`;
    if (tokens >= 1_000) return `${Math.round(tokens / 100) / 10}K`;
    return Math.round(tokens).toLocaleString("zh-CN");
}

export function formatContextBytes(bytes: number | undefined) {
    if (bytes === undefined) return "—";
    if (bytes >= 1_000_000) return `${Math.round(bytes / 100_000) / 10} MB`;
    if (bytes >= 1_000) return `${Math.round(bytes / 100) / 10} KB`;
    return `${Math.round(bytes).toLocaleString("zh-CN")} 字节`;
}

export function AgentContextRing({ view, theme }: { view: AgentContextUsageView; theme: CanvasTheme }) {
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    const marker = view.compactRatio && view.compactRatio > 0 && view.compactRatio < 1 ? view.compactRatio : undefined;
    const percent = view.ratio === undefined ? view.label : `${Math.round(view.ratio * 100)}%`;
    const meterLabel = view.ratio === undefined ? "—" : percent;
    const used = formatContextCount(view.inputTokens);
    const budget = formatContextCount(view.usableTokens);
    const remaining = formatContextCount(view.remainingTokens);
    const protocolBytes = formatContextBytes(view.protocolBytes);
    const usedRatio = view.ratio === undefined ? 0 : Math.max(0, Math.min(1, view.ratio));
    const phaseLabel = CONTEXT_PHASE_LABEL[view.phase];
    const sourceLabel = view.tokenSource === "pi" ? "Pi 会话估算" : "未测量";
    const usageHeading = view.ratio !== undefined ? `上下文已用 ${percent}` : view.phase === "idle" ? "上下文用量" : view.phase === "unknown" ? "上下文窗口未知" : `上下文${view.label}`;

    return (
        <Popover
            ref={popoverRef}
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topRight"
            autoAdjustOverflow
            arrow={false}
            classNames={{ root: "agent-context-popover" }}
            // 助手面板会裁切内容；独立挂到 body，并显式携带画布主题。
            getPopupContainer={() => document.body}
            styles={{ root: { "--agent-surface-base": theme.node.panel, "--agent-ink": theme.node.text, "--agent-accent": theme.accent.primary } as CSSProperties }}
            content={
                <div className="agent-context-panel" data-phase={view.phase}>
                    <span className="agent-context-eyebrow">下一次请求 · 上下文窗口占用</span>
                    <div className="agent-context-panel-head">
                        <strong>{usageHeading}</strong>
                        {view.phase !== "ok" ? <span className={`agent-context-phase is-${view.phase}`}>{phaseLabel}</span> : null}
                    </div>
                    <div className="agent-context-summary">
                        {view.remainingTokens !== undefined && view.usableTokens !== undefined ? (
                            <>
                                <strong>{used}</strong>
                                <span>/ {budget} Token</span>
                                <em>剩余 {remaining}</em>
                            </>
                        ) : (
                            <>
                                <strong>{used}</strong>
                                <span>Token</span>
                            </>
                        )}
                    </div>
                    <div className="agent-context-progress-head">
                        <span>上下文窗口占用</span>
                        <strong>{percent}</strong>
                    </div>
                    <div className="agent-context-progress" role="progressbar" aria-label={`上下文已用 ${percent}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={view.ratio === undefined ? undefined : Math.round(view.ratio * 100)}>
                        <span style={{ width: `${usedRatio * 100}%` }} />
                        {marker ? <i style={{ left: `${marker * 100}%` }} aria-hidden="true" /> : null}
                    </div>
                    <p className="agent-context-detail">{view.detail}</p>
                    {view.breakdown.length || view.protocolBytes !== undefined || view.remainingTokens !== undefined ? (
                        <ul className="agent-context-breakdown">
                            {view.breakdown.map((item) => (
                                <li key={item.key}>
                                    <span className="agent-context-breakdown-dot" aria-hidden="true" />
                                    <span className="agent-context-breakdown-label">{item.label}</span>
                                    <span className="agent-context-breakdown-value">{formatContextCount(item.tokens)}</span>
                                </li>
                            ))}
                            {view.protocolBytes !== undefined ? (
                                <li className="is-secondary">
                                    <span className="agent-context-breakdown-dot" aria-hidden="true" />
                                    <span className="agent-context-breakdown-label">协议外壳</span>
                                    <span className="agent-context-breakdown-value">{protocolBytes}</span>
                                </li>
                            ) : null}
                            {view.remainingTokens !== undefined ? (
                                <li className="is-muted">
                                    <span className="agent-context-breakdown-dot" aria-hidden="true" />
                                    <span className="agent-context-breakdown-label">未使用</span>
                                    <span className="agent-context-breakdown-value">{remaining}</span>
                                </li>
                            ) : null}
                        </ul>
                    ) : null}
                    <div className="agent-context-panel-foot">
                        <span>
                            {sourceLabel}
                            {view.tokenSource === "pi" ? " · 不是计费 Token" : ""}
                        </span>
                        {view.compactAtTokens ? <span>压缩线 {formatContextCount(view.compactAtTokens)}</span> : null}
                    </div>
                    {view.compactionError ? (
                        <p className="agent-context-note" role="status">
                            {view.compactionError}
                        </p>
                    ) : view.lastCompaction ? (
                        <p className="agent-context-note">本轮已完成一次上下文压缩，下一次读数会刷新。</p>
                    ) : null}
                </div>
            }
        >
            <button type="button" className={`agent-context-ring is-${view.phase}`} aria-label={`${usageHeading}，${phaseLabel}。点击查看明细`} aria-expanded={open} title="查看上下文用量" onPointerDown={(event) => event.stopPropagation()}>
                <span
                    className="agent-context-ring-visual"
                    aria-hidden="true"
                    style={
                        {
                            "--agent-context-progress": `${view.ring * 100}%`,
                            "--agent-context-marker-angle": `${(marker || 0) * 360}deg`,
                        } as CSSProperties
                    }
                >
                    {marker ? <span className="agent-context-ring-marker" /> : null}
                </span>
                <span className="agent-context-meter-copy">
                    <strong>{meterLabel}</strong>
                </span>
            </button>
        </Popover>
    );
}

export { AgentHistory } from "./canvas-agent-history";

/** 消息只用引用表做节点链接和提及标签；节点正文（text）变了不影响消息展示。 */
function sameAgentLinkReference(left: CanvasResourceReference, right: CanvasResourceReference) {
    return (
        left === right ||
        (left.id === right.id &&
            left.nodeId === right.nodeId &&
            left.kind === right.kind &&
            left.label === right.label &&
            left.title === right.title &&
            left.previewUrl === right.previewUrl &&
            left.mentionToken === right.mentionToken &&
            left.sourceType === right.sourceType &&
            left.assetId === right.assetId &&
            left.skill === right.skill)
    );
}

/**
 * 画布里改节点正文时引用表会变，但消息里的链接没变。链接字段都相同就沿用上一份引用表，
 * 消息不会因此重新解析 Markdown；输入框的 @ 菜单仍拿最新的完整引用表。
 */
function useLinkStableReferences(references: CanvasResourceReference[]) {
    const previousRef = useRef(references);
    const stable = useMemo(() => {
        const previous = previousRef.current;
        return previous.length === references.length && previous.every((item, index) => sameAgentLinkReference(item, references[index])) ? previous : references;
    }, [references]);
    useLayoutEffect(() => {
        previousRef.current = stable;
    }, [stable]);
    return stable;
}

/**
 * 只有对话停在 Agent 的最后一条回复上（之后没有用户发言）时，这条回复末尾的编号选项
 * 才变成可点击卡片；更早的回复保持原文，便于回看。
 */
function agentReplyOptionsTarget(messages: readonly CloudAgentChatMessage[]): { id: string; options: AgentReplyOptions } | null {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        const message = messages[index];
        if (message.role === "user") return null;
        // 调用方只在本轮已停下（非运行、无审批）时启用，这里的最后一条回复一定是完整的。
        if (message.role !== "assistant" || message.reasoning) continue;
        const options = extractAgentReplyOptions(message.text);
        return options ? { id: message.id, options } : null;
    }
    return null;
}

export function AgentConversation({
    theme,
    messages,
    references,
    busy,
    activity = "running",
    nodeCount = null,
    dramaPageLabel,
    workspacePageLabel,
    onChooseSkill,
    onDraftPrompt,
    approval,
    approvalTargetGenerating,
    approvalSubmitting,
    approvalBlockedReason,
    onFocusNode,
    onUndo,
    undoStates,
    onApprovalReasonChange,
    onApprove,
    onReject,
    onWithdrawInterjection,
    withdrawingInterjectionId,
    onRequeueInterjection,
    onReplyOption,
    replyOptionsDisabled = false,
    retryableErrorId = null,
    onRetryRun,
    retryingRun = false,
}: {
    theme: CanvasTheme;
    messages: CloudAgentChatMessage[];
    references: CanvasResourceReference[];
    busy: boolean;
    activity?: "submitting" | "queued" | "running" | "stopping";
    nodeCount?: number | null;
    dramaPageLabel?: string;
    workspacePageLabel?: string;
    onChooseSkill?: () => void;
    /** 欢迎页的创作入口只填草稿；历史恢复完成前不提供。 */
    onDraftPrompt?: (prompt: string) => void;
    approval: ApprovalState | null;
    approvalTargetGenerating?: CanvasNodeData;
    approvalSubmitting: boolean;
    /** 审批卡暂时不能提交的原因；见 ApprovalCard.blockedReason。 */
    approvalBlockedReason?: string;
    onFocusNode?: (nodeId: string) => void;
    onUndo?: (target: AgentCanvasUndoTarget) => void;
    undoStates?: Record<string, AgentCanvasUndoState>;
    onApprovalReasonChange: (reason: string) => void;
    onApprove: (settings?: AgentMediaSettings) => void;
    onReject: () => void;
    onWithdrawInterjection?: (messageId: string) => void;
    withdrawingInterjectionId?: string | null;
    /** 未送达的插话转为下一轮发送，或放回队列编辑。 */
    onRequeueInterjection?: (messageId: string, mode: "send" | "edit") => void;
    /** 不传表示当前不该出现选项卡片（例如 ask_user 提问条已在展示）。 */
    onReplyOption?: (text: string) => void;
    replyOptionsDisabled?: boolean;
    /** 可以重试的失败卡片（本轮失败且空闲时）；重试用新的幂等键重新发起一轮，会重新计费。 */
    retryableErrorId?: string | null;
    onRetryRun?: () => void;
    retryingRun?: boolean;
}) {
    const appearance = useEffectiveCanvasAppearance();
    const reducedMotion = useReducedMotion();
    const scrollRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    const followRef = useRef(true);
    // 离底部超过 48px 时显示「回到底部」，期间新到的消息计数。
    const [awayFromBottom, setAwayFromBottom] = useState(false);
    const [unseenCount, setUnseenCount] = useState(0);
    const lastUserId = messages.findLast((item) => item.role === "user")?.id;
    const segments = useMemo(() => buildAgentFeedSegments(messages), [messages]);
    // 只渲染最近的一小段历史：几千条消息全部挂到 DOM 会让画布拖动明显掉帧。
    const [visibleCount, setVisibleCount] = useState(80);
    const startIndex = Math.max(0, segments.length - visibleCount);
    const lastMessage = messages.at(-1);
    const tail = segments.at(-1);
    const liveActivity = busy && !approval && activity === "running";
    const tailItem = tail?.kind === "activity" ? tail.items.at(-1) : tail?.item;
    const inlineActivity = liveActivity && ((tail?.kind === "activity" && tailItem?.role === "tool") || (tailItem?.role === "assistant" && tailItem.streaming));
    const activityLabel = { submitting: "正在发送…", queued: "等待启动", running: "正在处理", stopping: "正在停止…" }[activity];
    const replyOptionsEnabled = Boolean(onReplyOption) && !busy && !approval;
    const replyTarget = useMemo(() => (replyOptionsEnabled ? agentReplyOptionsTarget(messages) : null), [messages, replyOptionsEnabled]);
    // 父组件每次渲染（例如输入框每敲一个字）都会传入新的回调和引用表。消息组件已 memo，
    // 这里换成稳定的回调和“只看链接字段”的引用表，消息才能跳过与它无关的重渲染。
    const handlersRef = useRef({ onUndo, onWithdrawInterjection, onRequeueInterjection, onReplyOption, onRetryRun });
    useLayoutEffect(() => {
        handlersRef.current = { onUndo, onWithdrawInterjection, onRequeueInterjection, onReplyOption, onRetryRun };
    });
    const stableRetry = useCallback(() => handlersRef.current.onRetryRun?.(), []);
    const pauseFollow = useCallback(() => {
        followRef.current = false;
    }, []);
    const syncScrollPosition = useCallback((element: HTMLDivElement) => {
        const following = element.scrollHeight - element.scrollTop - element.clientHeight < 48;
        followRef.current = following;
        setAwayFromBottom(!following);
        if (following) setUnseenCount(0);
    }, []);
    const seenSegmentsRef = useRef(segments.length);
    useEffect(() => {
        const added = segments.length - seenSegmentsRef.current;
        seenSegmentsRef.current = segments.length;
        if (!followRef.current && added > 0) setUnseenCount((count) => count + added);
    }, [segments.length]);
    const scrollToLatest = () => {
        const element = scrollRef.current;
        if (!element) return;
        followRef.current = true;
        setUnseenCount(0);
        element.scrollTo({ top: element.scrollHeight, behavior: reducedMotion ? "auto" : "smooth" });
    };
    const stableUndo = useCallback((target: AgentCanvasUndoTarget) => handlersRef.current.onUndo?.(target), []);
    const stableWithdraw = useCallback((messageId: string) => handlersRef.current.onWithdrawInterjection?.(messageId), []);
    const stableRequeue = useCallback((messageId: string, mode: "send" | "edit") => handlersRef.current.onRequeueInterjection?.(messageId, mode), []);
    const stableReply = useCallback((text: string) => handlersRef.current.onReplyOption?.(text), []);
    const linkReferences = useLinkStableReferences(references);
    const showWelcome = messages.length === 0 && !busy && !approval;

    // 自己发送时恢复跟随；阅读旧消息时不让流式输出抢走滚动位置。
    useLayoutEffect(() => {
        followRef.current = true;
    }, [lastUserId]);
    useLayoutEffect(() => {
        const element = scrollRef.current;
        if (element && followRef.current) element.scrollTop = element.scrollHeight;
    }, [messages, busy, approval]);
    useEffect(() => {
        const element = scrollRef.current;
        const content = contentRef.current;
        if (!element || !content) return;
        const observer = new ResizeObserver(() => {
            if (followRef.current) element.scrollTop = element.scrollHeight;
            else syncScrollPosition(element);
        });
        observer.observe(element);
        observer.observe(content);
        return () => observer.disconnect();
    }, [syncScrollPosition]);

    return (
        <div className="agent-conversation-frame">
            <div ref={scrollRef} data-agent-conversation className="agent-conversation thin-scrollbar min-h-0 flex-1 overflow-y-auto" onScroll={(event) => syncScrollPosition(event.currentTarget)}>
                {showWelcome && onDraftPrompt && onChooseSkill ? (
                    <AgentWelcome appearance={appearance} dramaPageLabel={dramaPageLabel} workspacePageLabel={workspacePageLabel} nodeCount={nodeCount} onChooseSkill={onChooseSkill} onDraftPrompt={onDraftPrompt} />
                ) : null}
                <div ref={contentRef} className="agent-conversation-messages">
                    {startIndex > 0 ? (
                        <button type="button" className="agent-load-earlier" onClick={() => setVisibleCount((count) => count + 80)}>
                            查看更早的 {Math.min(startIndex, 80)} 条记录
                        </button>
                    ) : null}
                    {segments.slice(startIndex).map((segment, offset) => {
                        const index = startIndex + offset;
                        return segment.kind === "activity" ? (
                            <AgentActivityFeed
                                key={segment.key}
                                items={segment.items}
                                onInspect={pauseFollow}
                                theme={theme}
                                references={linkReferences}
                                onFocusNode={onFocusNode}
                                onUndo={onUndo ? stableUndo : undefined}
                                undoStates={undoStates}
                                live={liveActivity && index === segments.length - 1}
                            />
                        ) : (
                            <AgentChatMessage
                                key={segment.key}
                                item={segment.item}
                                assistantName={appearance.agentName}
                                theme={theme}
                                references={linkReferences}
                                onFocusNode={onFocusNode}
                                onUndo={onUndo ? stableUndo : undefined}
                                undoStates={undoStates}
                                onWithdrawInterjection={onWithdrawInterjection ? stableWithdraw : undefined}
                                withdrawing={withdrawingInterjectionId === segment.item.id}
                                onRequeueInterjection={onRequeueInterjection ? stableRequeue : undefined}
                                isStreaming={liveActivity && segment.item.streaming === true && segment.item === lastMessage}
                                replyOptions={replyTarget?.id === segment.item.id ? replyTarget.options : null}
                                onReplyOption={replyTarget?.id === segment.item.id && onReplyOption ? stableReply : undefined}
                                replyOptionsDisabled={replyOptionsDisabled}
                                onRetry={onRetryRun && retryableErrorId === segment.item.id ? stableRetry : undefined}
                                retrying={retryingRun && retryableErrorId === segment.item.id}
                            />
                        );
                    })}
                    {approval ? (
                        <ApprovalCard
                            key={approval.approvalId}
                            approval={approval}
                            theme={theme}
                            submitting={approvalSubmitting}
                            blockedReason={approvalBlockedReason}
                            targetGenerating={approvalTargetGenerating}
                            onFocusNode={onFocusNode}
                            onReasonChange={onApprovalReasonChange}
                            onApprove={onApprove}
                            onReject={onReject}
                        />
                    ) : null}
                    <AnimatePresence initial={false}>
                        {busy && !approval && !inlineActivity ? (
                            <motion.div
                                key="working"
                                className="agent-working-reveal"
                                initial={{ height: 0, opacity: 0 }}
                                animate={{ height: "auto", opacity: 1 }}
                                exit={{ height: 0, opacity: 0 }}
                                transition={{ duration: reducedMotion ? 0 : 0.2, ease: "easeOut" }}
                            >
                                <AgentWorkingMessage theme={theme} label={activityLabel} />
                            </motion.div>
                        ) : null}
                    </AnimatePresence>
                </div>
            </div>
            {awayFromBottom ? (
                <button type="button" className="agent-scroll-latest" onClick={scrollToLatest} aria-label={unseenCount > 0 ? `有 ${unseenCount} 条新消息，回到底部` : "回到底部"}>
                    <ArrowDown className="size-3.5" aria-hidden="true" />
                    {unseenCount > 0 ? `${unseenCount} 条新消息` : "回到底部"}
                </button>
            ) : null}
        </div>
    );
}

export function ComposerControls({
    config,
    selectedModel,
    permissionMode,
    theme,
    onPermissionChange,
    skillsOpen,
    onSkillsOpenChange,
    selectedSkillCount,
    reasoningMode,
    onReasoningModeChange,
}: {
    config: ReturnType<typeof useEffectiveConfig>;
    selectedModel: string;
    permissionMode: AgentPermissionMode;
    theme: CanvasTheme;
    onPermissionChange: (mode: AgentPermissionMode) => void;
    skillsOpen: boolean;
    onSkillsOpenChange: (open: boolean) => void;
    selectedSkillCount: number;
    reasoningMode: AgentReasoningMode;
    onReasoningModeChange: (value: AgentReasoningMode) => void;
}) {
    const canUseSkills = useSkillLibraryAccess();
    const [thinkingOpen, setThinkingOpen] = useState(false);
    const thinkingAnchor = usePopoverAnchorAlign(thinkingOpen);
    const thinking = modelCapabilityConfigFor(config, selectedModel).text?.thinking || LEGACY_TEXT_THINKING_CONFIG;
    const levels = thinkingLevelsFor(thinking);
    const thinkingLabel = reasoningMode === "auto" ? "默认" : reasoningMode === "deep" ? "深入" : THINKING_LEVEL_LABELS[reasoningMode];
    const permissionVisual = agentPermissionVisual(permissionMode);
    const PermissionIcon = permissionVisual.icon;
    return (
        <div className="agent-composer-selection flex min-w-0 flex-1 flex-nowrap items-center gap-0.5">
            {/* 权限常显文字：只读 / 审批 / 自动，面板窄时只留图标。图标形状和颜色同时区分三种权限。 */}
            <Dropdown trigger={["click"]} placement="topLeft" menu={{ items: agentPermissionMenuItems(permissionMode, onPermissionChange) }}>
                <button
                    type="button"
                    className="agent-permission-trigger"
                    style={{ "--agent-permission-color": permissionVisual.color } as CSSProperties}
                    aria-label={`执行权限：${agentPermissionLabel(permissionMode)}，点击切换`}
                    title={`执行权限：${agentPermissionLabel(permissionMode)}，点击切换`}
                >
                    <PermissionIcon className="size-3.5 shrink-0" aria-hidden="true" />
                    <span className="agent-permission-label">{agentPermissionShortLabel(permissionMode)}</span>
                </button>
            </Dropdown>
            {canUseSkills && (
                <button
                    type="button"
                    className="agent-skills-trigger flex h-8 shrink-0 items-center gap-1 rounded-md px-2 text-[var(--fs-label)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/25"
                    style={{ color: selectedSkillCount ? theme.accent.primary : theme.node.muted, background: skillsOpen ? theme.node.fill : "transparent" }}
                    aria-label={`打开 Skills 技能库${selectedSkillCount ? `，本对话已固定 ${selectedSkillCount} 个` : ""}`}
                    aria-expanded={skillsOpen}
                    aria-haspopup="dialog"
                    title={selectedSkillCount ? `本对话已固定 ${selectedSkillCount} 个技能；其他已安装技能 Agent 会按任务自动查找` : "已安装的技能 Agent 会按任务自动查找"}
                    onClick={() => onSkillsOpenChange(true)}
                >
                    <Blocks className="size-3.5" aria-hidden="true" />
                    {/* 面板窄时只留图标和数量，把位置让给模型名。 */}
                    <span className="agent-skills-label">技能</span>
                    {selectedSkillCount ? <span className="tabular-nums">{selectedSkillCount}</span> : null}
                </button>
            )}
            {levels.length ? (
                <Popover
                    ref={thinkingAnchor}
                    open={thinkingOpen}
                    onOpenChange={setThinkingOpen}
                    trigger="click"
                    placement="top"
                    arrow={false}
                    content={
                        <div className="agent-thinking-popover">
                            <ThinkingLevelSlider levels={levels} value={reasoningMode} resolvedLevel={resolveThinkingLevel(thinking, reasoningMode)} onChange={onReasoningModeChange} />
                        </div>
                    }
                >
                    <button type="button" className="agent-thinking-trigger" aria-label={`选择推理强度：${thinkingLabel}`} title={`推理强度：${thinkingLabel}`} aria-expanded={thinkingOpen} onPointerDown={(event) => event.stopPropagation()}>
                        <Brain className="size-3.5" aria-hidden="true" />
                        <span className="agent-thinking-label">{thinkingLabel}</span>
                    </button>
                </Popover>
            ) : null}
        </div>
    );
}

export function ApprovalCard({
    approval,
    theme,
    submitting,
    blockedReason,
    targetGenerating,
    onFocusNode,
    onReasonChange,
    onApprove,
    onReject,
}: {
    approval: ApprovalState;
    theme: CanvasTheme;
    /** 本机的审批请求正在提交。 */
    submitting: boolean;
    /** 暂时不能提交的原因（连接未就绪、画布上有别的 Agent）。和“正在提交”分开：没有请求在路上时不显示转圈。 */
    blockedReason?: string;
    /** 目标节点已在画布上直接生成：禁用“同意执行”，等待后端关闭本次审批。 */
    targetGenerating?: CanvasNodeData;
    onFocusNode?: (nodeId: string) => void;
    onReasonChange: (value: string) => void;
    onApprove: (settings?: AgentMediaSettings) => void;
    onReject: () => void;
}) {
    const [showReason, setShowReason] = useState(Boolean(approval.reason));
    const [mediaSettings, setMediaSettings] = useState<AgentMediaSettings>();
    const imageApproval = agentImageApproval(approval.detail);
    const videoApproval = agentVideoApproval(approval.detail);
    const effectiveConfig = useEffectiveConfig();
    const currentSettings = mediaSettings || imageApproval || videoApproval;
    const mediaMode = videoApproval ? "video" : "image";
    const settingsModel = currentSettings ? agentApprovalModel(effectiveConfig, currentSettings, mediaMode) : "";
    const settingsError =
        currentSettings && settingsModel
            ? mediaSettingIssues(
                  {
                      ...effectiveConfig,
                      model: settingsModel,
                      size: currentSettings.size,
                      quality: mediaMode === "image" ? currentSettings.quality : "",
                      imageResolution: currentSettings.imageResolution || "",
                      imageParameters: currentSettings.imageParameters,
                      count: "1",
                      transparentBackground: "false",
                      vquality: currentSettings.quality,
                      videoSeconds: String(currentSettings.durationSeconds || ""),
                      videoGenerateAudio: currentSettings.videoGenerateAudio === undefined ? "" : String(currentSettings.videoGenerateAudio),
                      videoWatermark: currentSettings.videoWatermark === undefined ? "" : String(currentSettings.videoWatermark),
                  },
                  mediaMode,
              )
                  .map((item) => item.message)
                  .join("；")
            : "";
    const action = agentApprovalPresentation(approval.detail);
    return (
        <section className="canvas-agent-approval-card" aria-label={action.title}>
            <div className="canvas-agent-approval-header">
                <span className="canvas-agent-approval-icon" aria-hidden="true">
                    <ShieldCheck className="size-4" />
                </span>
                <h3>{action.title}</h3>
                <span className="canvas-agent-approval-badge">{targetGenerating ? "已在节点中生成" : "等待你的确认"}</span>
            </div>
            <p className="canvas-agent-approval-description" style={{ color: theme.node.muted }}>
                {action.description}
            </p>
            {action.items.length ? (
                <div className="canvas-agent-approval-items" aria-label="涉及节点">
                    {action.items.map((item, index) => (
                        <ApprovalPreviewItemView
                            key={`${item.operation}-${item.nodeId || item.nodeTitle || index}-${index}`}
                            item={imageApproval || videoApproval ? { ...item, details: item.details?.filter((detail) => !/^(模型|画幅|质量|时长|音频)[：:]/.test(detail)) } : item}
                            theme={theme}
                            onFocusNode={onFocusNode}
                        />
                    ))}
                </div>
            ) : (
                <div className="canvas-agent-approval-empty" style={{ color: theme.node.muted }}>
                    无法确认具体目标，继续前请重新读取画布。
                </div>
            )}
            {imageApproval ? (
                <CanvasAgentImageApprovalSettings initial={imageApproval} value={mediaSettings} onChange={setMediaSettings} theme={theme} disabled={submitting} />
            ) : videoApproval ? (
                <CanvasAgentVideoApprovalSettings initial={videoApproval} value={mediaSettings} onChange={setMediaSettings} theme={theme} disabled={submitting} />
            ) : null}
            {(imageApproval || videoApproval) && action.kind === "media_batch" ? (
                <p className="canvas-agent-approval-description" style={{ color: theme.node.muted }}>
                    模型与规格修改应用于本批次全部项目；修改视频时长会统一各项时长，提交前会重新校验模型能力与费用。
                </p>
            ) : null}
            <button type="button" className="canvas-agent-approval-reason-toggle" aria-expanded={showReason} onClick={() => setShowReason((value) => !value)} disabled={submitting}>
                {showReason ? "收起拒绝理由" : "填写拒绝理由（可选）"}
            </button>
            {showReason ? (
                <Input.TextArea
                    className="canvas-agent-approval-reason"
                    value={approval.reason}
                    onChange={(event) => onReasonChange(event.target.value)}
                    placeholder="告诉 Agent 为什么暂不执行"
                    autoSize={{ minRows: 2, maxRows: 3 }}
                    maxLength={2000}
                    disabled={submitting}
                />
            ) : null}
            {targetGenerating ? (
                <p className="canvas-agent-approval-description" role="status" style={{ color: theme.node.muted }}>
                    你已在节点《{targetGenerating.title || "未命名节点"}》上直接提交了生成，Agent 不会重复提交；本次审批会自动关闭。
                </p>
            ) : blockedReason && !submitting ? (
                <p className="canvas-agent-approval-description" role="status" style={{ color: theme.node.muted }}>
                    {blockedReason}
                </p>
            ) : null}
            <div className="canvas-agent-approval-actions">
                {settingsError ? (
                    <p role="alert" className="text-xs">
                        {settingsError}
                    </p>
                ) : null}
                <button type="button" className="canvas-agent-approval-reject" disabled={submitting || Boolean(blockedReason)} onClick={onReject}>
                    暂不执行
                </button>
                <button
                    type="button"
                    className="canvas-agent-approval-approve"
                    disabled={submitting || Boolean(blockedReason) || Boolean(targetGenerating) || Boolean(settingsError)}
                    onClick={() => {
                        if (!settingsError) onApprove(mediaSettings);
                    }}
                >
                    {submitting ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
                    {submitting ? "正在提交" : targetGenerating ? "已在节点中生成" : "同意执行"}
                </button>
            </div>
        </section>
    );
}

export function ApprovalPreviewItemView({ item, theme, onFocusNode }: { item: ReturnType<typeof agentApprovalPresentation>["items"][number]; theme: CanvasTheme; onFocusNode?: (nodeId: string) => void }) {
    const operationLabel =
        item.operation === "add_node"
            ? "新增"
            : item.operation === "update_node"
              ? "修改"
              : item.operation === "connect_nodes"
                ? "连线"
                : item.operation === "arrange_nodes"
                  ? "整理"
                  : item.operation === "create_storyboard"
                    ? "创建分镜"
                    : item.operation === "page_control"
                      ? "操作页面"
                      : item.operation === "update_channel"
                        ? "修改渠道"
                        : item.operation === "create_canvas"
                          ? "新建画布"
                          : item.operation === "update_drama_settings"
                            ? "修改制作参数"
                            : item.operation === "edit_storyboard" || item.operation === "update_drama_shot"
                              ? "修改分镜"
                              : item.operation === "create_character"
                                ? "创建角色卡"
                                : item.operation === "plan_step"
                                  ? "计划"
                                  : item.operation === "adopt_drama_media"
                                    ? "采用到短剧"
                                    : item.operation === "build_board"
                                      ? "搭建看板"
                                      : item.operation === "previs_scene_create"
                                        ? "创建场景"
                                        : item.operation === "previs_apply_patch"
                                          ? "修改场景"
                                          : "生成";
    const renderNode = (title: string | undefined, id: string | undefined, typeLabel: string | undefined, role: "source" | "target" | "node") => {
        if (!title) return null;
        const content = (
            <>
                <span className="canvas-agent-approval-node-title">{title}</span>
                {typeLabel ? <span className="canvas-agent-approval-node-type">{typeLabel}</span> : null}
            </>
        );
        return id && onFocusNode && item.operation !== "update_drama_shot" ? (
            <button type="button" className="canvas-agent-approval-node canvas-agent-approval-node-button" onClick={() => onFocusNode(id)} title="定位到画布节点">
                {content}
            </button>
        ) : (
            <span className={`canvas-agent-approval-node canvas-agent-approval-node-${role}`}>{content}</span>
        );
    };
    return (
        <article className={`canvas-agent-approval-item canvas-agent-approval-item-${item.operation}${item.fields?.length ? " canvas-agent-approval-item-has-fields" : ""}`}>
            <div className="canvas-agent-approval-item-main">
                <span className={`canvas-agent-approval-operation canvas-agent-approval-operation-${item.operation}`}>{operationLabel}</span>
                {item.operation === "connect_nodes" ? (
                    <div className="canvas-agent-approval-connection">
                        {renderNode(item.nodeTitle, item.nodeId, item.nodeTypeLabel, "source")}
                        <span className="canvas-agent-approval-arrow" aria-hidden="true">
                            →
                        </span>
                        {renderNode(item.targetNodeTitle, item.targetNodeId, undefined, "target")}
                    </div>
                ) : (
                    <div className="canvas-agent-approval-node-summary">
                        {renderNode(item.nodeTitle, item.nodeId, item.nodeTypeLabel, "node")}
                        {item.resultTitle ? (
                            <>
                                <span className="canvas-agent-approval-change-arrow" aria-hidden="true">
                                    改为
                                </span>
                                <span className="canvas-agent-approval-result-title">《{item.resultTitle}》</span>
                            </>
                        ) : null}
                    </div>
                )}
            </div>
            {item.fields?.length ? (
                <div className="canvas-agent-approval-field-list">
                    {item.operation === "add_node" ? "包含：" : "修改："}
                    {item.fields.map((field) => (
                        <span key={field}>{field}</span>
                    ))}
                </div>
            ) : null}
            {item.details?.length && item.operation === "update_drama_shot" ? (
                <details className="canvas-agent-approval-shot-details">
                    <summary>查看修改前后</summary>
                    <div>
                        {item.details.map((detail) => (
                            <p key={detail}>{detail}</p>
                        ))}
                    </div>
                </details>
            ) : item.details?.length ? (
                <div className="canvas-agent-approval-detail-list">
                    {item.details.map((detail) => (
                        <span key={detail}>{detail}</span>
                    ))}
                </div>
            ) : null}
            <div className="canvas-agent-approval-summary">{item.summary}</div>
        </article>
    );
}

/**
 * 团队协作视图：这一轮团队的成员、角色、当前状态与任务板。
 *
 * 团队事件是编排事实（谁在跑、派了什么、回报了什么），与对话消息是两种语义：
 * 这里单独呈现，不混进对话流。面板只是「看得见」——成员执行由服务端编排。
 */
export function AgentTeamBoard({ theme, state }: { theme: CanvasTheme; state: AgentTeamState }) {
    if (!state.started) return null;
    return (
        <section className="flex flex-col gap-1 border-b px-5 py-2 text-xs" aria-label="团队协作" style={{ color: theme.node.text, borderColor: theme.node.stroke }}>
            <header className="flex items-center justify-between gap-2">
                <span>团队协作</span>
                <span style={{ color: theme.node.muted }}>
                    {state.members.length} 名成员{state.completed ? (state.converged ? " · 已收敛" : " · 未收敛") : " · 进行中"}
                </span>
            </header>
            <ul className="flex flex-col gap-1">
                {state.members.map((member) => (
                    <li key={member.id} className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{member.id}</span>
                        <span style={{ color: theme.node.muted }}>{agentTeamRoleLabel(member.role)}</span>
                        <span style={{ color: member.status === "failed" ? theme.node.faint : theme.accent.primary }}>{agentTeamStatusLabel(member.status)}</span>
                        {member.model ? <span style={{ color: theme.node.faint }}>{member.model}</span> : null}
                        {member.messages > 0 ? <span style={{ color: theme.node.faint }}>协作消息 {member.messages}</span> : null}
                        {member.failureMessage ? <span style={{ color: theme.node.faint }}>{member.failureMessage}</span> : null}
                    </li>
                ))}
            </ul>
            {state.board.length > 0 ? (
                <ul className="flex flex-col gap-1">
                    {state.board.map((task) => (
                        <li key={task.taskId} className="flex flex-wrap items-center gap-2">
                            <span>{task.title || task.taskId}</span>
                            <span style={{ color: theme.node.muted }}>{task.status}</span>
                            {task.assignee ? <span style={{ color: theme.node.muted }}>执行：{task.assignee}</span> : null}
                            {task.result ? <span>{task.result}</span> : null}
                            {task.error ? <span style={{ color: theme.node.faint }}>{task.error}</span> : null}
                        </li>
                    ))}
                </ul>
            ) : null}
        </section>
    );
}

/** 团队角色的中文标签（闭集与后端一致）。 */
function agentTeamRoleLabel(role: string) {
    if (role === "manager") return "派发者";
    if (role === "worker") return "执行者";
    if (role === "peer") return "平级协作";
    return role;
}

/** 成员状态标签。 */
function agentTeamStatusLabel(status: string) {
    if (status === "running") return "执行中";
    if (status === "completed") return "已完成";
    if (status === "failed") return "失败";
    return "待命";
}
