import { expect, test } from "bun:test";
import type { DramaEpisodeRow, DramaInboxItem, DramaSettings } from "@/services/api/drama";
import { normalizeDramaSummary, type DramaSummaryResponse } from "../src/lib/drama/workflow";

function response(reviewMode: DramaSettings["reviewMode"] = "auto"): DramaSummaryResponse {
    const episode = { id: "episode", number: 2, stage: "review", awaitingMedia: true, approved: false, finalStale: false, stats: { segments: 2, promptReady: 2, videoReady: 0, videoGenerated: 0, failed: 0 } } as DramaEpisodeRow;
    const review = { id: "review:episode", kind: "review", title: "审阅本集", detail: "确认本集后继续", episodeId: episode.id } as DramaInboxItem;
    return {
        project: { id: "project" },
        production: { status: "running", settings: { reviewMode, mediaMode: "manual" } },
        episodes: [episode],
        inbox: [review],
        inboxCount: 1,
        inboxFailureCount: 0,
        inboxRetryCounts: { images: 0, videos: 0 },
        jobCounts: {},
    } as DramaSummaryResponse;
}

test("missing action and snapshot retain the exact manual media target", () => {
    const summary = normalizeDramaSummary(response());
    expect(summary.production.nextAction).toBe(summary.workflow.primaryAction);
    expect(summary.workflow.primaryAction).toMatchObject({ action: "release_media", nextEpisodeId: "episode", nextEpisodeNumber: 2, awaitingMediaCount: 1 });
    expect(summary.inboxCount).toBe(0);
    expect(summary.workflow.progress).toBe(50);
});

test("incomplete snapshot preserves review, including a finished sample", () => {
    const raw = response("sample");
    Object.assign(raw.episodes[0], { number: 1, stage: "done", awaitingMedia: false });
    raw.workflow = { steps: [] };
    const { workflow } = normalizeDramaSummary(raw);
    expect(workflow.primaryAction).toMatchObject({ action: "review", nextEpisodeNumber: 1, requiresConfirmation: true });
    expect(workflow.steps.find((step) => step.state === "active")?.key).toBe("final");
    expect(workflow.completedEpisodes).toBe(1);
});

test("ready videos open the right episode for local editing before it counts as finished", () => {
    const raw = response();
    const ready = { ...raw.episodes[0], stage: "render" as const, awaitingMedia: false, stats: { ...raw.episodes[0].stats, videoReady: 2, videoGenerated: 2 } };
    raw.episodes = [{ ...raw.episodes[0], id: "first", number: 1, stage: "queued", awaitingMedia: false }, ready];
    raw.inbox = [];
    raw.inboxCount = 0;
    const { workflow } = normalizeDramaSummary(raw);
    expect(workflow.primaryAction).toMatchObject({ action: "edit_final", nextEpisodeId: ready.id, nextEpisodeNumber: 2 });
    expect(workflow.steps.find((step) => step.state === "active")?.key).toBe("final");
    expect(workflow.completedEpisodes).toBe(0);
});

test("an exact segment review takes precedence over releasing video", () => {
    const raw = response("every");
    Object.assign(raw.inbox[0], { media: "prompt", segmentIndex: 0 });
    expect(normalizeDramaSummary(raw).workflow.primaryAction).toMatchObject({ action: "review", nextSegmentIndex: 0, nextEpisodeId: "episode" });
});

test("a paused automatic production routes this episode's isolated rewrite to manuscript approval", () => {
    const raw = response();
    raw.production.status = "paused";
    raw.production.settings.mediaMode = "auto";
    raw.episodes[0].rewriteReviewRequired = true;
    const summary = normalizeDramaSummary(raw);
    expect(summary.inbox).toEqual(raw.inbox);
    expect(summary.workflow.primaryAction).toMatchObject({ action: "review", nextEpisodeId: "episode", requiresConfirmation: true });
    expect(summary.production.status).toBe("paused");
});

test("both readers and commands use the same server action", () => {
    const raw = response("every");
    const { workflow } = normalizeDramaSummary(raw);
    raw.workflow = workflow;
    raw.production.nextAction = { ...workflow.primaryAction, action: "wait" };
    const result = normalizeDramaSummary(raw);
    expect(result.workflow.primaryAction).toBe(result.production.nextAction);
    expect(result.production.nextAction.action).toBe("review");
});

test("a missing episode list fails at the boundary, not at render time", () => {
    expect(() => normalizeDramaSummary({ ...response(), episodes: undefined } as unknown as DramaSummaryResponse)).toThrow("作品摘要缺少制作数据");
});
