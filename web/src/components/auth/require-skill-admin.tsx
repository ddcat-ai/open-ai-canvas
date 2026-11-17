import type { ReactNode } from "react";
import { RequireAuth } from "@/components/auth/require-auth";
import { WorkspaceForbiddenState } from "@/components/layout/workspace-state";
import { useCanManageSkills } from "@/lib/skill-access";

export function RequireSkillAdmin({ children }: { children: ReactNode }) {
    const allowed = useCanManageSkills();
    return <RequireAuth>{allowed ? children : <WorkspaceForbiddenState description="技能管理仅供管理员操作；技能浏览与使用已对登录用户开放。" />}</RequireAuth>;
}
