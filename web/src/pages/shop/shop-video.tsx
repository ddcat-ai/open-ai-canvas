import { LayoutGroup, motion, useReducedMotion } from "motion/react";
import { takeHotLaunch } from "./hot-launch";
import { useEffect, useState, useRef } from "react";
import { useLocation, useNavigate } from "react-router";

import { useEcommerceVideo } from "@/pages/ecommerce/video/use-ecommerce-video";
import { FeatureGlyph, KIND_DETAILS, KindGlyph } from "@/pages/ecommerce/video/video-glyphs";
import { REPLACE_KINDS, type ReplaceKind } from "@/pages/ecommerce/video/video-kinds";
import { EcommerceVideoResults } from "@/pages/ecommerce/video/video-results";
import type { EcommerceWorkRemix } from "@/services/api/canvas-templates";
import "@/pages/ecommerce/composer.css";
import "@/pages/ecommerce/output-gallery.css";
import "@/pages/ecommerce/video/ecommerce-video.css";
import { ResizablePanes } from "./resizable-panes";
import { VIDEO_KIND_COVERS } from "./shop-covers";
import { ShopVideoComposer } from "./shop-video-composer";
import { ShopVideoPending } from "./shop-video-pending";
import "./shop-video.css";
import "./script/script.css";

type Item = { id: ReplaceKind | "dance"; title: string; description: string; comingSoon?: boolean };

/** 视频复刻：左侧列出本站真实可用的复刻功能（各类替换 + 跳舞复刻），中间是该功能的素材与参数，右侧是生成历史。 */
export default function ShopVideo() {
    const state = useEcommerceVideo();
    const reduced = useReducedMotion();
    const location = useLocation();
    const navigate = useNavigate();

    const appliedRender = useRef<typeof state | null>(null);
    const pending = useRef<{ work: EcommerceWorkRemix; started: number; loaded: boolean } | null>(null);
    // 剧本创作会把视频功能切到 viral；回到复刻页时切回复刻。
    useEffect(() => {
        if (state.feature === "viral") state.setFeature("replace");
    }, [state.feature, state.setFeature]);
    // 首页 / 作品页带过来的入口：指定功能、做同款素材或提示词。
    useEffect(() => {
        const incoming = location.state as { hotLaunch?: string; videoFeature?: unknown; workRemix?: EcommerceWorkRemix; workPrompt?: unknown } | null;
        if (!incoming) return;
        if (incoming.hotLaunch) {
            const work = takeHotLaunch(incoming.hotLaunch);
            if (work) pending.current = { work, started: Date.now(), loaded: false };
        }
        if (incoming.videoFeature === "dance" || incoming.videoFeature === "replace") state.setFeature(incoming.videoFeature);
        if (incoming.videoFeature === "viral") {
            navigate("/shop/script", { replace: true });
            return;
        }
        if (incoming.workRemix?.materials?.length) state.applyWorkRemix(incoming.workRemix);
        else if (typeof incoming.workPrompt === "string" && incoming.workPrompt.trim()) state.setNotes(incoming.workPrompt.slice(0, 6000));
        navigate(location.pathname + location.search, { replace: true, state: null });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [location.key]);

    useEffect(() => {
        const task = pending.current;
        if (!task) return;
        if (Date.now() - task.started > 60000) {
            pending.current = null;
            return;
        }
        if (!state.draftHydrated || state.publicConfigLoading || !state.publicConfig || !state.config) return;
        const { work } = task;
        if (!task.loaded) {
            if (!state.applyWorkRemix(work)) {
                pending.current = null;
                return;
            }
            appliedRender.current = state;
            task.loaded = true;
            return;
        }
        if (appliedRender.current === state) return;
        appliedRender.current = null;
        const ref = work.materials.find((v) => v.category === "reference_video");
        const images = work.materials.filter((v) => v.category === "product_image");
        if (
            state.kind !== work.replaceMode ||
            state.feature !== "replace" ||
            state.notes !== work.prompt ||
            state.video?.resourceId !== ref?.resourceId ||
            state.images.length !== images.length ||
            images.some((v, i) => v.resourceId !== state.images[i]?.resourceId)
        ) {
            pending.current = null;
            return;
        }
        if (state.missing === "正在估算积分" || !state.selectedModel || state.submitting) return;
        pending.current = null;
        void state.generate();
    }, [state]);
    const items: Item[] = [
        ...REPLACE_KINDS.filter((kind) => !state.disabledKinds.includes(kind.id)).map((kind) => ({
            id: kind.id,
            title: KIND_DETAILS[kind.id]?.title || kind.label,
            description: KIND_DETAILS[kind.id]?.description || kind.materialHint,
            comingSoon: kind.comingSoon,
        })),
        ...(state.disabledKinds.includes("dance") ? [] : [{ id: "dance" as const, title: "跳舞复刻", description: "参考视频里的动作和音乐，换成你的人物" }]),
    ];
    const activeId = state.feature === "dance" ? "dance" : state.kind;
    const active = items.find((item) => item.id === activeId) || items[0];
    const pick = (id: Item["id"]) => {
        if (items.find((item) => item.id === id)?.comingSoon) return;
        if (id === "dance") state.setFeature("dance");
        else {
            state.setFeature("replace");
            state.setKind(id);
        }
    };
    // 点了生成就在右栏最前面放一张视频等待卡，直到项目建好、出现真正的生成中卡片。
    const [submittedAt, setSubmittedAt] = useState(0);
    useEffect(() => {
        setSubmittedAt(state.submitting ? Date.now() : 0);
    }, [state.submitting]);
    const running = state.projects.filter((project) => ["analyzing", "generating", "composing"].includes(project.status)).length;

    return (
        <>
            <ResizablePanes
                storageKey="shop-video"
                className="sp-page ss-page sv-page ms-scope"
                defaults={{ left: 268, right: 360 }}
                rightLimits={{ min: 260, max: Number.POSITIVE_INFINITY }}
                centerMin={400}
                left={
                    <nav className="ss-nav" aria-label="视频复刻功能">
                        <div className="ss-nav-group">
                            <h3>参考做同款</h3>
                            <LayoutGroup id="sv-nav">
                                {items.map((item) => (
                                    <button
                                        key={item.id}
                                        type="button"
                                        className="ss-nav-item"
                                        data-coming-soon={item.comingSoon || undefined}
                                        title={item.comingSoon ? "功能暂未开放，敬请期待" : undefined}
                                        data-active={(!item.comingSoon && item.id === active?.id) || undefined}
                                        onClick={() => pick(item.id)}
                                        disabled={state.submitting || item.comingSoon}
                                    >
                                        {!item.comingSoon && item.id === active?.id ? <motion.span layoutId="sv-nav-active" className="ss-nav-active" transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 480, damping: 38 }} /> : null}
                                        {VIDEO_KIND_COVERS[item.id] ? (
                                            <span className="sv-cover">
                                                <img src={VIDEO_KIND_COVERS[item.id]} alt="" loading="lazy" decoding="async" />
                                            </span>
                                        ) : (
                                            <span className={`sv-glyph ecv-glyph-tile ${item.id === "dance" ? "is-dance" : `is-kind is-${item.id}`}`}>{item.id === "dance" ? <FeatureGlyph id="dance" /> : <KindGlyph id={item.id} />}</span>
                                        )}
                                        <span className="ss-nav-copy">
                                            <strong>{item.title}</strong>
                                            <small>{item.comingSoon ? "敬请期待" : item.description}</small>
                                        </span>
                                    </button>
                                ))}
                            </LayoutGroup>
                        </div>
                    </nav>
                }
                center={
                    <main className="ss-center sv-center svx">
                        <div className="svx-stage">
                            <motion.div
                                key={active?.id}
                                className="svx-hero"
                                initial={reduced ? false : { opacity: 0, y: 10, filter: "blur(4px)" }}
                                animate={{ opacity: 1, y: 0, filter: "blur(0px)" }}
                                transition={{ duration: 0.4, ease: [0.22, 1, 0.36, 1] }}
                            >
                                {active && VIDEO_KIND_COVERS[active.id] ? (
                                    <span className="svx-hero-cover">
                                        <img src={VIDEO_KIND_COVERS[active.id]} alt="" />
                                    </span>
                                ) : null}
                                <span hidden={Boolean(active && VIDEO_KIND_COVERS[active.id])} className={`svx-hero-icon sv-glyph ecv-glyph-tile ${active?.id === "dance" ? "is-dance" : `is-kind is-${active?.id}`}`}>
                                    {active?.id === "dance" ? <FeatureGlyph id="dance" /> : active ? <KindGlyph id={active.id as ReplaceKind} /> : null}
                                </span>
                                <small>看中一条视频，照着做</small>
                                <h2>{active?.title}</h2>
                                <p>{active?.comingSoon ? "功能暂未开放，敬请期待" : active?.description}</p>
                                {running ? <span className="sv-running">{running} 个生成中</span> : null}
                            </motion.div>
                        </div>
                        <div className="svx-dock" hidden={active?.comingSoon}>
                            <ShopVideoComposer state={state} showMaterialLibraryShortcuts={false} />
                        </div>
                    </main>
                }
                right={
                    <aside className="ss-history" aria-label="生成历史">
                        <EcommerceVideoResults state={state} pending={submittedAt ? <ShopVideoPending ratio={state.ratio} since={submittedAt} label="视频生成中" phrases={["上传素材", "登记参考视频", "AI 正在理解原片", "准备逐段生成"]} /> : null} />
                    </aside>
                }
            />
        </>
    );
}
