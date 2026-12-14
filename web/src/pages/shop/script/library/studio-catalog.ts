import type { StudioEntry, StudioSkillEntry } from "@/services/api/studio-catalog";
export type { StudioSlot } from "@/services/api/studio-catalog";
export type StudioChoice = StudioEntry;
export type StudioSkill = StudioSkillEntry;

export function filterCreativeChoices<T extends StudioChoice>(options: readonly T[], category: string): T[] {
    const matches = options.filter((choice) => inStudioCategory(choice, category));
    return [...matches.filter((item) => item.featuredFor?.includes(category)), ...matches.filter((item) => !item.featuredFor?.includes(category))];
}

export const creativeCategories = ["全部", "剧情广告", "抖音爆款", "跨境电商", "达人口播", "MiniMax H3", "Seedance 2.5", "开箱体验", "品牌TVC", "AI炫酷视觉", "质感大片", "穿搭试用", "生活种草", "社媒创意", "口播种草", "效果实证"] as const;

export function inStudioCategory(choice: StudioChoice, category: string) {
    return category === "全部" || choice.category === category || Boolean(choice.tags?.includes(category));
}
