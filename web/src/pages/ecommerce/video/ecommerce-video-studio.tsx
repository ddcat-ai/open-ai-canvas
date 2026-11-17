import { useEffect, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";

import { SegmentedControl } from "@/components/ui/base/segmented-control/segmented-control";

import { useEcommerceVideo } from "./use-ecommerce-video";
import { EcommerceVideoComposer } from "./video-composer";
import { EcommerceVideoResults } from "./video-results";
import "./ecommerce-video.css";
import ViralVideoStudio from "./viral-video-studio";

export default function EcommerceVideoStudio({ kindSwitch, hidden = false }: { kindSwitch: ReactNode; hidden?: boolean }) {
    const [mode, setMode] = useState<"viral" | "replace">("viral");
    const modeSwitch = (
        <div className="ecv-mode-switch">
            <SegmentedControl<"viral" | "replace">
                block
                ariaLabel="商品视频创作模式"
                value={mode}
                onChange={setMode}
                options={[
                    { value: "viral", label: "爆款策划" },
                    { value: "replace", label: "视频替换" },
                ]}
            />
        </div>
    );
    return (
        <>
            <ViralVideoStudio kindSwitch={kindSwitch} modeSwitch={modeSwitch} hidden={hidden || mode !== "viral"} />
            <ReplacementVideoStudio kindSwitch={kindSwitch} modeSwitch={modeSwitch} hidden={hidden || mode !== "replace"} />
        </>
    );
}

/** 替换入口维持原有参考视频、生成及作品逻辑。 */
function ReplacementVideoStudio({ kindSwitch, modeSwitch, hidden = false }: { kindSwitch: ReactNode; modeSwitch: ReactNode; hidden?: boolean }) {
    const { t } = useTranslation();
    const state = useEcommerceVideo();
    const location = useLocation();
    const navigate = useNavigate();
    useEffect(() => {
        const incoming = (location.state as { workPrompt?: unknown } | null)?.workPrompt;
        if (typeof incoming !== "string" || !incoming.trim()) return;
        state.setNotes(incoming.slice(0, 6000));
        navigate(location.pathname + location.search, { replace: true, state: null });
    }, [location.key]);
    const [mobileView, setMobileView] = useState<"create" | "works">("create");
    const running = state.projects.filter((project) => ["analyzing", "generating", "composing"].includes(project.status)).length;
    return (
        <div className="ecs-shell ecv-shell" data-mobile-view={mobileView} style={hidden ? { display: "none" } : undefined} aria-hidden={hidden || undefined}>
            <div className="ecs-mobile-tabs">
                <SegmentedControl<"create" | "works">
                    block
                    ariaLabel={t("ecommerceVideo.studio.switchLabel")}
                    value={mobileView}
                    onChange={setMobileView}
                    options={[
                        { value: "create", label: t("ecommerceVideo.studio.create") },
                        { value: "works", label: running ? t("ecommerceVideo.studio.worksRunning", { count: running }) : t("ecommerceVideo.studio.works") },
                    ]}
                />
            </div>
            <aside className="ecs-composer" aria-label={t("ecommerceVideo.studio.composerLabel")}>
                <header className="ecs-composer-head">
                    {kindSwitch}
                    {modeSwitch}
                </header>
                <EcommerceVideoComposer state={state} />
            </aside>
            <EcommerceVideoResults state={state} />
        </div>
    );
}
