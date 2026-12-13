import type { GenerationTaskPage } from "@/services/api/task-center";

/** 轮询只刷新最新一页，继续加载才推进历史游标。新任务挤出首页的记录也要保留。 */
export function mergeTaskHistoryPage(current: GenerationTaskPage, incoming: GenerationTaskPage, cursor?: string): GenerationTaskPage {
    if (cursor && current.nextCursor !== cursor) return current;
    if (!current.tasks.length) return incoming;
    const tasks = new Map(current.tasks.map((task) => [task.id, task]));
    let overlap = false;
    let changed = false;
    for (const task of incoming.tasks) {
        const previous = tasks.get(task.id);
        if (previous) overlap = true;
        if (previous && Date.parse(previous.updatedAt) > Date.parse(task.updatedAt)) continue;
        if (
            previous?.updatedAt === task.updatedAt &&
            previous.status === task.status &&
            previous.previewUrl === task.previewUrl &&
            previous.previewPosterUrl === task.previewPosterUrl &&
            previous.billing?.status === task.billing?.status &&
            previous.billing?.amountMicrocredits === task.billing?.amountMicrocredits &&
            previous.billing?.chargedMicrocredits === task.billing?.chargedMicrocredits &&
            previous.billing?.refundedMicrocredits === task.billing?.refundedMicrocredits
        )
            continue;
        changed = true;
        tasks.set(task.id, task);
    }
    // 首次响应前创建的任务也可能和首页重叠，此时尚无可保留的历史页。
    const nextCursor = cursor || !overlap || current.tasks.length < incoming.tasks.length ? incoming.nextCursor : current.nextCursor;
    if (!changed && nextCursor === current.nextCursor) return current;
    // 保留服务端同一时刻的排序，迟到的首页也不能把本地新建任务挤到末尾。
    const ordered = cursor ? tasks : new Map([...incoming.tasks.map((task) => [task.id, task] as const), ...tasks]);
    return { tasks: [...ordered.values()].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt)), nextCursor };
}
