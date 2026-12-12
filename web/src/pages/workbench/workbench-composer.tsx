import { Button, Popover, Progress, Select, Switch } from "antd";
import {
    ArrowRight,
    ArrowUp,
    BookmarkPlus,
    Check,
    ChevronDown,
    ChevronUp,
    Clapperboard,
    ImagePlus,
    Images,
    ListChecks,
    Maximize2,
    Megaphone,
    Mic,
    Palette,
    PenLine,
    Plus,
    ScanSearch,
    ShoppingBag,
    SlidersHorizontal,
    Sparkles,
    UserRound,
    X,
} from "lucide-react";
import { useEffect, useMemo, useState, type DragEvent, type ReactNode } from "react";

import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { videoDurationOptions, type VideoCapabilityConfig } from "@/lib/model-capabilities";
import { promptHasPhrase } from "@/lib/prompt-phrases";
import { cn } from "@/lib/utils";
import type { WorkbenchKind, WorkbenchPromptPreset, WorkbenchReferenceSlot, WorkbenchTool } from "@/services/api/workbench";

import { workbenchMediaLabel } from "./workbench-catalog";
import { workbenchReferenceLabels, workbenchSubmitLabel } from "./workbench-input";
import { WORKBENCH_EXAMPLES, workbenchRatioUsage, workbenchSceneTone, workbenchToolSubtitle, type InspirationGroup, type SceneTone } from "./workbench-presets";

export type WorkbenchReference = {
    id: string;
    name: string;
    kind: "image" | "video" | "audio";
    resourceId?: string;
    previewUrl: string;
    progress: number;
    uploading: boolean;
    error?: string;
    slotKey?: string;
};

export const TONE_ICONS: Record<SceneTone, typeof ShoppingBag> = {
    product: ShoppingBag,
    people: UserRound,
    scene: Images,
    detail: ScanSearch,
    marketing: Megaphone,
    video: Clapperboard,
    creative: Palette,
};

export function SceneGlyph({ tool, kind, size = "md" }: { tool: WorkbenchTool | null; kind: WorkbenchKind; size?: "sm" | "md" | "lg" }) {
    const tone = workbenchSceneTone(tool, kind);
    const Icon = tool ? TONE_ICONS[tone] : PenLine;
    const image = tool?.coverUrl || tool?.iconUrl;
    return (
        <span className={cn("wb-scene-glyph", `is-${size}`)} data-tone={tool ? tone : "free"} aria-hidden>
            {image ? <img src={image} alt="" loading="lazy" /> : <Icon />}
        </span>
    );
}

export function ComposerSection({ title, hint, aside, children, className }: { title: string; hint?: ReactNode; aside?: ReactNode; children: ReactNode; className?: string }) {
    return (
        <section className={cn("wb-section", className)} aria-label={title}>
            <header className="wb-section-head">
                <div className="wb-section-title">
                    <h3>{title}</h3>
                    {hint ? <span>{hint}</span> : null}
                </div>
                {aside ? <div className="wb-section-aside">{aside}</div> : null}
            </header>
            {children}
        </section>
    );
}

export function SceneSection({
    kind,
    tool,
    quickTools,
    loading,
    error,
    onOpenLibrary,
    onChoose,
    onRetry,
}: {
    kind: WorkbenchKind;
    tool: WorkbenchTool | null;
    quickTools: WorkbenchTool[];
    loading: boolean;
    error: string;
    onOpenLibrary: () => void;
    onChoose: (tool: WorkbenchTool | null) => void;
    onRetry: () => void;
}) {
    const subtitle = tool ? workbenchToolSubtitle(tool) : kind === "image" ? "不套用场景模板，直接描述想要的商品画面" : "不套用场景模板，直接描述镜头里发生什么";
    return (
        <ComposerSection
            title="出品场景"
            hint={tool ? undefined : "自动套用模板与素材要求"}
            aside={
                <Button size="small" type="text" className="wb-text-action" onClick={onOpenLibrary}>
                    全部场景
                    <ArrowRight className="size-3.5" />
                </Button>
            }
        >
            <button type="button" className="wb-scene-current" onClick={onOpenLibrary} aria-haspopup="dialog" title={tool ? `${tool.name}\n${subtitle}` : "选择出品场景"}>
                <SceneGlyph tool={tool} kind={kind} size="lg" />
                <span className="wb-scene-current-copy">
                    <strong>{tool?.name || "自由创作"}</strong>
                    <small>{subtitle}</small>
                </span>
                <span className="wb-scene-current-switch">更换</span>
            </button>
            {error ? (
                <div className="wb-inline-error" role="alert">
                    <span>{error}</span>
                    <Button size="small" onClick={onRetry}>
                        重试
                    </Button>
                </div>
            ) : loading ? (
                <div className="wb-scene-chips is-loading" aria-hidden>
                    {Array.from({ length: 4 }, (_, index) => (
                        <span key={index} className="wb-skeleton-chip" />
                    ))}
                </div>
            ) : quickTools.length ? (
                <div className="wb-scene-chips" role="group" aria-label="常用场景">
                    {quickTools.map((item) => (
                        <button key={item.id} type="button" className="wb-chip" aria-pressed={item.id === tool?.id} title={workbenchToolSubtitle(item) || item.name} onClick={() => onChoose(item.id === tool?.id ? null : item)}>
                            {item.name}
                        </button>
                    ))}
                </div>
            ) : null}
        </ComposerSection>
    );
}

function slotRequirementText(slot: WorkbenchReferenceSlot) {
    const media = slot.mediaTypes.map(workbenchMediaLabel).join(" / ");
    return slot.required || slot.minCount > 0 ? `${media} · 必填` : `${media} · 可选`;
}

function ReferenceThumb({ reference, kind, badgeText, onRemove }: { reference: WorkbenchReference; kind: WorkbenchKind; badgeText?: string; onRemove: () => void }) {
    return (
        <div className={cn("wb-ref is-slot-tile", reference.error && "is-error")} title={reference.error || reference.name}>
            <span className="wb-ref-media">
                {reference.kind === "video" ? (
                    <video src={reference.previewUrl} muted playsInline preload="metadata" />
                ) : reference.kind === "audio" ? (
                    <span className="wb-ref-audio">
                        <Mic />
                    </span>
                ) : reference.previewUrl ? (
                    <img src={reference.previewUrl} alt={reference.name} loading="lazy" />
                ) : (
                    <span className="wb-ref-audio">
                        <ImagePlus />
                    </span>
                )}
                {reference.uploading ? (
                    <span className="wb-ref-progress">
                        <Progress type="circle" percent={Math.round(reference.progress)} size={30} strokeWidth={10} showInfo={false} />
                    </span>
                ) : null}
                {reference.error ? <span className="wb-ref-error">{reference.resourceId ? "读取失败" : "上传失败"}</span> : null}
            </span>
            <button type="button" className="wb-ref-remove" data-icon-only aria-label={`移除${reference.name}`} onClick={onRemove}>
                <X />
            </button>
            {!reference.error && (badgeText || (kind === "video" && reference.kind === "image")) ? <span className="wb-ref-tag">{badgeText || "参考图"}</span> : null}
        </div>
    );
}

function hasDraggedFiles(event: DragEvent) {
    return Array.from(event.dataTransfer?.types || []).includes("Files");
}

export const referenceSources = [
    { label: "商品", key: "product", media: "image" },
    { label: "模特", key: "model", media: "image" },
    { label: "场景", key: "scene", media: "image" },
    { label: "声音", key: "voice", media: "audio" },
] as const;

function WorkbenchReferenceStrip({
    kind,
    tool,
    references,
    unslottedLimit,
    availableMedia,
    onOpenPicker,
    onDropFiles,
    onRemove,
    onInsertMention,
}: {
    kind: WorkbenchKind;
    tool: WorkbenchTool | null;
    references: WorkbenchReference[];
    unslottedLimit: number;
    availableMedia: WorkbenchReference["kind"][];
    onOpenPicker: (slotKey?: string, acceptOverride?: WorkbenchReference["kind"][]) => void;
    onDropFiles: (files: File[], slotKey?: string) => void;
    onRemove: (reference: WorkbenchReference) => void;
    onInsertMention: (reference: WorkbenchReference) => void;
}) {
    const [dragging, setDragging] = useState(false);
    const declaredSlots = tool?.inputContract?.slots || [];
    const labels = workbenchReferenceLabels(references);

    if (!declaredSlots.length && unslottedLimit <= 0 && !references.length) return null;

    return (
        <div
            className={cn("wb-ref-strip", dragging && "is-dragging")}
            onDragOver={(event) => {
                if (!hasDraggedFiles(event)) return;
                event.preventDefault();
                setDragging(true);
            }}
            onDragLeave={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
            }}
            onDrop={(event) => {
                if (!hasDraggedFiles(event)) return;
                event.preventDefault();
                setDragging(false);
                onDropFiles(Array.from(event.dataTransfer.files));
            }}
        >
            {declaredSlots.length ? (
                declaredSlots.map((slot) => {
                    const items = references.filter((item) => item.slotKey === slot.key);
                    const required = slot.required || slot.minCount > 0;
                    const missing = items.filter((item) => item.resourceId && !item.uploading && !item.error).length < Math.max(slot.minCount, required ? 1 : 0);
                    const full = items.length >= slot.maxCount;
                    return (
                        <div key={slot.key} className="wb-strip-group">
                            {items.map((ref) => (
                                <ReferenceThumb key={ref.id} reference={ref} kind={kind} badgeText={slot.name} onRemove={() => onRemove(ref)} />
                            ))}
                            {!full ? (
                                <button type="button" className={cn("wb-ref-tile-add", !items.length && "is-wide", missing && "is-missing")} onClick={() => onOpenPicker(slot.key, slot.mediaTypes)}>
                                    <span className="wb-ref-tile-add-icon">
                                        <ImagePlus />
                                    </span>
                                    <span className="wb-ref-tile-add-copy">
                                        <strong>
                                            {slot.name || "添加素材"}
                                            {required ? "（必填）" : ""}
                                        </strong>
                                        {!items.length ? <small>{slotRequirementText(slot)}</small> : null}
                                    </span>
                                </button>
                            ) : null}
                        </div>
                    );
                })
            ) : (
                <>
                    {references.map((ref, index) => (
                        <div key={ref.id} className="wb-source-reference">
                            <ReferenceThumb reference={ref} kind={kind} badgeText={labels[index]} onRemove={() => onRemove(ref)} />
                            <button
                                type="button"
                                className="wb-source-mention"
                                disabled={!!ref.error || ref.uploading}
                                aria-label={`插入 @${labels[index]}`}
                                title={ref.error || `在${kind === "image" ? "描述" : "脚本"}中引用 @${labels[index]}`}
                                onClick={() => onInsertMention(ref)}
                            />
                        </div>
                    ))}
                    {referenceSources
                        .filter((source) => availableMedia.includes(source.media) && !references.some((item) => item.slotKey === "__starter_" + source.key))
                        .map((source) => (
                            <button type="button" key={source.key} className="wb-source-add" onClick={() => onOpenPicker("__starter_" + source.key, [source.media])} aria-label={"添加" + source.label}>
                                {source.media === "image" ? <img src={`/images/workbench/reference-${source.key}.webp`} alt="" /> : <Mic />}
                                <span>添加{source.label}</span>
                            </button>
                        ))}
                    {availableMedia.length > 0 && (
                        <button type="button" className="wb-source-add" aria-label={kind === "image" ? "添加参考图" : "添加参考素材"} onClick={() => onOpenPicker()}>
                            <Plus />
                            <span>点击添加</span>
                        </button>
                    )}
                </>
            )}
        </div>
    );
}

/** 一体化素材与提示词主卡，取代原来的分段长表单。 */
export function ComposerCard({
    kind,
    tool,
    commerce,
    preset,
    references,
    unslottedLimit,
    availableMedia,
    prompt,
    maxChars,
    editor,
    onOpenPicker,
    onDropFiles,
    onRemoveRef,
    onClearRefs,
    onChoosePreset,
    onInsertMention,
    onSavePrompt,
    onOpenSavedPrompts,
    onOpenExpanded,
    onOpenAiAssist,
    onOpenDirector,
    onUseExample,
}: {
    kind: WorkbenchKind;
    tool: WorkbenchTool | null;
    commerce: boolean;
    preset: WorkbenchPromptPreset | null;
    references: WorkbenchReference[];
    unslottedLimit: number;
    availableMedia: WorkbenchReference["kind"][];
    prompt: string;
    maxChars: number;
    editor: ReactNode;
    onOpenPicker: (slotKey?: string, acceptOverride?: WorkbenchReference["kind"][]) => void;
    onDropFiles: (files: File[], slotKey?: string) => void;
    onRemoveRef: (reference: WorkbenchReference) => void;
    onClearRefs: () => void;
    onChoosePreset: (preset: WorkbenchPromptPreset) => void;
    onInsertMention: (reference: WorkbenchReference) => void;
    onSavePrompt: () => void;
    onOpenSavedPrompts: () => void;
    onOpenExpanded: () => void;
    onOpenAiAssist: () => void;
    onOpenDirector?: () => void;
    onUseExample: (prompt: string) => void;
}) {
    const examples = commerce && kind === "video" ? [{ label: "展示商品细节", prompt: "镜头缓慢靠近，展示商品的材质和细节，保持外观和文字标识一致。" }] : WORKBENCH_EXAMPLES[kind][references.some((ref) => ref.kind === "image") ? "photo" : "text"];
    const strip = (
        <WorkbenchReferenceStrip
            kind={kind}
            tool={tool}
            references={references}
            unslottedLimit={unslottedLimit}
            availableMedia={availableMedia}
            onOpenPicker={onOpenPicker}
            onDropFiles={onDropFiles}
            onRemove={onRemoveRef}
            onInsertMention={onInsertMention}
        />
    );
    const referenceLimit = tool?.inputContract?.slots.length ? tool.inputContract.slots.reduce((sum, slot) => sum + slot.maxCount, 0) : unslottedLimit;
    return (
        <div className="wb-unified-card">
            {(referenceLimit > 0 || references.length > 0) && (
                <div className="wb-source-assets">
                    <div className="wb-unified-head">
                        <strong>
                            {kind === "image" ? "参考图" : "参考素材"}{" "}
                            <small>
                                {references.length} / {referenceLimit}
                            </small>
                        </strong>
                        {references.length ? (
                            <span>
                                {availableMedia.length > 0 && !tool?.inputContract?.slots.length && (
                                    <button type="button" className="wb-unified-clear" onClick={() => onOpenPicker()}>
                                        添加素材
                                    </button>
                                )}
                                <button type="button" className="wb-unified-clear" onClick={onClearRefs}>
                                    清空素材
                                </button>
                            </span>
                        ) : (
                            <small>支持拖拽或粘贴</small>
                        )}
                    </div>
                    {strip}
                </div>
            )}
            <div className="wb-unified-prompt">
                {editor}
                {!tool && !prompt.trim() && (kind === "image" || commerce) ? (
                    <div className="wb-compose-examples" role="group" aria-label="填写示例">
                        {examples.map((example) => (
                            <button key={example.label} type="button" className="wb-chip" onClick={() => onUseExample(example.prompt)}>
                                {example.label}
                            </button>
                        ))}
                    </div>
                ) : null}
                {tool && tool.presets.length > 1 ? (
                    <div className="wb-preset-row is-compact" role="group" aria-label="模板变体">
                        {tool.presets.slice(0, 5).map((item) => (
                            <button key={item.id} type="button" className="wb-preset" aria-pressed={preset?.id === item.id} title={item.summary || item.name} onClick={() => onChoosePreset(item)}>
                                {preset?.id === item.id ? <Check /> : null}
                                <span>{item.name}</span>
                            </button>
                        ))}
                    </div>
                ) : null}
                <div className="wb-unified-prompt-bar">
                    <button type="button" className="wb-ai-inline-btn" onClick={onOpenDirector || onOpenAiAssist}>
                        {onOpenDirector ? <Clapperboard /> : <Sparkles />}
                        <span>{onOpenDirector ? "智能编导" : "帮我写"}</span>
                    </button>
                    {onOpenDirector && (
                        <Tooltip title="帮我写 · 快速润色描述">
                            <button type="button" className="wb-icon-button" aria-label="帮我写" onClick={onOpenAiAssist}>
                                <Sparkles />
                            </button>
                        </Tooltip>
                    )}
                    <small className="wb-source-count">
                        {prompt.length} / {maxChars}
                    </small>
                    <div className="wb-unified-tools">
                        <Tooltip title="保存描述">
                            <button type="button" className="wb-icon-button" data-icon-only aria-label="保存描述" disabled={!prompt.trim()} onClick={onSavePrompt}>
                                <BookmarkPlus />
                            </button>
                        </Tooltip>
                        <Tooltip title="常用描述">
                            <button type="button" className="wb-icon-button" data-icon-only aria-label="常用描述" onClick={onOpenSavedPrompts}>
                                <ListChecks />
                            </button>
                        </Tooltip>
                        <Tooltip title="放大编辑">
                            <button type="button" className="wb-icon-button" data-icon-only aria-label="放大编辑" onClick={onOpenExpanded}>
                                <Maximize2 />
                            </button>
                        </Tooltip>
                    </div>
                </div>
            </div>
        </div>
    );
}

export function ComposerParamBar({
    kind,
    specSummary,
    hasSpecIssue,
    specPopoverContent,
    open: specOpen,
    onOpenChange: setSpecOpen,
}: {
    kind: WorkbenchKind;
    specSummary: string;
    hasSpecIssue: boolean;
    specPopoverContent: ReactNode;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    return (
        <Popover open={specOpen} onOpenChange={setSpecOpen} trigger="click" placement="topRight" arrow={false} classNames={{ root: "wb-spec-popover" }} content={<div className="wb-spec-popover-body">{specPopoverContent}</div>}>
            <button type="button" className={cn("wb-capsule-spec", specOpen && "is-open", hasSpecIssue && "has-issue")} aria-expanded={specOpen} title={specSummary}>
                <span className="wb-capsule-kicker">
                    {hasSpecIssue ? <span className="wb-issue-dot" aria-label="参数需要注意" /> : null}
                    {kind === "image" ? "图片设置" : "视频设置"}
                </span>
                <strong>{specSummary}</strong>
                <SlidersHorizontal className="wb-capsule-spec-icon" aria-hidden />
            </button>
        </Popover>
    );
}

export function PromptSection({
    kind,
    tool,
    preset,
    prompt,
    maxChars,
    inspirations,
    editor,
    onChoosePreset,
    onTogglePhrase,
    onClear,
}: {
    kind: WorkbenchKind;
    tool: WorkbenchTool | null;
    preset: WorkbenchPromptPreset | null;
    prompt: string;
    maxChars: number;
    inspirations: InspirationGroup[];
    editor: ReactNode;
    onChoosePreset: (preset: WorkbenchPromptPreset) => void;
    onTogglePhrase: (phrase: string) => void;
    onClear: () => void;
}) {
    const [group, setGroup] = useState(inspirations[0]?.key || "");
    const activeGroup = inspirations.find((item) => item.key === group) || inspirations[0];
    return (
        <ComposerSection
            title="画面描述"
            hint={kind === "image" ? "写清商品、场景、光线和需要保留的细节" : "写清主体动作、运镜、节奏和结尾画面"}
            aside={
                prompt ? (
                    <Button size="small" type="text" className="wb-text-action" onClick={onClear}>
                        清空
                    </Button>
                ) : null
            }
        >
            {tool?.presets.length ? (
                <div className="wb-preset-row" role="group" aria-label="场景提示词模板">
                    {tool.presets.slice(0, 5).map((item) => (
                        <button key={item.id} type="button" className="wb-preset" aria-pressed={preset?.id === item.id} title={item.summary || item.name} onClick={() => onChoosePreset(item)}>
                            {preset?.id === item.id ? <Check /> : null}
                            <span>{item.name}</span>
                        </button>
                    ))}
                </div>
            ) : null}
            <div className="wb-prompt">
                {editor}
                <div className="wb-prompt-meta">
                    <span className={cn(prompt.length > maxChars * 0.9 && "is-warning")}>
                        {prompt.length.toLocaleString("zh-CN")} / {maxChars.toLocaleString("zh-CN")}
                    </span>
                    <span>输入 @ 引用素材 · ⌘ / Ctrl + Enter 生成</span>
                </div>
            </div>
            {activeGroup ? (
                <div className="wb-inspire">
                    <div className="wb-inspire-tabs" role="tablist" aria-label="灵感词分类">
                        {inspirations.map((item) => (
                            <button key={item.key} type="button" role="tab" aria-selected={item.key === activeGroup.key} className={item.key === activeGroup.key ? "is-active" : ""} onClick={() => setGroup(item.key)}>
                                {item.label}
                            </button>
                        ))}
                    </div>
                    <div className="wb-inspire-chips" role="group" aria-label={`${activeGroup.label}灵感词，点击加入或移出描述`}>
                        {activeGroup.phrases.map((phrase) => {
                            const active = promptHasPhrase(prompt, phrase);
                            return (
                                <button key={phrase} type="button" className="wb-chip is-soft" aria-pressed={active} onClick={() => onTogglePhrase(phrase)}>
                                    {active ? <Check /> : null}
                                    {phrase}
                                </button>
                            );
                        })}
                    </div>
                </div>
            ) : null}
        </ComposerSection>
    );
}

export function VideoDurationSlider({ duration, value, onChange }: { duration: VideoCapabilityConfig["duration"]; value: string; onChange: (value: string) => void }) {
    const [preview, setPreview] = useState<number | null>(null);
    const seconds = useMemo(() => {
        const options = videoDurationOptions({ duration });
        return duration.selection === "enum" ? [...new Set(options)].sort((a, b) => a - b) : options;
    }, [duration]);
    const min = seconds[0];
    const max = seconds.at(-1);
    if (max === undefined) return null;
    // 等距档位直接使用秒数。只有不等距的档位需要按索引吸附。
    const step = seconds.length > 1 ? seconds[1] - min : 1;
    const indexed = duration.selection === "enum" && seconds.some((n, i) => n !== min + i * step);
    const toSeconds = (position: number) => (indexed ? seconds[position] : position);
    const current = preview ?? (seconds.includes(Number(value)) ? Number(value) : min);
    const label = `${preview ?? value} 秒`;
    const commit = (next: number) => {
        setPreview(null);
        if (next !== Number(value) && seconds.includes(next)) onChange(String(next));
    };
    return (
        <div className="wb-field wb-duration">
            <div className="wb-field-head">
                <span className="wb-field-label">时长</span>
                <strong>{label}</strong>
            </div>
            {seconds.length > 1 ? (
                <div className="wb-duration-track">
                    <span aria-hidden>{min}s</span>
                    <input
                        type="range"
                        min={indexed ? 0 : min}
                        max={indexed ? seconds.length - 1 : max}
                        step={indexed ? 1 : step}
                        value={indexed ? seconds.indexOf(current) : current}
                        aria-label="视频时长"
                        aria-valuetext={label}
                        onPointerDown={(event) => {
                            if (event.button !== 0) return;
                            event.currentTarget.setPointerCapture(event.pointerId);
                            setPreview(toSeconds(event.currentTarget.valueAsNumber));
                        }}
                        onChange={(event) => {
                            // 拖动时仅预览，松手后再保存并请求报价。键盘调整直接生效。
                            const next = toSeconds(event.currentTarget.valueAsNumber);
                            if (preview === null) commit(next);
                            else setPreview(next);
                        }}
                        onPointerUp={(event) => {
                            if (preview !== null) commit(toSeconds(event.currentTarget.valueAsNumber));
                        }}
                        onPointerCancel={() => setPreview(null)}
                        onLostPointerCapture={() => setPreview(null)}
                    />
                    <span aria-hidden>{max}s</span>
                </div>
            ) : null}
        </div>
    );
}

export function ChoiceChips({
    label,
    value,
    options,
    onChange,
    columns,
}: {
    label: string;
    value: string;
    options: Array<{ value: string; label: string; caption?: string; title?: string; ratio?: number }>;
    onChange: (value: string) => void;
    columns?: number;
}) {
    if (options.length > 8) {
        return (
            <label className="wb-field">
                <span className="wb-field-label">{label}</span>
                <Select aria-label={label} value={value} onChange={onChange} options={options.map((option) => ({ value: option.value, label: option.caption ? `${option.label} · ${option.caption}` : option.label }))} />
            </label>
        );
    }
    return (
        <div className="wb-field">
            <span className="wb-field-label">{label}</span>
            <div className={cn("wb-choice-grid", options.some((option) => option.caption) && "has-caption")} role="radiogroup" aria-label={label} style={columns ? { gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` } : undefined}>
                {options.map((option) => (
                    <button key={option.value} type="button" role="radio" aria-checked={value === option.value} className={cn("wb-choice", value === option.value && "is-active")} title={option.title} onClick={() => onChange(option.value)}>
                        {option.ratio ? <RatioIcon ratio={option.ratio} /> : null}
                        <span>{option.label}</span>
                        {option.caption ? <small>{option.caption}</small> : null}
                    </button>
                ))}
            </div>
        </div>
    );
}

function RatioIcon({ ratio }: { ratio: number }) {
    const width = 18 * Math.min(1, ratio);
    const height = 18 * Math.min(1, 1 / ratio);
    return <span className="wb-ratio-icon" style={{ width, height }} aria-hidden />;
}

export function videoRatioOptions(ratios: string[]) {
    return ratios.map((value) => {
        const usage = workbenchRatioUsage("video", value);
        const match = /^(\d+(?:\.\d+)?):(\d+(?:\.\d+)?)$/.exec(value.trim());
        return { value, label: value === "adaptive" ? "自适应" : value, ...(usage ? { caption: usage.label, title: usage.title } : {}), ...(match ? { ratio: Number(match[1]) / Number(match[2]) } : {}) };
    });
}

export function SwitchRow({ items }: { items: Array<{ key: string; label: string; detail?: string; checked: boolean; onChange: (checked: boolean) => void }> }) {
    if (!items.length) return null;
    return (
        <div className="wb-switches">
            {items.map((item) => (
                <label key={item.key} className="wb-switch">
                    <span>
                        <strong>{item.label}</strong>
                        {item.detail ? <small>{item.detail}</small> : null}
                    </span>
                    <Switch size="small" checked={item.checked} onChange={item.onChange} />
                </label>
            ))}
        </div>
    );
}

/** 生成数量沿用全站“[1][2][3][4▲▼]”四格规范：前三格直选，第四格为可输入的微调框。 */
export function CountStepper({ kind, value, max, onChange }: { kind: WorkbenchKind; value: number; max: number; onChange: (value: number) => void }) {
    const limit = Math.max(1, max);
    const current = Math.min(limit, Math.max(1, Math.floor(value) || 1));
    const unit = kind === "image" ? "张" : "条";
    const stepperActive = current >= 4;
    const [draft, setDraft] = useState(String(Math.max(4, current)));
    useEffect(() => {
        if (current >= 4) setDraft(String(current));
    }, [current]);
    const commit = (next: number) => {
        const clamped = Math.min(limit, Math.max(1, Math.floor(next) || 1));
        setDraft(String(Math.max(4, clamped)));
        onChange(clamped);
    };
    const base = stepperActive ? current : Number(draft) || 4;
    return (
        <div className="wb-count" role="group" aria-label={`生成数量，最多 ${limit} ${unit}`}>
            {Array.from({ length: Math.min(3, limit) }, (_, index) => index + 1).map((item) => (
                <button key={item} type="button" className={cn("wb-count-cell", current === item && "is-active")} aria-pressed={current === item} onClick={() => onChange(item)}>
                    {item}
                </button>
            ))}
            {limit >= 4 ? (
                <div className={cn("wb-count-cell wb-count-stepper", stepperActive && "is-active")} onClick={() => !stepperActive && commit(base)}>
                    <input
                        type="text"
                        inputMode="numeric"
                        aria-label={`自定义数量（4 到 ${limit} ${unit}）`}
                        value={draft}
                        onChange={(event) => setDraft(event.target.value.replace(/\D/g, "").slice(0, 2))}
                        onFocus={(event) => {
                            event.currentTarget.select();
                            if (!stepperActive) commit(base);
                        }}
                        onBlur={() => commit(Number(draft) || 4)}
                        onKeyDown={(event) => {
                            if (event.key === "Enter") event.currentTarget.blur();
                            if (event.key === "ArrowUp" || event.key === "ArrowDown") {
                                event.preventDefault();
                                commit(base + (event.key === "ArrowUp" ? 1 : -1));
                            }
                        }}
                    />
                    <span className="wb-count-steps">
                        <button
                            type="button"
                            tabIndex={-1}
                            aria-label={`增加 1 ${unit}`}
                            disabled={stepperActive && current >= limit}
                            onClick={(event) => {
                                event.stopPropagation();
                                commit(base + 1);
                            }}
                        >
                            <ChevronUp />
                        </button>
                        <button
                            type="button"
                            tabIndex={-1}
                            aria-label={`减少 1 ${unit}`}
                            disabled={stepperActive && current <= 1}
                            onClick={(event) => {
                                event.stopPropagation();
                                commit(base - 1);
                            }}
                        >
                            <ChevronDown />
                        </button>
                    </span>
                </div>
            ) : null}
        </div>
    );
}

export function ComposerFooter({
    kind,
    count,
    taskCount,
    estimate,
    busy,
    disabled,
    disabledReason,
    onSubmit,
}: {
    kind: WorkbenchKind;
    count: number;
    taskCount: number;
    estimate: string;
    busy: boolean;
    disabled?: boolean;
    disabledReason?: string;
    onSubmit: () => void;
}) {
    const unit = kind === "image" ? "张" : "条";
    const actionLabel = workbenchSubmitLabel(kind, count);
    const metaText = estimate || (taskCount > 1 ? `${count} ${unit} · ${taskCount} 个任务` : "");
    const button = (
        <Button className="wb-submit is-full" type="primary" size="large" loading={busy} disabled={disabled || Boolean(disabledReason)} aria-describedby={disabledReason ? "wb-submit-reason" : undefined} onClick={onSubmit}>
            <ArrowUp />
            <span className="wb-submit-main">{actionLabel}</span>
            {metaText ? <span className="wb-submit-meta">{metaText}</span> : null}
        </Button>
    );
    return (
        <footer className="wb-footer">
            {button}
            {disabledReason ? (
                <p id="wb-submit-reason" className="wb-submit-reason" role="status">
                    {disabledReason}
                </p>
            ) : null}
        </footer>
    );
}
