import type { VideoCapabilityConfig } from "@/lib/model-capabilities";
import type { ViralDirectorPlan, ViralInsight, ViralOverlayPosition, ViralPlanAnalysis, ViralPlanOptions, ViralProductEntryPace, ViralScript, ViralScriptInputs, ViralScriptShot, ViralStoryText, ViralTextDesign, ViralTextFont, ViralVoiceBinding } from "@/services/api/viral-plan";

export const VIRAL_SCENES = ["电商带货", "同城到店", "上门服务", "教育培训"] as const;
export const VIRAL_LANGUAGES = ["中文", "英文", "日文", "德文", "法文"] as const;
export const VIRAL_MAX_COUNT = 3;
export const VIRAL_CONTENT_TYPES = ["智能匹配", "带货类", "种草类", "同城类", "知识类", "娱乐类", "卖点钩子", "不限定"] as const;
export const VIRAL_FILMING_METHODS = ["智能匹配", "口播", "桌拍", "情景演绎", "Vlog/生活记录", "跟拍/运动镜头", "一镜到底", "品牌TVC", "不限定"] as const;
export const VIRAL_VIDEO_STYLES = ["干净明亮", "高级感", "直播感", "生活化", "电影质感", "不限定"] as const;
export const VIRAL_SUBTITLE_STYLES = [
    { value: "auto", label: "跟随产品", description: "按产品调性选择字重与留白" },
    { value: "clean", label: "清晰口播", description: "简洁无衬线，居中短句" },
    { value: "editorial", label: "留白质感", description: "轻字重与宽留白，节奏克制" },
    { value: "bold", label: "重点醒目", description: "加粗短句，适合明快节奏" },
] as const;
export const VIRAL_SUBTITLE_FONTS = [
    { value: "auto", label: "跟随产品", description: "使用脚本按产品调性给出的字体与配色" },
    { value: "sans", label: "思源黑体", description: "清晰有力，适合口播与信息字幕" },
    { value: "serif", label: "思源宋体", description: "更有编辑感，适合克制的品牌表达" },
] as const;
export const VIRAL_DIRECTOR_FIELDS = {
    tone: "产品调性",
    pacing: "叙事节奏",
    openingStyle: "开场出现方式",
    hookFirstFrame: "第一帧",
    hookBy3s: "前 3 秒事件",
    hookProductLink: "产品关联",
    hookPayoff: "后续兑现",
    editStyle: "剪辑方式",
    propPolicy: "道具与物理逻辑",
} as const;
/** 开场出现方式与剪辑方式是新版导演方案才有的字段，旧脚本可以没有。 */
const VIRAL_DIRECTOR_OPTIONAL = new Set<string>(["openingStyle", "editStyle"]);
/** 只属于开场的导演字段：后续分段不再重复，避免每段都重演钩子。 */
const VIRAL_OPENING_FIELDS = new Set<string>(["openingStyle", "hookFirstFrame", "hookBy3s", "hookProductLink"]);
export const VIRAL_TEXT_FONTS: { value: ViralTextFont; label: string; description: string }[] = [
    { value: "sans-black", label: "粗黑", description: "冲击力强：促销、数码、运动、零食" },
    { value: "sans-bold", label: "黑体", description: "清晰有力：通用口播与功能演示" },
    { value: "sans-light", label: "细黑", description: "轻盈干净：护肤、家居、极简" },
    { value: "serif-black", label: "粗宋", description: "有态度：国潮、茶酒、文化" },
    { value: "serif-bold", label: "宋体", description: "雅致：礼品、服饰、高端" },
    { value: "serif-light", label: "细宋", description: "克制高级：香水、珠宝、奢品" },
];
export const VIRAL_OVERLAY_POSITIONS: Record<ViralOverlayPosition, string> = { top: "顶部", center: "居中", "upper-left": "左上", "upper-right": "右上" };
const TEXT_DESIGN_FIELDS = { font: "字体", primary: "主色", accent: "强调色", layout: "排版", reason: "依据" } as const;
/** 单段提示词上限（与后端一致）。 */
// 单段提示词前端上限；实际以所选模型的提示词上限为准（取两者较小值）。
export const VIRAL_SEGMENT_PROMPT_LIMIT = 20000;

export const DEFAULT_VIRAL_OPTIONS: ViralPlanOptions = {
    stage: "recognize",
    scene: "电商带货",
    language: "中文",
    displayOnly: false,
    subtitles: false,
    subtitleStyle: "auto",
    subtitleFont: "auto",
    textOverlays: true,
    supplement: "",
    deepThinking: true,
    count: 1,
    descriptions: {},
    insight: null,
    bindings: [],
};
export const EMPTY_INSIGHT: ViralInsight = { name: "", category: "", identity: "", problem: "", features: [], sellingPoints: [], usageSteps: [], proofPlan: [], audience: [], scenarios: [], unknowns: [] };
export const INSIGHT_LISTS = [
    { key: "features", label: "产品特性", placeholder: "如 大容量、防漏、便携，回车添加" },
    { key: "sellingPoints", label: "核心卖点", placeholder: "如 适合通勤、办公室能用，回车添加" },
    { key: "audience", label: "目标人群", placeholder: "如 上班族、学生，回车添加" },
    { key: "scenarios", label: "使用场景", placeholder: "如 办公室、通勤路上，回车添加" },
] as const;

const textList = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);
const text = (v: unknown) => (typeof v === "string" ? v : "");

/**
 * 改版前创建的项目没有商品洞察，后端会把空切片输出成 null；旧草稿缓存也可能缺列表字段。
 * 统一补成数组，避免渲染时 .map 到 null。
 */
export function normalizeViralInsight(value?: Partial<ViralInsight> | null): ViralInsight {
    const v = value || {};
    return {
        name: text(v.name),
        category: text(v.category),
        identity: text(v.identity),
        problem: text(v.problem),
        features: textList(v.features),
        sellingPoints: textList(v.sellingPoints),
        usageSteps: textList(v.usageSteps),
        proofPlan: textList(v.proofPlan),
        audience: textList(v.audience),
        scenarios: textList(v.scenarios),
        unknowns: textList(v.unknowns),
    };
}

export const VIRAL_MAX_ANSWERS = 3;
/** 只保留有内容的回答：后端按问题原文对应，最多 3 条。 */
export function normalizeViralAnswers(value: unknown): Record<string, string> {
    if (!value || typeof value !== "object") return {};
    const entries = Object.entries(value as Record<string, unknown>).filter((entry): entry is [string, string] => typeof entry[1] === "string" && entry[0].trim() !== "" && entry[1].trim() !== "");
    return Object.fromEntries(entries.slice(0, VIRAL_MAX_ANSWERS));
}

/** 识别结果每条使用步骤、证明画面带来源标签，展示时去掉；用户改过的条目不再带标签，后端按用户事实处理。 */
export function viralInsightText(value: string) {
    return value.replace(/^【(?:可见|用户|推测)】\s*/, "");
}
export const viralInsightGuessed = (value: string) => value.startsWith("【推测】");

function normalizeViralScriptShape(s: Partial<ViralScript>): ViralScript {
    return {
        id: text(s.id),
        title: text(s.title),
        hook: text(s.hook),
        overview: textList(s.overview),
        sceneLighting: textList(s.sceneLighting),
        alignment: textList(s.alignment),
        shots: Array.isArray(s.shots) ? s.shots : [],
        forbidden: textList(s.forbidden),
        referenceNeeds: Array.isArray(s.referenceNeeds) ? s.referenceNeeds : [],
        ...(s.extendedSeconds && Array.isArray(s.segmentSeconds) ? { extendedSeconds: s.extendedSeconds, segmentSeconds: s.segmentSeconds } : {}),
        ...(Array.isArray(s.narrative) ? { narrative: s.narrative.map((beat) => ({ role: text(beat.role), shot: Number(beat.shot), action: text(beat.action) })) } : {}),
        ...(s.director
            ? {
                  director: Object.fromEntries(
                      Object.keys(VIRAL_DIRECTOR_FIELDS)
                          .map((key) => [key, text(s.director?.[key as keyof ViralDirectorPlan])])
                          .filter(([key, value]) => value || !VIRAL_DIRECTOR_OPTIONAL.has(key)),
                  ) as ViralDirectorPlan,
              }
            : {}),
        ...(s.textDesign ? { textDesign: normalizeViralTextDesign(s.textDesign) } : {}),
        ...(s.productClarity ? { productClarity: { identity: text(s.productClarity.identity), usage: text(s.productClarity.usage), proof: text(s.productClarity.proof) } } : {}),
    };
}

export function normalizeViralTextDesign(value: Partial<ViralTextDesign>): ViralTextDesign {
    const color = (v: unknown, fallback: string) => (typeof v === "string" && /^#[0-9a-f]{6}$/i.test(v) ? v.toUpperCase() : fallback);
    return {
        font: VIRAL_TEXT_FONTS.some((f) => f.value === value.font) ? (value.font as ViralTextFont) : "sans-bold",
        primary: color(value.primary, "#FFFFFF"),
        accent: color(value.accent, "#FFD400"),
        layout: text(value.layout),
        reason: text(value.reason),
    };
}

/** 服务端识别结果里的列表字段可能为 null（旧项目 / Go 空切片），读取前统一补齐。 */
export function normalizeViralAnalysis(a?: ViralPlanAnalysis | null): ViralPlanAnalysis | undefined {
    if (!a) return undefined;
    return {
        ...a,
        sourceResourceIds: textList(a.sourceResourceIds),
        materials: (Array.isArray(a.materials) ? a.materials : []).map((m) => ({ ...m, description: text(m?.description) })),
        insight: a.insight ? normalizeViralInsight(a.insight) : undefined,
        batches: (Array.isArray(a.batches) ? a.batches : []).map((b) => ({ ...b, scripts: (Array.isArray(b?.scripts) ? b.scripts : []).map(normalizeViralScriptShape) })),
    };
}

export function normalizeViralProductEntryPace(value?: string | null): ViralProductEntryPace {
    return value === "early" || value === "mid" || value === "late" ? value : "";
}

/**
 * 草稿缓存可能缺字段或带着已移除的字段：
 * 只保留当前字段并补齐默认值——后端解析请求时拒绝未知字段。
 */
export function normalizeViralOptions(value?: Partial<ViralPlanOptions> | null): ViralPlanOptions {
    const v = value || {};
    return {
        creativeBrief: v.creativeBrief,
        conflictResolution: typeof v.conflictResolution === "string" ? v.conflictResolution : undefined,
        referenceDelivery: v.referenceDelivery === "frames" ? "frames" : "video",
        referenceFrameIds: textList(v.referenceFrameIds),
        stage: v.stage === "script" || v.stage === "story" ? v.stage : "recognize",
        confirmed: Boolean(v.confirmed),
        displayOnly: Boolean(v.displayOnly),
        subtitles: v.subtitles === true && (v.mode === "studio" || !v.displayOnly),
        subtitleStyle: VIRAL_SUBTITLE_STYLES.some((style) => style.value === v.subtitleStyle) ? v.subtitleStyle : "auto",
        subtitleFont: VIRAL_SUBTITLE_FONTS.some((font) => font.value === v.subtitleFont) ? v.subtitleFont : "auto",
        textOverlays: v.textOverlays !== false,
        supplement: typeof v.supplement === "string" ? v.supplement : "",
        answers: normalizeViralAnswers(v.answers),
        deepThinking: v.deepThinking ?? DEFAULT_VIRAL_OPTIONS.deepThinking,
        scene: v.scene || DEFAULT_VIRAL_OPTIONS.scene,
        format: typeof v.format === "string" ? v.format : "",
        dramaStyle: v.format === "drama-commerce" ? text(v.dramaStyle) : "",
        mode: v.mode === "direct" || v.mode === "studio" ? v.mode : undefined,
        autoMatch: v.autoMatch,
        webSearch: v.webSearch === true,
        studioFlow: v.studioFlow === true || undefined,
        studioChoices: v.studioChoices,
        studioStoryId: v.studioStoryId,
        studioAssets: Array.isArray(v.studioAssets) ? v.studioAssets : undefined,
        productEntryPace: normalizeViralProductEntryPace(v.productEntryPace) || undefined,
        storyRevision: typeof v.storyRevision === "string" ? v.storyRevision : undefined,
        platform: text(v.platform),
        language: v.language && (VIRAL_LANGUAGES as readonly string[]).includes(v.language) ? v.language : DEFAULT_VIRAL_OPTIONS.language,
        contentType: VIRAL_CONTENT_TYPES.includes(v.contentType as (typeof VIRAL_CONTENT_TYPES)[number]) ? v.contentType : "智能匹配",
        filmingMethod: VIRAL_FILMING_METHODS.includes(v.filmingMethod as (typeof VIRAL_FILMING_METHODS)[number]) ? v.filmingMethod : "智能匹配",
        videoStyle: VIRAL_VIDEO_STYLES.includes(v.videoStyle as (typeof VIRAL_VIDEO_STYLES)[number]) ? v.videoStyle : "不限定",
        count: Math.max(1, Math.min(VIRAL_MAX_COUNT, Number(v.count) || 1)),
        descriptions: v.descriptions || {},
        insight: v.insight ? normalizeViralInsight(v.insight) : null,
        bindings: Array.isArray(v.bindings) ? v.bindings : [],
    };
}

/** 比较策划设定用的稳定键：服务端 JSON 的 map 按键名排序，前端对象保持填写顺序，不能直接比较 JSON.stringify。 */
export function viralOptionsKey(options?: Partial<ViralPlanOptions> | null) {
    const descriptions = Object.fromEntries(Object.entries(options?.descriptions || {}).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)));
    const i = options?.insight;
    const insight = i ? [i.name, i.category, i.identity || "", i.problem || "", i.features, i.sellingPoints, i.usageSteps || [], i.proofPlan || [], i.audience, i.scenarios, i.unknowns || []] : null;
    return JSON.stringify([
        viralCreativeKey(options?.creativeBrief),
        options?.conflictResolution || "",
        options?.referenceDelivery || "video",
        options?.referenceFrameIds || [],
        options?.scene,
        options?.format || "",
        options?.dramaStyle || "",
        options?.platform || "",
        options?.mode || "",
        options?.autoMatch,
        Boolean(options?.webSearch),
        Boolean(options?.studioFlow),
        viralCreativeKey(options?.studioChoices),
        options?.studioStoryId || "",
        options?.studioAssets || [],
        normalizeViralProductEntryPace(options?.productEntryPace),
        options?.language,
        options?.contentType || "智能匹配",
        options?.filmingMethod || "智能匹配",
        options?.videoStyle || "不限定",
        Boolean(options?.displayOnly),
        Boolean(options?.subtitles),
        options?.subtitleStyle || "auto",
        options?.subtitleFont || "auto",
        options?.textOverlays !== false,
        options?.supplement,
        Object.entries(normalizeViralAnswers(options?.answers)).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)),
        Boolean(options?.deepThinking),
        options?.count || 1,
        descriptions,
        insight,
        options?.bindings || [],
    ]);
}

export function viralCreativeKey(brief?: Record<string, unknown> | null) {
    const stable = (value: unknown): unknown => {
        if (Array.isArray(value)) return value.map(stable);
        if (value && typeof value === "object")
            return Object.fromEntries(
                Object.entries(value)
                    .sort(([a], [b]) => a.localeCompare(b))
                    .map(([key, item]) => [key, stable(item)]),
            );
        return value;
    };
    return brief ? JSON.stringify(stable(brief)) : "";
}

/** 规范化视频创作的模板/选项键，避免空字符串与 undefined 导致草稿状态误判。 */
export function viralStudioChoicesKey(choices?: Record<string, string | undefined> | null) {
    const cleaned = Object.fromEntries(Object.entries(choices || {}).filter(([, value]) => typeof value === "string" && value.trim() !== ""));
    return viralCreativeKey(cleaned);
}
/** 生成预览必须使用选中批次的设定，不能从正在编辑的下一批草稿读取。 */
export function viralSubtitleSettings(inputs?: ViralScriptInputs) {
    return {
        enabled: inputs?.subtitles === true && !inputs.displayOnly,
        style: VIRAL_SUBTITLE_STYLES.find((style) => style.value === inputs?.subtitleStyle) || VIRAL_SUBTITLE_STYLES[0],
        font: VIRAL_SUBTITLE_FONTS.find((font) => font.value === inputs?.subtitleFont) || VIRAL_SUBTITLE_FONTS[0],
        overlays: inputs?.textOverlays === true,
    };
}
export function viralMaterialLimit(profile?: VideoCapabilityConfig) {
    return Math.max(0, profile?.references.maxImages || 0);
}
export function viralDurationPresets(max: number) {
    return [...new Set([5, 10, 15, 30, 60, 90, 120, 180, 300, 600, max].filter((v) => v >= 4 && v <= max))].sort((a, b) => a - b);
}

export type ViralSegment = { start: number; end: number; seconds: number };

const DEFAULT_VIRAL_SEGMENT_SECONDS = Array.from({ length: 12 }, (_, i) => i + 4);

export function viralModelSegmentMax(allowed: number[]) {
    return Math.max(...(allowed.length ? allowed.filter((value) => value >= 1 && value <= 60) : DEFAULT_VIRAL_SEGMENT_SECONDS), 0);
}

export function viralPreviewSegments(shots: ViralScriptShot[], total: number, allowed: number[], planned?: number[]) {
    if (!planned?.length) return planViralSegments(shots, total, allowed, true);
    const usable = allowed.length ? allowed : DEFAULT_VIRAL_SEGMENT_SECONDS;
    const segments: ViralSegment[] = [];
    let start = 0;
    for (const seconds of planned) {
        const end = Math.min(total, start + seconds);
        if (!usable.includes(seconds) || end <= start || !shots.some((shot) => shot.end === end)) break;
        segments.push({ start, end, seconds });
        start = end;
    }
    if (segments.length === planned.length && planned.length <= 40 && start === total) return segments;
    return planViralSegments(shots, total, allowed, true);
}

/** 与服务端使用同一分段规则：先减少多生成的秒数，再减少调用次数，最后优先长段。
 * 固定时长模型允许末段多生成，成片裁到目标秒数；报价使用每段完整生成时长。
 */
export function planViralSegments(shots: ViralScriptShot[], total: number, allowed: number[], protectDialogue = false): ViralSegment[] {
    if (!Number.isInteger(total) || total < 4 || total > 3600) return [];
    const usable = [...new Set(allowed.length ? allowed : DEFAULT_VIRAL_SEGMENT_SECONDS)].filter((v) => Number.isInteger(v) && v >= 1 && v <= 60);
    if (!usable.length) return [];
    const spokenShots = protectDialogue ? shots.filter((shot) => shot.voiceover?.trim()) : [];
    const blockedCuts = spokenShots.length ? Array.from({ length: total }, (_, second) => spokenShots.some((shot) => shot.start < second && second < shot.end)) : [];
    const limit = total + Math.max(...usable) - 1;
    const calls = new Uint8Array(limit + 1);
    const durations = new Uint8Array(total);
    for (let generated = total; generated <= limit; generated++) {
        calls.fill(41);
        durations.fill(0);
        calls[generated] = 0;
        for (let start = total - 1; start >= 0; start--) {
            if (blockedCuts[start]) continue;
            for (const seconds of usable) {
                const end = start + seconds;
                if (end > generated) continue;
                const count = calls[end] + 1;
                if (count < calls[start] || (count === calls[start] && seconds > durations[start])) {
                    calls[start] = count;
                    durations[start] = seconds;
                }
            }
        }
        if (calls[0] > 40) continue;
        const segments: ViralSegment[] = [];
        for (let start = 0; start < total;) {
            const seconds = durations[start];
            const end = Math.min(total, start + seconds);
            segments.push({ start, end, seconds });
            start = end;
        }
        return segments;
    }
    return [];
}

function section(title: string, lines: string[]) {
    return lines.length ? `## ${title}\n${lines.map((line) => `- ${line}`).join("\n")}` : "";
}

function shotLine(shot: ViralScriptShot, offset = 0) {
    const camera = [shot.framing, shot.camera].filter(Boolean).join(" · ");
    const parts = [`${shot.start - offset}-${shot.end - offset}秒`, camera ? `【${camera}】` : "", shot.visual];
    let line = parts.filter(Boolean).join(" ");
    if (shot.evidence) line += `\n  卖点证据：${shot.evidence}`;
    if (shot.performance) line += `\n  人物表演：${shot.performance}`;
    if (shot.voiceover) line += `\n  口播：“${shot.voiceover}”`;
    if (shot.delivery) line += `\n  语气：${shot.delivery}`;
    if (shot.sound) line += `\n  声音：${shot.sound}`;
    if (shot.transition) line += `\n  转场衔接：${shot.transition}`;
    if (shot.overlay) line += `\n  构图留白：${VIRAL_OVERLAY_POSITIONS[shot.overlayPosition as ViralOverlayPosition] || "顶部"}区域背景保持干净，留给后期花字，画面里不生成任何文字`;
    return line;
}

const scriptSections = { overview: "视频总览", sceneLighting: "场景与光线", alignment: "复刻对位", forbidden: "画面禁止项" } as const;
const shotFields = {
    evidence: "卖点证据",
    framing: "景别与角度",
    camera: "运镜",
    visual: "画面",
    performance: "人物表演",
    delivery: "语气",
    voiceover: "口播",
    sound: "音效与音乐",
    transition: "转场衔接",
    overlay: "花字",
    overlayPosition: "花字位置",
} as const;
/** 这些字段旧脚本可能没有：没有时编辑文本不列出，保存后仍然没有。 */
const optionalShotFields = new Set<string>(["performance", "transition", "overlay", "overlayPosition"]);
type ShotTextField = keyof typeof shotFields;

// 同一个开场只展示一次，编辑首段时同步黄金三秒。单独策划的开场则原样保留。
function firstBeat(plot: string) {
    return plot.split(/\n(?=\s*\d+(?:\.\d+)?\s*[-–—])/u, 1)[0].replace(/^0\s*[-–—]\s*\d+(?:\.\d+)?\s*秒\s*/u, "").trim();
}

export function storyNote(story: ViralStoryText) {
    const opening = firstBeat(story.plot) === story.opening ? "" : "黄金三秒：" + story.opening + "\n\n";
    return (story.title || "剧情草稿") + "\n\n" + opening + story.plot;
}

export function parseStoryNote(value: string): ViralStoryText {
    const [first, ...lines] = value.replaceAll("\r\n", "\n").split("\n");
    const title = first.trim();
    const body = lines.join("\n").trim();
    const separate = /^黄金三秒[：:]([\s\S]*?)\n\s*\n/u.exec(body);
    const plot = body.slice(separate?.[0].length ?? 0).trim();
    const opening = separate ? separate[1].trim() : /^0\s*[-–—]/.test(plot) ? firstBeat(plot) : plot.split("\n")[0];
    if (!title || !opening || !plot) throw new Error("请在首行填写标题，下一行起写剧情");
    return { title, opening, plot };
}

export function viralScriptEditText(script: ViralScript, notepad = false) {
    const shots = script.shots.map((shot) =>
        [
            `${notepad ? "" : "### "}${shot.start}–${shot.end} 秒`,
            ...Object.entries(shotFields)
                .filter(([field]) => notepad ? field === "visual" || shot[field as ShotTextField] : !optionalShotFields.has(field) || shot[field as ShotTextField] !== undefined)
                .map(([field, label]) => `${notepad ? "" : "- "}${label}：${field === "overlayPosition" ? VIRAL_OVERLAY_POSITIONS[shot.overlayPosition as ViralOverlayPosition] || "" : shot[field as ShotTextField] || ""}`),
        ].join("\n"),
    );
    const director = script.director
        ? section(
              "导演设计",
              Object.entries(VIRAL_DIRECTOR_FIELDS)
                  .filter(([key]) => !VIRAL_DIRECTOR_OPTIONAL.has(key) || script.director![key as keyof ViralDirectorPlan] !== undefined)
                  .map(([key, label]) => `${label}：${script.director![key as keyof ViralDirectorPlan] || ""}`),
          )
        : "";
    const design = script.textDesign
        ? section(
              "字体与排版",
              Object.entries(TEXT_DESIGN_FIELDS).map(([key, label]) => {
                  const value = script.textDesign![key as keyof ViralTextDesign];
                  return `${label}：${key === "font" ? VIRAL_TEXT_FONTS.find((f) => f.value === value)?.label || value : value}`;
              }),
          )
        : "";
    const details = [
        section("一句话亮点", [script.hook]),
        director,
        design,
        ...(script.narrative?.length
            ? [
                  section(
                      "叙事结构",
                      script.narrative.map((beat) => `${beat.role}｜镜头${beat.shot}｜${beat.action}`),
                  ),
              ]
            : []),
        ...Object.entries(scriptSections).map(([field, title]) => section(title, script[field as keyof typeof scriptSections])),
    ].filter(Boolean);
    if (notepad) {
        const notes = details.map((part) => part.replace(/^## (.+)/, "【$1】"));
        return [script.title, ...shots, ...notes].join("\n\n");
    }
    return [section("脚本标题", [script.title]), ...details, ["## 逐秒镜头拆解列表", ...shots].join("\n\n")].filter(Boolean).join("\n\n");
}

export function parseViralScriptEdit(value: string, id: string, seconds: number, notepad = false): ViralScript {
    if (notepad) {
        const [title, ...lines] = value.split(/\r?\n/);
        if (!title.trim()) throw new Error("请在首行填写脚本标题");
        const headings = new Set(["一句话亮点", "导演设计", "字体与排版", "叙事结构", ...Object.values(scriptSections)]);
        const parts = lines.join("\n").split(/^【([^】\n]+)】\s*$/gm);
        const labels = new Set<string>(Object.values(shotFields));
        const shots = parts[0].split("\n").map((line) => {
            if (/^\s*\d+(?:\.\d+)?\s*[-–—]\s*\d+(?:\.\d+)?\s*(?:秒|s)?\s*$/.test(line)) return "### " + line.trim();
            if (/[:：]/.test(line) && labels.has(line.split(/[:：]/, 1)[0].trim())) return "- " + line.trimStart();
            return line;
        });
        const sections = [section("脚本标题", [title]), "## 逐秒镜头拆解列表", ...shots];
        for (let i = 1; i < parts.length; i += 2) {
            if (!headings.delete(parts[i])) throw new Error("请检查段落标题「" + parts[i] + "」");
            sections.push("## " + parts[i], parts[i + 1]);
        }
        value = sections.join("\n");
    }
    const sections = new Map(
        value
            .split(/^## +/m)
            .slice(1)
            .map((block) => {
                const [title, ...lines] = block.split(/\r?\n/);
                return [title.trim(), lines.join("\n").trim()] as const;
            }),
    );
    const readList = (title: string) =>
        (sections.get(title) || "")
            .split(/^- +/m)
            .map((line) => line.trim())
            .filter(Boolean);
    const shots: ViralScriptShot[] = [];
    let cursor = 0;
    const shotText = sections.get("逐秒镜头拆解列表") || "";
    const [prefix, ...blocks] = shotText.split(/^### +/m);
    if (prefix.trim()) throw new Error("请保留每个镜头的起止时间和字段名称");
    for (const block of blocks) {
        const [time, ...lines] = block.split(/\r?\n/);
        const match = /^(\d+(?:\.[05])?)\s*[-–—]\s*(\d+(?:\.[05])?)\s*(?:秒|s)?\s*$/.exec(time);
        if (!match || Number(match[1]) !== cursor || Number(match[2]) <= cursor) {
            throw new Error("镜头时间须从 0 秒开始，以 0.5 秒为刻度首尾相接");
        }
        const shot = { start: cursor, end: Number(match[2]), visual: "", camera: "", voiceover: "", sound: "", ...(notepad ? { evidence: "", framing: "", delivery: "" } : {}) };
        const fields = lines
            .join("\n")
            .split(/^- +/m)
            .map((line) => line.trim())
            .filter(Boolean);
        const entries = fields.map((line) => {
            const separator = line.search(/[:：]/);
            const field = Object.keys(shotFields).find((key) => shotFields[key as ShotTextField] === line.slice(0, separator).trim());
            if (!field || separator < 0) throw new Error("请保留镜头字段名称");
            return [field, line.slice(separator + 1).trim()] as const;
        });
        if (new Set(entries.map(([field]) => field)).size !== entries.length) throw new Error(`请检查第 ${shots.length + 1} 镜的重复字段`);
        const positionOf = (label: string) => Object.entries(VIRAL_OVERLAY_POSITIONS).find(([, name]) => name === label)?.[0];
        for (const [field, value] of entries) {
            if (field === "overlayPosition" && value && !positionOf(value)) throw new Error("花字位置请填写 顶部、居中、左上 或 右上");
        }
        Object.assign(shot, Object.fromEntries(entries.map(([field, value]) => [field, field === "overlayPosition" ? positionOf(value) || "" : value])));
        if (!shot.visual) throw new Error("每个镜头都需要填写画面内容");
        shots.push(shot);
        cursor = shot.end;
    }
    if (!shots.length || cursor !== seconds) throw new Error(`镜头须完整覆盖 ${seconds} 秒`);
    let director: ViralDirectorPlan | undefined;
    if (sections.has("导演设计")) {
        const entries = readList("导演设计").map((line) => {
            const separator = line.search(/[:：]/);
            const field = Object.keys(VIRAL_DIRECTOR_FIELDS).find((key) => VIRAL_DIRECTOR_FIELDS[key as keyof ViralDirectorPlan] === line.slice(0, separator).trim());
            if (!field || separator < 0) throw new Error("请保留导演设计字段名称");
            return [field, line.slice(separator + 1).trim()];
        });
        director = Object.fromEntries(entries) as ViralDirectorPlan;
        if (Object.keys(VIRAL_DIRECTOR_FIELDS).some((key) => !VIRAL_DIRECTOR_OPTIONAL.has(key) && !director?.[key as keyof ViralDirectorPlan])) throw new Error("请完整填写产品调性、前三秒设计、兑现与道具逻辑");
    }
    let textDesign: ViralTextDesign | undefined;
    if (sections.has("字体与排版")) {
        const entries = readList("字体与排版").map((line) => {
            const separator = line.search(/[:：]/);
            const field = Object.keys(TEXT_DESIGN_FIELDS).find((key) => TEXT_DESIGN_FIELDS[key as keyof typeof TEXT_DESIGN_FIELDS] === line.slice(0, separator).trim());
            if (!field || separator < 0) throw new Error("请保留字体与排版字段名称");
            const value = line.slice(separator + 1).trim();
            return [field, field === "font" ? VIRAL_TEXT_FONTS.find((f) => f.label === value || f.value === value)?.value || "" : value];
        });
        const parsed = Object.fromEntries(entries) as Partial<ViralTextDesign>;
        if (!parsed.font) throw new Error(`字体请填写：${VIRAL_TEXT_FONTS.map((f) => f.label).join("、")}`);
        if (!/^#[0-9a-f]{6}$/i.test(parsed.primary || "") || !/^#[0-9a-f]{6}$/i.test(parsed.accent || "")) throw new Error("主色和强调色请填写 #RRGGBB 颜色");
        textDesign = normalizeViralTextDesign(parsed);
    }
    return {
        id,
        title: readList("脚本标题").join(" "),
        hook: readList("一句话亮点").join(" "),
        overview: readList(scriptSections.overview),
        sceneLighting: readList(scriptSections.sceneLighting),
        alignment: readList(scriptSections.alignment),
        forbidden: readList(scriptSections.forbidden),
        shots,
        ...(director ? { director } : {}),
        ...(textDesign ? { textDesign } : {}),
        ...(sections.has("叙事结构")
            ? {
                  narrative: readList("叙事结构").map((line) => {
                      const match = /^(.+?)｜镜头(\d+)｜(.+)$/.exec(line);
                      if (!match) throw new Error("叙事结构请保留：阶段｜镜头序号｜具体行动");
                      return { role: match[1], shot: Number(match[2]), action: match[3] };
                  }),
              }
            : {}),
    };
}

/** 把一条脚本（或其中一段）组装成提交给视频模型的提示词（Markdown 分节，与脚本面板一致）。 */
export function viralScriptPrompt(script: ViralScript, segment?: ViralSegment, segmentIndex = 0, segmentCount = 1, tailFrameContinuation = true) {
    const shots = segment ? script.shots.filter((s) => s.end > segment.start && s.start < segment.end).map((s) => ({ ...s, start: Math.max(s.start, segment.start), end: Math.min(s.end, segment.end) })) : script.shots;
    const offset = segment?.start || 0;
    const head =
        segmentCount > 1
            ? [
                  `本段为完整视频的第 ${segmentIndex + 1}/${segmentCount} 段（原脚本 ${segment!.start}-${segment!.end} 秒）。${segmentIndex > 0 ? (tailFrameContinuation ? "承接上一段提供的尾帧状态，不重演开场钩子。" : "按照脚本顺序延续人物、商品和场景，不重演开场钩子；当前片段独立生成，没有上一段画面输入。") : ""}${segmentIndex < segmentCount - 1 ? "结尾按本镜转场留下可读完成态，人物与商品保持清楚可见，不黑场、不淡出、不突然静止；只有下一镜立即延续同一动作时才在动作中切开。" : "结尾完成脚本的情绪与产品兑现。"}`,
              ]
            : [];
    return [
        head.join(""),
        script.director
            ? section(
                  "导演设计",
                  Object.entries(VIRAL_DIRECTOR_FIELDS)
                      .filter(([key]) => (segmentIndex === 0 || !VIRAL_OPENING_FIELDS.has(key)) && script.director![key as keyof ViralDirectorPlan])
                      .map(([key, label]) => `${label}：${script.director![key as keyof ViralDirectorPlan]}`),
              )
            : "",
        segmentIndex > 0 && segment
            ? section(
                  "承接上一段",
                  script.shots.filter((shot) => shot.end === segment.start && shot.transition).map((shot) => `仅继承此衔接，不重演上一镜：${shot.transition}`),
              )
            : "",
        section("视频总览", script.overview),
        section("场景与光线", script.sceneLighting),
        section(segmentCount > 1 ? `参考继承（只执行本段 ${segment!.start}–${segment!.end} 秒对应镜头）` : "参考继承", script.alignment),
        `## 逐秒分镜\n${shots.map((s) => `- ${shotLine(s, offset)}`).join("\n")}`,
        section("画面禁止项", script.forbidden),
    ]
        .filter(Boolean)
        .join("\n\n");
}

/**
 * 音色分配段落：告诉视频模型每段参考音频（按提交顺序）对应脚本里的哪个 @音频N、什么角色、跟哪些图片里的人物/商品走。
 * voices 为提交的参考音频（顺序即提交顺序），labelOf 把资源 ID 映射到 @图片N / @音频N。
 */
export function viralVoiceSection(bindings: ViralVoiceBinding[], voices: string[], labelOf: (resourceId: string) => string) {
    if (!voices.length) return "";
    const lines = voices.map((id, i) => {
        const b = bindings.find((x) => x.audioResourceId === id);
        const images = (b?.imageResourceIds || []).map(labelOf).filter(Boolean);
        return `- 参考音频第 ${i + 1} 段（脚本中的 @${labelOf(id)}）：${b?.role || "旁白"}${images.length ? `，画面出现 ${images.map((l) => "@" + l).join("、")} 时由它说` : ""}${b?.default ? "；其余镜头默认用它" : ""}`;
    });
    return `## 音色分配\n${lines.join("\n")}\n口播音色严格按上面分配，不要混用；旁白不对口型。`;
}

export function scriptItemCount(script: ViralScript) {
    return { overview: script.overview.length, sceneLighting: script.sceneLighting.length, alignment: script.alignment.length, shots: script.shots.length, forbidden: script.forbidden.length };
}
