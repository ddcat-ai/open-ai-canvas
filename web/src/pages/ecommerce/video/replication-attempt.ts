import type { VideoReplicationProject } from "@/services/api/video-replication";

const storageKey = (id: string) => "ecv-generation-start:" + id;

// Analysis start is only returned while the analysis lease is live. Retain it
// for this submission across later polling responses and tab reloads.
export function rememberGenerationStart(project: VideoReplicationProject, startedAt: number) {
    const submission = project.parameters.submissionId;
    if (!submission || !Number.isFinite(startedAt)) return;
    try {
        window.sessionStorage.setItem(storageKey(project.id), JSON.stringify({ submission, startedAt }));
    } catch {
        // In restricted browsers the mounted card keeps its own start time.
    }
}

export function generationStartedAt(project: VideoReplicationProject, now: number) {
    const analysisStart = Date.parse(project.analysisStartedAt || "");
    if (project.status === "analyzing" && Number.isFinite(analysisStart)) return Math.min(analysisStart, now);
    const submission = project.parameters.submissionId;
    if (submission) {
        try {
            const stored = JSON.parse(window.sessionStorage.getItem(storageKey(project.id)) || "null");
            if (stored?.submission === submission && Number.isFinite(stored.startedAt) && stored.startedAt > 0) return Math.min(stored.startedAt, now);
        } catch {
            // Old or missing values fall back to this attempt's server timestamps.
        }
    }
    // On a different device there may be no local marker. Restrict the fallback
    // to confirmed plans and matching shots. A reused analysis may be hours old.
    if (project.status === "generating" || project.status === "composing") {
        const planStart = Date.parse(project.plan?.confirmedAt || "");
        if (Number.isFinite(planStart)) return Math.min(planStart, now);
        const shots = new Set(project.plan?.segments?.map((item) => item.shotId) || []);
        const starts = project.runs.filter((run) => shots.has(run.shotId) && run.kind !== "voice").map((run) => Date.parse(run.createdAt)).filter(Number.isFinite);
        if (starts.length) return Math.min(now, ...starts);
    }
    const updated = Date.parse(project.updatedAt);
    return Number.isFinite(updated) ? Math.min(now, updated) : now;
}
