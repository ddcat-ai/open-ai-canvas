import type { StudioCatalog } from "@/services/api/studio-catalog";
import type { ViralStudioChoices } from "@/services/api/viral-plan";

export type StudioPromptChoiceKind = "template" | "creative" | "skill";
export type StudioChoiceTag = { key: keyof ViralStudioChoices; prefix: string; label: string };

export function studioChoiceTags(choices: ViralStudioChoices | undefined, catalog: StudioCatalog | undefined): StudioChoiceTag[] {
    if (!choices) return [];
    const defs: Array<{ key: keyof ViralStudioChoices; prefix: string; collection: keyof StudioCatalog }> = [
        { key: "template", prefix: "模板", collection: "creatives" },
        { key: "hook", prefix: "Hook", collection: "hooks" },
        { key: "style", prefix: "风格", collection: "styles" },
        { key: "creative", prefix: "创意", collection: "creatives" },
        { key: "skill", prefix: "技能", collection: "skills" },
    ];
    return defs.flatMap(({ key, prefix, collection }) => {
        const id = choices[key];
        if (!id) return [];
        const label = catalog?.[collection]?.find((entry) => entry.id === id)?.label || id;
        return [{ key, prefix, label }];
    });
}

function choicePromptText(catalog: StudioCatalog | undefined, choices: ViralStudioChoices | undefined, kind: StudioPromptChoiceKind) {
    const id = choices?.[kind];
    if (!catalog || !id) return "";
    if (kind === "skill") {
        const entry = catalog.skills.find((item) => item.id === id);
        return (entry?.seed || entry?.guidance || entry?.note || "").trim().slice(0, 2000);
    }
    const entry = catalog.creatives.find((item) => item.id === id);
    return (entry?.guidance || entry?.note || "").trim().slice(0, 2000);
}

/** Keep user-written text intact while auto-filling or swapping template/creative/skill prompts. */
export function applyStudioChoicePrompt(
    current: string,
    previousChoices: ViralStudioChoices | undefined,
    nextChoices: ViralStudioChoices | undefined,
    catalog: StudioCatalog | undefined,
    changed: StudioPromptChoiceKind,
) {
    const trimmed = current.trim();
    const autoFilled = (["template", "creative", "skill"] as const)
        .map((kind) => choicePromptText(catalog, previousChoices, kind))
        .filter(Boolean);
    if (trimmed && !autoFilled.includes(trimmed)) return current;
    const direct = choicePromptText(catalog, nextChoices, changed);
    if (direct) return direct;
    for (const fallback of ["template", "creative", "skill"] as const) {
        const text = choicePromptText(catalog, nextChoices, fallback);
        if (text) return text;
    }
    return "";
}
