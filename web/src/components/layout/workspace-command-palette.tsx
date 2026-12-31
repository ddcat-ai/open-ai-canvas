import { Bot, Command, Home, Search, X } from "lucide-react";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useNavigate } from "react-router";

import { navigationTools } from "@/constant/navigation-tools";
import { AppModal } from "@/components/ui/product/app-modal";
import { Kbd } from "@/components/ui/base/kbd";
import { cn } from "@/lib/utils";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { useUserStore } from "@/stores/use-user-store";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { useTranslation } from "react-i18next";
import { usePageCommands, workspaceSearchShortcut, type WorkspaceCommand } from "./workspace-top-bar-extension";

type PaletteEntry = Omit<WorkspaceCommand, "run"> & {
    to?: string;
    run?: () => void;
};

/** 顶栏搜索 / ⌘K 命令面板：按功能开关过滤当前可用页面入口。 */
export function WorkspaceCommandPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
    const navigate = useNavigate();
    const features = useUserStore((state) => state.features);
    const canUseSkills = useSkillLibraryAccess();
    const [query, setQuery] = useState("");
    const [highlight, setHighlight] = useState(0);
    const [trigger] = useState(() => document.activeElement);
    const inputRef = useRef<HTMLInputElement>(null);
    const listId = useId();
    const resultsRef = useRef<HTMLDivElement>(null);
    const commands = usePageCommands();
    const { t, i18n } = useTranslation();
    const placeholder = t(commands.length ? "create.landing.searchTools" : "shell.palette.placeholder");
    const entries = useMemo<PaletteEntry[]>(() => {
        const toolEntry = (slug: string, to?: string): PaletteEntry => {
            const tool = navigationTools.find((item) => item.slug === slug);
            return { id: slug, title: tool ? t(tool.labelKey) : slug, icon: tool?.icon ?? Home, to };
        };
        return [
            ...commands,
            { id: "home", title: t("shell.palette.home"), icon: Home, to: "/" },
            ...(features.shortDramaEnabled ? [toolEntry("projects", "/projects")] : []),
            toolEntry("canvas", "/canvas"),
            ...(features.taskCenterEnabled ? [toolEntry("tasks", "/tasks")] : []),
            toolEntry("assets", "/assets"),
            ...(canUseSkills ? [toolEntry("skills", "/skills")] : []),
            ...(features.creditsEnabled ? [{ ...toolEntry("wallet"), run: () => openWorkspaceWallet() }] : []),
            toolEntry("settings", "/settings"),
            // 与 ⌘/Ctrl+J 相同：打开平台 Agent 面板。
            { id: "agent", title: t("shell.palette.agent"), icon: Bot, run: () => useGlobalAgentStore.getState().openAgent() },
        ];
    }, [commands, features, t, i18n.language, canUseSkills]);

    const filtered = useMemo(() => {
        const keyword = query.trim().toLowerCase();
        if (!keyword) return entries;
        return entries.filter((entry) => entry.title.toLowerCase().includes(keyword) || entry.hint?.toLowerCase().includes(keyword));
    }, [entries, query]);

    const activateEntry = (entry: PaletteEntry) => {
        onClose();
        if (entry.run) {
            entry.run();
            return;
        }
        if (entry.to) navigate(entry.to);
    };

    useLayoutEffect(() => {
        if (!open) return;
        const frame = window.requestAnimationFrame(() => inputRef.current?.focus());
        return () => {
            window.cancelAnimationFrame(frame);
            // 命令面板关闭时立即卸载，待弹窗焦点锁释放后再回到入口。
            window.requestAnimationFrame(() => {
                if (document.activeElement === document.body && trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true });
            });
        };
    }, [open, trigger]);

    useEffect(() => {
        setHighlight(0);
    }, [query, open]);

    useEffect(() => {
        resultsRef.current?.querySelectorAll("li")[highlight]?.scrollIntoView({ block: "nearest" });
    }, [highlight, query]);

    const onSearchKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        if (event.nativeEvent.isComposing || event.defaultPrevented) return;
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            const step = event.key === "ArrowDown" ? 1 : -1;
            setHighlight((index) => Math.max(0, Math.min(index + step, filtered.length - 1)));
        } else if (event.key === "Enter" && filtered[highlight]) {
            event.preventDefault();
            activateEntry(filtered[highlight]);
        }
    };

    return (
        <AppModal flush open={open} onCancel={onClose} title={null} aria-label={placeholder} closable={false} footer={null} width={576} style={{ top: "min(12dvh, 128px)" }}>
            <div className="bg-[var(--workspace-surface-strong)]">
                <div className="p-3 pb-2">
                    <div className="flex h-10 items-center gap-2 rounded-[var(--r-md)] border border-[var(--workspace-border)] bg-foreground/5 px-3 transition-colors hover:border-[var(--workspace-border-strong)] focus-within:border-[var(--workspace-border-strong)] focus-within:bg-foreground/[.06]">
                        <Search className="size-4 shrink-0 text-foreground/45" strokeWidth={1.6} />
                        <input
                            ref={inputRef}
                            role="combobox"
                            aria-label={placeholder}
                            aria-autocomplete="list"
                            aria-expanded={Boolean(filtered.length)}
                            aria-controls={filtered.length ? listId : undefined}
                            aria-activedescendant={filtered[highlight] ? `${listId}-${highlight}` : undefined}
                            onKeyDown={onSearchKeyDown}
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                            className="min-w-0 flex-1 bg-transparent text-[var(--fs-body)] outline-none placeholder:text-foreground/45"
                            placeholder={placeholder}
                        />
                        <Kbd aria-hidden className="hidden shrink-0 sm:inline-flex">
                            {workspaceSearchShortcut}
                        </Kbd>
                        <button type="button" onClick={onClose} className="ml-0.5 shrink-0 rounded-md p-1 text-foreground/50 transition-colors hover:bg-surface-hover hover:text-foreground" aria-label={t("shell.palette.close")}>
                            <X className="size-4" strokeWidth={1.6} />
                        </button>
                    </div>
                </div>

                <div ref={resultsRef} className="max-h-[min(20rem,55dvh)] overflow-y-auto p-2">
                    {filtered.length ? (
                        <ul id={listId} role="listbox" aria-label={placeholder} className="flex flex-col gap-0.5">
                            {filtered.map((entry, index) => {
                                const Icon = entry.icon;
                                return (
                                    <li key={entry.id} role="none">
                                        <button
                                            type="button"
                                            role="option"
                                            id={`${listId}-${index}`}
                                            aria-selected={index === highlight}
                                            tabIndex={-1}
                                            onMouseEnter={() => setHighlight(index)}
                                            onClick={() => activateEntry(entry)}
                                            className={cn("flex w-full items-center gap-2 rounded-[var(--r-sm)] px-3 py-2 text-left text-[var(--fs-body)] transition-colors", index === highlight ? "bg-surface-hover text-foreground" : "text-foreground/65")}
                                        >
                                            <Icon className={cn("size-4 shrink-0", index === highlight ? "text-foreground" : "text-foreground/55")} strokeWidth={1.6} />
                                            <span className="truncate">{entry.title}</span>
                                            {entry.hint && <span className="ml-auto text-[var(--fs-caption)] text-foreground/60">{entry.hint}</span>}
                                        </button>
                                    </li>
                                );
                            })}
                        </ul>
                    ) : (
                        <div role="status" className="flex flex-col items-center justify-center py-8">
                            <Command className="mb-2 size-6 text-foreground/30" strokeWidth={1.5} />
                            <p className="text-[var(--fs-caption)] font-medium text-foreground/55">{t("shell.palette.empty", { query })}</p>
                        </div>
                    )}
                </div>
            </div>
        </AppModal>
    );
}
