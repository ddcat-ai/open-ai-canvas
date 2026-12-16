import { videoWorkspace } from "@/lib/commerce-workspace";
import type { VideoReplicationProject as Project, VideoReplicationProjectSummary as Summary } from "@/services/api/video-replication";

export const HISTORY_PAGE_SIZE = 24;
export const SUMMARY_PAGE_SIZE = 30;

export function isGalleryProject(project: Project | null, workspace: string): project is Project {
    return Boolean(project && !project.parameters.viral && videoWorkspace(project) === workspace && (project.status !== "draft" || project.outputs.length));
}

export function historyChanges(summaries: Summary[], previous: Project[], active: (project: Project) => boolean) {
    const byId = new Map(previous.map((item) => [item.id, item]));
    // The summary endpoint includes drafts and other workspaces. Never load their details.
    return summaries
        .filter((item) => videoWorkspace(item) === "video" && item.status !== "draft")
        .slice(0, HISTORY_PAGE_SIZE)
        .filter((item) => {
            const old = byId.get(item.id);
            if (!old) return true;
            if (active(old) || Date.parse(item.updatedAt) < Date.parse(old.updatedAt)) return false;
            return item.updatedAt !== old.updatedAt || item.status !== old.status || item.error !== old.error || item.stage !== old.stage;
        });
}

// A deletion in a different tab is observable only inside the returned page.
// Never infer deletion from an item falling past the page boundary.
export function removedHistory(summaries: Summary[], previous: Project[], active: (project: Project) => boolean) {
    const floor = summaries.length < SUMMARY_PAGE_SIZE ? -Infinity : Date.parse(summaries[summaries.length - 1].updatedAt);
    const ids = new Set(summaries.map((item) => item.id));
    return new Set(previous.filter((item) => !active(item) && !ids.has(item.id) && Date.parse(item.updatedAt) > floor));
}

// A late response may race a retry, deletion, cancellation or the faster active-job poll.
// Only replace the exact entry present when this request began.
export function mergeHistory(current: Project[], snapshot: Project[], incoming: Project[], incremental: boolean, active: (project: Project) => boolean) {
    const before = new Map(snapshot.map((item) => [item.id, item]));
    const items = new Map(current.map((item) => [item.id, item]));
    if (!incremental) {
        const received = new Set(incoming.map((item) => item.id));
        for (const item of snapshot) {
            if (!received.has(item.id) && items.get(item.id) === item) items.delete(item.id);
        }
    }
    for (const item of incoming) {
        const old = items.get(item.id);
        if (old !== before.get(item.id) || (old && Date.parse(item.updatedAt) < Date.parse(old.updatedAt))) continue;
        items.set(item.id, item);
    }
    const next = Array.from(items.values()).sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt));
    if (incremental) {
        const limit = Math.max(current.length, HISTORY_PAGE_SIZE);
        for (let i = next.length - 1; i >= 0 && next.length > limit; i--) {
            if (!active(next[i]) && before.get(next[i].id) === next[i]) next.splice(i, 1);
        }
    }
    return next.length === current.length && next.every((item, i) => item === current[i]) ? current : next;
}
