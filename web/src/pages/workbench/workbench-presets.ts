import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";

import { workbenchCategoryLabel } from "./workbench-catalog";

export type RatioUsage = { label: string; title: string };

const IMAGE_RATIO_USAGE: Record<string, RatioUsage> = {
    "1:1": { label: "方形", title: "头像、方形插画或动态配图" },
    "3:4": { label: "竖版", title: "人像、竖版封面" },
    "4:3": { label: "横版", title: "照片、横版配图" },
    "9:16": { label: "竖屏", title: "手机壁纸、故事封面" },
    "16:9": { label: "横屏", title: "视频封面、风景、演示文稿" },
    "2:3": { label: "海报", title: "竖版海报、插画" },
    "3:2": { label: "横版", title: "横版海报与图文配图" },
    "4:5": { label: "信息流", title: "社媒信息流竖图" },
    "5:4": { label: "横版", title: "横版照片或插画" },
    "21:9": { label: "超宽", title: "全景风景、宽幅画面" },
};

const VIDEO_RATIO_USAGE: Record<string, RatioUsage> = {
    "9:16": { label: "竖屏", title: "手机竖屏观看" },
    "1:1": { label: "方形", title: "方形动态或循环短片" },
    "3:4": { label: "竖版", title: "竖幅人物、日常记录" },
    "4:3": { label: "横版", title: "传统横向画幅" },
    "16:9": { label: "横屏", title: "电脑、电视或横屏视频" },
    "21:9": { label: "宽银幕", title: "电影感宽屏画面" },
    adaptive: { label: "跟随素材", title: "按参考素材的画幅生成" },
};

function normalizedRatio(value: string) {
    return value.trim().replace("：", ":");
}

export function workbenchRatioUsage(kind: WorkbenchKind, ratio: string): RatioUsage | undefined {
    const key = normalizedRatio(ratio);
    return kind === "image" ? IMAGE_RATIO_USAGE[key] : VIDEO_RATIO_USAGE[key];
}

export const WORKBENCH_EXAMPLES = {
    image: {
        text: [
            { label: "画水彩小猫", prompt: "画一只趴在窗台晒太阳的橘猫，用温暖的水彩画风。" },
            { label: "做读书会封面", prompt: "做一张读书会封面，画一本摊开的书和一杯茶，上方留白方便加标题。" },
            { label: "画雨夜街景", prompt: "画一条雨后的街道，路灯倒映在水洼里，远处有人撑着伞。" },
        ],
        photo: [
            { label: "换背景", prompt: "把背景换成阳光下的草地，保留原图主体的样子和位置。" },
            { label: "换画风", prompt: "把整张图改成柔和的水彩风，保留原来的构图和主体轮廓。" },
        ],
    },
    video: {
        text: [
            { label: "雨后的水滴", prompt: "雨刚停，屋檐上的水滴慢慢落入水洼，镜头保持静止。" },
            { label: "猫咪眨眼", prompt: "一只猫坐在窗边轻轻眨眼，窗帘被风吹动，镜头保持静止。" },
        ],
        photo: [
            { label: "镜头慢慢靠近", prompt: "镜头缓慢靠近画面主体，保持原来的外观、背景和光线。" },
            { label: "让画面轻轻动起来", prompt: "保留原图构图，让主体自然地轻微动一下，镜头保持静止。" },
        ],
    },
};

export function isCommerceWorkbenchCategory(category?: string) {
    return category === "ecommerce" || category === "product";
}

export function isCommerceWorkbenchTool(tool: WorkbenchTool) {
    return isCommerceWorkbenchCategory(tool.categoryId) || Boolean(tool.inputContract?.slots.some((slot) => (slot.required || slot.minCount > 0) && slot.name.startsWith("商品")));
}

export type InspirationGroup = { key: string; label: string; phrases: string[] };

export const WORKBENCH_INSPIRATIONS: Record<WorkbenchKind, InspirationGroup[]> = {
    image: [
        { key: "background", label: "背景", phrases: ["纯白无缝背景", "浅灰影棚背景", "大理石台面", "原木桌面", "绿植与自然光", "简约居家场景", "户外阳光", "节日氛围布景"] },
        { key: "light", label: "光线", phrases: ["柔和棚拍光", "自然窗光", "侧逆光勾勒轮廓", "高调明亮", "低调质感光", "真实接触阴影"] },
        { key: "composition", label: "构图", phrases: ["商品居中完整呈现", "45° 俯拍", "平视正面", "微距细节特写", "一侧留白便于排版", "多件组合陈列"] },
        { key: "style", label: "风格", phrases: ["极简高级感", "清新日系", "奢华质感", "科技未来感", "国潮配色", "温暖生活感"] },
    ],
    video: [
        { key: "camera", label: "运镜", phrases: ["镜头缓慢推近", "环绕商品展示", "平稳横移", "俯拍缓慢下降", "固定机位", "低角度跟拍"] },
        { key: "rhythm", label: "节奏", phrases: ["节奏舒缓", "轻快明亮", "开场 3 秒内露出商品", "结尾定格 1 秒"] },
        { key: "light", label: "光影", phrases: ["柔和棚拍光", "光线缓慢扫过商品表面", "自然窗光", "侧逆光勾边"] },
        { key: "mood", label: "氛围", phrases: ["高级质感", "清新自然", "温暖居家", "科技感", "节日喜庆"] },
    ],
};

export type SceneFacet = { key: string; label: string; keywords: string[] };

export const WORKBENCH_SCENE_FACETS: Record<WorkbenchKind, SceneFacet[]> = {
    image: [
        { key: "hero", label: "主图白底", keywords: ["主图", "白底", "柔影", "换背景", "陈列", "套系"] },
        { key: "model", label: "模特上身", keywords: ["模特", "上身", "上脚", "佩戴", "手持", "穿搭"] },
        { key: "detail", label: "细节材质", keywords: ["细节", "微距", "质地", "面料", "工艺", "尺寸", "色号"] },
        { key: "scene", label: "场景氛围", keywords: ["场景", "氛围", "空间", "生活方式", "静物", "软装", "故事"] },
        { key: "marketing", label: "详情营销", keywords: ["详情", "活动", "海报", "广告", "封面", "卖点", "变体"] },
    ],
    video: [
        { key: "showcase", label: "商品展示", keywords: ["英雄", "环绕", "推进", "揭示", "聚光", "静帧", "收尾"] },
        { key: "model", label: "模特动态", keywords: ["模特", "步态", "通勤", "转身", "面料"] },
        { key: "detail", label: "细节特写", keywords: ["微距", "细节", "特写", "微光", "滴管", "喷雾", "热气"] },
        { key: "usage", label: "使用演示", keywords: ["使用", "开箱", "冲煮", "功能", "演示"] },
        { key: "ads", label: "短视频投放", keywords: ["钩子", "竖屏", "对照", "短片"] },
    ],
};

function toolSearchText(tool: WorkbenchTool) {
    return `${tool.name} ${tool.subtitle || ""} ${tool.description || ""} ${(tool.searchKeywords || []).join(" ")}`.toLocaleLowerCase();
}

export function toolMatchesFacet(tool: WorkbenchTool, facet: SceneFacet) {
    const name = `${tool.name} ${tool.subtitle || ""}`.toLocaleLowerCase();
    return facet.keywords.some((keyword) => name.includes(keyword.toLocaleLowerCase()));
}

export function filterWorkbenchTools(tools: WorkbenchTool[], category: string, query: string, facet?: SceneFacet) {
    const normalized = query.trim().toLocaleLowerCase();
    return tools.filter(
        (tool) => (category === "all" || workbenchUseCase(tool) === category) && (!facet || toolMatchesFacet(tool, facet)) && (!normalized || `${toolSearchText(tool)} ${workbenchCategoryLabel(tool.categoryId).toLocaleLowerCase()}`.includes(normalized)),
    );
}

const PAGE_USE_CASES = new Map([
    ["edit-photo", "改照片"],
    ["cover", "做封面"],
    ["character", "人物与角色"],
    ["scene", "做场景"],
    ["animate-photo", "让照片动起来"],
    ["short-video", "做短片"],
    ["storyboard", "做分镜"],
    ["ecommerce", "商品营销"],
]);

export function workbenchUseCase(tool: WorkbenchTool) {
    if (isCommerceWorkbenchTool(tool)) return "ecommerce";
    const category = tool.categoryId;
    if (tool.kind === "image") {
        if (category === "enhancement" || /换背景|写真真实感增强/.test(tool.name)) return "edit-photo";
        if (category === "short-video") return "cover";
    } else if (/图生视频|参考图轻动作|首尾帧过渡|镜头运动测试/.test(tool.name)) {
        return "animate-photo";
    }
    if (category === "people" || category === "drama-character") return "character";
    return category === "drama-scene" ? "scene" : category;
}

export function sortWorkbenchTools(tools: WorkbenchTool[]) {
    return [...tools].sort(
        (a, b) => Number(isCommerceWorkbenchTool(a)) - Number(isCommerceWorkbenchTool(b)) || Number(Boolean(b.recommended)) - Number(Boolean(a.recommended)) || (a.recommendationOrder ?? a.sortOrder) - (b.recommendationOrder ?? b.sortOrder),
    );
}

export function workbenchPageCategories(tools: WorkbenchTool[]) {
    const present = new Set(tools.map(workbenchUseCase));
    const known = [...PAGE_USE_CASES.keys()].filter((id) => present.has(id));
    const unknown = [...present].filter((id) => !PAGE_USE_CASES.has(id));
    return [...known, ...unknown].map((value) => ({ value, label: PAGE_USE_CASES.get(value) || workbenchCategoryLabel(value) }));
}

export const WORKBENCH_TEMPLATE_BATCH_SIZE = 3;

export function workbenchTemplateBatch(tools: readonly WorkbenchTool[], previous: readonly WorkbenchTool[] = []) {
    const previousIds = new Set(previous.map((tool) => tool.id));
    const fresh = tools.filter((tool) => !previousIds.has(tool.id));
    const repeats = tools.filter((tool) => previousIds.has(tool.id));
    const batch: WorkbenchTool[] = [];
    const size = Math.min(WORKBENCH_TEMPLATE_BATCH_SIZE, tools.length);

    while (batch.length < size) {
        const pool = fresh.length ? fresh : repeats;
        const index = Math.floor(Math.random() * pool.length);
        batch.push(...pool.splice(index, 1));
    }
    return batch;
}

export type SceneTone = "product" | "people" | "scene" | "detail" | "marketing" | "video" | "creative";

const SCENE_TONE_RULES: Array<[SceneTone, RegExp]> = [
    ["people", /模特|人物|上身|上脚|穿搭|佩戴|手持/],
    ["detail", /细节|微距|质地|面料|工艺|特写/],
    ["marketing", /详情|活动|海报|广告|封面|卖点|钩子/],
    ["scene", /场景|氛围|空间|背景|生活|静物/],
    ["product", /主图|商品|白底|电商|包装|陈列|套图/],
];

/**
 * 场景图标与分类色：只用于工具字形 tile，按钮和选中态仍用全站中性色。
 * 先按名称判断，名称没有线索时才看副标题；说明里常出现“细节”“背景”等泛化词，不能决定分类。
 */
export function workbenchSceneTone(tool: WorkbenchTool | null, kind: WorkbenchKind): SceneTone {
    if (!tool) return "creative";
    for (const source of [tool.name, isModelIdLike(tool.subtitle) ? "" : tool.subtitle || ""]) {
        const match = SCENE_TONE_RULES.find(([, pattern]) => pattern.test(source));
        if (match) return match[0];
    }
    return kind === "video" ? "video" : "creative";
}

/** 后台副标题有时误填成模型 ID，展示时回退到说明文字，避免把内部标识露给用户。 */
export function isModelIdLike(value: string | undefined) {
    if (!value) return true;
    const normalized = value.trim();
    if (!normalized) return true;
    return /^[a-z0-9][a-z0-9._-]{1,40}$/i.test(normalized) && /[._-]/.test(normalized);
}

export function workbenchToolSubtitle(tool: WorkbenchTool) {
    return isModelIdLike(tool.subtitle) ? tool.description || "" : tool.subtitle || tool.description || "";
}
