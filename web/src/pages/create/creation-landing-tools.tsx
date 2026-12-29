import { lazy, Suspense, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { ArrowUpRight, Clapperboard, FileSearch, Image, Layers, Megaphone, MessageSquareText, Package, ScanLine, Scissors, Search, TrendingUp, Video } from "lucide-react";
import { Button } from "antd";
import { useTranslation } from "react-i18next";

import { useWorkspaceCommands, workspaceSearchShortcut } from "@/components/layout/workspace-top-bar-extension";
import { Kbd } from "@/components/ui/base/kbd";
import { AppModal } from "@/components/ui/product/app-modal";
import { allCreationPresets, editingTool, recommended, shortcutPresets, toolCoverPosition, videoTools, type Preset } from "@/constant/creation-presets";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import type { CanvasTool } from "@/lib/creation/canvas-tools";
import { resolveCreationTool, toolHint } from "@/lib/creation/tool-destination";
import { mediaParseQuery } from "@/services/api/media-parse";
import { trackSiteTrafficAction } from "@/services/site-traffic";
import { useUserStore } from "@/stores/use-user-store";

const CanvasToolPicker = lazy(() => import("./canvas-tool-picker").then(({ CanvasToolPicker }) => ({ default: CanvasToolPicker })));
const modeIcons = { image: Image, text: MessageSquareText, video: Video };
const shortcutIcons = {
    product: Package,
    detail: Layers,
    research: TrendingUp,
    remix: Clapperboard,
    breakdown: ScanLine,
    analysis: FileSearch,
    marketing: Megaphone,
};
const shortcutKeys = Object.keys(shortcutPresets) as (keyof typeof shortcutPresets)[];

export type LandingChange = Preset | { mode: Preset["mode"]; prompt?: undefined; title?: undefined };

export function CreationPromptChoice({ change, canAppend, showReferenceWarning, onCancel, onApply }: { change: LandingChange; canAppend: boolean; showReferenceWarning: boolean; onCancel: () => void; onApply: (append: boolean) => void }) {
    const { t } = useTranslation();
    const mode = t(`create.mode.${change.mode}`);
    const title = change.prompt !== undefined ? t("create.landing.usePrompt", { title: change.title, mode }) : t("create.landing.switchMode", { mode });
    return (
        <AppModal
            open
            centered
            title={title}
            onCancel={onCancel}
            width={480}
            footer={
                <div className="flex flex-wrap justify-end gap-2">
                    <Button type="text" onClick={onCancel}>
                        {t("common.cancel")}
                    </Button>
                    {canAppend && <Button onClick={() => onApply(false)}>{t("create.landing.replace")}</Button>}
                    <Button type="primary" onClick={() => onApply(canAppend)}>
                        {canAppend ? t("create.landing.append") : t("common.confirm")}
                    </Button>
                </div>
            }
        >
            {change.prompt && <p className="max-h-[36dvh] overflow-y-auto rounded-lg bg-foreground/5 p-3 text-sm leading-relaxed whitespace-pre-wrap break-words">{change.prompt}</p>}
            {showReferenceWarning && <p className="mt-3 text-sm text-foreground/75">{t("create.landing.referenceWarning", { mode })}</p>}
        </AppModal>
    );
}

export function CreationLandingTools({ hidden, onPick }: { hidden: boolean; onPick: (change: LandingChange) => void }) {
    const [video, setVideo] = useState(false);
    const { t } = useTranslation();
    const features = useUserStore((state) => state.features);
    const userId = useUserStore((state) => state.user?.id);
    const { data: parser } = useQuery(mediaParseQuery);
    const showParser = Boolean(parser?.enabled && parser.home);
    const { openAuth } = useAuthEntry();
    const navigate = useNavigate();
    const [picker, setPicker] = useState<{ title: string; tool: CanvasTool; owner: string }>();
    const pick = useRef(onPick);
    useLayoutEffect(() => {
        pick.current = onPick;
    }, [onPick]);

    const action = useCallback(
        (item: Preset) => {
            const target = resolveCreationTool(item.title, features, Boolean(parser?.enabled));
            const run = () => {
                if (target.kind === "prompt" || target.kind === "composer") {
                    pick.current(target.kind === "composer" ? { mode: item.mode } : item);
                } else if (!userId) {
                    openAuth({ preferDialog: true, next: target.kind === "page" ? target.to : "/" });
                } else if (target.kind === "page") {
                    if (target.to.startsWith("/ecommerce")) trackSiteTrafficAction("open_ecommerce");
                    navigate(target.to);
                } else if (target.kind === "canvas") {
                    setPicker({ title: item.title, tool: target.action, owner: userId });
                }
            };
            return { target, run, hint: toolHint(item.title, target) };
        },
        [features, parser?.enabled, navigate, openAuth, userId],
    );

    const commands = useMemo(
        () =>
            allCreationPresets
                .filter((item) => item !== shortcutPresets.analysis || parser?.enabled)
                .map((item) => {
                    const { target, run } = action(item);
                    return { id: "create-" + item.title, title: item.title, icon: modeIcons[item.mode], hint: target.label, run };
                }),
        [action, parser?.enabled],
    );
    const openPalette = useWorkspaceCommands(commands);

    return (
        <section className="creation-landing-tools" aria-label={t("create.landing.tools")} hidden={hidden}>
            <div className="creation-quick-tools">
                {shortcutKeys.map((key) => {
                    const useCut = key === "analysis" && !showParser;
                    const item = useCut ? editingTool : shortcutPresets[key];
                    const Icon = useCut ? Scissors : shortcutIcons[key];
                    const { target, run, hint } = action(item);
                    return (
                        <button key={key} type="button" title={hint} aria-description={hint} onClick={run}>
                            <Icon aria-hidden />
                            {item.title}
                            {key === "product" && target.kind === "page" && <ArrowUpRight className="creation-open-page" aria-hidden />}
                        </button>
                    );
                })}
                <button type="button" className="creation-all-tools" aria-haspopup="dialog" onClick={openPalette} aria-keyshortcuts="Control+k Meta+k">
                    <Search aria-hidden />
                    {t("create.landing.allTools")}
                    <Kbd aria-hidden>{workspaceSearchShortcut}</Kbd>
                </button>
            </div>
            <div className="creation-tool-tabs" role="group" aria-label={t("create.landing.tools")}>
                <button type="button" aria-pressed={!video} onClick={() => setVideo(false)}>
                    {t("create.studio.tools")}
                </button>
                <button type="button" aria-pressed={video} onClick={() => setVideo(true)}>
                    {t("create.studio.video")}
                </button>
            </div>
            <div className="creation-tool-grid">
                {(video ? videoTools : recommended).map((item, index) => {
                    const { target, run, hint } = action(item);
                    return (
                        <button key={item.title} type="button" className={index < 2 ? "is-featured" : undefined} title={hint} aria-description={hint} onClick={run}>
                            <span className="creation-tool-image" aria-hidden="true" style={{ backgroundPosition: toolCoverPosition(item.cover) }} />
                            <span className="creation-tool-copy">
                                <strong>{item.title}</strong>
                                <span>{target.kind === "prompt" ? `模板 · ${item.hint}` : item.hint}</span>
                            </span>
                        </button>
                    );
                })}
            </div>
            {picker && picker.owner === userId && (
                <Suspense fallback={null}>
                    <CanvasToolPicker title={picker.title} tool={picker.tool} onClose={() => setPicker(undefined)} />
                </Suspense>
            )}
        </section>
    );
}
