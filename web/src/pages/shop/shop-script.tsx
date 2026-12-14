import { App } from "antd";
import { AnimatePresence, LayoutGroup, motion, useReducedMotion } from "motion/react";
import { ArrowUpRight, Check, ChevronDown, Clapperboard, FileText, Plus, RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useUserStore } from "@/stores/use-user-store";

import { useEcommerceVideo } from "@/pages/ecommerce/video/use-ecommerce-video";
import { useViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { EcommerceVideoResults } from "@/pages/ecommerce/video/video-results";
import "@/pages/ecommerce/composer.css";
import "@/pages/ecommerce/output-gallery.css";
import "@/pages/ecommerce/video/ecommerce-video.css";
import "@/pages/ecommerce/video/viral-plan.css";
import { ScriptPop } from "./script/script-spec";
import { ScriptDrafts, useScriptDrafts } from "./script/script-drafts";
import { ScriptProgress } from "./script/script-progress";
import { ResizablePanes } from "./resizable-panes";
import { SCRIPT_FORMAT_GROUPS, SCRIPT_FORMATS, scriptFormat, type ScriptFormat, type ScriptFormatId } from "./script-formats";
import { ScriptComposer } from "./script/script-composer";
import { applyStudioChoicePrompt, StudioTemplateGallery, useStudioCatalog } from "./script/script-studio-catalog";
import { DRAMA_COMMERCE_FORMAT, dramaExamples, dramaStyle } from "./script/drama-styles";
import { SCRIPT_FORMAT_COVERS } from "./shop-covers";
import "./script/script.css";

const FORMAT_KEY = "meiye.shop.script.format";
function readFormat(): ScriptFormatId {
    try {
        return scriptFormat(window.localStorage.getItem(FORMAT_KEY) || "free").id;
    } catch {
        return "free";
    }
}

function FormatTile({ format, size = 36 }: { format: ScriptFormat; size?: number }) {
    const cover = SCRIPT_FORMAT_COVERS[format.id];
    if (cover)
        return (
            <span className="ss-tile ss-tile-photo" style={{ width: size, height: size, ["--tile-ring" as string]: format.tone[0] }} aria-hidden>
                <img src={cover} alt="" loading="lazy" decoding="async" />
            </span>
        );
    return (
        <span className="ss-tile" style={{ width: size, height: size, background: `linear-gradient(135deg, ${format.tone[0]}, ${format.tone[1]})` }} aria-hidden>
            {format.glyph}
        </span>
    );
}

/** 剧本创作：左侧选创作功能，中间写想法 + 上传素材，「灵犀中枢」识别商品并写脚本，右侧是生成历史。 */
export default function ShopScript() {
    const user = useUserStore((state) => state.user?.id || "");
    return <ShopScriptWorkspace key={user} />;
}

function ShopScriptWorkspace() {
    const { message } = App.useApp();
    const reduced = useReducedMotion();
    const state = useEcommerceVideo({ draftNamespace: "script" });
    const p = useViralPlan(state, true);
    const [formatId, setFormatId] = useState<ScriptFormatId>(readFormat);
    const [composerKey, setComposerKey] = useState(0);
    const [switching, setSwitching] = useState(false);
    const drafts = useScriptDrafts(state.refreshProjects);
    const format = scriptFormat(p.options.format ?? formatId);
    const studioCatalog = useStudioCatalog(format.id === "free");
    const isDramaCommerce = format.id === DRAMA_COMMERCE_FORMAT;
    const selectedDramaStyle = dramaStyle(p.options.dramaStyle);
    const examples = isDramaCommerce ? dramaExamples(p.options.dramaStyle) : format.examples.map((text) => ({ text, style: "" }));
    const exampleKey = `${format.id}:${p.options.dramaStyle || ""}`;
    const [exampleGroup, setExampleGroup] = useState({ key: "", page: 0 });
    const examplePage = exampleGroup.key === exampleKey ? exampleGroup.page : 0;
    const examplePageCount = Math.ceil(examples.length / 3);
    const visibleExamples = examples.slice(examplePage * 3, examplePage * 3 + 3);

    // 剧本创作就是爆款策划：进入页面时把视频功能切到 viral。
    useEffect(() => {
        if (state.feature !== "viral") state.setFeature("viral");
    }, [state.feature, state.setFeature]);
    // 还原草稿的类型，允许新会话延续上次选择。
    useEffect(() => {
        try {
            window.localStorage.setItem(FORMAT_KEY, format.id);
        } catch {
            /* 不记住选择也能用 */
        }
        if (p.hydrating || p.running) return;
        const id = format.id === "free" ? "" : format.id;
        if (p.options.format !== id || p.options.scene !== format.scene) p.patch({ format: id, scene: format.scene });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [format.id, p.hydrating, p.running, p.options.format, p.options.scene]);

    const textarea = useRef<HTMLTextAreaElement>(null);
    const activeDraft = p.project?.id;
    const stage = p.project?.stage;
    const directSession = p.options.mode === "direct";
    const directRunning = directSession && p.running;
    const directError = directSession ? p.project?.error || p.error : "";
    const directSubmitted = directSession && stage === "已提交视频";
    const { refetch } = drafts;
    useEffect(() => {
        if (activeDraft) void refetch();
    }, [activeDraft, stage, refetch]);
    const busy = switching || p.busy || p.hydrating || state.linkBusy || state.video?.uploading === true || state.images.some((image) => !image.resourceId && !image.error);
    const saveCurrent = async () => {
        if (p.running || !(p.project || p.options.supplement.trim() || p.options.dramaStyle || state.productName.trim() || p.images.length || p.voices.length || state.video)) return true;
        if (await p.run("draft")) return true;
        message.error("草稿保存失败，可以重试");
        return false;
    };
    const switchDraft = async (id?: string) => {
        if (busy || (id === activeDraft && id)) return false;
        setSwitching(true);
        try {
            if (!(await saveCurrent())) return false;
            if (id) {
                if (!(await p.openProject(id))) return false;
            } else {
                state.reset();
                p.resetDraft({ format: format.id === "free" ? "" : format.id, scene: format.scene, autoMatch: format.id !== "free" });
            }
            setComposerKey((value) => value + 1);
            void refetch();
            return true;
        } finally {
            setSwitching(false);
        }
    };
    const chooseFormat = (item: ScriptFormat) => {
        if (item.id === format.id) return;
        setFormatId(item.id);
        p.patch({
            format: item.id === "free" ? "" : item.id,
            dramaStyle: item.id === DRAMA_COMMERCE_FORMAT ? (state.video ? "reference" : "custom") : "",
            creativeBrief: undefined,
            conflictResolution: "",
            scene: item.scene,
            autoMatch: item.id !== "free",
            contentType: "智能匹配",
            filmingMethod: "智能匹配",
            videoStyle: "不限定",
        });
    };

    return (
        <>
            <ResizablePanes
                storageKey="shop-script"
                className="sp-page ss-page ss-script-page ms-scope"
                defaults={{ left: 268, right: 340 }}
                rightLimits={{ min: 260, max: Number.POSITIVE_INFINITY }}
                centerMin={400}
                left={
                    <nav className="ss-nav" aria-label="创作功能">
                        <LayoutGroup id="ss-nav">
                            {SCRIPT_FORMAT_GROUPS.map((group) => (
                                <div key={group || "top"} className="ss-nav-group">
                                    {group ? <h3>{group}</h3> : null}
                                    {SCRIPT_FORMATS.filter((item) => item.group === group).map((item) => (
                                        <button key={item.id} type="button" className="ss-nav-item" aria-pressed={item.id === format.id} data-active={item.id === format.id || undefined} onClick={() => chooseFormat(item)} disabled={busy || p.running}>
                                            {item.id === format.id ? <motion.span layoutId="ss-nav-active" className="ss-nav-active" transition={reduced ? { duration: 0 } : { type: "spring", stiffness: 480, damping: 38 }} /> : null}
                                            <FormatTile format={item} />
                                            <span className="ss-nav-copy">
                                                <strong>{item.label}</strong>
                                                <small>{item.tagline}</small>
                                            </span>
                                        </button>
                                    ))}
                                </div>
                            ))}
                        </LayoutGroup>
                    </nav>
                }
                center={
                    <main className="ss-center" data-drama={isDramaCommerce || undefined}>
                        <header className="ss-center-head">
                            <ScriptPop
                                placement="bottom"
                                trigger={(open, toggle) => (
                                    <button type="button" className="ss-format-pill" data-open={open || undefined} aria-expanded={open} aria-label="切换创作类型" onClick={toggle} disabled={busy || p.running}>
                                        <FormatTile format={format} size={32} />
                                        <span>
                                            <strong>{format.label}</strong>
                                            <small>{format.tagline}</small>
                                        </span>
                                        <ChevronDown className="ss-caret size-4" />
                                    </button>
                                )}
                            >
                                {(close) => (
                                    <div className="ss-format-menu">
                                        {SCRIPT_FORMATS.map((item) => (
                                            <button key={item.id} type="button" data-active={item.id === format.id || undefined} onClick={() => (chooseFormat(item), close())}>
                                                <FormatTile format={item} size={26} />
                                                <span>{item.label}</span>
                                                {item.id === format.id ? <Check className="size-3.5" /> : null}
                                            </button>
                                        ))}
                                    </div>
                                )}
                            </ScriptPop>
                            <div className="ss-draft-actions">
                                <ScriptDrafts
                                    drafts={drafts}
                                    current={activeDraft}
                                    busy={busy || p.running}
                                    onOpen={switchDraft}
                                    onDelete={async (id) => {
                                        await p.removeProject(id);
                                        if (id === activeDraft) setComposerKey((value) => value + 1);
                                    }}
                                />
                                <button type="button" className="ss-new" disabled={busy} onClick={() => void switchDraft()}>
                                    <Plus className="size-3.5" /> 新建
                                </button>
                            </div>
                        </header>

                        <div className="ss-center-body" data-studio={format.id === "free" || undefined} data-session={directRunning || directSubmitted || Boolean(directError) || undefined}>
                            {directRunning ? (
                                <ScriptProgress key={activeDraft || composerKey} p={p} />
                            ) : directError ? (
                                <p role="alert" className="ss-error">
                                    {directError}
                                </p>
                            ) : directSubmitted ? (
                                <div role="status" className="ss-run-progress">
                                    <div className="ss-run-stage">
                                        <Check className="size-4" />
                                        <strong>已提交视频</strong>
                                    </div>
                                    <small className="ss-run-note">在视频作品查看生成进度，脚本可从灵犀中枢打开。</small>
                                </div>
                            ) : format.id === "free" ? (
                                <StudioTemplateGallery catalog={studioCatalog.data?.catalog} loading={studioCatalog.isPending} failed={studioCatalog.isError}
                                    onRetry={() => void studioCatalog.refetch()} selected={p.options.studioChoices?.template}
                                    onSelect={(template) => {
                                        if (p.running) return;
                                        const previous = p.options.studioChoices;
                                        const nextChoices = { ...previous, template: previous?.template === template ? undefined : template };
                                        const supplement = applyStudioChoicePrompt(p.options.supplement, previous, nextChoices, studioCatalog.data?.catalog, "template");
                                        p.patch({ studioChoices: nextChoices, supplement });
                                        requestAnimationFrame(() => textarea.current?.focus({ preventScroll: true }));
                                    }} />
                            ) : (
                                <AnimatePresence mode="wait">
                                    <motion.div key={exampleKey} className="ss-empty" initial={reduced ? false : { opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: reduced ? 0 : 0.15 }}>
                                        {isDramaCommerce ? (
                                            <div className="ss-drama-heading">
                                                <span className="ss-drama-icon" aria-hidden="true">
                                                    <Clapperboard className="size-5" />
                                                </span>
                                                <div>
                                                    <h2>{selectedDramaStyle ? `${selectedDramaStyle.label}，从一个小冲突开始` : format.headline}</h2>
                                                    <p className="ss-drama-intro">{selectedDramaStyle ? selectedDramaStyle.description : "选一条灵感，或写下你自己的故事"}</p>
                                                </div>
                                            </div>
                                        ) : (
                                            <>
                                                <span className="ss-empty-art" aria-hidden>
                                                    <FileText className="size-7" />
                                                    <i />
                                                </span>
                                                <h2>{format.headline}</h2>
                                            </>
                                        )}
                                        <div className="ss-example-heading">
                                            <span>从一个想法开始</span>
                                            {examplePageCount > 1 ? (
                                                <button type="button" className="ss-example-next" onClick={() => setExampleGroup({ key: exampleKey, page: (examplePage + 1) % examplePageCount })}>
                                                    <RefreshCw className="size-3.5" aria-hidden="true" />
                                                    换一组
                                                    <span className="ss-example-page" aria-label={`第 ${examplePage + 1} 组，共 ${examplePageCount} 组`}>
                                                        {examplePage + 1}/{examplePageCount}
                                                    </span>
                                                </button>
                                            ) : null}
                                        </div>
                                        <div className="ss-examples" aria-label="创作灵感">
                                            {visibleExamples.map((example) => (
                                                <button
                                                    key={example.text}
                                                    type="button"
                                                    data-input-modality={isDramaCommerce ? "keyboard" : undefined}
                                                    onClick={() => (p.patch({ supplement: example.text, ...(isDramaCommerce ? { dramaStyle: example.style } : {}) }), textarea.current?.focus())}
                                                >
                                                    <span className="ss-example-copy">
                                                        {isDramaCommerce && !selectedDramaStyle ? <strong className="ss-example-style">{dramaStyle(example.style)?.label}</strong> : null}
                                                        <span>{example.text}</span>
                                                    </span>
                                                    <ArrowUpRight className="ss-example-arrow size-4" aria-hidden="true" />
                                                </button>
                                            ))}
                                        </div>
                                    </motion.div>
                                </AnimatePresence>
                            )}
                        </div>

                        <ScriptComposer key={composerKey} state={state} p={p} format={format} textareaRef={textarea} studioCatalog={studioCatalog.data?.catalog} />
                    </main>
                }
                right={
                    <aside className="ss-history" aria-label="生成历史">
                        <EcommerceVideoResults state={state} emptyDescription="提交生成后，可在这里查看视频进度和成片。" />
                    </aside>
                }
            />
        </>
    );
}
