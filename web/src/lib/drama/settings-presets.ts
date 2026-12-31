import { PACING_LABEL, TRANSITION_LABEL } from "@/lib/drama/storyboard";
import { THINKING_REQUEST_OPTIONS } from "@/lib/text-thinking";
import type { DramaModelChoice, DramaSettings, DramaSkillRef } from "@/services/api/drama";
import type { DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";

export { DRAMA_PRESET_FILE_MAX_BYTES, DRAMA_PRESET_NAME_MAX, parseDramaSettingsPresetFile, serializeDramaSettingsPresetFile } from "@/lib/drama/settings-preset-file";

type Change = { label: string; before: string; after: string };
type Group = { key: string; label: string; changes: Change[] };

const stepLabels = { bible: "资产提取", plan: "分集规划", script: "分镜拆分", prompt: "视频提示词" } as const;
const modelLabels = { text: "默认文字", image: "默认图片", video: "默认视频", bibleText: "资产提取", scriptText: "分镜拆分", promptText: "视频提示词", characterImage: "角色参考图", propImage: "道具参考图", sceneImage: "场景参考图" } as const;

function modelText(value?: DramaModelChoice) {
    const choice = value?.logicalModelId || (value?.channelId && value.modelKey ? `${value.channelId} / ${value.modelKey}` : "");
    return choice ? [...new Set([value?.label, choice, value?.priceLabel].filter(Boolean))].join(" · ") : "使用默认模型";
}

function skillText(value?: DramaSkillRef) {
    return value ? [...new Set([value.skillName, value.skillId, value.path || "SKILL.md"].filter(Boolean))].join(" · ") : "使用内置规则";
}

function episodeGroup(settings: DramaSettings) {
    if (settings.episodeMode === "chapter") return `每 ${settings.chaptersPerEpisode || 1} 章一集`;
    return settings.episodeMode === "auto" ? "模型自动分集" : "未指定";
}

export function formatDramaPresetBudget(microcredits: number) {
    if (!microcredits) return "不限预算";
    const remainder = microcredits % 1_000_000;
    const whole = (microcredits - remainder) / 1_000_000;
    const fraction = String(remainder).padStart(6, "0").replace(/0+$/, "");
    return `${whole.toLocaleString("zh-CN")}${fraction && `.${fraction}`} 积分`;
}

function summary({ settings, budgetMicrocredits }: DramaSettingsSnapshot) {
    const { assets, storyboard } = settings;
    const thinking: Record<string, string> = {};
    const skills: Record<string, string> = {};
    const models: Record<string, string> = {};
    for (const step of Object.keys(stepLabels) as Array<keyof typeof stepLabels>) {
        skills[`${stepLabels[step]}技能`] = skillText(settings[`${step}Skill`]);
        const level = settings.textThinking?.[step]?.trim() || "auto";
        thinking[`${stepLabels[step]}思考等级`] = THINKING_REQUEST_OPTIONS.find(({ value }) => value === level)!.label;
    }
    for (const key of Object.keys(modelLabels) as Array<keyof typeof modelLabels>) models[`${modelLabels[key]}模型`] = modelText(settings.models[key]);
    const unit = (value: number | undefined, suffix: string) => (value === undefined ? "使用预设" : `${value} ${suffix}`);
    const userText = (value: string | undefined, fallback: string) => (value ? `「${value}」` : fallback);
    return {
        storyboard: {
            单集时长: `${settings.episodeSeconds} 秒`,
            分集方式: episodeGroup(settings),
            小说对白: settings.novelDialogueMode === "adapted" ? "有原文出处的口语化改编" : "原文逐字摘句",
            镜头节奏: PACING_LABEL[storyboard.pacing],
            切段方式: { auto: "智能切段", fixed: "固定时长", range: "时长范围" }[storyboard.segmentMode],
            固定段时长: `${storyboard.segmentSeconds} 秒`,
            切段时长范围: `${storyboard.segmentMinSeconds} 至 ${storyboard.segmentMaxSeconds} 秒`,
            对白密度: { dense: "密集", standard: "标准", sparse: "稀疏", custom: "自定义" }[storyboard.dialogue],
            自定义语速: unit(storyboard.speechRate, "字/秒"),
            自定义台词间隔: unit(storyboard.lineSeconds, "秒"),
            自定义单句上限: unit(storyboard.lineMaxRunes, "字"),
            自定义台词气口: unit(storyboard.linePauseMs, "毫秒"),
            转场方式: storyboard.transition === "auto" ? "自动" : TRANSITION_LABEL[storyboard.transition],
            转场时长: `${storyboard.transitionMs} 毫秒`,
            表演强度: `${storyboard.performance} / 10`,
            运镜动感: `${storyboard.cameraMotion} / 10`,
        },
        steps: { ...skills, ...thinking },
        models: { ...models, 视频分辨率: settings.videoResolution || "模型默认" },
        assets: {
            角色参考图方案: { portrait: "角色肖像", turnaround: "角色三视图", fourview: "角色四视图", custom: "自定义" }[assets.mode],
            角色图画幅: assets.characterRatio,
            角色图分辨率: assets.resolution || "模型默认",
            场景图分辨率: assets.sceneResolution || "模型默认",
            道具图分辨率: assets.propResolution || "模型默认",
            角色提示词: userText(assets.characterPrompt, "默认模板"),
            场景提示词: userText(assets.scenePrompt, "默认模板"),
            道具提示词: userText(assets.propPrompt, "默认模板"),
            模板来源: [assets.sourceSkillName, assets.sourceSkillId, assets.sourcePath].filter(Boolean).join(" · ") || "未指定",
        },
        production: {
            审阅方式: { every: "每集确认", sample: "先看样片", auto: "全自动" }[settings.reviewMode],
            生成节奏: settings.mediaMode === "manual" ? "手动生成参考图与视频" : "自动生成素材",
            段落衔接: { tail_frame: "逐段尾帧续接", scene_tail: "同场续接", parallel: "并行出片" }[settings.videoContinuity || "tail_frame"],
            视频声音: { on_set: "同期人声与环境声", as_written: "按导演稿安排", silent: "生成静音画面" }[settings.soundMode || "as_written"],
            作品世界锚卡: userText(settings.worldNotes, "从原文提取"),
            同时生成数: String(settings.concurrency),
            每段最多参考图: settings.referenceLimit ? `${settings.referenceLimit} 张` : "按模型上限",
            预算上限: formatDramaPresetBudget(budgetMicrocredits),
        },
    } satisfies Record<string, Record<string, string>>;
}

const groupLabels: Record<keyof ReturnType<typeof summary>, string> = { storyboard: "分集与分镜", steps: "写作技能与思考等级", models: "制作模型", assets: "参考图与提示词", production: "制作与预算" };

export function previewDramaSettingsPreset(current: DramaSettingsSnapshot, preset: DramaSettingsSnapshot, { canEditGrouping }: { canEditGrouping: boolean }): DramaSettingsSnapshot & { groups: Group[]; skipped: string[] } {
    const original = current.settings;
    const incoming = preset.settings;
    const settings: DramaSettings = { ...incoming, aspectRatio: original.aspectRatio, styleName: original.styleName, stylePrompt: original.stylePrompt, language: original.language, soundMode: incoming.soundMode || original.soundMode };
    const skipped: string[] = [];
    if (original.aspectRatio !== incoming.aspectRatio) skipped.push("作品画幅");
    if (original.styleName !== incoming.styleName || original.stylePrompt !== incoming.stylePrompt) skipped.push("视觉风格");
    if (original.language !== incoming.language) skipped.push("对白语言");
    if (!canEditGrouping || !incoming.episodeMode) {
        if (!canEditGrouping && incoming.episodeMode && episodeGroup(original) !== episodeGroup(incoming)) skipped.push("分集方式");
        settings.episodeMode = original.episodeMode;
        settings.chaptersPerEpisode = original.chaptersPerEpisode;
    }
    const next = { settings, budgetMicrocredits: preset.budgetMicrocredits };
    const before = summary(current);
    const after = summary(next);
    const groups: Group[] = [];
    for (const key of Object.keys(groupLabels) as Array<keyof typeof groupLabels>) {
        const changes: Change[] = [];
        const incomingRows: Record<string, string> = after[key];
        for (const [label, value] of Object.entries(before[key])) {
            if (value !== incomingRows[label]) changes.push({ label, before: value, after: incomingRows[label] });
        }
        if (changes.length) groups.push({ key, label: groupLabels[key], changes });
    }
    return { ...(groups.length ? next : current), groups, skipped };
}
