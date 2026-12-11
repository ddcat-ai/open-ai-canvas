import { App, Button, ConfigProvider, Input, InputNumber, Select, Slider, Switch } from "antd";
import { ChevronDown, ChevronLeft, ChevronRight, FileText, FolderOpen, History, Info, Minus, Music, Plus, Scissors, Sparkles, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Link } from "react-router";
import { ModelPicker } from "@/components/model-picker";
import { AntTooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { CreditStar } from "@/components/ui/credit-star";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { WorkbenchAssetPicker } from "@/pages/workbench/workbench-asset-picker";
import { resourceFileUrl } from "@/services/api/resources";
import { listVideoReplicationProjects, type VideoReplicationProjectSummary } from "@/services/api/video-replication";
import { FeatureSwitcher } from "./video-composer";
import { ProductStack, ViralReferenceVideo } from "./viral-materials";
import { ViralVoices } from "./viral-voices";
import { TrimVideoModal } from "./video-editors";
import { EcommerceVideoResults } from "./video-results";
import type { EcommerceVideoState } from "./use-ecommerce-video";
import type { MaterialSlot } from "./video-kinds";
import { useViralPlan, type ViralPlan } from "./use-viral-plan";
import { INSIGHT_LISTS, VIRAL_CONTENT_TYPES, VIRAL_FILMING_METHODS, VIRAL_VIDEO_STYLES, VIRAL_LANGUAGES, VIRAL_MAX_COUNT, VIRAL_SCENES, VIRAL_SUBTITLE_STYLES, VIRAL_SUBTITLE_FONTS, viralDurationPresets } from "./viral-plan-model";
import { creditsLabel, useCreditsQuote, ViralPreviewModal, ViralScriptPanel } from "./viral-script-panel";
import { viralReferenceItems } from "./viral-reference-images";
import { ViralProgress } from "./viral-progress";
import { VoicePresetLibrary } from "./voice-preset-library";
import { voicePresetFile } from "./voice-presets";
import { ViralHistoryModal } from "./viral-history-modal";
import "./viral-plan.css";

function Section({ title, hint, extra, children }: { title: string; hint?: ReactNode; extra?: ReactNode; children: ReactNode }) {
    return (
        <section className="vp-section">
            <header>
                <div>
                    <h3>{title}</h3>
                    {hint ? <span>{hint}</span> : null}
                </div>
                {extra}
            </header>
            {children}
        </section>
    );
}
function Hint({ text, children }: { text: string; children: ReactNode }) {
    return (
        <AntTooltip title={text}>
            <span className="vp-hint-wrap">{children}</span>
        </AntTooltip>
    );
}
function InfoTip({ text }: { text: string }) {
    return (
        <AntTooltip title={text}>
            <span className="vp-info" tabIndex={0} aria-label={text}>
                <Info size={11} />
            </span>
        </AntTooltip>
    );
}

/** 可编辑的标签列表：点标签就地改文案，× 删除，输入框回车添加。 */
function TagList({ label, values, placeholder, onChange, disabled }: { label: string; values: string[]; placeholder: string; onChange: (v: string[]) => void; disabled?: boolean }) {
    const [text, setText] = useState("");
    const [editing, setEditing] = useState<number | null>(null);
    const [draft, setDraft] = useState("");
    const add = () => {
        const value = text.trim();
        if (!value) return;
        if (!values.includes(value)) onChange([...values, value].slice(0, 30));
        setText("");
    };
    const commit = () => {
        if (editing === null) return;
        const value = draft.trim();
        onChange(value ? values.map((v, i) => (i === editing ? value : v)) : values.filter((_, i) => i !== editing));
        setEditing(null);
    };
    return (
        <div className="vp-tags">
            <h4>{label}</h4>
            <ul>
                {values.map((v, i) =>
                    editing === i ? (
                        <li key={i} className="vp-tag is-editing">
                            <Input.TextArea
                                autoFocus
                                autoSize={{ minRows: 1, maxRows: 4 }}
                                value={draft}
                                maxLength={200}
                                onChange={(e) => setDraft(e.target.value)}
                                onBlur={commit}
                                onKeyDown={(e) => {
                                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                                        e.preventDefault();
                                        commit();
                                    }
                                    if (e.key === "Escape") setEditing(null);
                                }}
                            />
                        </li>
                    ) : (
                        <li key={i} className="vp-tag">
                            <button
                                type="button"
                                className="vp-tag-text"
                                disabled={disabled}
                                title="点击编辑"
                                onClick={() => {
                                    setEditing(i);
                                    setDraft(v);
                                }}
                            >
                                {v}
                            </button>
                            <button type="button" className="vp-tag-remove" aria-label={`删除 ${v}`} disabled={disabled} onClick={() => onChange(values.filter((_, j) => j !== i))}>
                                <X size={12} />
                            </button>
                        </li>
                    ),
                )}
            </ul>
            <Input
                variant="filled"
                className="vp-tag-input"
                value={text}
                disabled={disabled}
                maxLength={200}
                placeholder={placeholder}
                onChange={(e) => setText(e.target.value)}
                onBlur={add}
                onKeyDown={(e: KeyboardEvent<HTMLInputElement>) => {
                    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                        e.preventDefault();
                        add();
                    }
                }}
            />
        </div>
    );
}

function ChipGroup({ value, options, onChange, label }: { value: string; options: readonly string[]; onChange: (v: string) => void; label: string }) {
    return (
        <div className="vp-chips" role="radiogroup" aria-label={label}>
            {options.map((o) => (
                <button key={o} type="button" role="radio" aria-checked={value === o} onClick={() => onChange(o)}>
                    {o}
                </button>
            ))}
        </div>
    );
}

function ToggleCard({ title, desc, checked, onChange, disabled }: { title: string; desc: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
    return (
        <div
            className="vp-toggle"
            data-on={checked}
            aria-disabled={disabled}
            onClick={() => {
                if (!disabled) onChange(!checked);
            }}
        >
            <Switch size="small" checked={checked} disabled={disabled} onClick={(_, e) => e.stopPropagation()} onChange={onChange} aria-label={title} />
            <div>
                <strong>{title}</strong>
                <p>{desc}</p>
            </div>
        </div>
    );
}

function MaterialStep({ p }: { p: ViralPlan }) {
    const materials = p.analysis?.materials || [];
    return (
        <>
            <Section title="素材分析" hint="每张图的画面描述，可编辑，用于生成保持主体一致">
                <div className="vp-materials">
                    {materials.map((m) => (
                        <article key={m.resourceId} className="vp-material-card">
                            <img src={resourceFileUrl(m.resourceId)} alt={m.name} loading="lazy" />
                            <div>
                                <header>
                                    <strong>
                                        @{m.name}
                                        {p.planningReferences.some((image) => image.resourceId === m.resourceId) ? " · 分镜参考图" : ""}
                                    </strong>
                                    <button type="button" className="vp-icon-btn is-danger" aria-label={`移除 ${m.name}`} onClick={() => void p.removeMaterial(m.resourceId)}>
                                        <Trash2 size={13} />
                                    </button>
                                </header>
                                <Input.TextArea
                                    variant="filled"
                                    aria-label={`@${m.name} 画面描述`}
                                    autoSize={{ minRows: 2, maxRows: 6 }}
                                    maxLength={1000}
                                    value={p.options.descriptions?.[m.resourceId] ?? m.description}
                                    onChange={(e) => p.patch({ descriptions: { ...(p.options.descriptions || {}), [m.resourceId]: e.target.value } })}
                                />
                            </div>
                        </article>
                    ))}
                </div>
            </Section>
            <Section title="商品洞察" hint="名称、特性、卖点、目标人群和使用场景都会带入脚本生成">
                <div className="vp-insight">
                    <label>
                        <span>商品名称</span>
                        <Input variant="filled" maxLength={60} value={p.insight.name} onChange={(e) => p.patchInsight({ name: e.target.value })} placeholder="如 机械键盘" />
                    </label>
                    <label>
                        <span>商品类目</span>
                        <Input variant="filled" maxLength={60} value={p.insight.category} onChange={(e) => p.patchInsight({ category: e.target.value })} placeholder="如 电脑外设-键盘" />
                    </label>
                    {INSIGHT_LISTS.map((l) => (
                        <TagList key={l.key} label={l.label} values={p.insight[l.key]} placeholder={l.placeholder} onChange={(v) => p.patchInsight({ [l.key]: v })} />
                    ))}
                </div>
            </Section>
        </>
    );
}

function SettingsStep({ p, voices }: { p: ViralPlan; voices: ReactNode }) {
    const [more, setMore] = useState(true);
    const summary = [p.options.scene, p.options.language, p.options.displayOnly ? "仅展示" : "", p.options.deepThinking ? "深度思考" : ""].filter(Boolean).join(" · ");
    return (
        <>
            <Section title="内容类型">
                <ChipGroup label="内容类型" value={p.options.contentType || "智能匹配"} options={VIRAL_CONTENT_TYPES} onChange={(contentType) => p.patch({ contentType })} />
            </Section>
            <Section title="拍摄方式" extra={<InfoTip text="决定镜头组织与人物出镜方式，智能匹配会根据商品选择" />}>
                <ChipGroup label="拍摄方式" value={p.options.filmingMethod || "智能匹配"} options={VIRAL_FILMING_METHODS} onChange={(filmingMethod) => p.patch({ filmingMethod })} />
            </Section>
            <Section title="视频风格">
                <ChipGroup label="视频风格" value={p.options.videoStyle || "不限定"} options={VIRAL_VIDEO_STYLES} onChange={(videoStyle) => p.patch({ videoStyle })} />
            </Section>
            <Section title="字幕与花字" extra={<InfoTip text="文字都在后期叠加，字体和配色由脚本按产品调性决定，不会让视频模型生成乱码文字" />}>
                <ToggleCard
                    title="添加字幕"
                    desc={p.options.displayOnly ? "仅展示没有台词，关闭仅展示后可添加字幕" : p.options.subtitles ? "按脚本台词添加，可自行后期调整" : "保留干净画面，可自行添加字幕"}
                    checked={Boolean(p.options.subtitles) && !p.options.displayOnly}
                    disabled={p.options.displayOnly}
                    onChange={(subtitles) => p.patch({ subtitles })}
                />
                {p.options.subtitles && !p.options.displayOnly ? (
                    <div className="vp-field vp-subtitle-style">
                        <label htmlFor="viral-subtitle-style">字幕样式</label>
                        <Select id="viral-subtitle-style" aria-label="字幕样式" value={p.options.subtitleStyle || "auto"} options={[...VIRAL_SUBTITLE_STYLES]} onChange={(subtitleStyle) => p.patch({ subtitleStyle })} />
                        <p className="vp-muted">{(VIRAL_SUBTITLE_STYLES.find((style) => style.value === p.options.subtitleStyle) || VIRAL_SUBTITLE_STYLES[0]).description}</p>
                        <label htmlFor="viral-subtitle-font">字幕字体</label>
                        <Select id="viral-subtitle-font" aria-label="字幕字体" value={p.options.subtitleFont || "auto"} options={[...VIRAL_SUBTITLE_FONTS]} onChange={(subtitleFont) => p.patch({ subtitleFont })} />
                        <p className="vp-muted">{(VIRAL_SUBTITLE_FONTS.find((font) => font.value === p.options.subtitleFont) || VIRAL_SUBTITLE_FONTS[0]).description}</p>
                    </div>
                ) : null}
                <ToggleCard
                    title="花字与 UI 元素"
                    desc={p.options.textOverlays !== false ? "开场钩子标题、卖点标签、结尾引导，按产品配字体配色" : "不加花字，只保留画面（与字幕）"}
                    checked={p.options.textOverlays !== false}
                    onChange={(textOverlays) => p.patch({ textOverlays })}
                />
            </Section>
            {voices}
            <section className="vp-more" data-open={more}>
                <button type="button" className="vp-more-head" aria-expanded={more} onClick={() => setMore(!more)}>
                    <ChevronDown size={14} />
                    <span>更多设置</span>
                    <small>{summary}</small>
                </button>
                <div className="vp-more-body">
                    <div>
                        <div className="vp-field">
                            <h4>
                                业务场景
                                <InfoTip text="决定脚本的转化目标与话术：带货促单、到店核销、预约上门或咨询试听" />
                            </h4>
                            <ChipGroup label="业务场景" value={p.options.scene} options={VIRAL_SCENES} onChange={(scene) => p.patch({ scene })} />
                        </div>
                        <div className="vp-field">
                            <h4>
                                口播语言
                                <InfoTip text="口播台词使用的语言，画面要求仍按中文提示词组织" />
                            </h4>
                            <ChipGroup label="口播语言" value={p.options.language} options={VIRAL_LANGUAGES} onChange={(language) => p.patch({ language })} />
                        </div>
                        <ToggleCard title="仅展示" desc="保留环境声和配乐，去掉口播、旁白和对白" checked={p.options.displayOnly} onChange={(displayOnly) => p.patch({ displayOnly, ...(displayOnly ? { subtitles: false } : {}) })} />
                        <div className="vp-field">
                            <h4>
                                补充说明
                                <InfoTip text="镜头偏好、必须出现的卖点、禁用元素等，最高优先级带入脚本" />
                            </h4>
                            <Input.TextArea
                                variant="filled"
                                className="vp-textarea"
                                rows={4}
                                maxLength={2000}
                                value={p.options.supplement}
                                placeholder="例如：前 2 秒要有钩子；多给面料和细节特写；结尾自然引导下单。"
                                onChange={(e) => p.patch({ supplement: e.target.value })}
                            />
                        </div>
                        <div className="vp-field">
                            <h4>生成设置</h4>
                            <ToggleCard title="深度思考" desc="更懂图、效果更好，生成较慢（约 1-2 分钟）" checked={p.options.deepThinking} onChange={(deepThinking) => p.patch({ deepThinking })} />
                            <AntTooltip title="联网搜索暂未接入，开放后可结合实时热点改写">
                                <div>
                                    <ToggleCard title="联网搜索" desc="结合实时信息辅助改写，按需开启（即将开放）" checked={false} disabled onChange={() => {}} />
                                </div>
                            </AntTooltip>
                        </div>
                    </div>
                </div>
            </section>
        </>
    );
}

export function ViralPlanStudio({ state, kindSwitch }: { state: EcommerceVideoState; kindSwitch: ReactNode }) {
    const p = useViralPlan(state);
    const { modal, message } = App.useApp();
    const [library, setLibrary] = useState<MaterialSlot | "video" | null>(null);
    const [trim, setTrim] = useState(false);
    const [panel, setPanel] = useState(false);
    const [preview, setPreview] = useState(false);
    const referenceItems = viralReferenceItems(p);
    const [mobile, setMobile] = useState(false);
    const [historyOpen, setHistoryOpen] = useState(false);
    const [historyProjects, setHistoryProjects] = useState<VideoReplicationProjectSummary[]>([]);
    const [historyLoading, setHistoryLoading] = useState(false);
    const [historyError, setHistoryError] = useState("");
    const historyTrigger = useRef<HTMLButtonElement>(null);
    const scrollRef = useRef<HTMLDivElement>(null);
    const productSlot: MaterialSlot = { key: "viral-product", category: "product_image", label: "商品图", max: Math.max(0, p.limit - p.planningReferences.length), note: `最多 ${p.limit} 张`, tip: "product" };
    const referenceSlot: MaterialSlot = { key: "viral-reference", category: "viral_reference_image", label: "分镜参考图", max: Math.max(0, p.limit - Math.max(1, p.productImages.length)), note: "人物、道具或场景" };
    const voiceSlot: MaterialSlot = { key: "voice", category: "voice_audio", label: "参考音色", media: "audio", max: p.maxAudios, note: `最多 ${p.maxAudios} 段，合计 ${state.maxVoiceSeconds} 秒`, tip: "voice" };
    // 模型价格跟随滑块时长：超过模型单次时长时按分段逐段报价求和。
    const planSeconds = p.exactSegments.map((segment) => segment.seconds);
    const quote = useCreditsQuote(state, planSeconds, Math.min(p.images.length, p.limit || 0));
    const pickerPrice = quote.enabled ? (
        <span className="model-picker-price vp-picker-price inline-flex shrink-0 items-center gap-1 font-semibold tabular-nums" title={`${p.seconds} 秒${planSeconds.length > 1 ? `，分 ${planSeconds.length} 段生成` : ""}`}>
            <CreditStar className="model-picker-price-icon" aria-hidden="true" />
            <span key={`${quote.credits}`} className="vp-rolling">
                {quote.loading && quote.credits === null ? "…" : quote.credits !== null ? creditsLabel(quote.credits) : quote.usage ? "按量" : "—"}
            </span>
        </span>
    ) : undefined;
    useEffect(() => {
        scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" });
        setPanel(false);
        setPreview(false);
    }, [p.step]);
    useEffect(() => {
        if (p.step === 2 && p.scriptRunning) setPanel(true);
    }, [p.step, p.scriptRunning]);
    useEffect(() => {
        if (!historyOpen) return;
        const controller = new AbortController();
        setHistoryProjects([]);
        setHistoryLoading(true);
        setHistoryError("");
        listVideoReplicationProjects(controller.signal, "viral")
            .then((projects) => {
                if (!controller.signal.aborted) setHistoryProjects(projects);
            })
            .catch(() => {
                if (!controller.signal.aborted) setHistoryError("历史项目加载失败，请关闭后重新打开");
            })
            .finally(() => {
                if (!controller.signal.aborted) setHistoryLoading(false);
            });
        return () => controller.abort();
    }, [historyOpen, p.project?.id, p.project?.status]);
    const clean = () =>
        modal.confirm({
            title: "清除这份策划草稿？",
            content: "开始一份新策划。已保存的策划可从历史项目打开。",
            okText: "清除草稿",
            cancelText: "取消",
            onOk: () => {
                state.reset();
                p.resetDraft();
                setPanel(false);
            },
        });
    const deleteProject = (item: VideoReplicationProjectSummary) =>
        modal.confirm({
            title: "删除策划项目？",
            content: `「${item.title}」及其脚本批次将从历史项目移除。素材库中的文件和已提交的视频任务会保留。`,
            okText: "删除项目",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                try {
                    await p.removeProject(item.id);
                    setHistoryProjects((projects) => projects.filter((project) => project.id !== item.id));
                    if (p.project?.id === item.id) {
                        setPanel(false);
                        setPreview(false);
                    }
                    message.success("策划项目已删除");
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "删除项目失败");
                }
            },
        });
    const generateScripts = async () => {
        if (p.missing || !p.fresh || p.running) return;
        setMobile(false);
        setPanel(true);
        await p.run("script");
    };
    const steps = ["商品素材", "确认信息", "视频设定"];
    // 后台配置的识别 / 脚本价格（0 为免费，不显示价格）。
    const recognizeFee = state.publicConfig?.viralRecognizeCredits || 0;
    const scriptFee = (state.publicConfig?.viralScriptCredits || 0) * p.options.count;
    const hasScripts = p.scripts.length > 0;
    const feeLabel = (credits: number) => (credits > 0 ? ` · ${creditsLabel(credits)} 积分` : "");
    const materialChanged = p.step > 0 && !p.fresh;
    const actionBlocked = materialChanged ? "素材已变化，请先重新识别" : p.step === 1 ? "" : p.missing;
    const stepDisabled = (i: number) => p.running || (i > 0 && !p.fresh) || (i === 2 && !p.confirmed);
    const requestModelChange = p.requestModelChange;
    return (
        <div className="ecs-shell ecv-shell vp-shell" data-mobile-view={mobile ? "works" : "create"} data-panel={panel ? "open" : "closed"}>
            <div className="ecs-mobile-tabs">
                <Button onClick={() => setMobile(!mobile)}>{mobile ? "返回创作" : "查看作品"}</Button>
            </div>
            <aside className="ecs-composer vp-composer" aria-label="爆款策划创作面板">
                <header className="ecs-composer-head">
                    {kindSwitch}
                    <Button ref={historyTrigger} type="text" size="small" aria-haspopup="dialog" icon={<History size={15} />} onClick={() => setHistoryOpen(true)}>
                        历史项目
                    </Button>
                    <ViralHistoryModal
                        open={historyOpen}
                        projects={historyProjects}
                        loading={historyLoading}
                        error={historyError}
                        activeId={p.project?.id}
                        busy={p.running}
                        onClose={() => {
                            setHistoryOpen(false);
                            historyTrigger.current?.focus();
                        }}
                        onDelete={deleteProject}
                        onOpen={(item) => {
                            void p.openProject(item.id).then((ok) => {
                                if (!ok) return;
                                setPanel(false);
                                setPreview(false);
                                setHistoryOpen(false);
                            });
                        }}
                    />
                </header>
                <div className="vp-composer-top">
                    <FeatureSwitcher state={state} />
                    <nav className="vp-steps" aria-label="爆款策划步骤">
                        {steps.map((label, i) => (
                            <Hint key={label} text={i > 0 && !p.fresh ? "请先完成商品分析" : i === 2 && !p.confirmed ? "确认信息后点击下一步" : label}>
                                <button type="button" className="vp-step" disabled={stepDisabled(i)} aria-current={p.step === i ? "step" : undefined} data-done={p.step > i || undefined} onClick={() => p.setStep(i)}>
                                    <span>{i + 1}</span>
                                    {label}
                                </button>
                            </Hint>
                        ))}
                    </nav>
                </div>
                <div className="ecs-composer-scroll vp-scroll" ref={scrollRef}>
                    <ConfigProvider componentDisabled={p.running}>
                        <fieldset disabled={p.running} className="vp-fieldset">
                            <div key={p.step} className="vp-step-body">
                                {p.step === 0 ? (
                                    <>
                                        <Section title="视频设置">
                                            <ModelPicker config={state.config} value={state.selectedModel} onChange={requestModelChange} closeOnSelect capability="video" modelFilter={state.systemModel} fullWidth selectedPrice={pickerPrice} />
                                            <div className="vp-duration">
                                                <Slider aria-label="视频时长" min={4} max={p.max} value={p.seconds} onChange={p.setSeconds} tooltip={{ formatter: (v) => `${v} 秒` }} />
                                                <InputNumber
                                                    aria-label="视频时长秒数"
                                                    min={4}
                                                    max={p.max}
                                                    precision={0}
                                                    value={p.seconds}
                                                    onChange={(v) => {
                                                        if (v !== null) p.setSeconds(Math.max(4, Math.min(p.max, v)));
                                                    }}
                                                    suffix="秒"
                                                />
                                            </div>
                                            <div className="vp-range">
                                                <span>4 秒</span>
                                                {planSeconds.length > 1 ? <span>超过模型单次时长，将分 {planSeconds.length} 段生成并自动合成</span> : null}
                                                <span>{p.max} 秒</span>
                                            </div>
                                            {state.selectedModel && !planSeconds.length ? <p className="vp-warn">当前模型无法生成 {p.seconds} 秒，请调整时长或切换模型。</p> : null}
                                            <div className="vp-chips is-presets">
                                                {viralDurationPresets(p.max).map((v) => (
                                                    <button key={v} type="button" aria-pressed={p.seconds === v} onClick={() => p.setSeconds(v)}>
                                                        常用 {v} 秒
                                                    </button>
                                                ))}
                                            </div>
                                        </Section>
                                        <Section
                                            title="商品素材"
                                            hint={
                                                <span key={p.limit} className="vp-rolling">
                                                    {p.limit ? `1–${p.limit} 张 · 可拖入 / 粘贴` : state.profile ? "当前模型不支持商品图片" : "正在读取模型能力"}
                                                </span>
                                            }
                                            extra={
                                                <Button type="text" size="small" icon={<FolderOpen size={14} />} disabled={!p.limit || p.images.length >= p.limit} onClick={() => setLibrary(productSlot)}>
                                                    素材库
                                                </Button>
                                            }
                                        >
                                            <div
                                                onPaste={(e) => {
                                                    const files = Array.from(e.clipboardData.files).filter((f) => f.type.startsWith("image/"));
                                                    if (files.length) {
                                                        e.preventDefault();
                                                        void state.addImageFiles(productSlot, files);
                                                    }
                                                }}
                                                tabIndex={0}
                                                aria-label="商品图片上传，支持粘贴"
                                            >
                                                <ProductStack state={state} slot={productSlot} />
                                            </div>
                                        </Section>
                                        <Section
                                            title="分镜参考图"
                                            hint="选填 · 人物、道具或场景"
                                            extra={
                                                <Button type="text" size="small" icon={<FolderOpen size={14} />} disabled={p.planningReferences.length >= referenceSlot.max} onClick={() => setLibrary(referenceSlot)}>
                                                    素材库
                                                </Button>
                                            }
                                        >
                                            <p className="vp-material-hint">Agent 会先识别这些图片，再把对应编号写进分镜。图片与商品图共用模型的图片额度。</p>
                                            <ProductStack state={state} slot={referenceSlot} />
                                            <Link className="vp-reference-create" to="/create" target="_blank" rel="noopener">
                                                去创作页生成参考图
                                            </Link>
                                        </Section>
                                        <Section
                                            title="参考视频"
                                            hint="选填 · 1 条 · 分析风格、镜头和节奏，用于策划分镜"
                                            extra={
                                                <button type="button" className="vp-pill" disabled={!state.video?.resourceId || state.video.uploading} onClick={() => setTrim(true)}>
                                                    <span aria-hidden>
                                                        <Scissors size={11} />
                                                    </span>
                                                    裁剪视频
                                                </button>
                                            }
                                        >
                                            <ViralReferenceVideo state={state} onLibrary={() => setLibrary("video")} />
                                        </Section>
                                        <Section
                                            title="参考音色"
                                            hint={
                                                p.maxAudios ? (
                                                    <span className="vp-hint-inline">
                                                        选填 · {p.voices.length}/{p.maxAudios} 段
                                                        <InfoTip text={`口播会参考上传的音色；mp3 / wav，最多 ${p.maxAudios} 段，合计 ${state.maxVoiceSeconds} 秒。生成时可在预览里选择使用哪几段。`} />
                                                    </span>
                                                ) : (
                                                    "当前模型不支持参考音频"
                                                )
                                            }
                                            extra={
                                                p.maxAudios ? (
                                                    <VoicePresetLibrary
                                                        remainingSlots={p.maxAudios - p.voices.length}
                                                        remainingMs={state.maxVoiceSeconds * 1000 - p.voices.reduce((total, v) => total + (v.durationMs || 0), 0)}
                                                        selectedNames={p.voices.filter((v) => v.resourceId && !v.error).map((v) => v.name)}
                                                        onPersonalLibrary={() => setLibrary(voiceSlot)}
                                                        onAdd={async (preset) => (await state.addImageFiles(voiceSlot, [await voicePresetFile(preset)])) > 0}
                                                    >
                                                        <button type="button" className="vp-pill">
                                                            <span aria-hidden>
                                                                <Music size={11} />
                                                            </span>
                                                            素材库
                                                        </button>
                                                    </VoicePresetLibrary>
                                                ) : null
                                            }
                                        >
                                            {p.maxAudios ? <ViralVoices state={state} slot={voiceSlot} p={p} /> : <p className="vp-muted">切换到支持参考音频的模型后可上传，口播会锁定为上传的音色。</p>}
                                        </Section>
                                        <Section title="想介绍的商品" hint="选填 · 多主体时帮 AI 聚焦">
                                            <Input variant="filled" maxLength={10} placeholder="如 连衣裙、保温杯" value={state.subjectHint} onChange={(e) => state.setSubjectHint(e.target.value)} />
                                        </Section>
                                    </>
                                ) : null}
                                {p.step === 1 && p.analysis ? <MaterialStep p={p} /> : null}
                                {p.step === 2 ? (
                                    <>
                                        <Section
                                            title="视频规格"
                                            extra={
                                                <Button type="text" size="small" onClick={() => p.setStep(0)}>
                                                    调整时长
                                                </Button>
                                            }
                                        >
                                            <ModelPicker
                                                config={state.config}
                                                value={state.selectedModel}
                                                onChange={requestModelChange}
                                                closeOnSelect
                                                capability="video"
                                                modelFilter={state.systemModel}
                                                className="creation-model-picker"
                                                variant="creation"
                                                fullWidth
                                                selectedPrice={pickerPrice}
                                            />
                                            <div className="vp-video-spec">
                                                <span>{p.seconds} 秒</span>
                                                <Select aria-label="画面比例" value={state.ratio} onChange={state.setRatio} options={state.ratios.map((r) => ({ value: r, label: r }))} />
                                                <Select aria-label="分辨率" value={state.resolution} onChange={state.setResolution} options={state.resolutions.map((r) => ({ value: r, label: r.toUpperCase() }))} />
                                            </div>
                                        </Section>
                                        <SettingsStep
                                            p={p}
                                            voices={
                                                <Section
                                                    title="参考音色"
                                                    hint={`选填 · ${p.voices.length}/${p.maxAudios} 段`}
                                                    extra={
                                                        p.maxAudios ? (
                                                            <VoicePresetLibrary
                                                                remainingSlots={p.maxAudios - p.voices.length}
                                                                remainingMs={state.maxVoiceSeconds * 1000 - p.voices.reduce((total, v) => total + (v.durationMs || 0), 0)}
                                                                selectedNames={p.voices.filter((v) => v.resourceId && !v.error).map((v) => v.name)}
                                                                onPersonalLibrary={() => setLibrary(voiceSlot)}
                                                                onAdd={async (preset) => (await state.addImageFiles(voiceSlot, [await voicePresetFile(preset)])) > 0}
                                                            >
                                                                <button type="button" className="vp-pill">
                                                                    <Music size={11} />
                                                                    素材库
                                                                </button>
                                                            </VoicePresetLibrary>
                                                        ) : null
                                                    }
                                                >
                                                    {p.maxAudios ? <ViralVoices state={state} slot={voiceSlot} p={p} /> : <p className="vp-muted">切换到支持参考音频的模型后可上传。</p>}
                                                </Section>
                                            }
                                        />
                                    </>
                                ) : null}
                            </div>
                        </fieldset>
                    </ConfigProvider>
                </div>
                <footer className="vp-footer">
                    {p.error || (p.project?.error && p.project.status === "failed") ? <p role="alert">{p.error || p.project?.error}</p> : null}
                    {p.recognizing ? <ViralProgress compact title="正在分析商品素材" stage={p.project?.status === "analyzing" ? p.project.stage : "正在提交素材"} progress={p.project?.status === "analyzing" ? p.project.progress : undefined} /> : null}
                    {p.step === 2 ? (
                        <div className="vp-footer-meta">
                            <span className="vp-muted">
                                <Sparkles size={13} /> {p.seconds} 秒{scriptFee > 0 ? ` · 预计 ${creditsLabel(scriptFee)} 积分` : ""}
                            </span>
                            <div className="vp-stepper" aria-label="生成条数">
                                <span>生成条数</span>
                                <button type="button" aria-label="减少" disabled={p.options.count <= 1 || p.running} onClick={() => p.patch({ count: p.options.count - 1 })}>
                                    <Minus size={12} />
                                </button>
                                <strong key={p.options.count} className="vp-rolling">
                                    {p.options.count} 条
                                </strong>
                                <button type="button" aria-label="增加" disabled={p.options.count >= VIRAL_MAX_COUNT || p.running} onClick={() => p.patch({ count: p.options.count + 1 })}>
                                    <Plus size={12} />
                                </button>
                            </div>
                        </div>
                    ) : null}
                    <div className="vp-footer-actions" data-has-scripts={hasScripts || undefined}>
                        <AntTooltip title="清除草稿">
                            <Button type="text" className="vp-trash" icon={<Trash2 size={16} />} aria-label="清除草稿" disabled={p.running} onClick={clean} />
                        </AntTooltip>
                        {p.step === 2 ? (
                            <Button icon={<ChevronLeft size={14} />} disabled={p.running} onClick={() => p.setStep(1)}>
                                上一步
                            </Button>
                        ) : null}
                        {hasScripts ? (
                            <Button
                                icon={<FileText size={14} />}
                                aria-pressed={panel}
                                onClick={() => {
                                    setMobile(false);
                                    setPanel(!panel);
                                }}
                            >
                                查看脚本
                            </Button>
                        ) : null}
                        {p.step === 1 ? (
                            <Hint text={p.missing}>
                                <Button disabled={p.running || Boolean(p.missing)} onClick={() => void p.run("recognize")}>
                                    重新识别{feeLabel(recognizeFee)}
                                </Button>
                            </Hint>
                        ) : null}
                        <Hint text={actionBlocked}>
                            <Button
                                type="primary"
                                className="vp-primary"
                                loading={p.step === 1 && p.running && !p.recognizing}
                                disabled={Boolean(actionBlocked) || p.running}
                                onClick={() => {
                                    if (p.step === 0) void p.run("recognize");
                                    else if (p.step === 1)
                                        void p.persist().then((ok) => {
                                            if (ok) p.setStep(2);
                                        });
                                    else {
                                        setMobile(false);
                                        void generateScripts();
                                    }
                                }}
                            >
                                {p.step === 0 ? (p.recognizing ? "识别中" : `开始识别${feeLabel(recognizeFee)}`) : p.step === 1 ? "下一步" : p.scriptRunning ? "生成中" : hasScripts ? "重新生成脚本分镜" : "生成分镜脚本"}
                                {p.step === 1 ? <ChevronRight size={14} /> : null}
                            </Button>
                        </Hint>
                    </div>
                </footer>
            </aside>
            <ViralScriptPanel
                p={p}
                regenerateLabel={`重新生成${feeLabel(scriptFee)}`}
                open={panel}
                compact={false}
                onClose={() => setPanel(false)}
                onRegenerate={p.step === 2 ? () => void generateScripts() : undefined}
                onPreview={() => setPreview(true)}
            />
            <EcommerceVideoResults state={state} />
            <WorkbenchAssetPicker
                open={Boolean(library)}
                accept={library === "video" ? ["video"] : [library?.media === "audio" ? "audio" : "image"]}
                maxCount={library === "video" ? 1 : Math.max(0, (library?.max || 0) - state.slotImages(library?.key || "").length)}
                slotName={library === "video" ? "参考视频" : library?.label}
                onClose={() => setLibrary(null)}
                onPick={(items) => {
                    if (library === "video") {
                        if (items[0]) void state.pickVideo(items[0]);
                    } else if (library) {
                        const picked = library.media === "audio" ? items : items.filter((item) => !p.images.some((image) => image.resourceId === item.resourceId));
                        if (picked.length !== items.length) message.info("已跳过重复图片");
                        state.addPickedImages(library, picked);
                    }
                }}
            />
            {state.video ? (
                <TrimVideoModal
                    open={trim}
                    src={state.video.previewUrl}
                    value={state.trim}
                    maxSeconds={state.maxReferenceSeconds}
                    onMeta={state.setVideoMeta}
                    onCancel={() => setTrim(false)}
                    onApply={(value) => {
                        state.setTrim(value);
                        setTrim(false);
                    }}
                />
            ) : null}
            <ViralPreviewModal state={state} p={p} open={preview} onClose={() => setPreview(false)} onSubmitted={() => setPreview(false)} referenceItems={referenceItems} onModelChange={requestModelChange} />
        </div>
    );
}
