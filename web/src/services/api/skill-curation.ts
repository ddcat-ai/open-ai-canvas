import { http } from "./request";
import { withSkillManageAccess, withSkillViewAccess } from "./skills";

export type CurationCategory = { id: string; rootTag: string; name: string; sortOrder: number; enabled: boolean };
export type CurationRoot = { id: string; name: string; iconKey: string; sortOrder: number; enabled: boolean };
export type SkillCuration = { enabled: boolean; revision: number; categories: CurationCategory[]; assignments: { skillId: string; categoryId: string }[]; roots?: CurationRoot[]; rootAssignments?: { skillId: string; rootId: string }[] };
export type CurationChange = { enabled: boolean } | { category: CurationCategory } | { root: CurationRoot } | { assignment: { skillId: string; categoryIds: string[]; rootId?: string } };
export function getSkillCuration(admin = false) {
    const request = () => http.get<SkillCuration>(admin ? "/admin/skill-curation" : "/skills/curation");
    // 公开策展目录登录可读；管理员视角只允许管理员。
    return admin ? withSkillManageAccess(request) : withSkillViewAccess(request);
}
/** 策展写操作（分类、根目录、启用状态、技能归类）仅管理员。 */
export function updateSkillCuration(expectedRevision: number, change: CurationChange) {
    return withSkillManageAccess(() => http.put<SkillCuration>("/admin/skill-curation", { expectedRevision, ...change }));
}
