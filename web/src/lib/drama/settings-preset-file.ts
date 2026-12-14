import { CHARACTER_VARIABLES, PROP_VARIABLES, SCENE_VARIABLES, unknownAssetVariables } from "@/lib/drama/asset-prompt";
import { DIALOGUE_LIMITS, DIRECTION_LEVEL_MAX, DIRECTION_LEVEL_MIN, MAX_EPISODE_SECONDS, MAX_SEGMENT_SECONDS, MIN_EPISODE_SECONDS, MIN_SEGMENT_SECONDS, MIN_TRANSITION_MS } from "@/lib/drama/storyboard";
import { THINKING_LEVELS } from "@/lib/text-thinking";
import type { DramaModelChoice, DramaSettings } from "@/services/api/drama";
import type { DramaSettingsPreset } from "@/services/api/drama-settings-presets";

export const DRAMA_PRESET_FILE_MAX_BYTES = 256 * 1024;
export const DRAMA_PRESET_NAME_MAX = 80;

type PresetFileContent = Omit<DramaSettingsPreset, "id">;
type Reader<Value> = (input: unknown, path: string) => Value;

function invalid(path: string, requirement: string): never {
    throw new Error(`设置方案的 ${path} ${requirement}`);
}

function fields<Shape extends Record<string, Reader<unknown>>>(shape: Shape): Reader<{ [Key in keyof Shape]: ReturnType<Shape[Key]> }> {
    return (input, path) => {
        if (!input || typeof input !== "object" || Array.isArray(input)) invalid(path, "应为对象");
        const source = input as Record<string, unknown>;
        for (const key of Object.keys(source)) {
            if (!Object.hasOwn(shape, key)) invalid(`${path}.${key}`, "属于未支持的字段");
        }
        const result: Record<string, unknown> = {};
        for (const [key, read] of Object.entries(shape)) {
            const value = read(source[key], `${path}.${key}`);
            if (value !== undefined) result[key] = value;
        }
        return result as { [Key in keyof Shape]: ReturnType<Shape[Key]> };
    };
}

function optional<Value>(read: Reader<Value>): Reader<Value | undefined> {
    return (input, path) => (input === undefined ? undefined : read(input, path));
}

function text(max?: number): Reader<string> {
    return (input, path) => {
        if (typeof input !== "string") invalid(path, "应为文本");
        if (max !== undefined && [...input].length > max) invalid(path, `最多 ${max} 字`);
        return input;
    };
}

function oneOf<const Value extends string>(...values: Value[]): Reader<Value> {
    return (input, path) => {
        if (typeof input !== "string" || !values.includes(input as Value)) invalid(path, "取值不受支持");
        return input as Value;
    };
}

function optionalEnum<const Value extends string>(...values: Value[]): Reader<Value | undefined> {
    const read = optional(oneOf(...values));
    return (input, path) => (input === "" ? undefined : read(input, path));
}

function numeric(min: number, max: number, integer = true): Reader<number> {
    return (input, path) => {
        if (typeof input !== "number" || !Number.isFinite(input) || input < min || input > max || !Number.isSafeInteger(integer ? input : input * 10)) invalid(path, `应为 ${min} 至 ${max} 的${integer ? "整数" : "数值（最多一位小数）"}`);
        return input;
    };
}

const aspect = oneOf("9:16", "16:9", "1:1", "3:4", "4:3");
const resolution = optional(oneOf("", "1k", "1.5k", "2k", "4k", "8k"));
const modelFields = fields({ logicalModelId: optional(text()), channelId: optional(text()), modelKey: optional(text()), label: optional(text()), priceLabel: optional(text()) });
const model: Reader<DramaModelChoice> = (input, path) => {
    const value = modelFields(input, path);
    const hasChannel = Boolean(value.channelId?.trim());
    if (hasChannel !== Boolean(value.modelKey?.trim()) || (hasChannel && value.logicalModelId?.trim())) invalid(path, "请填写一个平台模型或一对渠道与模型标识");
    return value;
};

const skillFields = fields({ skillId: text(64), skillName: text(120), path: text(300) });
const skill = optional((input, path) => {
    const value = skillFields(input, path);
    if (!value.skillId.trim()) invalid(path, "缺少技能标识");
    if (value.path && (value.path.includes("\\") || value.path.split("/").some((part) => !part || part === "." || part === ".."))) invalid(path, "应引用技能包内的相对路径");
    return value;
});
const thinking = optionalEnum(...THINKING_LEVELS, "auto", "deep");
const segmentSeconds = numeric(MIN_SEGMENT_SECONDS, MAX_SEGMENT_SECONDS);
const direction = numeric(DIRECTION_LEVEL_MIN, DIRECTION_LEVEL_MAX);

function assetPrompt(allowed: readonly string[]): Reader<string> {
    const read = text(4000);
    return (input, path) => {
        const value = read(input, path);
        if (unknownAssetVariables(value, allowed).length) invalid(path, "含有无法识别的模板变量");
        return value;
    };
}

const settingsFields = fields({
    aspectRatio: aspect,
    styleName: text(60),
    stylePrompt: text(1200),
    language: text(30),
    episodeSeconds: numeric(MIN_EPISODE_SECONDS, MAX_EPISODE_SECONDS),
    episodeMode: optionalEnum("auto", "chapter"),
    chaptersPerEpisode: optional(numeric(0, 12)),
    novelDialogueMode: optionalEnum("verbatim", "adapted"),
    assets: fields({
        mode: oneOf("portrait", "turnaround", "fourview", "custom"),
        characterPrompt: assetPrompt(CHARACTER_VARIABLES),
        scenePrompt: assetPrompt(SCENE_VARIABLES),
        propPrompt: optional(assetPrompt(PROP_VARIABLES)),
        characterRatio: aspect,
        resolution,
        sceneResolution: resolution,
        propResolution: resolution,
        sourceSkillId: optional(text(64)),
        sourceSkillName: optional(text(120)),
        sourcePath: optional(text(240)),
    }),
    storyboard: fields({
        segmentMode: oneOf("auto", "fixed", "range"),
        segmentSeconds,
        segmentMinSeconds: segmentSeconds,
        segmentMaxSeconds: segmentSeconds,
        pacing: oneOf("rapid", "fast", "standard", "relaxed", "slow"),
        dialogue: oneOf("dense", "standard", "sparse", "custom"),
        speechRate: optional(numeric(DIALOGUE_LIMITS.speechRate.min, DIALOGUE_LIMITS.speechRate.max, false)),
        lineSeconds: optional(numeric(DIALOGUE_LIMITS.lineSeconds.min, DIALOGUE_LIMITS.lineSeconds.max, false)),
        lineMaxRunes: optional(numeric(DIALOGUE_LIMITS.lineMaxRunes.min, DIALOGUE_LIMITS.lineMaxRunes.max)),
        linePauseMs: optional(numeric(DIALOGUE_LIMITS.linePauseMs.min, DIALOGUE_LIMITS.linePauseMs.max)),
        transition: oneOf("auto", "cut", "fadeblack", "fadewhite"),
        transitionMs: numeric(MIN_TRANSITION_MS, 1500),
        performance: direction,
        cameraMotion: direction,
    }),
    models: fields({ text: model, image: model, video: model, bibleText: optional(model), scriptText: optional(model), promptText: optional(model), characterImage: optional(model), propImage: optional(model), sceneImage: optional(model) }),
    bibleSkill: skill,
    planSkill: skill,
    scriptSkill: skill,
    promptSkill: skill,
    textThinking: optional(fields({ bible: thinking, plan: thinking, script: thinking, prompt: thinking })),
    videoResolution: optional(text(32)),
    videoContinuity: optionalEnum("tail_frame", "scene_tail", "parallel"),
    soundMode: optionalEnum("on_set", "as_written", "silent"),
    worldNotes: optional(text(1500)),
    reviewMode: oneOf("sample", "every", "auto"),
    mediaMode: oneOf("manual", "auto"),
    concurrency: numeric(1, 16),
    referenceLimit: numeric(0, 20),
});

const settings: Reader<DramaSettings> = (input, path) => {
    const value = settingsFields(input, path);
    if (value.storyboard.segmentMinSeconds > value.storyboard.segmentMaxSeconds) invalid(`${path}.storyboard`, "分段时长下限超过上限");
    if (value.assets.mode === "custom" && !value.assets.characterPrompt.trim()) invalid(`${path}.assets.characterPrompt`, "使用自定义参考图方案时不能为空");
    return value;
};

const timestamp: Reader<string> = (input, path) => {
    if (typeof input !== "string" || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(input) || !Number.isFinite(Date.parse(input))) invalid(path, "应为带时区的日期时间");
    return input;
};

const fileFormat = "yingce.drama-settings-preset";
const fileVersion = 1;
const readFile = fields({
    format: oneOf(fileFormat),
    version: (input: unknown) => {
        if (input !== fileVersion) throw new Error("当前版本不支持该设置方案的文件版本");
        return fileVersion;
    },
    name: (input: unknown, path: string) => {
        const name = text()(input, path).trim();
        if (!name || [...name].length > DRAMA_PRESET_NAME_MAX) invalid(path, `应为 1 至 ${DRAMA_PRESET_NAME_MAX} 字`);
        return name;
    },
    createdAt: timestamp,
    updatedAt: timestamp,
    settings,
    budgetMicrocredits: numeric(0, Number.MAX_SAFE_INTEGER),
});

function checkFileSize(raw: string) {
    if (raw.length > DRAMA_PRESET_FILE_MAX_BYTES || new TextEncoder().encode(raw).length > DRAMA_PRESET_FILE_MAX_BYTES) throw new Error("设置方案文件最大为 256 KiB");
}

export function parseDramaSettingsPresetFile(raw: string): PresetFileContent {
    checkFileSize(raw);
    let data: unknown;
    try {
        data = JSON.parse(raw.replace(/^\uFEFF/, ""));
    } catch {
        throw new Error("设置方案文件的 JSON 格式无效");
    }
    const { name, createdAt, updatedAt, settings, budgetMicrocredits } = readFile(data, "文件");
    return { name, createdAt, updatedAt, settings, budgetMicrocredits };
}

export function serializeDramaSettingsPresetFile({ name, createdAt, updatedAt, settings, budgetMicrocredits }: PresetFileContent): string {
    const file = readFile({ format: fileFormat, version: fileVersion, name, createdAt, updatedAt, settings, budgetMicrocredits }, "文件");
    const raw = JSON.stringify(file, null, 2);
    checkFileSize(raw);
    return raw;
}
