// 分镜规则与单集时长的纯函数：与后端 production/storyboard.go 同一套默认值与夹取规则。
import type { DramaDialogue, DramaPacing, DramaSegmentMode, DramaStoryboardSettings, DramaTransition } from "@/services/api/drama";
import { videoDurationOptions, type VideoCapabilityConfig } from "@/lib/model-capabilities";

export const MIN_SEGMENT_SECONDS = 4;
export const MAX_SEGMENT_SECONDS = 60;
export const AUTO_SEGMENT_WINDOW = { min: 8, max: 15 } as const;
export const MIN_EPISODE_SECONDS = 30;
export const MAX_EPISODE_SECONDS = 1200;

export const DEFAULT_STORYBOARD: DramaStoryboardSettings = {
    segmentMode: "range",
    segmentSeconds: 10,
    segmentMinSeconds: AUTO_SEGMENT_WINDOW.min,
    segmentMaxSeconds: AUTO_SEGMENT_WINDOW.max,
    pacing: "relaxed",
    dialogue: "standard",
    transition: "auto",
    transitionMs: 150,
    performance: 7,
    cameraMotion: 5,
};

/** 镜头节奏从快到慢五档的平均镜头长度（秒），与后端 production.pacingRules 一致。 */
const PACING_AVERAGE_SECONDS: Record<DramaPacing, number> = { rapid: 2, fast: 2.5, standard: 3.5, relaxed: 4.5, slow: 5.5 };
export const PACING_ORDER = Object.keys(PACING_AVERAGE_SECONDS) as DramaPacing[];
export const PACING_LABEL: Record<DramaPacing, string> = { rapid: "极快节奏", fast: "快节奏", standard: "标准节奏", relaxed: "舒缓节奏", slow: "慢节奏" };
/** 转场时长下限，也是默认值；与后端 DefaultTransitionMs 一致。 */
export const MIN_TRANSITION_MS = 150;

/** 表演强度与运镜动感的档位范围，与后端 MinDirectionLevel / MaxDirectionLevel 一致；0 或缺省按默认档。 */
export const DIRECTION_LEVEL_MIN = 1;
export const DIRECTION_LEVEL_MAX = 10;

function directionLevel(value: unknown, fallback: number) {
    const level = Math.round(Number(value));
    return Number.isFinite(level) && level > 0 ? clamp(level, DIRECTION_LEVEL_MIN, DIRECTION_LEVEL_MAX) : fallback;
}

export const EPISODE_PRESETS = [60, 90, 120, 180, 300, 600];

/** 一档对白：语速（字/秒）、平均每隔多少秒一句、单句字数上限、台词后的气口（毫秒）。 */
export type DialogueRule = { speechRate: number; lineSeconds: number; lineMaxRunes: number; linePauseMs: number };
/** 三档预设，与后端 production.dialogueRules 一致：语速都是每秒 4.5 字，最长一句恰好在间隔内说完。 */
export const DIALOGUE_PRESETS: Record<Exclude<DramaDialogue, "custom">, DialogueRule> = {
    dense: { speechRate: 4.5, lineSeconds: 3, lineMaxRunes: 12, linePauseMs: 300 },
    standard: { speechRate: 4.5, lineSeconds: 4.5, lineMaxRunes: 16, linePauseMs: 500 },
    sparse: { speechRate: 4.5, lineSeconds: 7, lineMaxRunes: 20, linePauseMs: 500 },
};
/** 自定义对白的可设范围，与后端 Min/Max 常量一致。 */
export const DIALOGUE_LIMITS: Record<keyof DialogueRule, { min: number; max: number }> = {
    speechRate: { min: 2, max: 8 },
    lineSeconds: { min: 1.5, max: 20 },
    lineMaxRunes: { min: 4, max: 40 },
    linePauseMs: { min: 100, max: 2000 },
};

export const TRANSITION_LABEL: Record<DramaTransition, string> = { cut: "硬切", fadeblack: "黑场过渡", fadewhite: "闪白" };

const clamp = (value: number, low: number, high: number) => Math.max(low, Math.min(high, value));

export function normalizeStoryboard(input?: Partial<DramaStoryboardSettings>): DramaStoryboardSettings {
    const value = { ...DEFAULT_STORYBOARD, ...input };
    const seconds = (raw: number, fallback: number) => clamp(Math.round(raw || fallback), MIN_SEGMENT_SECONDS, MAX_SEGMENT_SECONDS);
    const low = seconds(value.segmentMinSeconds, DEFAULT_STORYBOARD.segmentMinSeconds);
    const high = seconds(value.segmentMaxSeconds, DEFAULT_STORYBOARD.segmentMaxSeconds);
    const dialogue: DramaDialogue = (["dense", "sparse", "custom", "standard"] as DramaDialogue[]).includes(value.dialogue) ? value.dialogue : DEFAULT_STORYBOARD.dialogue;
    // 自定义参数填了就夹到范围；自定义档缺项按标准档补齐，预设档下未填的保持未填（与后端 Normalized 一致）。
    const param = (key: keyof DialogueRule, round: (n: number) => number) => {
        const raw = Number(value[key]);
        if (!(raw > 0)) return dialogue === "custom" ? DIALOGUE_PRESETS.standard[key] : undefined;
        return round(clamp(raw, DIALOGUE_LIMITS[key].min, DIALOGUE_LIMITS[key].max));
    };
    const tenth = (n: number) => Math.round(n * 10) / 10;
    return {
        segmentMode: (["fixed", "range", "auto"] as DramaSegmentMode[]).includes(value.segmentMode) ? value.segmentMode : DEFAULT_STORYBOARD.segmentMode,
        segmentSeconds: seconds(value.segmentSeconds, DEFAULT_STORYBOARD.segmentSeconds),
        segmentMinSeconds: Math.min(low, high),
        segmentMaxSeconds: Math.max(low, high),
        pacing: PACING_ORDER.includes(value.pacing) ? value.pacing : DEFAULT_STORYBOARD.pacing,
        dialogue,
        speechRate: param("speechRate", tenth),
        lineSeconds: param("lineSeconds", tenth),
        lineMaxRunes: param("lineMaxRunes", Math.round),
        linePauseMs: param("linePauseMs", Math.round),
        transition: ["cut", "fadeblack", "fadewhite"].includes(value.transition) ? value.transition : "auto",
        transitionMs: clamp(Math.round(value.transitionMs || MIN_TRANSITION_MS), MIN_TRANSITION_MS, 1500),
        performance: directionLevel(value.performance, DEFAULT_STORYBOARD.performance),
        cameraMotion: directionLevel(value.cameraMotion, DEFAULT_STORYBOARD.cameraMotion),
    };
}

export function averageShotSeconds(settings: DramaStoryboardSettings) {
    return PACING_AVERAGE_SECONDS[normalizeStoryboard(settings).pacing];
}

/** 生效的对白参数：预设档取固定值，自定义档取用户设定。 */
export function dialogueRule(settings: DramaStoryboardSettings): DialogueRule {
    const rules = normalizeStoryboard(settings);
    if (rules.dialogue !== "custom") return DIALOGUE_PRESETS[rules.dialogue];
    return { speechRate: rules.speechRate!, lineSeconds: rules.lineSeconds!, lineMaxRunes: rules.lineMaxRunes!, linePauseMs: rules.linePauseMs! };
}

/** 说完最长一句（含气口）要多少秒；长于每句间隔时，实际台词会比设定稀。 */
export function longestLineSeconds(rule: DialogueRule) {
    return Math.round((rule.lineMaxRunes / rule.speechRate + rule.linePauseMs / 1000) * 10) / 10;
}

/** 估算对白容量时使用的每句间隔。 */
export function lineEverySeconds(settings: DramaStoryboardSettings) {
    return dialogueRule(settings).lineSeconds;
}

export type SegmentLimits = { mode: DramaSegmentMode; min: number; max: number; targetSeconds: number; unavailable?: boolean };

/** 剧情段实际约束（秒）：与后端 SegmentLimits 一致，任何模式都不超过视频模型单次上限；智能模式且模型未声明上限时 max 为 0。 */
export function segmentLimits(settings: DramaStoryboardSettings, modelMaxSeconds?: number, duration?: VideoCapabilityConfig["duration"]): SegmentLimits {
    const rules = normalizeStoryboard(settings);
    const options = duration ? videoDurationOptions({ duration }) : [];
    const floor = options.length ? Math.min(...options) : 0;
    const ceiling = modelMaxSeconds || (options.length ? Math.max(...options) : 0);
    const capped = (seconds: number) => Math.max(floor, ceiling ? Math.min(seconds, ceiling) : seconds);
    const mode = rules.segmentMode;
    const min = mode === "auto" ? floor : capped(mode === "fixed" ? rules.segmentSeconds : rules.segmentMinSeconds);
    const max = mode === "auto" ? ceiling : capped(mode === "fixed" ? rules.segmentSeconds : rules.segmentMaxSeconds);
    const preferred = mode === "auto" ? Math.min(AUTO_SEGMENT_WINDOW.max, max) : Math.floor((min + max) / 2);
    if (!duration) return { mode, min, max, targetSeconds: preferred };
    const allowed = options.filter((seconds) => seconds >= min && seconds <= max).sort((left, right) => left - right);
    if (!allowed.length) return { mode, min, max, targetSeconds: 0, unavailable: true };
    const shortest = allowed[0];
    const longest = allowed[allowed.length - 1];
    let target = allowed.find((seconds) => seconds >= preferred) ?? shortest;
    if (mode === "auto") {
        target = allowed.findLast((seconds) => seconds >= AUTO_SEGMENT_WINDOW.min && seconds <= AUTO_SEGMENT_WINDOW.max) ?? allowed.find((seconds) => seconds >= AUTO_SEGMENT_WINDOW.min) ?? longest;
    }
    return { mode, min: shortest, max: longest, targetSeconds: target };
}

export function shotTarget(settings: DramaStoryboardSettings, episodeSeconds: number) {
    return clamp(Math.round(episodeSeconds / averageShotSeconds(settings)), 4, 240);
}

export function lineTarget(settings: DramaStoryboardSettings, episodeSeconds: number) {
    return Math.max(1, Math.round(episodeSeconds / lineEverySeconds(settings)));
}

export function formatEpisodeSeconds(seconds: number) {
    if (seconds < 60) return `${seconds} 秒`;
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return rest ? `${minutes} 分 ${rest} 秒` : `${minutes} 分钟`;
}

/** 解析“90”“5分钟”“5min”“2:30”“1分30秒”等写法为秒；无法识别返回 null。 */
export function parseEpisodeSeconds(raw: string): number | null {
    const text = raw.trim().toLowerCase().replace(/\s+/g, "");
    if (!text) return null;
    const clock = text.match(/^(\d+):(\d{1,2})$/);
    if (clock) return Number(clock[1]) * 60 + Number(clock[2]);
    const mixed = text.match(/^(\d+(?:\.\d+)?)(?:分钟?|min|m)(?:(\d+)(?:秒|s)?)?$/);
    if (mixed) return Math.round(Number(mixed[1]) * 60 + Number(mixed[2] || 0));
    const seconds = text.match(/^(\d+(?:\.\d+)?)(?:秒|s|sec)?$/);
    if (seconds) return Math.round(Number(seconds[1]));
    return null;
}

export function clampEpisodeSeconds(seconds: number) {
    return clamp(Math.round(seconds), MIN_EPISODE_SECONDS, MAX_EPISODE_SECONDS);
}
