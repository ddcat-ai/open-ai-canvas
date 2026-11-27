import { memo, useEffect, useRef, useState } from "react";
import { Dropdown, Input, InputNumber, Slider, type InputRef } from "antd";
import { registerAgentDraftNumber } from "@/lib/agent-page-controls";
import { ChevronDown, Film, TriangleAlert } from "lucide-react";

import {
    averageShotSeconds,
    clampEpisodeSeconds,
    DIALOGUE_LIMITS,
    DIALOGUE_PRESETS,
    dialogueRule,
    DIRECTION_LEVEL_MAX,
    DIRECTION_LEVEL_MIN,
    EPISODE_PRESETS,
    formatEpisodeSeconds,
    lineTarget,
    longestLineSeconds,
    MAX_EPISODE_SECONDS,
    MAX_SEGMENT_SECONDS,
    MIN_EPISODE_SECONDS,
    MIN_SEGMENT_SECONDS,
    MIN_TRANSITION_MS,
    normalizeStoryboard,
    parseEpisodeSeconds,
    segmentLimits,
    segmentTargetSeconds,
    shotTarget,
    TRANSITION_LABEL,
    type DialogueRule,
    type SegmentLimits,
} from "@/lib/drama/storyboard";
import type { DramaDialogue, DramaModelOption, DramaPacing, DramaSegmentMode, DramaStoryboardSettings } from "@/services/api/drama";

/** 单集时长：可直接输入“5分钟 / 300 / 2:30”，也可点右侧从常用时长里选。 */
export function EpisodeDurationInput({ value, onChange, creationDraft }: { value: number; onChange: (seconds: number) => void; creationDraft?: boolean }) {
    const inputRef = useRef<InputRef>(null);
    const [text, setText] = useState(formatEpisodeSeconds(value));
    const [error, setError] = useState("");
    const [open, setOpen] = useState(false);
    useEffect(() => {
        const input = inputRef.current?.input;
        if (creationDraft && input)
            return registerAgentDraftNumber(input, {
                page: "newDrama",
                min: MIN_EPISODE_SECONDS,
                max: MAX_EPISODE_SECONDS,
                apply: (seconds) => {
                    setError("");
                    onChange(seconds);
                },
            });
    }, [creationDraft, onChange]);
    useEffect(() => setText(formatEpisodeSeconds(value)), [value]);
    const commit = (raw: string) => {
        const parsed = parseEpisodeSeconds(raw);
        if (parsed === null) {
            setError("可输入 90、5分钟、2:30");
            setText(formatEpisodeSeconds(value));
            return;
        }
        const seconds = clampEpisodeSeconds(parsed);
        setError(seconds !== parsed ? `单集时长需在 ${formatEpisodeSeconds(MIN_EPISODE_SECONDS)}–${formatEpisodeSeconds(MAX_EPISODE_SECONDS)} 之间，已调整` : "");
        onChange(seconds);
        setText(formatEpisodeSeconds(seconds));
    };
    return (
        <div className="drama-field">
            <Dropdown
                open={open}
                onOpenChange={setOpen}
                trigger={["click"]}
                placement="bottomLeft"
                menu={{
                    selectable: true,
                    selectedKeys: [String(value)],
                    items: EPISODE_PRESETS.map((seconds) => ({
                        key: String(seconds),
                        label: (
                            <span className="drama-duration-option">
                                <span>{formatEpisodeSeconds(seconds)}</span>
                                <small>{seconds} 秒</small>
                            </span>
                        ),
                    })),
                    onClick: ({ key }) => {
                        setOpen(false);
                        setError("");
                        onChange(Number(key));
                    },
                }}
            >
                <Input
                    ref={inputRef}
                    value={text}
                    placeholder="如 90、5分钟、2:30"
                    aria-label="单集时长"
                    onChange={(event) => {
                        setText(event.target.value);
                        setError("");
                    }}
                    onBlur={() => commit(text)}
                    onPressEnter={(event) => {
                        commit(text);
                        setOpen(false);
                        (event.target as HTMLInputElement).blur();
                    }}
                    suffix={<ChevronDown className={`size-3.5 opacity-50 transition-transform ${open ? "rotate-180" : ""}`} aria-hidden />}
                />
            </Dropdown>
            {error ? <small className="drama-field-error">{error}</small> : <small className="drama-field-hint">约 {Math.round((value / 60) * 10) / 10} 分钟 · 也可直接输入</small>}
        </div>
    );
}

const SEGMENT_MODES: Array<{ value: DramaSegmentMode; label: string; detail: string }> = [
    { value: "auto", label: "智能", detail: "换场另起一段，同场长戏按模型档位分段" },
    { value: "fixed", label: "固定", detail: "换场另起一段，每段按固定档位生成" },
    { value: "range", label: "范围", detail: "换场另起一段，每段选范围内能容纳分镜的模型档位" },
];

/** 剧情段切法的一句话说明，分镜规则卡与剧本页共用。 */
export function segmentRuleLabel(limits: SegmentLimits) {
    if (limits.unavailable) return "当前范围内没有模型时长档位";
    if (limits.mode === "fixed") return `每段 ${limits.max} 秒`;
    if (limits.mode === "range") return `每段 ${limits.min}–${limits.max} 秒`;
    return limits.max ? `智能切段 · 单段不超过 ${limits.max} 秒` : "智能切段";
}
/** 与后端 production.pacingRules 一致，从快到慢。 */
const PACING: Array<{ value: DramaPacing; label: string; detail: string }> = [
    { value: "rapid", label: "极快", detail: "1.5–3 秒短镜连切，冲突与反转处密集切换，几乎不用长镜头" },
    { value: "fast", label: "快", detail: "2–4 秒短镜为主，冲突处密集切换" },
    { value: "standard", label: "标准", detail: "2–5 秒为主，关键台词可到 6 秒" },
    { value: "relaxed", label: "舒缓", detail: "3–6 秒为主，留出完整表演和对手反应，30 秒约 7 镜" },
    { value: "slow", label: "慢", detail: "4–8 秒长镜，可用空镜营造情绪" },
];
/** 具体数值由 dialogueRule 给出，这里只写适用场景。 */
const DIALOGUE: Array<{ value: DramaDialogue; label: string; detail: string }> = [
    { value: "dense", label: "密集", detail: "适合爽剧、对手戏" },
    { value: "standard", label: "标准", detail: "适合多数剧情" },
    { value: "sparse", label: "克制", detail: "留给动作与氛围" },
    { value: "custom", label: "自定义", detail: "自己设定语速、每句间隔、单句字数和气口，全剧统一口径" },
];

/** 对白参数的一句话说明：直接写出语速，回答“这一档说多快”。 */
function dialogueRuleText(rule: DialogueRule) {
    return `约每 ${rule.lineSeconds} 秒一句，单句不超过 ${rule.lineMaxRunes} 字，语速每秒 ${rule.speechRate} 字，气口 ${rule.linePauseMs / 1000} 秒`;
}
/** 1–10 档按五段说明，与后端 production.performanceBands / cameraBands 同一口径：1–2、3–4、5–6、7–8、9–10。 */
type LevelBand = { label: string; detail: string };
const PERFORMANCE_BANDS: LevelBand[] = [
    { label: "内敛", detail: "几乎不动声色，情绪只在眼神、呼吸和极细微的表情里，台词轻声平稳但有潜台词" },
    { label: "克制", detail: "表情变化小而准确，靠眼神、停顿传达情绪，关键句压低声音或放慢加力，适合悬疑、文艺" },
    { label: "自然", detail: "表情随台词实时变化，台词有轻重缓急和停顿，说话时其他人有可见反应" },
    { label: "饱满", detail: "冲突处瞪眼、咬牙、冷笑、红眼眶，台词音量随情绪起伏、关键句爆发，适合爽剧" },
    { label: "夸张", detail: "情绪大开大合、动作放大到一眼可读，爆发处怒吼、哽咽、破音，关键台词后给反应特写" },
];
const CAMERA_BANDS: LevelBand[] = [
    { label: "静态", detail: "固定机位为主，只做极缓慢的推近，靠构图和表演推动情绪" },
    { label: "稳定", detail: "以固定构图留住表演，人物换位或显露线索时可短横移" },
    { label: "标准", detail: "平静问答可固定，人物走位可跟拍或横移，发现线索时可缓推" },
    { label: "动感", detail: "快速位移可跟拍，动作转向可甩摇，对峙占上风时可低机位缓推" },
    { label: "强烈", detail: "快速推拉或手持跟拍抓动作转折，需要揭示高差或遮挡另一侧时可升降或环绕" },
];
const TRANSITIONS: Array<{ value: DramaStoryboardSettings["transition"]; label: string; detail: string }> = [
    { value: "auto", label: "智能", detail: "默认硬切，场景跳转用黑场，回忆用闪白" },
    { value: "cut", label: TRANSITION_LABEL.cut, detail: "全部直接切换" },
    { value: "fadeblack", label: TRANSITION_LABEL.fadeblack, detail: "每次切镜都经过黑场" },
    { value: "fadewhite", label: TRANSITION_LABEL.fadewhite, detail: "每次切镜都短暂闪白" },
];

/** 有限档位滑杆：每档一个刻度，只能停在刻度上，下方说明当前档位。 */
function ChoiceSlider<V extends string>({ label, value, options, onChange }: { label: string; value: V; options: Array<{ value: V; label: string; detail: string }>; onChange: (value: V) => void }) {
    const index = Math.max(
        0,
        options.findIndex((item) => item.value === value),
    );
    const current = options[index];
    return (
        <div className="drama-sbrules-level">
            <Slider
                className="drama-sbrules-slider"
                min={0}
                max={options.length - 1}
                step={1}
                marks={Object.fromEntries(options.map((item, position) => [position, item.label]))}
                value={index}
                tooltip={{ open: false }}
                aria-label={label}
                aria-valuetext={current.label}
                onChange={(next) => onChange(options[Number(next)]?.value ?? current.value)}
            />
            <span className="drama-sbrules-hint">
                {current.label}：{current.detail}
            </span>
        </div>
    );
}

/** 1–10 档滑杆：刻度标出五段名称，右侧显示当前档位，下方说明这一段在提示词里意味着什么。 */
function LevelSlider({ label, value, bands, onChange }: { label: string; value: number; bands: LevelBand[]; onChange: (value: number) => void }) {
    const band = bands[Math.min(bands.length - 1, Math.floor((value - DIRECTION_LEVEL_MIN) / 2))];
    const marks = Object.fromEntries(bands.map((item, index) => [DIRECTION_LEVEL_MIN + index * 2 + (index === bands.length - 1 ? 1 : 0), item.label]));
    return (
        <div className="drama-sbrules-level">
            <div className="drama-sbrules-level-track">
                <Slider
                    className="drama-sbrules-slider"
                    min={DIRECTION_LEVEL_MIN}
                    max={DIRECTION_LEVEL_MAX}
                    step={1}
                    marks={marks}
                    value={value}
                    tooltip={{ formatter: (next) => `${next} · ${bands[Math.min(bands.length - 1, Math.floor(((next ?? value) - DIRECTION_LEVEL_MIN) / 2))].label}` }}
                    aria-label={label}
                    aria-valuetext={`${value} 档，${band.label}`}
                    onChange={(next) => onChange(Number(next))}
                />
                <b className="drama-sbrules-level-value">
                    {value}
                    <small>/{DIRECTION_LEVEL_MAX}</small>
                </b>
            </div>
            <span className="drama-sbrules-hint">
                {band.label}：{band.detail}
            </span>
        </div>
    );
}

function Segmented<V extends string | number>({ label, value, options, onChange }: { label: string; value: V; options: Array<{ value: V; label: string; detail?: string }>; onChange: (value: V) => void }) {
    return (
        <div className="drama-tabs is-block" role="radiogroup" aria-label={label}>
            {options.map((item) => (
                <button key={String(item.value)} type="button" role="radio" className="drama-tab" aria-checked={value === item.value} title={item.detail} onClick={() => onChange(item.value)}>
                    {item.label}
                </button>
            ))}
        </div>
    );
}

/**
 * 分镜规则：决定剧情段多长、段内镜头节奏、台词密度与转场。改编剧本前设置，之后修改对新改编的集生效。
 * onEpisodeSecondsChange 有值时把“单集时长”作为第一行放进来；bare 用于已有外框的卡片内。
 */
export const StoryboardRules = memo(function StoryboardRules({
    value,
    onChange,
    episodeSeconds,
    onEpisodeSecondsChange,
    maxVideoSeconds,
    videoDuration,
    videoModelLabel,
    bare,
}: {
    value?: DramaStoryboardSettings;
    onChange: (value: DramaStoryboardSettings) => void;
    episodeSeconds: number;
    onEpisodeSecondsChange?: (seconds: number) => void;
    maxVideoSeconds?: number;
    videoDuration?: DramaModelOption["videoDuration"];
    videoModelLabel?: string;
    bare?: boolean;
}) {
    const rules = normalizeStoryboard(value);
    const set = (patch: Partial<DramaStoryboardSettings>) => onChange(normalizeStoryboard({ ...rules, ...patch }));
    const dialogue = dialogueRule(rules);
    const longest = longestLineSeconds(dialogue);
    // 第一次切到自定义时从当前档位的数值起步；填过的自定义值保留。
    const chooseDialogue = (next: DramaDialogue) => {
        if (next !== "custom" || rules.dialogue === "custom") return set({ dialogue: next });
        const base = DIALOGUE_PRESETS[rules.dialogue];
        set({ dialogue: next, speechRate: rules.speechRate || base.speechRate, lineSeconds: rules.lineSeconds || base.lineSeconds, lineMaxRunes: rules.lineMaxRunes || base.lineMaxRunes, linePauseMs: rules.linePauseMs || base.linePauseMs });
    };
    const dialogueNumber = (key: keyof DialogueRule, label: string, prefix: string, suffix: string, step: number, precision: number) => (
        <InputNumber
            className="drama-sbrules-number is-wide"
            size="small"
            min={DIALOGUE_LIMITS[key].min}
            max={DIALOGUE_LIMITS[key].max}
            step={step}
            precision={precision}
            value={dialogue[key]}
            prefix={prefix}
            suffix={suffix}
            aria-label={label}
            onChange={(next) => {
                if (typeof next === "number") set({ [key]: next } as Partial<DramaStoryboardSettings>);
            }}
        />
    );
    const limits = segmentLimits(rules, maxVideoSeconds, videoDuration);
    const target = segmentTargetSeconds(limits);
    const modelName = videoModelLabel || "视频模型";
    // 用户填的秒数超过模型单次上限时按上限执行，明确告诉用户而不是静默改值。
    const requested = rules.segmentMode === "fixed" ? rules.segmentSeconds : rules.segmentMode === "range" ? rules.segmentMaxSeconds : 0;
    const capped = Boolean(maxVideoSeconds && requested > maxVideoSeconds);
    const number = (value: number, onValue: (seconds: number) => void, label: string, bounds: { min: number; max: number }) => (
        <InputNumber
            className="drama-sbrules-number"
            size="small"
            min={bounds.min}
            max={bounds.max}
            precision={0}
            value={value}
            suffix="秒"
            aria-label={label}
            onChange={(next) => {
                if (typeof next === "number") onValue(next);
            }}
        />
    );
    return (
        <div className={`drama-sbrules ${bare ? "is-bare" : ""}`}>
            {onEpisodeSecondsChange ? (
                <div className="drama-sbrules-row">
                    <span className="drama-sbrules-label">单集时长</span>
                    <div className="drama-sbrules-duration">
                        <EpisodeDurationInput value={episodeSeconds} onChange={onEpisodeSecondsChange} />
                    </div>
                </div>
            ) : null}
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">剧情段</span>
                <div className="drama-sbrules-segment">
                    <Segmented label="剧情段切分" value={rules.segmentMode} options={SEGMENT_MODES} onChange={(segmentMode) => set({ segmentMode })} />
                    {rules.segmentMode === "fixed" ? number(rules.segmentSeconds, (segmentSeconds) => set({ segmentSeconds }), "每段时长", { min: MIN_SEGMENT_SECONDS, max: MAX_SEGMENT_SECONDS }) : null}
                    {rules.segmentMode === "range" ? (
                        <>
                            {number(rules.segmentMinSeconds, (segmentMinSeconds) => set({ segmentMinSeconds }), "每段最短", { min: MIN_SEGMENT_SECONDS, max: rules.segmentMaxSeconds })}
                            <span className="drama-sbrules-dash">至</span>
                            {number(rules.segmentMaxSeconds, (segmentMaxSeconds) => set({ segmentMaxSeconds }), "每段最长", { min: rules.segmentMinSeconds, max: MAX_SEGMENT_SECONDS })}
                        </>
                    ) : null}
                    <span className="drama-sbrules-hint">
                        {rules.segmentMode === "auto"
                            ? maxVideoSeconds
                                ? `换场另起一段，单段不超过 ${maxVideoSeconds} 秒（${modelName}上限）`
                                : "换场另起一段，单段不超过视频模型单次上限"
                            : SEGMENT_MODES.find((item) => item.value === rules.segmentMode)?.detail}
                    </span>
                </div>
            </div>
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">镜头节奏</span>
                <ChoiceSlider label="镜头节奏" value={rules.pacing} options={PACING} onChange={(pacing) => set({ pacing })} />
            </div>
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">对白密度</span>
                <div className="drama-sbrules-segment">
                    <Segmented label="对白密度" value={rules.dialogue} options={DIALOGUE} onChange={chooseDialogue} />
                    {rules.dialogue === "custom" ? (
                        <>
                            {dialogueNumber("speechRate", "语速（每秒字数）", "语速", "字/秒", 0.1, 1)}
                            {dialogueNumber("lineSeconds", "平均每隔多少秒一句", "每", "秒一句", 0.5, 1)}
                            {dialogueNumber("lineMaxRunes", "单句字数上限", "单句", "字内", 1, 0)}
                            {dialogueNumber("linePauseMs", "台词后的气口（毫秒）", "气口", "毫秒", 50, 0)}
                        </>
                    ) : null}
                    <span className="drama-sbrules-hint">
                        {DIALOGUE.find((item) => item.value === rules.dialogue)?.label}：{dialogueRuleText(dialogue)}
                        {rules.dialogue === "custom" ? `；最长一句约 ${longest} 秒说完` : `，${DIALOGUE.find((item) => item.value === rules.dialogue)?.detail}`}
                    </span>
                </div>
            </div>
            {rules.dialogue === "custom" && longest > dialogue.lineSeconds ? (
                <p className="drama-sbrules-warn">
                    <TriangleAlert className="size-3.5 shrink-0" />
                    单句 {dialogue.lineMaxRunes} 字按每秒 {dialogue.speechRate} 字要约 {longest} 秒说完，长于每 {dialogue.lineSeconds} 秒一句，实际台词会比设定稀。可调快语速、缩短单句或拉长间隔。
                </p>
            ) : null}
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">表演强度</span>
                <LevelSlider label="表演强度" value={rules.performance} bands={PERFORMANCE_BANDS} onChange={(performance) => set({ performance })} />
            </div>
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">运镜动感</span>
                <LevelSlider label="运镜动感" value={rules.cameraMotion} bands={CAMERA_BANDS} onChange={(cameraMotion) => set({ cameraMotion })} />
            </div>
            <div className="drama-sbrules-row">
                <span className="drama-sbrules-label">转场</span>
                <Segmented label="镜头转场" value={rules.transition} options={TRANSITIONS} onChange={(transition) => set({ transition })} />
            </div>
            {rules.transition !== "cut" ? (
                <div className="drama-sbrules-row">
                    <span className="drama-sbrules-label">转场时长</span>
                    <InputNumber className="drama-sbrules-number" min={MIN_TRANSITION_MS} max={1500} step={50} value={rules.transitionMs} onChange={(next) => set({ transitionMs: next || MIN_TRANSITION_MS })} suffix="毫秒" aria-label="转场时长" />
                    <span className="drama-sbrules-hint">{TRANSITIONS.find((item) => item.value === rules.transition)?.detail}</span>
                </div>
            ) : null}
            <div className="drama-sbrules-summary">
                <Film className="size-3.5" />
                <span>
                    每集参考 <b>{shotTarget(rules, episodeSeconds)}</b> 个镜头、<b>{lineTarget(rules, episodeSeconds)}</b> 句台词
                    {target ? (
                        <>
                            {" "}
                            · {segmentRuleLabel(limits)}，{limits.mode === "auto" ? "至少" : "约"} <b>{Math.max(1, Math.ceil(episodeSeconds / target))}</b> 段 · 每段约 <b>{Math.max(1, Math.round(target / averageShotSeconds(rules)))}</b> 镜
                        </>
                    ) : null}
                </span>
            </div>
            {limits.unavailable ? (
                <p className="drama-sbrules-warn" role="alert">
                    所选分段范围内没有可生成的秒数，请调整范围或更换视频模型。
                </p>
            ) : capped ? (
                <p className="drama-sbrules-warn">
                    <TriangleAlert className="size-3.5 shrink-0" />
                    {modelName}单次最长 {maxVideoSeconds} 秒，{rules.segmentMode === "fixed" ? `剧情段按 ${maxVideoSeconds} 秒切分` : `剧情段上限按 ${maxVideoSeconds} 秒执行`}。
                </p>
            ) : null}
        </div>
    );
});
