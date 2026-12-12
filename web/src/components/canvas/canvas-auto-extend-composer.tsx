import { ChevronDown, Clapperboard, CornerDownLeft, Layers3, LoaderCircle, MapPin, Sparkles, UserRound, WandSparkles } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { canvasThemes } from "@/lib/canvas-theme";
import type { CanvasAutoExtendDepth, CanvasAutoExtendKind, CanvasAutoExtendRequest, CanvasAutoExtendSource } from "@/lib/canvas/canvas-auto-extend";
import { useCanvasThemeStore } from "@/stores/canvas/use-canvas-theme-store";

type ExtendKind = CanvasAutoExtendKind;
type ExtendDepth = CanvasAutoExtendDepth;
type ExtendSource = CanvasAutoExtendSource;

type CanvasAutoExtendComposerProps = {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSubmit: (request: CanvasAutoExtendRequest) => Promise<void> | void;
    busy?: boolean;
};

const KIND_OPTIONS: Array<{ value: ExtendKind; label: string; icon: typeof Sparkles }> = [
    { value: "all", label: "全套", icon: Sparkles },
    { value: "story", label: "故事", icon: Layers3 },
    { value: "character", label: "人物", icon: UserRound },
    { value: "scene", label: "场景", icon: MapPin },
    { value: "storyboard", label: "分镜", icon: Clapperboard },
];

const DEPTH_LABEL: Record<ExtendDepth, string> = {
    light: "轻量 4–6 节点",
    standard: "标准 8–12 节点",
    deep: "深度 14–20 节点",
};

export function CanvasAutoExtendComposer({ open, onOpenChange, onSubmit, busy = false }: CanvasAutoExtendComposerProps) {
    const colorTheme = useCanvasThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [idea, setIdea] = useState("");
    const [kind, setKind] = useState<ExtendKind>("all");
    const [depth, setDepth] = useState<ExtendDepth>("standard");
    const [source, setSource] = useState<ExtendSource>("blank");
    const [error, setError] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const inputRef = useRef<HTMLTextAreaElement>(null);

    useEffect(() => {
        if (!open) return;
        const timer = window.setTimeout(() => inputRef.current?.focus(), 80);
        return () => window.clearTimeout(timer);
    }, [open]);

    const submit = async () => {
        if (busy || submitting) return;
        if (!idea.trim() && source === "blank") {
            inputRef.current?.focus();
            return;
        }
        setSubmitting(true);
        setError("");
        try {
            await onSubmit({ idea: idea.trim(), kind, depth, source });
            setIdea("");
            onOpenChange(false);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "自动延伸失败，请重试");
        } finally {
            setSubmitting(false);
        }
    };

    const working = busy || submitting;

    const surfaceStyle = {
        background: theme.spatial.elevated,
        borderColor: theme.toolbar.border,
        color: theme.node.text,
        boxShadow: "0 18px 60px rgba(0,0,0,.24)",
    } as const;

    if (!open) {
        return (
            <div className="pointer-events-none absolute inset-x-0 top-[var(--canvas-topbar-offset)] z-[30] flex justify-center px-3">
                <button
                    type="button"
                    data-canvas-no-zoom
                    className="pointer-events-auto inline-flex h-10 max-w-[calc(100vw-32px)] items-center gap-2 rounded-full border px-3.5 text-sm font-semibold backdrop-blur-xl transition hover:-translate-y-0.5"
                    style={surfaceStyle}
                    onClick={() => onOpenChange(true)}
                    title="一句话铺开故事、人物、场景、分镜，自动建节点并连线"
                >
                    <WandSparkles className="size-4" style={{ color: theme.accent.primary }} />
                    <span>AI 自动延伸</span>
                    <span className="hidden text-xs font-normal opacity-50 sm:inline">一句话铺开故事 / 人物 / 场景 / 分镜</span>
                    <ChevronDown className="size-3.5 opacity-45" />
                </button>
            </div>
        );
    }

    return (
        <div className="pointer-events-none absolute inset-x-0 top-[var(--canvas-topbar-offset)] z-[30] flex justify-center px-3">
            <section
                data-canvas-no-zoom
                className="pointer-events-auto w-[min(680px,calc(100vw-24px))] overflow-hidden rounded-2xl border backdrop-blur-2xl"
                style={surfaceStyle}
                aria-label="AI 自动延伸"
            >
                <header className="flex items-center justify-between gap-2 px-3.5 pt-3">
                    <div className="inline-flex min-w-0 items-center gap-2 text-sm font-semibold">
                        <WandSparkles className="size-4 shrink-0" style={{ color: theme.accent.primary }} />
                        <span>AI 自动延伸</span>
                        <span className="truncate text-xs font-normal opacity-45">说一句设定，模型直接拆节点、连线、写全提示词</span>
                    </div>
                    <button
                        type="button"
                        className="grid size-7 shrink-0 place-items-center rounded-full opacity-55 transition hover:bg-white/10 hover:opacity-100"
                        onClick={() => onOpenChange(false)}
                        aria-label="收起自动延伸"
                    >
                        <ChevronDown className="size-4 rotate-180" />
                    </button>
                </header>

                <div className="px-3.5 pb-3 pt-2">
                    <textarea
                        ref={inputRef}
                        value={idea}
                        onChange={(event) => setIdea(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                                event.preventDefault();
                                submit();
                            }
                            if (event.key === "Escape") onOpenChange(false);
                        }}
                        rows={3}
                        maxLength={2000}
                        placeholder={source === "continue" ? "接着当前画布往后写。可以直接留空，让 Agent 自己找末端继续；也可以给一个方向，例如：下一场写雨夜追车。" : "一句话、一个故事或一个人物，例如：一个送外卖的年轻人，在暴雨夜捡到一部能预知三分钟未来的手机。"}
                        className="thin-scrollbar w-full resize-none rounded-xl border bg-transparent px-3 py-2.5 text-sm leading-6 outline-none placeholder:opacity-40 focus:ring-1"
                        style={{ borderColor: theme.toolbar.border, caretColor: theme.accent.primary }}
                    />

                    <div className="mt-2 flex flex-wrap items-center gap-1.5">
                        <button
                            type="button"
                            className="rounded-full border px-2.5 py-1 text-xs transition"
                            style={{
                                borderColor: source === "blank" ? theme.accent.primary : theme.toolbar.border,
                                background: source === "blank" ? `color-mix(in srgb, ${theme.accent.primary} 14%, transparent)` : "transparent",
                            }}
                            onClick={() => setSource("blank")}
                        >
                            新开一条
                        </button>
                        <button
                            type="button"
                            className="rounded-full border px-2.5 py-1 text-xs transition"
                            style={{
                                borderColor: source === "continue" ? theme.accent.primary : theme.toolbar.border,
                                background: source === "continue" ? `color-mix(in srgb, ${theme.accent.primary} 14%, transparent)` : "transparent",
                            }}
                            onClick={() => setSource("continue")}
                        >
                            接着画布写
                        </button>
                        <span className="mx-1 h-4 w-px" style={{ background: theme.toolbar.border }} />
                        {KIND_OPTIONS.map((option) => {
                            const Icon = option.icon;
                            const active = kind === option.value;
                            return (
                                <button
                                    key={option.value}
                                    type="button"
                                    className="inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition"
                                    style={{
                                        borderColor: active ? theme.accent.primary : theme.toolbar.border,
                                        background: active ? `color-mix(in srgb, ${theme.accent.primary} 14%, transparent)` : "transparent",
                                    }}
                                    onClick={() => setKind(option.value)}
                                >
                                    <Icon className="size-3" />
                                    {option.label}
                                </button>
                            );
                        })}
                    </div>

                    <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
                        <label className="inline-flex items-center gap-2 text-xs opacity-65">
                            <span>深度</span>
                            <select
                                value={depth}
                                onChange={(event) => setDepth(event.target.value as ExtendDepth)}
                                className="rounded-md border bg-transparent px-2 py-1 text-xs outline-none"
                                style={{ borderColor: theme.toolbar.border, color: "inherit" }}
                            >
                                {Object.entries(DEPTH_LABEL).map(([value, label]) => (
                                    <option key={value} value={value} style={{ color: "#111" }}>
                                        {label}
                                    </option>
                                ))}
                            </select>
                        </label>
                        <button
                            type="button"
                            className="inline-flex h-9 items-center gap-1.5 rounded-lg px-3.5 text-sm font-semibold transition disabled:cursor-not-allowed disabled:opacity-35"
                            style={{ background: theme.accent.primary, color: theme.accent.onPrimary }}
                            disabled={working || (!idea.trim() && source === "blank")}
                            onClick={() => void submit()}
                        >
                            {working ? <LoaderCircle className="size-3.5 animate-spin" /> : null}
                            {working ? "正在拆解并建节点…" : "开始延伸"}
                            {working ? null : <CornerDownLeft className="size-3.5" />}
                        </button>
                    </div>
                    {error ? <p className="mt-2 text-xs text-red-400">{error}</p> : null}
                </div>
            </section>
        </div>
    );
}
