import { App } from "antd";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { ArrowUp, Check, Pencil, Plus, RefreshCw, Trash2, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { CreditStar } from "@/components/ui/credit-star";
import { Select } from "@/components/ui/base/select";
import { ReferencePromptTextarea } from "@/components/ui/reference-prompt-textarea";
import { resourceFileUrl } from "@/services/api/resources";
import type { ViralInsight, ViralProductClarity, ViralScript } from "@/services/api/viral-plan";
import type { EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { formatClock } from "@/pages/ecommerce/video/video-editors";
import { EMPTY_INSIGHT, VIRAL_CONTENT_TYPES, VIRAL_FILMING_METHODS, VIRAL_LANGUAGES, VIRAL_MAX_ANSWERS, VIRAL_VIDEO_STYLES, parseViralScriptEdit, viralInsightGuessed, viralInsightText, viralScriptEditText } from "@/pages/ecommerce/video/viral-plan-model";
import { creditsLabel, ScriptBody, useScriptCreditsQuote, useViralMedia } from "@/pages/ecommerce/video/viral-script-panel";
import { DurationTrack, ScriptModelButton, ScriptSpecButton } from "./script-spec";
import { SCRIPT_FORMATS, type ScriptFormat } from "../script-formats";
import { ScriptProgress } from "./script-progress";
import { DRAMA_COMMERCE_FORMAT, dramaStyle } from "./drama-styles";
import { ScriptCreativeDirection } from "./script-creative-direction";

export const BRAIN_NAME = "灵犀中枢";

function Credits({ value }: { value: number | null | undefined }) {
    if (!value) return null;
    return (
        <span className="ss-credits">
            <CreditStar className="size-3.5" aria-hidden />
            {creditsLabel(value)}
        </span>
    );
}

/** 脚本写好后逐行“打”出来：每一行用遮罩从左到右显露，依次错开。 */
function RevealScript({ script, media, animate }: { script: ViralScript; media: ReturnType<typeof useViralMedia>["images"]; animate: boolean }) {
    const root = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        if (!animate || !root.current) return;
        const nodes = root.current.querySelectorAll<HTMLElement>("h4, p, li, summary, button.vp-fold-head");
        nodes.forEach((node, index) => {
            node.style.animationDelay = `${Math.min(index * 70, 6000)}ms`;
            node.classList.add("ss-reveal-line");
        });
    }, [animate, script.id]);
    return (
        <div ref={root} className="ss-script-body">
            <ScriptBody script={script} media={media} />
        </div>
    );
}

/** tagged：展示时去掉来源标签；用户改过的条目不再带标签，后端按用户确认的事实处理。 */
function EditableList({ label, values, onChange, tagged = false }: { label: string; values: string[]; onChange: (values: string[]) => void; tagged?: boolean }) {
    return (
        <div className="ss-list">
            <h5>{label}</h5>
            {values.map((value, index) => (
                <div key={index} className="ss-list-row">
                    <input value={tagged ? viralInsightText(value) : value} maxLength={200} aria-label={`${label} ${index + 1}`} onChange={(event) => onChange(values.map((item, i) => (i === index ? event.target.value : item)))} />
                    <button type="button" aria-label={`删除${label}`} onClick={() => onChange(values.filter((_, i) => i !== index))}>
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            <button type="button" className="ss-list-add" aria-label={`添加${label}`} onClick={() => onChange([...values, ""].slice(0, 30))}>
                <Plus className="size-4" />
            </button>
        </div>
    );
}

function Chips({ options, value, onChange }: { options: readonly string[]; value: string; onChange: (value: string) => void }) {
    return (
        <div className="ss-chips">
            {options.map((item) => (
                <button key={item} type="button" data-active={item === value || undefined} onClick={() => onChange(item)}>
                    {item}
                </button>
            ))}
        </div>
    );
}

function ReferenceVideoAnalysis({ p }: { p: ViralPlan }) {
    const analysis = p.project?.analysis;
    const referenceAsset = p.project?.assets.find((asset) => asset.category === "reference_video");
    const reference = p.analysis?.reference;
    if (!p.fresh || !reference || !referenceAsset || !analysis?.videos?.some((video) => video.assetId === referenceAsset.id)) return null;

    const rhythm = [...new Set([analysis.summary?.rhythm, analysis.summary?.editingPace].filter(Boolean))].join("；");
    const fields = [
        ["视觉风格", analysis.summary?.style],
        ["光线", reference.sceneLighting],
        ["剪辑节奏", rhythm],
    ].filter(([, value]) => value?.trim());
    const shots = reference.shots || [];
    return (
        <section className="ss-reference-video" aria-labelledby="ss-reference-video-heading">
            <h4 id="ss-reference-video-heading">参考视频分析</h4>
            {fields.length ? (
                <dl>
                    {fields.map(([label, value]) => (
                        <div key={label}>
                            <dt>{label}</dt>
                            <dd>{value}</dd>
                        </div>
                    ))}
                </dl>
            ) : null}
            {shots.length ? (
                <details>
                    <summary>镜头拆解 · {shots.length} 个</summary>
                    <ol>
                        {shots.map((shot, index) => {
                            const description = [shot.shotSize, shot.camera, shot.composition, shot.action].filter(Boolean).join(" · ");
                            return (
                                <li key={`${shot.startMs}-${index}`}>
                                    <strong>
                                        {formatClock(shot.startMs)}–{formatClock(shot.endMs)}
                                    </strong>
                                    {description ? <p>{description}</p> : null}
                                </li>
                            );
                        })}
                    </ol>
                </details>
            ) : null}
        </section>
    );
}

/** 每条脚本开头说明它怎么讲商品，用户不读完分镜也能判断能不能用。 */
function ProductClarityNote({ clarity }: { clarity?: ViralProductClarity }) {
    const rows = clarity
        ? (
              [
                  ["是什么", clarity.identity],
                  ["怎么用", clarity.usage],
                  ["卖点", clarity.proof],
              ] as const
          ).filter(([, value]) => value.trim())
        : [];
    if (!rows.length) return null;
    return (
        <dl className="ss-clarity" aria-label="这条脚本怎么讲商品">
            {rows.map(([label, value]) => (
                <div key={label}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                </div>
            ))}
        </dl>
    );
}

/** AI 看懂的商品：默认只给一句话结论和用法，用户看一眼确认；认错了再展开修改。 */
function ProductCard({ p, insight, format }: { p: ViralPlan; insight: ViralInsight; format: ScriptFormat }) {
    const drama = format.id === DRAMA_COMMERCE_FORMAT;
    const named = Boolean(insight.name.trim());
    const [editing, setEditing] = useState(!named);
    const steps = insight.usageSteps.filter((step) => viralInsightText(step).trim());
    const plots = insight.scenarios.filter((item) => item.trim()).slice(0, 3);
    const questions = insight.unknowns.filter((item) => item.trim()).slice(0, VIRAL_MAX_ANSWERS);
    const answers = p.options.answers || {};
    const answer = (question: string, value: string) => {
        const next = { ...answers, [question]: value };
        if (!value) delete next[question];
        p.patch({ answers: next });
    };
    return (
        <section className="ss-product-card" aria-labelledby="ss-product-card-heading">
            <div className="ss-product-head">
                <h4 id="ss-product-card-heading">AI 看懂的商品</h4>
                <button type="button" className="ss-ghost" aria-expanded={editing} onClick={() => setEditing((value) => !value)}>
                    {editing ? "收起" : "不对，改一下"}
                </button>
            </div>
            {editing ? (
                <div className="ss-product-edit">
                    {!named ? <p className="ss-banner">没认出要卖的商品。填个名称和用法，脚本会更准。</p> : null}
                    <div className="ss-insight-grid">
                        <label>
                            <h5>商品名称</h5>
                            <input value={insight.name} maxLength={60} placeholder="例如：保温杯" onChange={(event) => p.patchInsight({ name: event.target.value })} />
                        </label>
                        <label>
                            <h5>它是做什么的</h5>
                            <input value={insight.identity} maxLength={200} placeholder="例如：按压开盖、单手能喝的通勤水杯" onChange={(event) => p.patchInsight({ identity: event.target.value })} />
                        </label>
                        <EditableList tagged label="怎么用（按顺序）" values={insight.usageSteps} onChange={(usageSteps) => p.patchInsight({ usageSteps })} />
                        <EditableList label="最想让人记住的卖点" values={insight.sellingPoints} onChange={(sellingPoints) => p.patchInsight({ sellingPoints })} />
                        {drama ? <EditableList label="推荐剧情" values={insight.scenarios} onChange={(scenarios) => p.patchInsight({ scenarios })} /> : null}
                    </div>
                    <details className="ss-product-more">
                        <summary>更多细节</summary>
                        <div className="ss-insight-grid">
                            <label>
                                <h5>商品类目</h5>
                                <input value={insight.category} maxLength={60} placeholder="例如：家居日用" onChange={(event) => p.patchInsight({ category: event.target.value })} />
                            </label>
                            <label>
                                <h5>解决的问题</h5>
                                <input value={insight.problem} maxLength={200} placeholder="例如：通勤路上单手喝水不方便" onChange={(event) => p.patchInsight({ problem: event.target.value })} />
                            </label>
                            <EditableList label="产品特性" values={insight.features} onChange={(features) => p.patchInsight({ features })} />
                            <EditableList tagged label="卖点怎么拍出来" values={insight.proofPlan} onChange={(proofPlan) => p.patchInsight({ proofPlan })} />
                            <EditableList label="目标人群" values={insight.audience} onChange={(audience) => p.patchInsight({ audience })} />
                            {drama ? null : <EditableList label="使用场景" values={insight.scenarios} onChange={(scenarios) => p.patchInsight({ scenarios })} />}
                        </div>
                    </details>
                </div>
            ) : (
                <div className="ss-product-summary">
                    <p>
                        <strong>{insight.name}</strong>
                        {insight.identity ? `：${insight.identity}` : ""}
                    </p>
                    {steps.length ? (
                        <ol aria-label="使用方法">
                            {steps.map((step, index) => (
                                <li key={index}>
                                    {viralInsightText(step)}
                                    {viralInsightGuessed(step) ? <em>AI 推测</em> : null}
                                </li>
                            ))}
                        </ol>
                    ) : null}
                    {drama && plots.length ? (
                        <div className="ss-product-plots">
                            <span>推荐剧情{dramaStyle(p.options.dramaStyle)?.label ? ` · ${dramaStyle(p.options.dramaStyle)?.label}` : ""}</span>
                            <ul>
                                {plots.map((plot, index) => (
                                    <li key={index}>{plot}</li>
                                ))}
                            </ul>
                        </div>
                    ) : null}
                </div>
            )}
            {questions.length ? (
                <div className="ss-product-questions">
                    <p>有 {questions.length} 处看不准，知道的话答一下，不答也能写，AI 会避开这些细节：</p>
                    {questions.map((question) => (
                        <label key={question}>
                            <span>{question}</span>
                            <input value={answers[question] || ""} maxLength={200} placeholder="选填" onChange={(event) => answer(question, event.target.value)} />
                        </label>
                    ))}
                </div>
            ) : null}
        </section>
    );
}

function RecognizeResult({ p, format }: { p: ViralPlan; format: ScriptFormat }) {
    const [platformOpen, setPlatformOpen] = useState(false);
    const materials = p.analysis?.materials || [];
    const media = useViralMedia(p);
    const references = [...media.images, ...media.voices];
    const insight: ViralInsight = p.insight || EMPTY_INSIGHT;
    const aiMatch = p.options.autoMatch ?? format.id !== "free";
    const percent = p.max > 4 ? ((p.seconds - 4) / (p.max - 4)) * 100 : 100;
    const language = p.options.displayOnly ? "无口播" : p.options.language;
    return (
        <fieldset className="ss-result" disabled={p.running} aria-label="识别结果与写法设定">
            <ProductCard p={p} insight={insight} format={format} />
            <section>
                <details className="ss-materials-fold">
                    <summary>素材画面描述 · {materials.length} 张（一般不用改）</summary>
                    {materials.map((m) => (
                        <div key={m.resourceId} className="ss-material">
                            <img src={resourceFileUrl(m.resourceId)} alt={m.name} loading="lazy" />
                            <ReferencePromptTextarea
                                materials={references}
                                value={p.options.descriptions?.[m.resourceId] ?? m.description}
                                maxLength={1000}
                                onChange={(value) => p.patch({ descriptions: { ...(p.options.descriptions || {}), [m.resourceId]: value } })}
                                aria-label={`${m.name} 画面描述`}
                            />
                        </div>
                    ))}
                </details>
            </section>
            <ReferenceVideoAnalysis p={p} />
            <ScriptCreativeDirection p={p} />
            <section>
                <h4>写法设定</h4>
                <div className="ss-setting-grid">
                    <div>
                        <h5>成片时长</h5>
                        <div className="ss-duration-head">
                            <strong>{p.seconds} 秒</strong>
                            <small>按这个时长分镜，超过单段上限会分段接力</small>
                        </div>
                        <DurationTrack value={p.seconds} max={p.max} percent={percent} onChange={p.setSeconds} />
                        <div className="ss-track-ends">
                            <span>4 秒</span>
                            <span>{p.max} 秒</span>
                        </div>
                    </div>
                    <div>
                        <h5>口播语言</h5>
                        <Chips options={[...VIRAL_LANGUAGES, "无口播"]} value={language} onChange={(value) => (value === "无口播" ? p.patch({ displayOnly: true }) : p.patch({ displayOnly: false, language: value }))} />
                    </div>
                </div>
            </section>
            <section>
                <h4>补充说明</h4>
                <ReferencePromptTextarea className="ss-supplement" materials={references} value={p.options.supplement} maxLength={2000} placeholder="想强调的开头、卖点、节奏都可以写（选填）" onChange={(supplement) => p.patch({ supplement })} />
            </section>
            {format.id !== "free" ? (
                <section className="ss-match">
                    <div className="ss-match-head">
                        <div>
                            <strong>AI 智能匹配</strong>
                            <small>内容类型、拍摄方式、视频风格交给 AI 按商品与「{format.label}」判断</small>
                        </div>
                        <button
                            type="button"
                            role="switch"
                            aria-label="AI 智能匹配"
                            aria-checked={aiMatch}
                            className="ss-switch"
                            data-on={aiMatch || undefined}
                            onClick={() => p.patch(aiMatch ? { autoMatch: false, contentType: format.contentType, filmingMethod: format.filmingMethod, videoStyle: format.videoStyle } : { autoMatch: true })}
                        >
                            <i />
                        </button>
                    </div>
                    <AnimatePresence initial={false}>
                        {!aiMatch ? (
                            <motion.div className="ss-match-body" initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} exit={{ height: 0, opacity: 0 }}>
                                <h5>内容类型</h5>
                                <Chips options={VIRAL_CONTENT_TYPES} value={p.options.contentType || "智能匹配"} onChange={(contentType) => p.patch({ contentType })} />
                                <h5>拍摄方式</h5>
                                <Chips options={VIRAL_FILMING_METHODS} value={p.options.filmingMethod || "智能匹配"} onChange={(filmingMethod) => p.patch({ filmingMethod })} />
                                <h5>视频风格</h5>
                                <Chips options={VIRAL_VIDEO_STYLES} value={p.options.videoStyle || "不限定"} onChange={(videoStyle) => p.patch({ videoStyle })} />
                            </motion.div>
                        ) : null}
                    </AnimatePresence>
                </section>
            ) : null}
            <section className="ss-match">
                <div className="ss-match-head">
                    <div>
                        <strong>字幕与画面文字</strong>
                        <small>{p.options.subtitles ? "根据产品、提示词与风格设计字体、配色和排版" : "关闭后不添加字幕、标题或卖点花字"}</small>
                    </div>
                    <button
                        type="button"
                        role="switch"
                        aria-label="字幕与画面文字"
                        aria-checked={p.options.subtitles}
                        className="ss-switch"
                        data-on={p.options.subtitles || undefined}
                        onClick={() => p.patch({ subtitles: !p.options.subtitles, textOverlays: !p.options.subtitles, subtitleStyle: "auto", subtitleFont: "auto" })}
                    >
                        <i />
                    </button>
                </div>
            </section>
            <section className="ss-platform">
                <label htmlFor="ss-platform">投放平台</label>
                <Select
                    id="ss-platform"
                    ariaLabel="投放平台"
                    appearance="field"
                    className="ss-platform-select"
                    classNames={{ popup: { root: "ms-scope ss-platform-menu" } }}
                    value={p.options.platform || ""}
                    disabled={p.running}
                    open={platformOpen}
                    onOpenChange={setPlatformOpen}
                    onInputKeyDown={(event) => {
                        if (event.key === "Escape" && platformOpen) {
                            event.stopPropagation();
                            setPlatformOpen(false);
                        }
                    }}
                    onChange={(platform) => p.patch({ platform })}
                    options={Object.entries({ "": "从补充说明识别", 抖音: "抖音", 小红书: "小红书", 快手: "快手", 视频号: "视频号", bilibili: "哔哩哔哩", tiktok: "TikTok", youtube: "YouTube Shorts", instagram: "Instagram Reels" }).map(
                        ([value, label]) => ({ value, label }),
                    )}
                />
            </section>
        </fieldset>
    );
}

/** 等待动画：发光的玻璃球缓慢呼吸旋转，下方文字逐字流光。 */
function Orb({ title, detail }: { title: string; detail: string }) {
    return (
        <div className="ss-wait">
            <div className="ss-orb" aria-hidden>
                <i />
                <i />
                <i />
            </div>
            <strong className="ss-shimmer">{title}</strong>
            <small>{detail}</small>
        </div>
    );
}

export type BrainView = 1 | 2;

/** 灵犀中枢：识别素材 → 写法设定与商品洞察 → 构思脚本（逐行打字）→ 选脚本生成视频。关掉后状态保留，从输入框按钮回来。 */
export function ScriptBrainModal({
    open,
    onClose,
    state,
    p,
    format,
    view,
    setView,
    onGenerate,
}: {
    open: boolean;
    onClose: () => void;
    state: EcommerceVideoState;
    p: ViralPlan;
    format: ScriptFormat;
    view: BrainView;
    setView: (view: BrainView) => void;
    onGenerate: () => void;
}) {
    const { modal } = App.useApp();
    const reduced = useReducedMotion();
    const media = useViralMedia(p);
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState("");
    const [editError, setEditError] = useState("");
    const [saving, setSaving] = useState(false);
    const [revealId, setRevealId] = useState("");
    const wasScripting = useRef(false);
    const scriptFee = (state.publicConfig?.viralScriptCredits || 0) * p.options.count;
    const recognitionFailed = !p.analysis && !p.running && Boolean(p.error || p.project?.error);
    const needsRecognition = !p.analysis || !p.fresh;
    const selected = p.selected;
    const selectedBatch = p.batches.find((batch) => batch.scripts.some((script) => script.id === selected?.id));
    const selectedInputs = selectedBatch?.inputs;
    const quote = useScriptCreditsQuote(state, p);

    // 脚本刚写完时只给新脚本做一次逐行显露动画。
    useEffect(() => {
        if (p.scriptRunning) wasScripting.current = true;
        else if (wasScripting.current && selected) {
            wasScripting.current = false;
            setRevealId(selected.id);
        }
    }, [p.scriptRunning, selected]);
    useEffect(() => {
        setEditing(false);
        setEditError("");
    }, [selected?.id]);

    const leaveEditor = (action: () => void) => {
        if (saving) return;
        if (editing) {
            modal.confirm({ title: "放弃未保存的修改？", okText: "放弃修改", cancelText: "继续编辑", onOk: () => (setEditing(false), action()) });
            return;
        }
        action();
    };
    const close = () => leaveEditor(onClose);
    const writeScript = () => {
        if (p.running) return;
        leaveEditor(() => {
            setView(2);
            void p.run("script", {
                mode: "studio",
                autoMatch: p.options.autoMatch ?? format.id !== "free",
                // Use a fast draft plus the independent genre/content review.
                deepThinking: false,
            });
        });
    };
    const save = async () => {
        if (!selected) return;
        try {
            const script = parseViralScriptEdit(draft, selected.id, selected.seconds);
            setSaving(true);
            const ok = await p.saveScript(script);
            if (ok) setEditing(false);
        } catch (error) {
            setEditError(error instanceof Error ? error.message : "请检查分镜文案");
        } finally {
            setSaving(false);
        }
    };

    const step1Done = Boolean(p.analysis && p.fresh);
    const step2Done = Boolean(selected) && !p.scriptRunning;
    const imagesForList = p.images;
    const uploadingImages = imagesForList.filter((image) => !image.resourceId && !image.error);
    const failedImages = imagesForList.filter((image) => image.error);
    const recognitionHint = failedImages.length ? `上传失败：${failedImages[0].error}。请返回调整素材。` : uploadingImages.length ? `还有 ${uploadingImages.length} 张图片上传中，完成后可开始识别` : p.missing || "素材已就绪，点击下方「开始识别」";
    useEffect(() => {
        if (!open) return;
        const previous = document.activeElement;
        const onEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape" && !event.defaultPrevented && !editing && !saving) onClose();
        };
        window.addEventListener("keydown", onEscape);
        return () => {
            window.removeEventListener("keydown", onEscape);
            if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
        };
    }, [open, editing, saving]);

    if (typeof document === "undefined") return null;
    return createPortal(
        <AnimatePresence>
            {open ? (
                <motion.div className="ss-brain-backdrop ms-scope" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
                    <motion.div
                        className="ss-brain"
                        role="dialog"
                        aria-label={BRAIN_NAME}
                        initial={reduced ? false : { opacity: 0, y: 24, scale: 0.96 }}
                        animate={{ opacity: 1, y: 0, scale: 1 }}
                        exit={{ opacity: 0, y: 12, scale: 0.98 }}
                        transition={{ duration: 0.32, ease: [0.22, 1, 0.36, 1] }}
                    >
                        <aside className="ss-brain-side">
                            <div className="ss-brain-brand">
                                <span className="ss-brain-mark" aria-hidden />
                                {BRAIN_NAME}
                            </div>
                            <p className="ss-brain-tagline">AI 先看懂你的商品，再写剧本</p>
                            <ol className="ss-brain-steps">
                                <li>
                                    <button type="button" data-active={view === 1 || undefined} data-done={step1Done || undefined} disabled={saving} onClick={() => view !== 1 && leaveEditor(() => setView(1))}>
                                        <span>{step1Done ? <Check className="size-3.5" /> : 1}</span>
                                        看懂商品
                                    </button>
                                </li>
                                <li>
                                    <button type="button" data-active={view === 2 || undefined} data-done={step2Done || undefined} disabled={saving || (!p.scripts.length && !p.scriptRunning)} onClick={() => view !== 2 && leaveEditor(() => setView(2))}>
                                        <span>{step2Done && view !== 2 ? <Check className="size-3.5" /> : 2}</span>
                                        选脚本 · 生成视频
                                    </button>
                                </li>
                            </ol>
                            <div className="ss-brain-assets">
                                <strong>识别用的素材</strong>
                                <div>
                                    {imagesForList.slice(0, 8).map((image) => (
                                        <img key={image.id} src={image.previewUrl || (image.resourceId ? resourceFileUrl(image.resourceId) : undefined)} alt={image.name} title={image.error || (!image.resourceId ? "上传中" : image.name)} />
                                    ))}
                                </div>
                                <small>
                                    {imagesForList.length} 张图{p.voices.length ? ` · ${p.voices.length} 段音色` : ""}
                                    {uploadingImages.length ? ` · ${uploadingImages.length} 张上传中` : ""}
                                    {failedImages.length ? ` · ${failedImages.length} 张上传失败` : ""}
                                    {state.video?.resourceId ? " · 1 条参考视频" : ""}
                                </small>
                            </div>
                        </aside>
                        <section className="ss-brain-main">
                            <header>
                                <h2>{view === 1 ? "看懂商品" : "选脚本 · 生成视频"}</h2>
                                <button type="button" className="ss-icon-btn" aria-label="关闭" disabled={saving} onClick={close}>
                                    <X className="size-4" />
                                </button>
                            </header>
                            <div className="ss-brain-scroll" data-canvas-wheel-scroll>
                                {p.modelLockIssue && !p.running ? (
                                    <div className="ss-banner" role="status">
                                        {p.modelLockIssue}
                                        <button
                                            type="button"
                                            className="ss-ghost"
                                            disabled={saving || Boolean(p.missing)}
                                            onClick={() =>
                                                leaveEditor(() => {
                                                    setView(1);
                                                    void p.run("recognize", { mode: "studio", format: format.id === "free" ? "" : format.id, scene: format.scene });
                                                })
                                            }
                                        >
                                            重新分析素材
                                        </button>
                                    </div>
                                ) : null}
                                {view === 1 ? (
                                    p.recognizing ? (
                                        <ScriptProgress p={p} />
                                    ) : p.analysis ? (
                                        <RecognizeResult p={p} format={format} />
                                    ) : recognitionFailed ? null : (
                                        <Orb title={failedImages.length ? "图片上传失败" : uploadingImages.length ? "图片上传中" : imagesForList.length ? "准备识别" : "还没有图片素材"} detail={recognitionHint} />
                                    )
                                ) : (
                                    <div className="ss-scripts">
                                        {p.scriptRunning ? <ScriptProgress p={p} /> : null}
                                        {!p.scriptRunning && selected ? (
                                            <>
                                                {selectedBatch && selectedBatch.scripts.length > 1 ? (
                                                    <div className="ss-script-tabs">
                                                        {selectedBatch.scripts.map((script, index) => (
                                                            <button
                                                                key={script.id}
                                                                type="button"
                                                                disabled={saving}
                                                                data-active={script.id === selected.id || undefined}
                                                                onClick={() => script.id !== selected.id && leaveEditor(() => p.setSelectedId(script.id))}
                                                            >
                                                                脚本 {index + 1}
                                                            </button>
                                                        ))}
                                                    </div>
                                                ) : null}
                                                <h4 className="ss-script-label">脚本</h4>
                                                {selectedInputs?.scene || selectedInputs?.platform ? (
                                                    <p className="ss-run-note">{[selectedInputs.scene, SCRIPT_FORMATS.find((item) => item.id === selectedInputs.format)?.label, selectedInputs.platform].filter(Boolean).join(" · ")}</p>
                                                ) : null}
                                                {selected.extendedSeconds && <p className="ss-run-note">已为对白补足时长，成片 {selected.seconds} 秒</p>}
                                                <ProductClarityNote clarity={selected.productClarity} />
                                                <article className="ss-script-card">
                                                    <header>
                                                        <span className="ss-radio" aria-hidden />
                                                        <div>
                                                            <strong>{selected.title || "候选脚本"}</strong>
                                                            {selected.hook ? <small>{selected.hook}</small> : null}
                                                        </div>
                                                    </header>
                                                    <div className="ss-script-tools">
                                                        <span>双击正文或点「编辑」修改</span>
                                                        {editing ? (
                                                            <span className="ss-script-edit-actions">
                                                                <button type="button" disabled={saving} onClick={() => setEditing(false)}>
                                                                    取消
                                                                </button>
                                                                <button type="button" className="is-primary" disabled={saving} onClick={() => void save()}>
                                                                    {saving ? "保存中" : "完成"}
                                                                </button>
                                                            </span>
                                                        ) : (
                                                            <button
                                                                type="button"
                                                                disabled={p.running}
                                                                onClick={() => {
                                                                    setDraft(viralScriptEditText(selected));
                                                                    setEditError("");
                                                                    setEditing(true);
                                                                }}
                                                            >
                                                                <Pencil className="size-3.5" /> 编辑
                                                            </button>
                                                        )}
                                                    </div>
                                                    {editing ? (
                                                        <>
                                                            <ReferencePromptTextarea
                                                                containerClassName="ss-script-editor-wrap"
                                                                className="ss-script-editor"
                                                                materials={[...media.images, ...media.voices]}
                                                                value={draft}
                                                                disabled={saving}
                                                                spellCheck={false}
                                                                onChange={setDraft}
                                                                aria-label="脚本文案"
                                                            />
                                                            {editError ? <p className="ss-error">{editError}</p> : null}
                                                        </>
                                                    ) : (
                                                        <div
                                                            onDoubleClick={() => {
                                                                if (p.running) return;
                                                                setDraft(viralScriptEditText(selected));
                                                                setEditing(true);
                                                            }}
                                                        >
                                                            <RevealScript script={selected} media={[...media.images, ...media.voices]} animate={revealId === selected.id && !reduced} />
                                                        </div>
                                                    )}
                                                </article>
                                            </>
                                        ) : null}
                                        {!p.scriptRunning && !selected && !p.error && !p.project?.error ? <Orb title="还没有脚本" detail="在「识别素材」中点「写脚本」开始" /> : null}
                                    </div>
                                )}
                                {p.error || p.project?.error ? (
                                    <p className="ss-error" role="alert">
                                        {p.error || p.project?.error}
                                    </p>
                                ) : null}
                            </div>
                            <footer className="ss-brain-foot">
                                {view === 1 ? (
                                    <>
                                        <span className="ss-foot-note">
                                            {p.recognizing
                                                ? "识别大约需要 20–60 秒，可以先关掉弹窗，识别完回来看"
                                                : p.scriptRunning
                                                  ? "正在按当前设定写脚本，完成后可继续调整"
                                                  : recognitionFailed
                                                    ? "可重新识别，或关闭弹窗调整素材与设置"
                                                    : needsRecognition
                                                      ? recognitionHint
                                                      : "识别结果和设置都可以改，写脚本时按改后的提交"}
                                        </span>
                                        {needsRecognition && p.missing && !p.running ? (
                                            <button type="button" className="ss-ghost" onClick={close}>
                                                调整素材
                                            </button>
                                        ) : null}
                                        <button
                                            type="button"
                                            className="ss-primary"
                                            data-pulse={p.recognizing || undefined}
                                            disabled={saving || p.running || Boolean(p.missing)}
                                            title={p.missing || undefined}
                                            onClick={() => (needsRecognition ? void p.run("recognize", { mode: "studio", format: format.id === "free" ? "" : format.id, scene: format.scene }) : writeScript())}
                                        >
                                            {p.recognizing ? (
                                                <span className="ss-bar-loader" aria-hidden="true" />
                                            ) : (
                                                <>
                                                    <Credits value={needsRecognition ? state.publicConfig?.viralRecognizeCredits || 0 : scriptFee} />
                                                    {needsRecognition ? (recognitionFailed || p.analysis ? "重新识别" : "开始识别") : "写脚本"} <ArrowUp className="size-4" />
                                                </>
                                            )}
                                        </button>
                                    </>
                                ) : p.scriptRunning ? (
                                    <>
                                        <span className="ss-foot-note">正在构思并检查脚本，可以先关闭弹窗，完成后回来查看</span>
                                        <button type="button" className="ss-primary" data-pulse disabled aria-label="正在写脚本">
                                            <span className="ss-bar-loader" aria-hidden="true" />
                                        </button>
                                    </>
                                ) : (
                                    <>
                                        <ScriptModelButton state={state} p={p} />
                                        <ScriptSpecButton state={state} p={p} />
                                        <span className="ss-foot-gap" />
                                        <button type="button" className="ss-ghost" disabled={saving || p.running || !p.fresh || Boolean(p.missing)} onClick={writeScript}>
                                            <RefreshCw className="size-3.5" /> 重新写
                                            <Credits value={scriptFee} />
                                        </button>
                                        <button type="button" className="ss-primary" disabled={!selected || !p.fresh || p.running || editing} onClick={onGenerate}>
                                            <Credits value={quote.credits} />
                                            生成 <ArrowUp className="size-4" />
                                        </button>
                                    </>
                                )}
                            </footer>
                        </section>
                    </motion.div>
                </motion.div>
            ) : null}
        </AnimatePresence>,
        document.body,
    );
}

export function BrainButtonLabel({ p }: { p: ViralPlan }): ReactNode {
    if (p.recognizing) return "识别中…";
    if (p.scriptRunning) return "正在写脚本…";
    if (p.scripts.length && p.fresh) return `回到${BRAIN_NAME} · 脚本已就绪`;
    if (p.analysis && p.fresh) return `回到${BRAIN_NAME}`;
    return BRAIN_NAME;
}
