import type { DramaEpisodeRow, DramaInboxItem, DramaNextAction, DramaNextActionKind, DramaProductionView, DramaSummary, DramaWorkflowSnapshot, DramaWorkflowStep } from "@/services/api/drama";

export type DramaSummaryResponse = Omit<DramaSummary, "production" | "workflow"> & {
    production: Omit<DramaProductionView, "nextAction"> & { nextAction?: DramaNextAction };
    workflow?: Partial<DramaWorkflowSnapshot>;
};

export const DRAMA_STEPS = { script: "剧本", prompts: "提示词", media: "视频", final: "成片" } as const;
export type DramaStepKey = keyof typeof DRAMA_STEPS;
const stepKeys = Object.keys(DRAMA_STEPS) as DramaStepKey[];

export function episodeStepDone(episode: DramaEpisodeRow, key: DramaStepKey) {
    switch (key) {
        case "script":
            return episode.stage !== "queued" && episode.stage !== "script";
        case "prompts":
            return episode.stats.segments > 0 && episode.stats.promptReady === episode.stats.segments;
        case "media":
            return episode.stats.segments > 0 && episode.stats.videoReady === episode.stats.segments;
        case "final":
            return episode.stage === "done" && !episode.finalStale;
    }
}

export function episodeIssueStep(item: DramaInboxItem, episode: DramaEpisodeRow): DramaStepKey | undefined {
    if (item.kind === "segment_failed") return item.media === "prompt" ? "prompts" : "media";
    if (item.kind === "episode_error") return episode.stage === "render" || episode.stage === "done" ? "final" : "script";
}

const actions: DramaNextActionKind[] = ["start", "resume", "release_media", "review", "edit_final", "retry_failed", "wait", "complete", "blocked"];
function count(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function usableAction(action: DramaNextAction | undefined, episodes: DramaEpisodeRow[]): action is DramaNextAction {
    if (
        !action ||
        !actions.includes(action.action) ||
        typeof action.reason !== "string" ||
        !action.reason ||
        typeof action.requiresConfirmation !== "boolean" ||
        !count(action.awaitingMediaCount) ||
        !count(action.failedCount) ||
        !count(action.recoverableCount)
    )
        return false;
    if (action.action === "edit_final") return episodes.some((episode) => episode.id === action.nextEpisodeId && episode.number === action.nextEpisodeNumber && episode.stage === "render");
    if (action.action !== "review" && action.action !== "release_media") return true;
    return (
        (action.nextSegmentIndex == null || count(action.nextSegmentIndex)) && episodes.some((episode) => episode.id === action.nextEpisodeId && episode.number === action.nextEpisodeNumber && (action.action !== "release_media" || episode.awaitingMedia))
    );
}

function fallbackAction(summary: DramaSummaryResponse): DramaNextAction {
    const { production, episodes, inbox, inboxFailureCount, jobCounts } = summary;
    const held = episodes.filter((episode) => episode.awaitingMedia);
    const base = { requiresConfirmation: false, failedCount: inboxFailureCount, awaitingMediaCount: held.length, recoverableCount: 0 };
    if (production.status === "draft") return { ...base, action: "start", reason: "开始后会生成剧本和分镜。" };
    const rewriteReview = episodes.find((episode) => episode.rewriteReviewRequired && episode.stage === "review" && !episode.approved);
    if (production.status === "paused" && !rewriteReview) return production.pauseReason ? { ...base, action: "blocked", reason: production.pauseReason } : { ...base, action: "resume", reason: "继续后从已有进度接着制作。" };
    if (inboxFailureCount) return { ...base, action: "retry_failed", recoverableCount: inboxFailureCount, reason: inbox.find((item) => item.severity === "error")?.detail || "重试后从当前进度继续。" };
    const review = inbox.find((item) => item.kind === "review");
    const target = review && episodes.find((episode) => episode.id === review.episodeId);
    if (target && review) return { ...base, action: "review", reason: review.detail, requiresConfirmation: true, nextEpisodeId: target.id, nextEpisodeNumber: target.number, ...(review.media === "prompt" ? { nextSegmentIndex: review.segmentIndex } : {}) };
    if (rewriteReview) return { ...base, action: "review", reason: "本集重写稿已就绪，等待确认。", requiresConfirmation: true, nextEpisodeId: rewriteReview.id, nextEpisodeNumber: rewriteReview.number };
    if (held.length) return { ...base, action: "release_media", reason: "本集的媒体生成需要你放行。", requiresConfirmation: true, nextEpisodeId: held[0].id, nextEpisodeNumber: held[0].number };
    const ready = episodes.find((episode) => episode.stage === "render");
    if (ready) return { ...base, action: "edit_final", reason: "段视频已就绪，可在本机剪辑并保存本集成片", nextEpisodeId: ready.id, nextEpisodeNumber: ready.number };
    if (production.status === "completed") return { ...base, action: "complete", reason: "全部集已完成。" };
    return { ...base, action: "wait", reason: jobCounts.running || jobCounts.queued ? "队列中的任务完成后会自动继续。" : "等待下一轮调度。" };
}

const phases = {
    start: ["setup", "准备开始"],
    resume: ["paused", "制作已暂停"],
    blocked: ["blocked", "需要处理"],
    retry_failed: ["blocked", "需要处理"],
    review: ["review", "等待确认"],
    edit_final: ["final", "待本机合成"],
    release_media: ["media", "等待放行"],
    complete: ["final", "全部完成"],
} as const;

function fallbackWorkflow(summary: DramaSummaryResponse, action: DramaNextAction): DramaWorkflowSnapshot {
    const { episodes, jobCounts, inbox } = summary;
    const total = episodes.length;
    const runningJobs = jobCounts.running ?? 0;
    const queuedJobs = jobCounts.queued ?? 0;
    const [phase, phaseLabel] = action.action === "wait" ? ["writing", runningJobs + queuedJobs ? "自动制作中" : "等待调度"] : phases[action.action];
    const steps = stepKeys.map((key): DramaWorkflowStep => {
        const done = episodes.filter((episode) => episodeStepDone(episode, key)).length;
        return { key, label: DRAMA_STEPS[key], done, total, state: total > 0 && done === total ? "done" : "todo", detail: `${done}/${total} 集` };
    });
    for (const item of inbox) {
        const episode = episodes.find((row) => row.id === item.episodeId);
        const key = item.kind === "cast_failed" ? "media" : episode && episodeIssueStep(item, episode);
        const step = steps.find((row) => row.key === key);
        if (step) {
            step.state = "blocked";
            step.detail = item.detail;
        }
    }
    const reviewEpisode = episodes.find((episode) => episode.id === action.nextEpisodeId);
    const focusKey = action.action === "edit_final" ? "final" : action.action === "review" ? (action.nextSegmentIndex == null && reviewEpisode?.stage === "done" ? "final" : "prompts") : action.action === "release_media" ? "media" : undefined;
    const focus = focusKey ? steps.find((step) => step.key === focusKey) : steps.find((step) => step.state === "todo");
    if (focus && !["start", "resume", "complete"].includes(action.action) && !steps.some((step) => step.state === "blocked")) focus.state = phase === "blocked" ? "blocked" : "active";
    return {
        phase,
        phaseLabel,
        steps,
        primaryAction: action,
        progress: total ? Math.floor((steps.reduce((sum, step) => sum + step.done, 0) * 100) / (total * steps.length)) : 0,
        completedEpisodes: steps[3].done,
        totalEpisodes: total,
        runningJobs,
        queuedJobs,
        reviewItems: inbox.filter((item) => item.kind === "review").length,
        failedItems: summary.inboxFailureCount,
        awaitingMediaCount: action.awaitingMediaCount,
    };
}

export function normalizeDramaSummary(raw: DramaSummaryResponse): DramaSummary {
    if (
        !raw?.project?.id ||
        !raw.production?.settings ||
        !["draft", "running", "paused", "completed"].includes(raw.production.status) ||
        !raw.jobCounts ||
        !Array.isArray(raw.episodes) ||
        !Array.isArray(raw.inbox) ||
        !count(raw.inboxFailureCount) ||
        !count(raw.inboxRetryCounts?.images) ||
        !count(raw.inboxRetryCounts?.videos) ||
        !count(raw.inboxCount) ||
        raw.episodes.some((episode) => !episode?.id || !episode.stats)
    )
        throw new Error("作品摘要缺少制作数据，请重新读取。");
    const snapshot = raw.workflow;
    const fromServer = [snapshot?.primaryAction, raw.production.nextAction].find((action) => usableAction(action, raw.episodes));
    const inbox = fromServer
        ? raw.inbox
        : raw.inbox.filter((item) => {
              if (item.kind !== "review" || item.media === "prompt") return true;
              const episode = raw.episodes.find((row) => row.id === item.episodeId);
              return (
                  episode &&
                  (((episode.rewriteReviewRequired || raw.production.settings.reviewMode === "every") && episode.stage === "review" && !episode.approved) ||
                      (raw.production.settings.reviewMode === "sample" && !raw.production.sampleApproved && episode.number === 1 && episodeStepDone(episode, "final")))
              );
          });
    const summary = { ...raw, inbox, inboxCount: raw.inboxCount - (raw.inbox.length - inbox.length) };
    const nextAction = fromServer ?? fallbackAction(summary);
    const completeSnapshot =
        fromServer &&
        snapshot?.phase &&
        snapshot.phaseLabel &&
        count(snapshot.progress) &&
        snapshot.progress <= 100 &&
        [snapshot.completedEpisodes, snapshot.totalEpisodes, snapshot.runningJobs, snapshot.queuedJobs, snapshot.failedItems, snapshot.reviewItems, snapshot.awaitingMediaCount].every(count) &&
        Array.isArray(snapshot.steps) &&
        snapshot.steps.length === stepKeys.length &&
        snapshot.steps.every((step, index) => step?.key === stepKeys[index] && step.label && step.detail && ["active", "blocked", "todo", "done"].includes(step.state) && count(step.done) && count(step.total));
    const workflow = completeSnapshot ? { ...(snapshot as DramaWorkflowSnapshot), primaryAction: nextAction } : fallbackWorkflow(summary, nextAction);
    if (!count(workflow.warningItems)) workflow.warningItems = raw.episodes.filter((episode) => episode.warning).length;
    if (!workflow.outcome) {
        if (summary.inboxFailureCount > 0 || nextAction.action === "retry_failed") {
            workflow.outcome = workflow.steps.some((step) => step.done > 0) ? "partial" : "failed";
        } else if (nextAction.action === "complete" && workflow.totalEpisodes > 0 && workflow.completedEpisodes === workflow.totalEpisodes) {
            workflow.outcome = workflow.warningItems ? "success_with_warning" : "succeeded";
        } else {
            workflow.outcome = "in_progress";
        }
    }
    return { ...summary, production: { ...raw.production, nextAction }, workflow };
}
