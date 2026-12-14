import { App, Button, Checkbox, Select } from "antd";
import { Check, ChevronDown, ChevronRight, Copy, History, Maximize2, Minimize2, Pencil, RefreshCw, Trash2, X } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { CanvasResourceMentionTextarea } from "@/components/canvas/canvas-resource-mention-textarea";
import { ModelPicker } from "@/components/model-picker";
import { AntTooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { CreditStar } from "@/components/ui/credit-star";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { resourceFileUrl } from "@/services/api/resources";
import { readViralReferenceImages, type ViralPrepareInput, type ViralScript, type ViralScriptShot } from "@/services/api/viral-plan";
import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { quoteReplicationTasks } from "./replication-quote";
import type { EcommerceVideoState } from "./use-ecommerce-video";
import type { ViralPlan } from "./use-viral-plan";
import { parseViralScriptEdit, scriptItemCount, VIRAL_DIRECTOR_FIELDS, VIRAL_OVERLAY_POSITIONS, VIRAL_TEXT_FONTS, viralScriptEditText, viralSubtitleSettings, viralVoiceSection } from "./viral-plan-model";
import { useViralPreparation } from "./use-viral-preparation";
import { ViralProgress } from "./viral-progress";
import { referenceActive, referenceReady, viralReferenceItems, VIRAL_REFERENCE_KINDS, type ViralReferenceItem } from "./viral-reference-images";

export type ViralMedia = { resourceId: string; label: string; kind: "image" | "audio"; name: string };

/** 商品图按项目登记顺序编号为 @图片N（与后端提交顺序一致），参考音色编号为 @音频N。 */
export function useViralMedia(p: ViralPlan): { images: ViralMedia[]; voices: ViralMedia[] } {
    return useMemo(() => {
        const assets = p.project?.assets || [];
        const saved = ["product_image", "viral_reference_image"].flatMap((category) => assets.filter((asset) => asset.category === category).sort((a, b) => a.sortOrder - b.sortOrder));
        const source = saved.length ? saved.map((a) => ({ resourceId: a.resourceId, name: a.name })) : p.images.map((i) => ({ resourceId: i.resourceId, name: i.name }));
        const images = source.filter((i) => i.resourceId).map((i, index) => ({ resourceId: i.resourceId, label: `图片${index + 1}`, kind: "image" as const, name: i.name }));
        const studioBatch = p.batches.find((batch) => batch.id === p.selected?.batchId)?.inputs;
        const savedVoices = p.options.studioFlow && studioBatch?.studioStoryId && studioBatch.voiceResourceIds
            ? studioBatch.voiceResourceIds.flatMap((id) => {
                const voice = assets.find((asset) => asset.category === "voice_audio" && asset.resourceId === id);
                return voice ? [voice] : [];
            })
            : p.voices.filter((voice) => voice.resourceId && !voice.error);
        const voices = savedVoices.map((voice, index) => ({
            resourceId: voice.resourceId, label: `音频${index + 1}`, kind: "audio" as const, name: voice.name,
        }));
        return { images, voices };
    }, [p.project?.assets, p.images, p.voices, p.options.studioFlow, p.batches, p.selected?.batchId]);
}

function viralBatchVoices(voices: ViralMedia[], ids?: string[]) {
    return ids
        ? ids.map((id, i) => {
              const voice = voices.find((item) => item.resourceId === id);
              return voice && { ...voice, label: `音频${i + 1}` };
          })
        : voices;
}

function viralMentionReference(m: ViralMedia): CanvasResourceReference {
    return {
        id: `viral:${m.kind}:${m.resourceId}`,
        nodeId: `viral:${m.resourceId}`,
        kind: m.kind,
        label: m.label,
        title: `${m.label} · ${m.name}`,
        previewUrl: m.kind === "image" ? resourceFileUrl(m.resourceId) : undefined,
        active: true,
        mentionToken: `@${m.label}`,
    };
}

/** 只读展示：把 @图片N / @音频N 渲染成带缩略图的引用标签。 */
export function MentionText({ text, media }: { text: string; media: ViralMedia[] }) {
    const parts = text.split(/(@(?:图片|音频)\d+)/g);
    return (
        <>
            {parts.map((part, i) => {
                const hit = part.startsWith("@") ? media.find((m) => `@${m.label}` === part) : undefined;
                if (!hit) return <Fragment key={i}>{part}</Fragment>;
                return (
                    <span key={i} className="vp-mention-chip" data-kind={hit.kind}>
                        {hit.kind === "image" ? <img src={resourceFileUrl(hit.resourceId)} alt="" /> : <span aria-hidden>♪</span>}@{hit.label}
                    </span>
                );
            })}
        </>
    );
}

function MentionField({ value, onChange, references, placeholder, minRows = 1 }: { value: string; onChange: (v: string) => void; references: CanvasResourceReference[]; placeholder?: string; minRows?: number }) {
    return (
        <CanvasResourceMentionTextarea
            value={value}
            references={references}
            onChange={(next) => onChange(next)}
            placeholder={placeholder || "输入内容，键入 @ 引用素材"}
            mentionMenuWidth={260}
            containerClassName="vp-mention"
            className="vp-mention-editor"
            style={{ minHeight: `${minRows * 1.7 + 1}em` }}
            spellCheck={false}
        />
    );
}

const SECTIONS = [
    { key: "sceneLighting", label: "场景与光线" },
    { key: "alignment", label: "复刻对位" },
    { key: "shots", label: "逐秒镜头拆解列表" },
    { key: "forbidden", label: "画面禁止项" },
] as const;

function Fold({ label, count, children, defaultOpen = false }: { label: string; count: number; children: ReactNode; defaultOpen?: boolean }) {
    const [open, setOpen] = useState(defaultOpen);
    return (
        <section className="vp-fold" data-open={open}>
            <button type="button" className="vp-fold-head" aria-expanded={open} onClick={() => setOpen(!open)}>
                <ChevronDown size={14} />
                <span>{label}</span>
                <small>{count} 项</small>
            </button>
            <div className="vp-fold-body">
                <div>{children}</div>
            </div>
        </section>
    );
}

function ShotLine({ shot, media }: { shot: ViralScriptShot; media: ViralMedia[] }) {
    const fields = [
        ["卖点证据", shot.evidence],
        ["景别与角度", shot.framing],
        ["运镜", shot.camera],
        ["画面", shot.visual],
        ["人物表演", shot.performance],
        ["语气", shot.delivery],
        ["口播", shot.voiceover],
        ["音效与音乐", shot.sound],
        ["转场衔接", shot.transition],
        ["花字", shot.overlay ? `${shot.overlay}（${VIRAL_OVERLAY_POSITIONS[shot.overlayPosition as keyof typeof VIRAL_OVERLAY_POSITIONS] || "顶部"}）` : ""],
    ];
    return (
        <li className="vp-shot">
            <span className="vp-shot-time">
                {shot.start}–{shot.end}s
            </span>
            <dl>
                {fields.map(([label, value]) =>
                    value ? (
                        <div key={label}>
                            <dt>{label}</dt>
                            <dd>
                                <MentionText text={value} media={media} />
                            </dd>
                        </div>
                    ) : null,
                )}
            </dl>
        </li>
    );
}

export function ScriptBody({ script: view, media }: { script: ViralScript; media: ViralMedia[] }) {
    const counts = scriptItemCount(view);
    return (
        <div className="vp-script-body">
            <section className="vp-overview">
                <h4>视频总览</h4>
                {view.hook ? <p className="vp-hook">{view.hook}</p> : null}
                <ul>
                    {view.overview.map((line, i) => (
                        <li key={i}>
                            <MentionText text={line} media={media} />
                        </li>
                    ))}
                </ul>
            </section>
            {view.narrative?.length ? (
                <Fold label="叙事结构" count={view.narrative.length} defaultOpen>
                    <ul className="vp-lines">
                        {view.narrative.map((beat) => (
                            <li key={beat.role}>
                                <strong>
                                    {beat.role} · 镜头 {beat.shot}：
                                </strong>
                                <MentionText text={beat.action} media={media} />
                            </li>
                        ))}
                    </ul>
                </Fold>
            ) : null}
            {view.director ? (
                <Fold label="导演设计" count={Object.keys(VIRAL_DIRECTOR_FIELDS).filter((key) => view.director![key as keyof typeof view.director]).length} defaultOpen>
                    <ul className="vp-lines">
                        {Object.entries(VIRAL_DIRECTOR_FIELDS).map(([key, label]) =>
                            !view.director![key as keyof typeof view.director] ? null : (
                                <li key={key}>
                                    <strong>{label}：</strong>
                                    <MentionText text={view.director![key as keyof typeof view.director] || ""} media={media} />
                                </li>
                            ),
                        )}
                    </ul>
                </Fold>
            ) : null}
            {view.textDesign ? (
                <Fold label="字体与排版" count={3} defaultOpen>
                    <ul className="vp-lines">
                        <li>
                            <strong>字体：</strong>
                            {VIRAL_TEXT_FONTS.find((f) => f.value === view.textDesign!.font)?.label || view.textDesign.font}
                            <span className="vp-muted">（{VIRAL_TEXT_FONTS.find((f) => f.value === view.textDesign!.font)?.description}）</span>
                        </li>
                        <li className="vp-text-colors">
                            <strong>配色：</strong>
                            <span className="vp-color-chip" style={{ background: view.textDesign.primary }} aria-hidden />
                            {view.textDesign.primary}
                            <span className="vp-color-chip" style={{ background: view.textDesign.accent }} aria-hidden />
                            {view.textDesign.accent}
                        </li>
                        {view.textDesign.layout ? (
                            <li>
                                <strong>排版：</strong>
                                {view.textDesign.layout}
                            </li>
                        ) : null}
                        {view.textDesign.reason ? (
                            <li>
                                <strong>依据：</strong>
                                {view.textDesign.reason}
                            </li>
                        ) : null}
                    </ul>
                </Fold>
            ) : null}
            {SECTIONS.map((s) => (
                <Fold key={s.key} label={s.label} count={counts[s.key]} defaultOpen={s.key === "shots"}>
                    {s.key === "shots" ? (
                        <ol className="vp-shot-list">
                            {view.shots.map((shot, i) => (
                                <ShotLine key={i} shot={shot} media={media} />
                            ))}
                        </ol>
                    ) : (
                        <ul className="vp-lines">
                            {view[s.key].map((line, i) => (
                                <li key={i}>
                                    <MentionText text={line} media={media} />
                                </li>
                            ))}
                        </ul>
                    )}
                </Fold>
            ))}
        </div>
    );
}

export function ViralScriptPanel({ p, open, onClose, compact, onRegenerate, onPreview, regenerateLabel }: { regenerateLabel: string; p: ViralPlan; open: boolean; onClose: () => void; compact: boolean; onRegenerate?: () => void; onPreview: () => void }) {
    const { modal, message } = App.useApp();
    const media = useViralMedia(p);
    const [history, setHistory] = useState(false);
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState("");
    const [editError, setEditError] = useState("");
    const [saving, setSaving] = useState(false);
    const scroll = useRef<HTMLDivElement>(null);
    const selected = p.selected;
    const selectedBatch = p.batches.find((b) => b.scripts.some((s) => s.id === selected?.id)) || p.batches.at(-1);
    const scriptVoices = viralBatchVoices(media.voices, selectedBatch?.inputs?.voiceResourceIds).filter((voice) => voice !== undefined);
    const visibleBatches = history ? p.batches : p.batches.slice(-3);
    const total = p.scripts.length;
    useEffect(() => {
        if (open) scroll.current?.scrollTo(0, 0);
    }, [open, p.project?.id, p.scriptRunning]);
    useEffect(() => {
        setEditing(false);
        setDraft("");
        setEditError("");
    }, [selected?.id]);
    const startEdit = () => {
        if (!selected) return;
        setDraft(viralScriptEditText(selected));
        setEditError("");
        setEditing(true);
    };
    const save = async () => {
        if (!selected) return;
        let script: ViralScript;
        try {
            script = parseViralScriptEdit(draft, selected.id, selected.seconds);
        } catch (error) {
            setEditError(error instanceof Error ? error.message : "请检查分镜文案");
            return;
        }
        setEditError("");
        setSaving(true);
        const ok = await p.saveScript(script);
        setSaving(false);
        if (ok) setEditing(false);
    };
    const leaveEdit = (next: () => void) => {
        if (!editing) return next();
        modal.confirm({ title: "放弃未保存的修改？", okText: "放弃修改", cancelText: "继续编辑", onOk: () => (setEditing(false), next()) });
    };
    const removeBatch = (id: string, index: number) => {
        modal.confirm({
            title: `删除批次 ${index}？`,
            content: "这个批次的候选脚本会从历史中移除。已提交的视频任务会保留。",
            okText: "删除批次",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                try {
                    await p.removeBatch(id);
                    message.success("脚本批次已删除");
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "删除批次失败");
                }
            },
        });
    };
    return (
        <aside className="vp-panel" data-open={open} aria-hidden={!open} inert={!open} aria-label="爆款策划脚本">
            <div className="vp-panel-inner">
                <header className="vp-panel-head">
                    <div>
                        <h2>爆款策划脚本</h2>
                        <p>{compact ? "查看已生成的脚本，可在「视频设定」里调整参数后再生成" : "挑一条脚本，点「脚本预览」确认素材与参数后提交"}</p>
                    </div>
                    <button type="button" className="vp-icon-btn" aria-label="关闭脚本面板" onClick={() => leaveEdit(onClose)}>
                        <X size={16} />
                    </button>
                </header>
                {p.scriptRunning ? (
                    <div className="vp-panel-wait">
                        <ViralProgress
                            title="正在生成分镜脚本"
                            stage={p.project?.status === "analyzing" ? p.project.stage : "正在提交视频设定"}
                            progress={p.project?.status === "analyzing" ? p.project.progress : undefined}
                            detail={`${p.seconds} 秒 · ${p.options.count} 条候选脚本`}
                        />
                    </div>
                ) : (
                    <div className="vp-panel-scroll" ref={scroll} data-editing={editing || undefined} data-canvas-wheel-scroll>
                        <button type="button" className="vp-history" aria-expanded={history} onClick={() => setHistory(!history)} disabled={p.batches.length <= 3}>
                            <History size={14} />
                            <span>历史脚本</span>
                            <small>已加载 {total} 条</small>
                            {p.batches.length > 3 ? <ChevronDown size={14} className="vp-history-chevron" /> : null}
                        </button>
                        {p.batches.length ? (
                            <div className="vp-batches" role="tablist" aria-label="脚本批次">
                                {visibleBatches.map((b) => (
                                    <div key={b.id} className="vp-batch-row" role="presentation">
                                        <button type="button" role="tab" aria-selected={b.id === selectedBatch?.id} className="vp-batch" onClick={() => leaveEdit(() => b.scripts[0] && p.setSelectedId(b.scripts[0].id))}>
                                            <strong>批次 {b.index}</strong>
                                            <span>
                                                <i className="is-done" aria-hidden />
                                                <small>{b.scripts.length ? `${b.scripts.length} 条 · ${b.seconds} 秒` : "生成失败"}</small>
                                            </span>
                                        </button>
                                        <button type="button" className="vp-history-delete" aria-label={`删除批次 ${b.index}`} title="删除批次" disabled={p.running || saving} onClick={() => removeBatch(b.id, b.index)}>
                                            <Trash2 size={14} aria-hidden />
                                        </button>
                                    </div>
                                ))}
                            </div>
                        ) : null}
                        {selectedBatch ? (
                            <div className="vp-script-cards">
                                {selectedBatch.scripts.map((s, i) => (
                                    <button key={s.id} type="button" className="vp-script-card" aria-pressed={s.id === selected?.id} onClick={() => leaveEdit(() => p.setSelectedId(s.id))}>
                                        <span className="vp-badge">脚本 {i + 1}</span>
                                        <strong>{s.title || `候选脚本 ${i + 1}`}</strong>
                                        {s.hook ? <small>{s.hook}</small> : null}
                                    </button>
                                ))}
                            </div>
                        ) : null}
                        {selected ? (
                            <section className="vp-selected">
                                <header>
                                    <h3>选中脚本（逐秒分镜）</h3>
                                    <span>{selected.seconds} 秒</span>
                                    {editing ? (
                                        <span className="vp-edit-actions">
                                            <Button size="small" onClick={() => setEditing(false)}>
                                                取消
                                            </Button>
                                            <Button size="small" type="primary" loading={saving} icon={<Check size={13} />} onClick={() => void save()}>
                                                完成
                                            </Button>
                                        </span>
                                    ) : (
                                        <Button size="small" icon={<Pencil size={13} />} disabled={p.running} onClick={startEdit}>
                                            编辑
                                        </Button>
                                    )}
                                </header>
                                <div className="vp-selected-card" key={selected.id}>
                                    {editing ? (
                                        <>
                                            <textarea className="vp-script-editor" aria-label="分镜脚本文案" value={draft} onChange={(event) => setDraft(event.target.value)} spellCheck={false} />
                                            {editError ? (
                                                <p className="vp-warn" role="alert">
                                                    {editError}
                                                </p>
                                            ) : null}
                                        </>
                                    ) : (
                                        <ScriptBody script={selected} media={[...media.images, ...scriptVoices]} />
                                    )}
                                </div>
                            </section>
                        ) : (
                            <div className="vp-panel-empty">
                                <p>还没有脚本</p>
                                <span>在「视频设定」中点击「生成分镜脚本」。</span>
                            </div>
                        )}
                    </div>
                )}
                <footer className="vp-panel-foot">
                    {onRegenerate ? (
                        <Button icon={<RefreshCw size={14} />} disabled={p.running || !p.fresh || Boolean(p.missing)} onClick={() => leaveEdit(onRegenerate)}>
                            {regenerateLabel}
                        </Button>
                    ) : null}
                    {compact ? null : (
                        <Button type="primary" className="vp-preview-btn" icon={<ChevronRight size={14} />} iconPlacement="end" disabled={!selected || !p.fresh || p.running || editing} onClick={onPreview}>
                            脚本预览
                        </Button>
                    )}
                </footer>
            </div>
        </aside>
    );
}

export function useCreditsQuote(
    state: EcommerceVideoState,
    seconds: number[],
    referenceCount: number,
    generateAudio = state.canGenerateAudio && state.audio !== "mute",
    audioCount = 0,
    referenceVideoDurationsMs: number[] = [],
    continuationReference = true,
) {
    const creditsEnabled = useUserStore((s) => s.features.creditsEnabled);
    const [quote, setQuote] = useState<{ key: string; credits: number | null; usage: boolean }>();
    const key = JSON.stringify([state.selectedModel, state.ratio, state.resolution, seconds, referenceCount, generateAudio, audioCount, referenceVideoDurationsMs, continuationReference]);
    const canQuote = Boolean(creditsEnabled && state.selectedModel && seconds.length);
    useEffect(() => {
        if (!canQuote) return;
        const controller = new AbortController();
        quoteReplicationTasks({
            config: state.config,
            model: state.selectedModel,
            ratio: state.ratio,
            resolution: state.resolution,
            seconds,
            referenceCount,
            referenceMode: "reference",
            generateAudio,
            audioCount,
            referenceVideoDurationsMs,
            continuationReference,
            signal: controller.signal,
        })
            .then((q) => {
                if (!controller.signal.aborted) setQuote({ key, credits: q.credits, usage: q.usage });
            })
            .catch(() => {
                if (!controller.signal.aborted) setQuote({ key, credits: null, usage: false });
            });
        return () => controller.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [canQuote, state.config, key]);
    const current = canQuote && quote?.key === key ? quote : null;
    return { credits: current?.credits ?? null, usage: current?.usage ?? false, loading: canQuote && !current, enabled: creditsEnabled, failed: Boolean(current && current.credits === null && !current.usage) };
}

export function creditsLabel(value: number | null) {
    return value === null ? "" : value.toLocaleString("zh-CN", { maximumFractionDigits: 2 });
}

/** 中枢和首页按选中的脚本分段报价，与生成预览保持一致。 */
export function useScriptCreditsQuote(state: EcommerceVideoState, p: ViralPlan, selected = true) {
    const media = useViralMedia(p);
    const imageCount = media.images.length + viralReferenceItems(p).filter(referenceReady).length + (p.options.referenceDelivery === "frames" ? p.options.referenceFrameIds?.length || 0 : 0);
    const segments = selected && p.selected ? p.selectedSegments : p.exactSegments;
    const voiceCount = p.voices.filter((voice) => voice.resourceId && !voice.error).length;
    const videoCount = viralReferenceVideoDurations(state, p).length;
    const tailFrameContinuation = segments.length > 1 && imageCount + 1 <= p.limit && imageCount + voiceCount + videoCount < 20;
    const usePrepared = Boolean(selected && p.selected && p.fresh && !p.scriptModelIssue);
    const provisional = useCreditsQuote(state, usePrepared ? [] : segments.map((s) => s.seconds), imageCount, p.generateAudio, voiceCount, viralReferenceVideoDurations(state, p), tailFrameContinuation);
    const batch = p.batches.find((value) => value.scripts.some((script) => script.id === p.selected?.id));
    const logicalModelId = logicalModelIDForConfig({ ...state.config, model: state.selectedModel }) || undefined;
    const input: ViralPrepareInput | null = p.selected
        ? {
              scriptId: p.selected.id,
              autoFit: true,
              segments: [],
              voiceResourceIds: batch?.inputs?.voiceResourceIds || p.voices.filter((voice) => voice.resourceId && !voice.error).map((voice) => voice.resourceId),
              referenceIds: viralReferenceItems(p)
                  .filter(referenceReady)
                  .map((item) => item.id),
              model: modelOptionName(state.selectedModel),
              logicalModelId,
              channelId: logicalModelId ? undefined : resolveModelChannel(state.config, state.selectedModel)?.id,
              modelLabel: modelDisplayName(state.config, state.selectedModel),
              ratio: state.ratio,
              resolution: state.resolution,
              shotSeconds: state.buildParameters().shotSeconds || [],
              generateAudio: p.generateAudio,
              maxReferenceImages: p.limit,
              maxReferenceAudios: p.maxAudios,
              estimatedCredits: 0,
          }
        : null;
    const preparation = useViralPreparation(p.project?.id || "", input, usePrepared, JSON.stringify(p.selected));
    return usePrepared
        ? {
              enabled: provisional.enabled,
              credits: preparation.prepared?.estimatedCredits ?? null,
              usage: false,
              loading: preparation.loading,
              failed: Boolean(preparation.error),
              error: preparation.error,
              segments: preparation.prepared?.segments || [],
              actualDuration: preparation.prepared?.actualDuration,
          }
        : { ...provisional, segments, actualDuration: undefined, error: "" };
}

function viralReferenceVideoDurations(state: EcommerceVideoState, p: ViralPlan): number[] {
    if (!state.video || p.options.referenceDelivery === "frames") return [];
    return [Math.max(0, (state.trim?.endMs || state.video.durationMs || 0) - (state.trim?.startMs || 0))];
}

/** 「脚本预览」弹窗：确认参考图 / 参考音频 / 逐段提示词与模型参数后提交生成。 */
export function ViralPreviewModal({
    state,
    p,
    open,
    onClose,
    onSubmitted,
    referenceItems,
    onModelChange,
    autoSubmit,
}: {
    state: EcommerceVideoState;
    p: ViralPlan;
    open: boolean;
    onClose: () => void;
    onSubmitted: () => void;
    referenceItems: ViralReferenceItem[];
    onModelChange: (model: string) => void;
    /** 一键生成：不弹窗，校验通过就直接提交；有需要用户处理的问题时才显示弹窗。 */
    autoSubmit?: boolean;
}) {
    const { message } = App.useApp();
    const media = useViralMedia(p);
    const script = p.selected;
    const batch = p.batches.find((b) => b.scripts.some((s) => s.id === script?.id));
    const inputs = batch?.inputs;
    const subtitle = viralSubtitleSettings(inputs);
    const generateAudio = p.generateAudio;
    const segmentsKey = JSON.stringify([script?.id, state.selectedModel]);
    const [promptDrafts, setPromptDrafts] = useState<Record<string, { values: string[]; seconds: number[]; labels: Record<string, string>; referenceLayout?: string; referenceMapping?: Record<string, string> }>>({});
    const [expanded, setExpanded] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    const submitLock = useRef(false);
    const [excluded, setExcluded] = useState<Record<string, string[]>>({});
    const [missingApproval, setMissingApproval] = useState("");
    const scriptId = script?.id || "";
    const excludedIds = excluded[scriptId] || [];
    const readyReferences = referenceItems.filter(referenceReady);
    const attachedReferences = readyReferences
        .filter((item) => !excludedIds.includes(item.id))
        .map((item, index) => ({
            ...item,
            resourceId: item.run!.outputResourceId,
            label: `图片${media.images.length + index + 1}`,
        }));
    const savedVoices = inputs ? viralBatchVoices(media.voices, inputs.voiceResourceIds || []) : media.voices.slice(0, p.maxAudios);
    const previewVoices = savedVoices.filter((voice) => voice !== undefined);
    const voiceIds = previewVoices.map((voice) => voice.resourceId);
    const videoDurations = viralReferenceVideoDurations(state, p);
    const imageCount = media.images.length + attachedReferences.length + (p.options.referenceDelivery === "frames" ? p.options.referenceFrameIds?.length || 0 : 0);
    const missingReferenceCount = referenceItems.length - attachedReferences.length;
    const referenceKey = JSON.stringify([scriptId, attachedReferences.map((item) => item.id)]);
    const contextKey = JSON.stringify([p.project?.id, scriptId, attachedReferences.map((item) => [item.id, item.resourceId])]);
    const [referenceContext, setReferenceContext] = useState<{ key: string; descriptions?: Record<string, string>; error?: string }>();
    const [contextAttempt, setContextAttempt] = useState(0);
    useEffect(() => {
        if (!open) return;
        const [projectId, id, images] = JSON.parse(contextKey) as [string | null, string, Array<[string, string]>];
        if (!projectId || !id || !images.length) return;
        const controller = new AbortController();
        void readViralReferenceImages(
            projectId,
            id,
            images.map(([needId]) => needId),
            controller.signal,
        )
            .then((descriptions) => {
                if (!controller.signal.aborted) setReferenceContext({ key: contextKey, descriptions });
            })
            .catch((error: unknown) => {
                if (!controller.signal.aborted) setReferenceContext({ key: contextKey, error: error instanceof Error ? error.message : "识别参考图失败" });
            });
        return () => controller.abort();
    }, [open, contextKey, contextAttempt]);
    const currentContext = referenceContext?.key === contextKey ? referenceContext : undefined;
    const contextLoading = attachedReferences.length > 0 && !currentContext;
    const visualDescriptions = currentContext?.descriptions || {};
    const allowMissingReferences = missingReferenceCount > 0 && missingApproval === referenceKey;
    const savedPrompts = promptDrafts[segmentsKey];
    const editedPrompts = savedPrompts
        ? savedPrompts.values.map((value) =>
              savedPrompts.referenceLayout
                  ? value
                  : value.replace(/@图片\d+/g, (token) => {
                        const id = savedPrompts.labels[token];
                        if (!id) return token;
                        const attached = attachedReferences.find((item) => item.id === id);
                        return attached ? `@${attached.label}` : `【未选用参考图：${referenceItems.find((item) => item.id === id)?.name || "补充图"}】`;
                    }),
          )
        : [];
    const logicalModelId = logicalModelIDForConfig({ ...state.config, model: state.selectedModel }) || undefined;
    const preparationInput: ViralPrepareInput | null = script
        ? {
              scriptId: script.id,
              title: `爆款策划 · ${script.title}`.slice(0, 60),
              autoFit: !savedPrompts,
              referenceLayout: savedPrompts?.referenceLayout,
              segments: editedPrompts.map((prompt, index) => ({ prompt, seconds: savedPrompts!.seconds[index] })),
              voiceResourceIds: voiceIds,
              referenceIds: attachedReferences.map((item) => item.id),
              allowMissingReferences,
              model: modelOptionName(state.selectedModel),
              logicalModelId,
              channelId: logicalModelId ? undefined : resolveModelChannel(state.config, state.selectedModel)?.id,
              modelLabel: modelDisplayName(state.config, state.selectedModel),
              ratio: state.ratio,
              resolution: state.resolution,
              shotSeconds: state.buildParameters().shotSeconds || [],
              generateAudio,
              maxReferenceImages: p.limit,
              maxReferenceAudios: p.maxAudios,
              estimatedCredits: 0,
          }
        : null;
    const preparation = useViralPreparation(p.project?.id || "", preparationInput, open && p.fresh && !p.scriptModelIssue && !contextLoading && !currentContext?.error, JSON.stringify(script));
    const prepared = preparation.prepared;
    const seconds = prepared?.actualDuration || script?.seconds || p.seconds;
    let fallbackStart = 0;
    const segments =
        prepared?.segments ||
        (savedPrompts?.seconds || []).map((duration) => {
            const start = fallbackStart;
            fallbackStart += duration;
            return { start, end: fallbackStart, seconds: duration };
        });
    const prompts = savedPrompts ? editedPrompts : prepared?.segments.map((segment) => segment.prompt) || [];
    const tailFrameContinuation = prepared?.tailFrameContinuation === true;
    useEffect(() => {
        if (!open) {
            setPromptDrafts({});
            setMissingApproval("");
        }
    }, [open]);
    const missingVoice = savedVoices.some((voice) => !voice);
    const referenceMapping = prepared?.referenceMapping || savedPrompts?.referenceMapping || {};
    const referenceToken = (id: string, label: string) => referenceMapping[id] || `@${label}`;
    const bindings = segments.map((_, index) => {
        const mentions = new Set(Array.from((prompts[index] || "").matchAll(/@图片\d+(?:的第\d+格)?/g), (match) => match[0]));
        return attachedReferences.filter((item) => mentions.has(referenceToken(item.resourceId, item.label)));
    });
    const promptReferences = [...media.images, ...attachedReferences.map((item) => ({ ...item, kind: "image" as const })), ...previewVoices].map((item) => {
        const token = referenceToken(item.resourceId, item.label);
        return { ...viralMentionReference(item), label: token.replace(/^@/, ""), title: `${token} · ${item.name}`, mentionToken: token };
    });
    const creditsEnabled = useUserStore((store) => store.features.creditsEnabled);
    const quote = { enabled: creditsEnabled, loading: preparation.loading, failed: Boolean(preparation.error), credits: prepared?.estimatedCredits ?? null, usage: false };
    // 将批次中的音色角色、出镜图片和默认音色追加到视频提示词。
    const labelOf = (id: string) => [...media.images, ...previewVoices].find((m) => m.resourceId === id)?.label || "";
    const voiceSection = viralVoiceSection(inputs ? inputs.voiceBindings || [] : p.options.bindings, voiceIds, labelOf);
    // The server evaluates the complete prompt, including delivery and bindings.
    const finalPrompt = (i: number) => prompts[i] || "";
    const withBindings = finalPrompt;
    const specPending = (state.ratios.length > 0 && !state.ratios.includes(state.ratio)) || (state.resolutions.length > 0 && !state.resolutions.includes(state.resolution));
    const blocked = (() => {
        if (!script) return "请先选择一条脚本";
        if (p.modelLockIssue || p.scriptModelIssue) return p.modelLockIssue || p.scriptModelIssue;
        if (!p.fresh) return "商品素材已变化，请重新识别并生成分镜脚本";
        if (preparation.loading) return "正在按当前模型调整分段并核对文本";
        if (preparation.error) return preparation.error;
        if (!inputs && (!p.analysis?.scriptReady || batch?.id !== p.batches.at(-1)?.id)) return "这条历史脚本缺少当前素材记录，请重新生成分镜脚本";
        if (missingVoice) return "脚本引用的参考音色已移除，请重新生成分镜脚本";
        if (!state.selectedModel || !state.profile) return "请选择可用的视频模型";
        if (specPending && !prepared) return "请选择该模型支持的画面比例和分辨率";
        if (!prepared || !segments.length) return "正在准备当前模型的视频方案";
        if (!media.images.length) return "没有可用的商品图";
        // Media capacities and timings are checked against the prepared execution
        // plan by the server; raw draft counts may differ after model adaptation.
        if (prompts.some((value) => value.includes("【未选用参考图："))) return "请重新选用提示词引用的参考图，或删除该引用";
        if (prompts.some((value) => [...value.matchAll(/@图片(\d+)/g)].some((match) => Number(match[1]) > imageCount))) return "提示词引用了未选中的图片，请检查图片编号";
        if (missingReferenceCount && !allowMissingReferences) return "请补齐分镜参考图，或确认继续生成";
        if (contextLoading) return "Agent 正在识别已选参考图";
        if (currentContext?.error) return "参考图识别失败，请重试或取消选用";
        if (prompts.some((v) => !v.trim())) return "提示词不能为空";
        return "";
    })();
    const submit = async () => {
        if (!script || blocked || submitLock.current || p.running) return false;
        submitLock.current = true;
        setSubmitting(true);
        const created = await p.generate({
            autoFit: prepared?.autoFit ?? !savedPrompts,
            referenceLayout: prepared?.referenceLayout,
            scriptId: script.id,
            title: `爆款策划 · ${script.title}`.slice(0, 60),
            segments: segments.map((s, i) => ({ seconds: s.seconds, prompt: finalPrompt(i) })),
            voiceResourceIds: voiceIds,
            referenceIds: attachedReferences.map((item) => item.id),
            allowMissingReferences,
            estimatedCredits: quote.credits || 0,
        });
        submitLock.current = false;
        setSubmitting(false);
        if (created?.status === "failed") {
            message.error(created.error || "视频任务提交失败");
            return false;
        }
        if (created) {
            message.success("已提交生成，右侧作品区可查看进度");
            onSubmitted();
            return true;
        }
        return false;
    };
    // 一键生成：参考图识别、报价这类会自己结束的等待就等；其余拦截原因要用户处理，才把弹窗显示出来。
    const [autoFallback, setAutoFallback] = useState(false);
    const autoFired = useRef(false);
    useEffect(() => {
        if (!open) {
            setAutoFallback(false);
            autoFired.current = false;
            return;
        }
        if (!autoSubmit || autoFallback || autoFired.current || submitting || p.running) return;
        if (contextLoading || preparation.loading) return;
        if (blocked) {
            setAutoFallback(true);
            message.info(blocked);
            return;
        }
        autoFired.current = true;
        void submit().then((ok) => {
            // 提交没被受理（失败已提示）：显示弹窗方便调整后重试。
            if (!ok) setAutoFallback(true);
        });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, autoSubmit, autoFallback, submitting, p.running, contextLoading, preparation.loading, blocked]);
    const visible = open && (!autoSubmit || autoFallback);
    const copy = async () => {
        try {
            await navigator.clipboard.writeText(prompts.map((_, i) => withBindings(i)).join("\n\n"));
            message.success("提示词已复制");
        } catch {
            message.info("浏览器不允许写入剪贴板");
        }
    };
    return (
        <AppModal open={visible} onCancel={onClose} width={expanded ? 1180 : 960} footer={null} flush className="vp-modal" title={null} closable={false} centered>
            <div className="vp-modal-inner" data-expanded={expanded}>
                <header className="vp-modal-head">
                    <div>
                        <h2>生成爆款策划视频</h2>
                        <p>确认素材、提示词与视频规格后生成</p>
                    </div>
                    <button type="button" className="vp-icon-btn is-round" aria-label="关闭" onClick={onClose}>
                        <X size={16} />
                    </button>
                </header>
                <div className="vp-modal-body" data-canvas-wheel-scroll>
                    <div className="vp-modal-refs">
                        <section className="vp-ref-card">
                            <header>
                                <strong>参考图片</strong>
                                <span>
                                    {prepared?.referenceCounts ? `保留 ${media.images.length + attachedReferences.length} 张原图 · 本次发送 ${prepared.referenceCounts.images} 张` : `原图 ${media.images.length + attachedReferences.length} 张 · 待模型核对`}
                                </span>
                            </header>
                            <div className="vp-ref-thumbs">
                                {media.images.map((m) => (
                                    <figure key={m.resourceId}>
                                        <img src={resourceFileUrl(m.resourceId)} alt={m.name} />
                                        <figcaption>{referenceToken(m.resourceId, m.label)}</figcaption>
                                    </figure>
                                ))}
                                {readyReferences.map((item) => {
                                    const attached = attachedReferences.find((ref) => ref.id === item.id);
                                    return (
                                        <figure key={item.id} className="vp-generated-ref" data-excluded={!attached || undefined}>
                                            <img src={resourceFileUrl(item.run!.outputResourceId)} alt={item.name} />
                                            <figcaption>
                                                {attached ? referenceToken(attached.resourceId, attached.label) : "未选用"} · {item.name}
                                            </figcaption>
                                            <Checkbox
                                                checked={Boolean(attached)}
                                                disabled={submitting}
                                                aria-label={`使用${item.name}参考图`}
                                                onChange={(event) => setExcluded((current) => ({ ...current, [scriptId]: event.target.checked ? excludedIds.filter((id) => id !== item.id) : [...excludedIds, item.id] }))}
                                            />
                                        </figure>
                                    );
                                })}
                            </div>
                            {referenceItems.length ? (
                                <div className="vp-preview-ref-controls">
                                    {referenceItems.some(referenceActive) ? (
                                        <span className="vp-muted" role="status">
                                            参考图生成中
                                        </span>
                                    ) : null}
                                    {attachedReferences.length ? (
                                        <span className={currentContext?.error ? "vp-warn" : "vp-muted"} role="status">
                                            {contextLoading ? "Agent 正在识别参考图" : currentContext?.error || "Agent 已识别参考图"}
                                        </span>
                                    ) : null}
                                    {attachedReferences.length && currentContext?.error ? (
                                        <Button
                                            size="small"
                                            onClick={() => {
                                                setReferenceContext(undefined);
                                                setContextAttempt((n) => n + 1);
                                            }}
                                        >
                                            重试识别
                                        </Button>
                                    ) : null}
                                    {missingReferenceCount ? (
                                        <Checkbox disabled={submitting} checked={allowMissingReferences} onChange={(event) => setMissingApproval(event.target.checked ? referenceKey : "")}>
                                            继续生成，接受未补图元素可能在切镜时变化
                                        </Checkbox>
                                    ) : null}
                                </div>
                            ) : null}
                        </section>
                        <section className="vp-ref-card">
                            <header>
                                <strong>参考音频</strong>
                                <span>选填 · 锁音色</span>
                            </header>
                            {previewVoices.length ? (
                                <div className="vp-voice-chips">
                                    {previewVoices.map((voice) => (
                                        <span key={voice.resourceId}>
                                            <Check size={12} />@{voice.label} <small>{voice.name}</small>
                                        </span>
                                    ))}
                                </div>
                            ) : (
                                <p className="vp-muted">未选择参考音色</p>
                            )}
                        </section>
                    </div>
                    <div className="vp-prompt-head">
                        <strong>提示词（逐秒分镜）</strong>
                        {segments.length > 1 ? <span>超过模型单次时长，将分 {segments.length} 段生成后自动合成</span> : null}
                        <Button size="small" icon={<Copy size={13} />} onClick={() => void copy()}>
                            复制
                        </Button>
                    </div>
                    {prepared?.adjustments.length ? (
                        <p className="vp-muted" role="status">
                            {prepared.adjustments.join("；")}
                        </p>
                    ) : null}
                    {preparation.loading ? (
                        <p className="vp-muted" role="status">
                            正在按当前模型调整分段并核对文本…
                        </p>
                    ) : null}
                    {preparation.error ? (
                        <Button size="small" onClick={preparation.retry}>
                            重新检查
                        </Button>
                    ) : null}
                    {segments.length > 0 ? (
                        <p className="vp-muted" data-testid="viral-billing-summary">
                            视频费用按当前模型的渠道价格计算：{segments.length} 次调用，共生成 {segments.reduce((sum, segment) => sum + segment.seconds, 0)} 秒，成片 {seconds} 秒。
                            {segments.reduce((sum, segment) => sum + segment.seconds, 0) > seconds ? "当前模型没有精确覆盖组合，多出的部分会自动裁剪；费用按实际生成次数或秒数计算。" : ""}
                            {segments.length > 1 && !tailFrameContinuation ? "当前模型的参考图名额已用满，片段按脚本顺序分别生成并自动拼接。" : ""}
                        </p>
                    ) : null}
                    <p className="vp-muted" data-testid="viral-subtitle-summary">
                        {subtitle.enabled ? `字幕：${subtitle.style.label}。按保存的脚本台词添加；修改台词请返回脚本编辑并保存。` : "字幕：不添加，保留干净画面。"}
                        {subtitle.overlays ? " 花字：开场标题、卖点标签与结尾引导在后期按脚本的字体与配色叠加。" : ""}
                    </p>
                    {!promptDrafts[segmentsKey] && Object.keys(promptDrafts).length > 0 ? <p className="vp-muted">已按当前模型重新分段。切回原模型可查看原片段的修改。</p> : null}
                    <div className="vp-prompts">
                        {segments.map((seg, i) => (
                            <div key={`${segmentsKey}-${i}`} className="vp-prompt">
                                {segments.length > 1 ? (
                                    <span className="vp-prompt-tag">
                                        片段 {i + 1} · {seg.start}–{seg.end}s · 生成 {seg.seconds}s
                                    </span>
                                ) : null}
                                <AntTooltip title={expanded ? "收起" : "放大编辑"}>
                                    <button type="button" className="vp-icon-btn vp-expand" aria-label={expanded ? "收起" : "放大编辑"} onClick={() => setExpanded(!expanded)}>
                                        {expanded ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
                                    </button>
                                </AntTooltip>
                                <MentionField
                                    value={prompts[i] || ""}
                                    references={promptReferences}
                                    onChange={(value) =>
                                        setPromptDrafts((current) => ({
                                            ...current,
                                            [segmentsKey]: {
                                                values: prompts.map((prompt, j) => (j === i ? value : prompt)),
                                                seconds: segments.map((segment) => segment.seconds),
                                                labels: Object.fromEntries(attachedReferences.map((item) => [`@${item.label}`, item.id])),
                                                referenceLayout: prepared?.referenceLayout || savedPrompts?.referenceLayout,
                                                referenceMapping,
                                            },
                                        }))
                                    }
                                />
                                {bindings[i]?.length ? (
                                    <div className="vp-segment-bindings">
                                        <strong>参考图绑定</strong>
                                        {bindings[i].map((item) => (
                                            <span key={item.id}>
                                                {VIRAL_REFERENCE_KINDS[item.kind].label} · {item.name} · {referenceToken(item.resourceId, item.label)}
                                                {visualDescriptions[item.id] ? ` · ${visualDescriptions[item.id]}` : ""}
                                            </span>
                                        ))}
                                    </div>
                                ) : null}
                                <small className="vp-count">
                                    {Array.from(prompts[i] || "").length} 字 · {prepared ? "完整提示词已通过模型校验" : "等待完整提示词校验"}
                                </small>
                            </div>
                        ))}
                    </div>
                    <p className="vp-muted vp-voice-note">
                        {inputs?.displayOnly
                            ? "仅展示。保留环境声和配乐，去掉口播、旁白和对白。"
                            : voiceIds.length
                              ? `将使用 ${previewVoices.map((voice) => "@" + voice.label).join("、")} 锁定口播音色。`
                              : "未选择参考音色，最终视频将由模型按脚本台词自动生成口播声线，声音风格可能与预期有偏差。"}
                        {voiceSection ? " 已按「音色与图片绑定」在每段提示词末尾附上音色分配。" : ""}
                    </p>
                </div>
                <footer className="vp-modal-foot">
                    {state.ratios.length ? <Select aria-label="画面比例" value={prepared?.ratio || state.ratio} onChange={state.setRatio} disabled={submitting} options={state.ratios.map((ratio) => ({ value: ratio, label: ratio }))} /> : null}
                    <div className="vp-foot-model">
                        <ModelPicker
                            config={state.config}
                            value={state.selectedModel}
                            onChange={(model) => {
                                if (!submitting) onModelChange(model);
                            }}
                            closeOnSelect
                            capability="video"
                            modelFilter={state.systemModel}
                            className="creation-model-picker"
                            variant="creation"
                            showSelectedPrice={false}
                            showOptionPrices
                            modelDisabledReason={() => (submitting || p.modelLocked ? "请等待当前任务完成" : "")}
                        />
                    </div>
                    {state.resolutions.length ? (
                        <Select
                            aria-label="分辨率"
                            value={prepared?.resolution || state.resolution}
                            onChange={state.setResolution}
                            disabled={submitting}
                            options={state.resolutions.map((resolution) => ({ value: resolution, label: resolution.toUpperCase() }))}
                        />
                    ) : null}
                    <span className="vp-chip">时长 {seconds} 秒</span>
                    <span className="vp-foot-spacer" />
                    {quote.enabled ? (
                        <span className="vp-credits" aria-live="polite">
                            <CreditStar aria-hidden="true" />
                            {quote.loading ? "…" : quote.credits !== null ? creditsLabel(quote.credits) : quote.usage ? "按实际用量结算" : "—"}
                        </span>
                    ) : null}
                    <AntTooltip title={blocked}>
                        <Button type="primary" size="large" className="vp-submit" loading={submitting} disabled={Boolean(blocked) || p.running} onClick={() => void submit()}>
                            提交生成
                        </Button>
                    </AntTooltip>
                    {blocked ? (
                        <p className="vp-submit-blocked vp-warn" role="status">
                            {blocked}
                        </p>
                    ) : null}
                </footer>
            </div>
        </AppModal>
    );
}
