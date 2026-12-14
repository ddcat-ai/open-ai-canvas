import { expect, test } from "bun:test";
import { applyStudioChoicePrompt, studioChoiceTags } from "../src/pages/shop/script/script-studio-prompt";
import type { StudioCatalog } from "../src/services/api/studio-catalog";

const catalog: StudioCatalog = {
    creatives: [
        { id: "ancient-drama", label: "古风名人短剧", category: "抖音爆款", note: "让历史人物以虚构短剧进入现代场景", guidance: "以古风名人穿越现代的小冲突开场，前 3 秒抛出反差痛点，再由商品自然化解。" },
        { id: "apocalypse", label: "末日带货", category: "抖音爆款", note: "以虚构末日情景制造紧迫感", guidance: "在虚构末日紧迫情境中突出商品可靠性与即时解决能力。" },
        { id: "note-only", label: "极简开箱", category: "开箱体验", note: "用特写节奏直接拆箱展示细节", guidance: "" },
    ],
    skills: [
        { id: "reversal", label: "反转短剧", category: "剧情广告", note: "强冲突反转", guidance: "三段式反转", seed: "围绕日常尴尬瞬间写一条 30 秒强反转短剧脚本。", mode: "text", slots: ["product"] },
    ],
    hooks: [],
    styles: [],
};

test("selecting, switching, and clearing templates syncs the composer prompt", () => {
    const first = applyStudioChoicePrompt("", undefined, { template: "ancient-drama" }, catalog, "template");
    expect(first).toBe(catalog.creatives[0].guidance);

    const switched = applyStudioChoicePrompt(first, { template: "ancient-drama" }, { template: "apocalypse" }, catalog, "template");
    expect(switched).toBe(catalog.creatives[1].guidance);

    const noteFallback = applyStudioChoicePrompt(switched, { template: "apocalypse" }, { template: "note-only" }, catalog, "template");
    expect(noteFallback).toBe(catalog.creatives[2].note);

    const cleared = applyStudioChoicePrompt(noteFallback, { template: "note-only" }, { template: undefined }, catalog, "template");
    expect(cleared).toBe("");
});

test("custom user-typed input is never overwritten when selecting or clearing templates", () => {
    const custom = "给我的冰蓝头戴式耳机拍一条古风名人穿越地铁的反转短剧";
    expect(applyStudioChoicePrompt(custom, undefined, { template: "ancient-drama" }, catalog, "template")).toBe(custom);
    expect(applyStudioChoicePrompt(custom, { template: "ancient-drama" }, { template: "apocalypse" }, catalog, "template")).toBe(custom);
    expect(applyStudioChoicePrompt(custom, { template: "apocalypse" }, { template: undefined }, catalog, "template")).toBe(custom);
});

test("choosing a skill or falling back after clearing template works seamlessly", () => {
    const withSkill = applyStudioChoicePrompt("", undefined, { skill: "reversal" }, catalog, "skill");
    expect(withSkill).toBe(catalog.skills[0].seed);

    const withTemplateAndSkill = applyStudioChoicePrompt(withSkill, { skill: "reversal" }, { skill: "reversal", template: "ancient-drama" }, catalog, "template");
    expect(withTemplateAndSkill).toBe(catalog.creatives[0].guidance);

    const backToSkill = applyStudioChoicePrompt(withTemplateAndSkill, { skill: "reversal", template: "ancient-drama" }, { skill: "reversal", template: undefined }, catalog, "template");
    expect(backToSkill).toBe(catalog.skills[0].seed);
});

test("studioChoiceTags resolves labels from catalog and falls back to raw IDs", () => {
    expect(studioChoiceTags({ template: "ancient-drama", skill: "reversal", style: "film-warm" }, catalog)).toEqual([
        { key: "template", prefix: "模板", label: "古风名人短剧" },
        { key: "style", prefix: "风格", label: "film-warm" },
        { key: "skill", prefix: "技能", label: "反转短剧" },
    ]);
    expect(studioChoiceTags(undefined, catalog)).toEqual([]);
});
