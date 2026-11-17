import { http } from "./request";

export type CommerceSkillOption = {
    skillId: string;
    skillName: string;
    versionId: string;
    contentHash: string;
};

// Business selection metadata only; skill content stays in the server planner.
export function listCommerceSkillOptions(signal?: AbortSignal) {
    return http.get<{ skills: CommerceSkillOption[] }>("/ecommerce/skills/options", { signal });
}
