import { App } from "antd";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { ArrowUp, Check, Pencil, Play, Plus, RefreshCw, Trash2, X } from "lucide-react";
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { CreditStar } from "@/components/ui/credit-star";
import { Select } from "@/components/ui/base/select";
import { ReferencePromptTextarea } from "@/components/ui/reference-prompt-textarea";
import { resourceFileUrl } from "@/services/api/resources";
import type { StudioCatalog } from "@/services/api/studio-catalog";
import type { ViralInsight, ViralPlanOptions, ViralProductClarity, ViralProductEntryPace, ViralScript, ViralStudioStory, ViralStudioTimingPlan, ViralWebResearch } from "@/services/api/viral-plan";
import type { EcommerceVideoState } from "@/pages/ecommerce/video/use-ecommerce-video";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { formatClock } from "@/pages/ecommerce/video/video-editors";
import {
    EMPTY_INSIGHT,
    VIRAL_CONTENT_TYPES,
    VIRAL_FILMING_METHODS,
    VIRAL_LANGUAGES,
    VIRAL_MAX_ANSWERS,
    VIRAL_VIDEO_STYLES,
    normalizeViralProductEntryPace,
    parseStoryNote,
    storyNote,
    parseViralScriptEdit,
    viralInsightGuessed,
    viralInsightText,
    viralScriptEditText,
    viralStudioChoicesKey,
} from "@/pages/ecommerce/video/viral-plan-model";
import { creditsLabel, ScriptBody, useScriptCreditsQuote, useViralMedia } from "@/pages/ecommerce/video/viral-script-panel";
import { DurationTrack, ScriptModelButton, ScriptSpecButton } from "./script-spec";
import { SCRIPT_FORMATS, type ScriptFormat } from "../script-formats";
import { ScriptProgress } from "./script-progress";
import { DRAMA_COMMERCE_FORMAT, dramaStyle } from "./drama-styles";
import { ScriptCreativeDirection } from "./script-creative-direction";
import { applyStudioChoicePrompt, studioChoiceTags } from "./script-studio-prompt";

import { StudioAssetTasks } from "./script-studio-asset-tasks";

const StudioAssetsPanel = lazy(() => import("./script-studio-assets"));
const studioSteps = ["看懂商品", "写剧情", "生成资产", "分镜脚本"] as const;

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
function RevealScript({ script, media, animate, onEditShot }: { script: ViralScript; media: ReturnType<typeof useViralMedia>["images"]; animate: boolean; onEditShot?: (index: number) => void }) {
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
            <ScriptBody
                script={script}
                media={media}
                shotAction={
                    onEditShot &&
                    ((index) => (
                        <button type="button" className="ss-icon-btn" aria-label={`编辑第 ${index + 1} 镜`} onClick={() => onEditShot(index)}>
                            <Pencil className="size-3.5" />
                        </button>
                    ))
                }
            />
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

function RecognitionVideo({ state }: { state: EcommerceVideoState }) {
    const dialog = useRef<HTMLDialogElement>(null);
    const [playing, setPlaying] = useState(false);
    const video = state.video;
    if (!video) return null;
    const src = video.previewUrl || (video.resourceId ? resourceFileUrl(video.resourceId) : "");
    const start = (state.trim?.startMs || 0) / 1000;
    const end = (state.trim?.endMs || video.durationMs || 0) / 1000;
    const label = video.uploading ? "上传中" : end > start ? formatClock(Math.round((end - start) * 1000)).split(".")[0] : "视频";
    return (
        <>
            <button
                type="button"
                className="ss-reference-thumb"
                aria-label={"预览参考视频 " + video.name}
                title={video.name}
                disabled={!src}
                onClick={() => {
                    setPlaying(true);
                    dialog.current?.showModal();
                }}
            >
                {src && (
                    <video
                        key={src + start}
                        src={src}
                        muted
                        playsInline
                        preload="metadata"
                        onLoadedMetadata={(e) => {
                            const el = e.currentTarget;
                            if (Number.isFinite(el.duration)) el.currentTime = Math.min(start + 0.1, el.duration);
                        }}
                    />
                )}
                <Play size={14} fill="currentColor" />
                <span>{label}</span>
            </button>
            <dialog
                className="ss-reference-player"
                ref={dialog}
                aria-label="参考视频"
                onClose={() => setPlaying(false)}
                onKeyDown={(e) => {
                    if (e.key === "Escape") e.stopPropagation();
                }}
            >
                <button type="button" aria-label="关闭预览" onClick={() => dialog.current?.close()}>
                    <X size={18} />
                </button>
                {playing && (
                    <video
                        controls
                        playsInline
                        autoPlay
                        src={src}
                        onLoadedMetadata={(e) => {
                            e.currentTarget.currentTime = start;
                        }}
                        onTimeUpdate={(e) => {
                            const el = e.currentTarget;
                            if (end > start && el.currentTime >= end) {
                                el.pause();
                                el.currentTime = start;
                            } else if (el.currentTime < start) el.currentTime = start;
                        }}
                    />
                )}
            </dialog>
        </>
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
                            const description = [shot.shotSize, shot.camera, shot.composition, shot.action, shot.productDisplay].filter(Boolean).join(" · ");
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

const PRODUCT_ENTRY_PACES: readonly { value: ViralProductEntryPace; label: string; hint: string }[] = [
    { value: "", label: "AI 推荐", hint: "按爆款趋势与时长自动判定" },
    { value: "early", label: "前段快出 0–5s", hint: "先钩子停滑，5 秒内快速露品" },
    { value: "mid", label: "中段破局 6–15s", hint: "前 3 秒纯冲突/抽象，6–15 秒登场" },
    { value: "late", label: "后段反转 15s+", hint: "前段铺足悬念，后段高光反转露品" },
];

function RecognizeResult({ p, format, webSearchReady, guided = false, studioCatalog }: { p: ViralPlan; format: ScriptFormat; webSearchReady: boolean; guided?: boolean; studioCatalog?: StudioCatalog }) {
    const [platformOpen, setPlatformOpen] = useState(false);
    const materials = p.analysis?.materials || [];
    const media = useViralMedia(p);
    const references = [...media.images, ...media.voices];
    const insight: ViralInsight = p.insight || EMPTY_INSIGHT;
    const aiMatch = p.options.autoMatch ?? format.id !== "free";
    const webSearch = p.options.webSearch === true;
    const percent = p.max > 4 ? ((p.seconds - 4) / (p.max - 4)) * 100 : 100;
    const language = p.options.displayOnly ? "无口播" : p.options.language;
    const pickedChoices = guided ? studioChoiceTags(p.options.studioChoices, studioCatalog) : [];
    const studioChoicesStale = Boolean(guided && p.analysis && !p.fresh && p.analysis.studioChoices !== undefined && viralStudioChoicesKey(p.analysis.studioChoices) !== viralStudioChoicesKey(p.options.studioChoices));
    const selectedTemplateEntry = guided && p.options.studioChoices?.template ? studioCatalog?.creatives.find((entry) => entry.id === p.options.studioChoices?.template) : undefined;
    const recommendWebSearch = Boolean(
        webSearchReady && !webSearch && guided && selectedTemplateEntry && (selectedTemplateEntry.category === "抖音爆款" || selectedTemplateEntry.category === "剧情广告" || selectedTemplateEntry.featuredFor?.includes("抖音爆款")),
    );
    return (
        <fieldset className="ss-result" disabled={p.running} aria-label="识别结果与写法设定">
            {studioChoicesStale ? <p className="ss-banner">已选创作模板或选项已更新，点击下方「重新识别」同步创作方向。</p> : null}
            <ProductCard p={p} insight={insight} format={format} />
            {pickedChoices.length > 0 ? (
                <section className="ss-studio-picked" aria-label="已选创作模板与选项">
                    <h4>已选创作模板与选项</h4>
                    <div className="ss-studio-picked-list">
                        {pickedChoices.map((tag) => (
                            <span key={tag.key} className="ss-studio-template-chip">
                                <span>
                                    {tag.prefix}：{tag.label}
                                </span>
                                <button
                                    type="button"
                                    aria-label={`移除${tag.prefix} ${tag.label}`}
                                    disabled={p.running}
                                    onClick={() => {
                                        const previous = p.options.studioChoices;
                                        const nextChoices = { ...previous, [tag.key]: undefined };
                                        if (tag.key === "template" || tag.key === "creative" || tag.key === "skill") {
                                            const supplement = applyStudioChoicePrompt(p.options.supplement, previous, nextChoices, studioCatalog, tag.key);
                                            p.patch({ studioChoices: nextChoices, supplement });
                                        } else {
                                            p.patch({ studioChoices: nextChoices });
                                        }
                                    }}
                                >
                                    <X className="size-3" aria-hidden />
                                </button>
                            </span>
                        ))}
                    </div>
                </section>
            ) : null}
            <section className="ss-match">
                <div className="ss-match-head">
                    <div>
                        <strong className="ss-match-title">
                            联网搜索
                            {recommendWebSearch ? <span className="ss-match-rec">推荐开启</span> : null}
                        </strong>
                        <small id="ss-web-search-hint">
                            {webSearchReady ? (guided ? "开启后检索抖音等平台近期爆款、黄金三秒与抽象/反转分镜，自动分析产品最佳出场时段" : "写脚本前检索近期平台爆款与黄金三秒分镜，分析产品最佳出场时段") : "联网搜索暂不可用，可以直接写脚本"}
                        </small>
                    </div>
                    <button
                        type="button"
                        role="switch"
                        aria-label="联网搜索"
                        aria-describedby="ss-web-search-hint"
                        aria-checked={webSearch}
                        disabled={!webSearchReady && !webSearch}
                        className="ss-switch"
                        data-on={webSearch || undefined}
                        onClick={() => p.patch({ webSearch: !webSearch })}
                    >
                        <i />
                    </button>
                </div>
            </section>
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
            {!guided && (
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
            )}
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

function StudioTimingPlan({ plan }: { plan?: ViralStudioTimingPlan }) {
    if (!plan) return null;
    const rows = [
        ["黄金三秒策略", plan.golden3sStrategy],
        ["出场时机分析", plan.productEntryReason],
        ["近期爆款与分镜观察", plan.trendInsights],
    ].filter((entry): entry is [string, string] => Boolean(entry[1]?.trim()));
    if (!plan.productEntryWindow?.trim() && !rows.length) return null;
    return (
        <article className="ss-studio-timing" aria-label="黄金三秒与产品出场策略">
            <div className="ss-studio-timing-head">
                <small>爆款节奏与出场策略</small>
                {plan.productEntryWindow?.trim() ? <span className="ss-studio-timing-badge">产品最佳出场：{plan.productEntryWindow}</span> : null}
            </div>
            {rows.length ? (
                <dl className="ss-studio-timing-grid">
                    {rows.map(([label, value]) => (
                        <div key={label}>
                            <dt>{label}</dt>
                            <dd>{value}</dd>
                        </div>
                    ))}
                </dl>
            ) : null}
        </article>
    );
}

function StudioResearch({ research, lessons }: { research?: ViralWebResearch; lessons?: string[] | null }) {
    if (!research) return null;
    if (research.status !== "found" || !research.sources?.length) {
        return <p className="ss-run-note">本次按平台爆款规律、商品信息和知识库分析黄金三秒与出场时段。{research.status === "empty" ? "未找到近 30 天有日期的公开案例。" : "联网搜索暂未返回结果。"}</p>;
    }
    return (
        <details className="ss-web-research">
            <summary>近期爆款联网参考 · {research.sources.length} 条</summary>
            {research.queries?.length ? <p className="ss-web-queries">检索关键词：{research.queries.join(" ｜ ")}</p> : null}
            <ul>
                {research.sources.map((source, index) => (
                    <li key={source.url}>
                        <a href={source.url} target="_blank" rel="noopener noreferrer">
                            {source.title}
                        </a>
                        <small>{[source.site, source.publishTime.slice(0, 10)].filter(Boolean).join(" · ")}</small>
                        {lessons?.[index] && (
                            <p className="ss-case-lesson">
                                <strong>{source.summary?.startsWith("视频画面") ? "视频参考" : "文字参考"}</strong> · {lessons[index]}
                            </p>
                        )}
                    </li>
                ))}
            </ul>
        </details>
    );
}

export type BrainView = 1 | 2 | 3 | 4;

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
    studioCatalog,
}: {
    open: boolean;
    onClose: () => void;
    state: EcommerceVideoState;
    p: ViralPlan;
    format: ScriptFormat;
    view: BrainView;
    setView: (view: BrainView) => void;
    onGenerate: () => void;
    studioCatalog?: StudioCatalog;
}) {
    const { modal } = App.useApp();
    const reduced = useReducedMotion();
    const media = useViralMedia(p);
    const guided = state.workspace === "script" && format.id === "free";
    const [assetBusy, setAssetBusy] = useState(false);
    const [paceDraft, setPaceDraft] = useState<ViralProductEntryPace>(normalizeViralProductEntryPace(p.story?.productEntryPace ?? p.options.productEntryPace));
    const [revisionDraft, setRevisionDraft] = useState("");
    const assetPending = p.studioAssetPending;
    useEffect(() => {
        setPaceDraft(normalizeViralProductEntryPace(p.story?.productEntryPace ?? p.options.productEntryPace));
    }, [p.story?.id, p.story?.productEntryPace, p.options.productEntryPace]);
    const recognize = () => p.run("recognize", { mode: "studio", format: format.id === "free" ? "" : format.id, scene: format.scene, ...(guided ? { studioFlow: true, subtitles: false } : {}) });
    const writeStory = (extra?: Partial<ViralPlanOptions>) => {
        if (p.running || !p.fresh || p.missing || assetPending) return;
        const patchValues: Partial<ViralPlanOptions> = {};
        if (extra && "webSearch" in extra) patchValues.webSearch = extra.webSearch;
        if (extra && "productEntryPace" in extra) patchValues.productEntryPace = extra.productEntryPace;
        if (Object.keys(patchValues).length > 0) p.patch(patchValues);
        setView(2);
        void p.run("story", { mode: "studio", format: "", studioFlow: true, subtitles: false, deepThinking: false, ...extra });
    };
    const refineStory = () => {
        const trimmed = revisionDraft.trim();
        const nextPace = normalizeViralProductEntryPace(paceDraft) || undefined;
        setRevisionDraft("");
        writeStory({ productEntryPace: nextPace, storyRevision: trimmed || undefined });
    };
    const noteRef = useRef<HTMLTextAreaElement>(null);
    const [editor, setEditor] = useState<{ original: string; story?: ViralStudioStory; scriptId?: string; cursor: number } | null>(null);
    useLayoutEffect(() => {
        const input = noteRef.current;
        if (!editor || !input) return;
        input.setSelectionRange(editor.cursor, editor.cursor);
        input.focus();
    }, [editor]);
    const editing = !!editor;
    const [draft, setDraft] = useState("");
    const [editError, setEditError] = useState("");
    const [saving, setSaving] = useState(false);
    const [revealId, setRevealId] = useState("");
    const wasScripting = useRef(false);
    const scriptFee = (state.publicConfig?.viralScriptCredits || 0) * p.options.count;
    const error = p.error || p.project?.error;
    const failedStep = { recognize: 1, story: 2, script: 4 }[p.project?.parameters.viral?.stage || "recognize"];
    const showError = Boolean(error && (!guided || (!p.running && (view === failedStep || Boolean(p.error)))));
    const dialogueOverflow = error?.match(/第 (\d+) 至 (\d+) 镜对白无法在所选 (\d+) 秒内自然说完/);
    const guidedError = dialogueOverflow
        ? `第 ${dialogueOverflow[1]} 至 ${dialogueOverflow[2]} 镜的对白过长，无法在 ${dialogueOverflow[3]} 秒内自然说完。可返回「写剧情」精简台词，或直接重写分镜。`
        : error && /积分不足|余额不足|请先登录|登录已失效|权限不足|已达上限|频次|请等待|请先|请移除|请检查|^剧情未通过|^剧情校验|^剧情审核|^独立评审|^创意或参考|^两轮构思|等待模型响应超时/.test(error)
          ? error
          : view === 1
            ? "商品识别还没完成，请重新识别。"
            : view === 2
              ? "本次剧情生成未成功。商品信息和创作选项已保留，可重新写剧情。"
              : "本次分镜生成失败，可沿用当前剧情和资产重写分镜。";
    const recognitionFailed = !p.analysis && !p.running && Boolean(p.error || p.project?.error);
    const needsRecognition = !p.analysis || !p.fresh;
    const selected = guided && (!p.storyReady || p.scriptModelIssue || !p.options.studioStoryId) ? null : p.selected;
    const selectedBatch = p.batches.find((batch) => batch.scripts.some((script) => script.id === selected?.id));
    const selectedInputs = selectedBatch?.inputs;
    const webResearch = selectedInputs?.webResearch;
    const quote = useScriptCreditsQuote(state, p);

    // 脚本刚写完时只给新脚本做一次逐行显露动画。
    useEffect(() => {
        if (p.scriptRunning) wasScripting.current = true;
        else if (wasScripting.current && selected) {
            wasScripting.current = false;
            setRevealId(selected.id);
        }
    }, [p.scriptRunning, selected]);
    const editingStory = guided && view === 2;
    const editLabel = editingStory ? "剧情" : guided ? "分镜" : "脚本";
    const canEdit = editingStory ? p.storyReady && p.story : view === (guided ? 4 : 2) && selected;
    const beginEdit = (shotIndex?: number) => {
        if (p.running || !canEdit) return;
        const story = editingStory ? p.story : undefined;
        const original = story ? storyNote(story) : selected ? viralScriptEditText(selected, true) : "";
        setDraft(original);
        const shot = shotIndex === undefined ? undefined : selected?.shots[shotIndex];
        const start = shot ? original.indexOf(`\n${shot.start}–${shot.end} 秒\n`) : -1;
        const visual = start < 0 ? -1 : original.indexOf("\n画面：", start);
        setEditor({ original, story, scriptId: selected?.id, cursor: visual < 0 ? 0 : visual + "\n画面：".length });
        setEditError("");
    };

    const leaveEditor = (action: () => void) => {
        if (saving) return;
        if (editor && draft !== editor.original) {
            modal.confirm({ title: "放弃未保存的修改？", okText: "放弃修改", cancelText: "继续编辑", onOk: () => (setEditor(null), action()) });
            return;
        }
        setEditor(null);
        action();
    };
    const close = () => leaveEditor(onClose);
    const writeScript = () => {
        if (p.running || (guided && (!p.storyReady || p.missing || assetPending || assetBusy || p.studioAssetIssue))) return;
        leaveEditor(() => {
            setView(guided ? 4 : 2);
            void p.run("script", {
                mode: "studio",
                ...(guided ? { studioFlow: true, format: "", subtitles: false } : {}),
                autoMatch: p.options.autoMatch ?? format.id !== "free",
                // Use a fast draft plus the independent genre/content review.
                deepThinking: false,
            });
        });
    };
    const save = async () => {
        if (!editor || saving) return;
        if (draft === editor.original) {
            setEditor(null);
            return;
        }
        try {
            setSaving(true);
            setEditError("");
            if (!editor.story && (!selected || selected.id !== editor.scriptId)) throw new Error("脚本已变化，请复制修改内容后重新打开");
            const ok = editor.story ? await p.saveStory(editor.story, parseStoryNote(draft)) : selected && (await p.saveScript(parseViralScriptEdit(draft, selected.id, selected.seconds, true)));
            if (ok) setEditor(null);
        } catch (error) {
            setEditError(error instanceof Error ? error.message : "保存失败，请重试");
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
        return () => {
            if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
        };
    }, [open]);
    useEffect(() => {
        if (!open) return;
        const onEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape" && !event.defaultPrevented && !editing && !saving && !assetBusy) onClose();
        };
        window.addEventListener("keydown", onEscape);
        return () => window.removeEventListener("keydown", onEscape);
    }, [open, editing, saving, assetBusy]);

    if (typeof document === "undefined") return null;
    return createPortal(
        <>
            {guided && <StudioAssetTasks p={p} />}
            <AnimatePresence>
                {open ? (
                    <motion.div className="ss-brain-backdrop ms-scope" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
                        <motion.div
                            className="ss-brain"
                            data-studio={guided || undefined}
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
                                <p className="ss-brain-tagline">{guided ? "从商品到分镜，分步完成" : "AI 先看懂你的商品，再写剧本"}</p>
                                <ol className="ss-brain-steps">
                                    {guided ? (
                                        studioSteps.map((label, index) => {
                                            const number = (index + 1) as BrainView;
                                            const enabled = [true, step1Done, step1Done && p.storyReady, Boolean(selected || p.scriptRunning || (p.storyReady && failedStep === 4 && error))][index];
                                            const done = [step1Done, p.storyReady, Boolean(selected), step2Done][index];
                                            return (
                                                <li key={label}>
                                                    <button
                                                        type="button"
                                                        data-active={view === number || undefined}
                                                        data-done={done || undefined}
                                                        aria-current={view === number ? "step" : undefined}
                                                        disabled={saving || assetBusy || (!enabled && view !== number)}
                                                        onClick={() => view !== number && leaveEditor(() => setView(number))}
                                                    >
                                                        <span>{done && view !== number ? <Check className="size-3.5" /> : number}</span>
                                                        {label}
                                                    </button>
                                                </li>
                                            );
                                        })
                                    ) : (
                                        <>
                                            <li>
                                                <button type="button" data-active={view === 1 || undefined} data-done={step1Done || undefined} disabled={saving} onClick={() => view !== 1 && leaveEditor(() => setView(1))}>
                                                    <span>{step1Done ? <Check className="size-3.5" /> : 1}</span>
                                                    看懂商品
                                                </button>
                                            </li>
                                            <li>
                                                <button
                                                    type="button"
                                                    data-active={view === 2 || undefined}
                                                    data-done={step2Done || undefined}
                                                    disabled={saving || (!p.scripts.length && !p.scriptRunning)}
                                                    onClick={() => view !== 2 && leaveEditor(() => setView(2))}
                                                >
                                                    <span>{step2Done && view !== 2 ? <Check className="size-3.5" /> : 2}</span>
                                                    选脚本 · 生成视频
                                                </button>
                                            </li>
                                        </>
                                    )}
                                </ol>
                                <div className="ss-brain-assets">
                                    <strong>识别用的素材</strong>
                                    <div>
                                        {state.video && <RecognitionVideo key={state.video.resourceId || state.video.previewUrl} state={state} />}
                                        {imagesForList.slice(0, state.video ? 7 : 8).map((image) => (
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
                                    <h2>{guided ? studioSteps[view - 1] : view === 1 ? "看懂商品" : "选脚本 · 生成视频"}</h2>
                                    {canEdit && !editing ? (
                                        <button type="button" className="ss-ghost ss-edit-note" disabled={p.running} onClick={() => beginEdit()}>
                                            <Pencil className="size-4" /> 编辑{editLabel}
                                        </button>
                                    ) : null}
                                    <button type="button" className="ss-icon-btn" aria-label="关闭" disabled={saving || assetBusy} onClick={close}>
                                        <X className="size-4" />
                                    </button>
                                </header>
                                {editor ? (
                                    <div className="ss-note" data-canvas-wheel-scroll>
                                        <ReferencePromptTextarea
                                            highlightLabels={false}
                                            materials={editor.story ? [] : [...media.images, ...media.voices]}
                                            containerClassName="ss-note-input"
                                            aria-label={editLabel + "正文"}
                                            ref={noteRef}
                                            spellCheck={false}
                                            readOnly={saving}
                                            value={draft}
                                            onChange={(value) => {
                                                setDraft(value);
                                                setEditError("");
                                            }}
                                            onKeyDown={(event) => {
                                                if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "s") {
                                                    event.preventDefault();
                                                    if (!event.nativeEvent.isComposing && !event.repeat) void save();
                                                }
                                            }}
                                        />
                                        {editError && (
                                            <p className="ss-error" role="alert">
                                                {editError}
                                            </p>
                                        )}
                                    </div>
                                ) : (
                                    <div className="ss-brain-scroll" key={guided ? view : "legacy"} data-asset-step={(guided && view === 3) || undefined} data-canvas-wheel-scroll>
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
                                                            void recognize();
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
                                                <RecognizeResult p={p} format={format} guided={guided} studioCatalog={studioCatalog} webSearchReady={state.publicConfig?.viralWebSearchReady === true} />
                                            ) : recognitionFailed ? null : (
                                                <Orb title={failedImages.length ? "图片上传失败" : uploadingImages.length ? "图片上传中" : imagesForList.length ? "准备识别" : "还没有图片素材"} detail={recognitionHint} />
                                            )
                                        ) : guided && view === 2 ? (
                                            p.storyRunning ? (
                                                <ScriptProgress p={p} />
                                            ) : p.storyReady && p.story ? (
                                                <motion.section className="ss-studio-stage" initial={reduced ? false : { opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }}>
                                                    {(() => {
                                                        const storyTags = studioChoiceTags(p.story.choices, studioCatalog);
                                                        return storyTags.length > 0 ? (
                                                            <div className="ss-studio-picked-list" aria-label="本剧情使用的模板与选项">
                                                                {storyTags.map((tag) => (
                                                                    <span key={tag.key} className="ss-studio-template-chip is-static">
                                                                        {tag.prefix}：{tag.label}
                                                                    </span>
                                                                ))}
                                                            </div>
                                                        ) : null;
                                                    })()}
                                                    {p.story.decision ? (
                                                        <details className="ss-web-research ss-story-choice">
                                                            <summary>创作依据 · 五案择优 · 原稿 {p.story.decision.total} / 100</summary>
                                                            <p>
                                                                {p.story.decision.idea.approach} · {p.story.decision.final.reason}
                                                            </p>
                                                            <div className="ss-story-score">
                                                                {["黄金三秒", "剧情精彩度", "持续观看", "创意原创", "自然植入", "商品真实", "生成可行", "结尾记忆"].map((label, i) => (
                                                                    <span key={label}>
                                                                        {label}{" "}
                                                                        <b>
                                                                            {p.story?.decision?.final.scores[i]} / {[20, 20, 15, 15, 10, 10, 5, 5][i]}
                                                                        </b>
                                                                    </span>
                                                                ))}
                                                            </div>
                                                            <small>内部创作审核分，不代表真实播放量或完播率。</small>
                                                            <StudioTimingPlan plan={p.story.timingPlan} />
                                                            <StudioResearch research={p.story.webResearch} lessons={p.story.decision.lessons} />
                                                        </details>
                                                    ) : (
                                                        <StudioTimingPlan plan={p.story.timingPlan} />
                                                    )}
                                                    <section className="ss-studio-refine" aria-label="微调出场时机与剧情">
                                                        <div className="ss-studio-refine-head">
                                                            <small>产品出场时机</small>
                                                            <div className="ss-studio-pace-pills" role="group" aria-label="选择产品出场时机">
                                                                {PRODUCT_ENTRY_PACES.map((item) => (
                                                                    <button key={item.value || "auto"} type="button" title={item.hint} disabled={p.running} data-active={paceDraft === item.value || undefined} onClick={() => setPaceDraft(item.value)}>
                                                                        {item.label}
                                                                    </button>
                                                                ))}
                                                            </div>
                                                        </div>
                                                        <div className="ss-studio-pace-pills" aria-label="快捷改写剧情">
                                                            {["换个脑洞", "加强反转", "更搞笑", "更有共鸣", "减少广告感"].map((label) => (
                                                                <button
                                                                    key={label}
                                                                    type="button"
                                                                    disabled={p.running || !p.fresh || !!p.missing || assetPending}
                                                                    onClick={() => {
                                                                        writeStory({ productEntryPace: normalizeViralProductEntryPace(paceDraft) || undefined, storyRevision: [label, revisionDraft.trim()].filter(Boolean).join("，").slice(0, 400) });
                                                                        setRevisionDraft("");
                                                                    }}
                                                                >
                                                                    {label}
                                                                </button>
                                                            ))}
                                                        </div>
                                                        <div className="ss-studio-refine-row">
                                                            <input
                                                                type="text"
                                                                maxLength={400}
                                                                disabled={p.running}
                                                                value={revisionDraft}
                                                                placeholder="一句话微调剧情（选填），例如：前3秒再抽象一点，商品第14秒再登场"
                                                                aria-label="一句话微调剧情"
                                                                onChange={(event) => setRevisionDraft(event.target.value)}
                                                                onKeyDown={(event) => {
                                                                    if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                                                                        event.preventDefault();
                                                                        refineStory();
                                                                    }
                                                                }}
                                                            />
                                                            <button
                                                                type="button"
                                                                className={paceDraft !== normalizeViralProductEntryPace(p.story.productEntryPace) || revisionDraft.trim() ? "ss-primary ss-studio-refine-btn" : "ss-ghost ss-studio-refine-btn"}
                                                                disabled={p.running || !p.fresh || Boolean(p.missing) || assetPending}
                                                                onClick={refineStory}
                                                            >
                                                                按调整重写
                                                            </button>
                                                        </div>
                                                    </section>
                                                    {state.publicConfig?.viralWebSearchReady === true && !p.story.webSearch ? (
                                                        <div className="ss-studio-web-cta">
                                                            <span>当前未开启联网检索，仅按平台规律与所选模板推演。</span>
                                                            <button type="button" className="ss-ghost" disabled={p.running || !p.fresh || Boolean(p.missing) || assetPending} onClick={() => writeStory({ webSearch: true })}>
                                                                开启抖音联网分析重写
                                                            </button>
                                                        </div>
                                                    ) : null}
                                                    <article className="ss-studio-opening" onDoubleClick={() => beginEdit()}>
                                                        <small>黄金三秒 · 0–3 秒</small>
                                                        <p>{p.story.opening}</p>
                                                    </article>
                                                    <article className="ss-studio-plot" onDoubleClick={() => beginEdit()}>
                                                        <small>{p.story.seconds} 秒剧情</small>
                                                        <h3>{p.story.title || "剧情草稿"}</h3>
                                                        <p>{p.story.plot}</p>
                                                    </article>
                                                    {!p.story.decision && <StudioResearch research={p.story.webResearch} />}
                                                </motion.section>
                                            ) : (
                                                <Orb title={showError ? "本次剧情未保存" : "准备写剧情"} detail={showError ? "可沿用当前商品信息与创作选项重试" : "根据当前商品信息、时长和创作选项编写剧情"} />
                                            )
                                        ) : guided && view === 3 ? (
                                            <Suspense
                                                fallback={
                                                    <p className="ss-run-note" role="status">
                                                        正在准备资产…
                                                    </p>
                                                }
                                            >
                                                {p.storyReady && p.story && <StudioAssetsPanel key={p.story.id} p={p} story={p.story} onBusy={setAssetBusy} />}
                                            </Suspense>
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
                                                        <h4 className="ss-script-label">{guided ? "分镜" : "脚本"}</h4>
                                                        {selectedInputs?.scene || selectedInputs?.platform ? (
                                                            <p className="ss-run-note">{[selectedInputs.scene, SCRIPT_FORMATS.find((item) => item.id === selectedInputs.format)?.label, selectedInputs.platform].filter(Boolean).join(" · ")}</p>
                                                        ) : null}
                                                        {selected.extendedSeconds && <p className="ss-run-note">已为对白补足时长，成片 {selected.seconds} 秒</p>}
                                                        {webResearch?.status === "found" && webResearch.sources?.length ? (
                                                            <details className="ss-web-research">
                                                                <summary>近期联网参考 · {webResearch.sources.length} 条</summary>
                                                                <p>公开网页摘要，热度未核验。</p>
                                                                <ul>
                                                                    {webResearch.sources.map((source) => (
                                                                        <li key={source.url}>
                                                                            <a href={source.url} target="_blank" rel="noopener noreferrer">
                                                                                {source.title}
                                                                            </a>
                                                                            <small>{[source.site, source.publishTime.slice(0, 10)].filter(Boolean).join(" · ")}</small>
                                                                        </li>
                                                                    ))}
                                                                </ul>
                                                            </details>
                                                        ) : webResearch ? (
                                                            <p className="ss-run-note">{webResearch.status === "empty" ? "未找到近 30 天有日期的案例，已按素材和知识库写脚本。" : "联网搜索暂不可用，已按素材和知识库写脚本。"}</p>
                                                        ) : null}
                                                        <ProductClarityNote clarity={selected.productClarity} />
                                                        <article className="ss-script-card">
                                                            <header>
                                                                <span className="ss-radio" aria-hidden />
                                                                <div>
                                                                    <strong>{selected.title || "候选脚本"}</strong>
                                                                    {selected.hook ? <small>{selected.hook}</small> : null}
                                                                </div>
                                                            </header>
                                                            <div onDoubleClick={() => beginEdit()}>
                                                                <RevealScript script={selected} onEditShot={p.running ? undefined : beginEdit} media={[...media.images, ...media.voices]} animate={revealId === selected.id && !reduced} />
                                                            </div>
                                                        </article>
                                                    </>
                                                ) : null}
                                                {!p.scriptRunning && !selected && !showError ? (
                                                    <Orb title={guided ? "还没有分镜" : "还没有脚本"} detail={guided ? p.scriptModelIssue || "按已确认的剧情和素材写分镜" : "在「识别素材」中点「写脚本」开始"} />
                                                ) : null}
                                            </div>
                                        )}
                                        {showError ? (
                                            <p className="ss-error" role="alert">
                                                {guided ? guidedError : error}
                                            </p>
                                        ) : null}
                                    </div>
                                )}
                                <footer className="ss-brain-foot">
                                    {editor ? (
                                        <>
                                            <span className="ss-foot-note">{editor.story ? "首行是标题。保存后保留已有资产和分镜。" : "首行是标题。请保留镜头时间和字段名。"}</span>
                                            <button type="button" className="ss-ghost" disabled={saving} onClick={() => setEditor(null)}>
                                                取消
                                            </button>
                                            <button type="button" className="ss-primary" disabled={saving} onClick={() => void save()} title="Ctrl / ⌘ + S">
                                                <Check className="size-4" /> {saving ? "保存中…" : "保存"}
                                            </button>
                                        </>
                                    ) : view === 1 ? (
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
                                                          : guided
                                                            ? "确认商品信息和时长后，开始写剧情"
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
                                                disabled={saving || p.running || Boolean(p.missing) || (guided && assetPending)}
                                                title={p.missing || (guided && assetPending ? "资产仍在生成" : undefined)}
                                                onClick={() => (needsRecognition ? void recognize() : guided ? writeStory() : writeScript())}
                                            >
                                                {p.recognizing ? (
                                                    <span className="ss-bar-loader" aria-hidden="true" />
                                                ) : (
                                                    <>
                                                        <Credits value={needsRecognition ? state.publicConfig?.viralRecognizeCredits || 0 : guided ? 0 : scriptFee} />
                                                        {needsRecognition ? (recognitionFailed || p.analysis ? "重新识别" : "开始识别") : guided ? "写剧情" : "写脚本"} <ArrowUp className="size-4" />
                                                    </>
                                                )}
                                            </button>
                                        </>
                                    ) : guided && view === 2 ? (
                                        <>
                                            <span className="ss-foot-note">{p.storyRunning ? "正在写剧情和前三秒开场" : p.storyReady ? "确认剧情后，准备角色、场景和声音" : "按当前时长重新写剧情"}</span>
                                            <button type="button" className={p.storyReady ? "ss-ghost" : "ss-primary"} disabled={p.running || !p.fresh || Boolean(p.missing) || assetPending} onClick={() => writeStory()}>
                                                {p.storyRunning ? "正在写剧情…" : "重新写剧情"}
                                            </button>
                                            {p.storyReady && !p.storyRunning && (
                                                <button type="button" className="ss-primary" onClick={() => setView(3)}>
                                                    准备资产 <ArrowUp className="size-4" />
                                                </button>
                                            )}
                                        </>
                                    ) : guided && view === 3 ? (
                                        <>
                                            <span className="ss-foot-note">{p.studioAssetIssue || p.missing || (assetBusy || assetPending ? "资产准备完成后可写分镜" : "将剧情和已准备的资产编排成分镜")}</span>
                                            <button type="button" className="ss-primary" disabled={!p.storyReady || !p.fresh || p.running || assetBusy || assetPending || Boolean(p.studioAssetIssue || p.missing)} onClick={writeScript}>
                                                <Credits value={scriptFee} /> 写分镜 <ArrowUp className="size-4" />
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
                                            <button type="button" className="ss-ghost" disabled={saving || p.running || !p.fresh || Boolean(p.missing) || (guided && (assetPending || Boolean(p.studioAssetIssue)))} onClick={writeScript}>
                                                <RefreshCw className="size-3.5" /> {guided ? "重新写分镜" : "重新写"}
                                                <Credits value={scriptFee} />
                                            </button>
                                            <button type="button" className="ss-primary" disabled={!selected || !p.fresh || p.running} onClick={onGenerate}>
                                                <Credits value={quote.credits} />
                                                {guided ? "生成视频" : "生成"} <ArrowUp className="size-4" />
                                            </button>
                                        </>
                                    )}
                                </footer>
                            </section>
                        </motion.div>
                    </motion.div>
                ) : null}
            </AnimatePresence>
        </>,
        document.body,
    );
}

export function BrainButtonLabel({ p }: { p: ViralPlan }): ReactNode {
    if (p.recognizing) return "识别中…";
    if (p.storyRunning) return "正在写剧情…";
    if (p.scriptRunning) return "正在写脚本…";
    if (p.storyReady && (!p.scripts.length || p.scriptModelIssue)) return `回到${BRAIN_NAME} · 剧情已就绪`;
    if (p.scripts.length && p.fresh) return `回到${BRAIN_NAME} · 脚本已就绪`;
    if (p.analysis && p.fresh) return `回到${BRAIN_NAME}`;
    return BRAIN_NAME;
}
