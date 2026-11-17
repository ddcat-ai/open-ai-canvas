import { useUserStore } from "@/stores/use-user-store";

/** 登录用户即可浏览与使用技能：创作页 @、画布 Agent 技能目录、短剧/项目导入、技能库浏览与详情。 */
export function canViewSkills(state = useUserStore.getState()) {
    return state.hydrated && Boolean(state.user?.id);
}

export function useCanViewSkills() {
    return useUserStore(canViewSkills);
}

/** 安装、加入/卸载、编辑、删除、上传、同步与分类管理等技能写操作仅管理员。 */
export function canManageSkills(state = useUserStore.getState()) {
    return state.hydrated && state.user?.role === "admin";
}

export function useCanManageSkills() {
    return useUserStore(canManageSkills);
}

export function skillViewUserId() {
    const state = useUserStore.getState();
    return canViewSkills(state) ? state.user!.id : null;
}

let accessRevision = 0;
useUserStore.subscribe((state, previous) => {
    if (state.hydrated !== previous.hydrated || state.user?.id !== previous.user?.id || state.user?.role !== previous.user?.role) accessRevision += 1;
});

/** 捕获读取时的账号快照；异步请求返回后用于丢弃切换账号/退出后的旧数据。 */
export function captureSkillViewAccess() {
    const userId = skillViewUserId();
    return userId ? { userId, revision: accessRevision } : null;
}

export function isSkillViewAccessCurrent(access: ReturnType<typeof captureSkillViewAccess>) {
    return Boolean(access && access.userId === skillViewUserId() && access.revision === accessRevision);
}
