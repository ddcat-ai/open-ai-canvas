import type { VideoReplicationOutput, VideoReplicationProject, VideoReplicationTarget } from "@/services/api/video-replication";

const reviews: Record<VideoReplicationTarget, string> = {
    product: "商品替换复核",
    model: "模特替换复核",
    apparel: "服饰替换复核",
    face: "人脸替换复核",
    background: "背景替换复核",
};
type Scope = Pick<VideoReplicationProject, "videoType" | "parameters">;
export function isReplacement({ parameters, videoType }: Scope) {
    return Boolean(!parameters.viral && !parameters.viralSource && (parameters.replaceMode || parameters.dance || ((!parameters.workspace || parameters.workspace === "video") && videoType?.trim())));
}

// 与服务端按创建时间倒序的成片列表一致。新版本复核未通过时，不回退到旧版成功结果。
type OutputHistory = Pick<VideoReplicationProject, "outputs"> & Partial<Pick<VideoReplicationProject, "status" | "stage" | "parameters" | "analysis" | "plan" | "planStale">>;

function fromCurrentAttempt(project: OutputHistory, output: VideoReplicationOutput) {
    if (!project.parameters?.replaceMode || project.parameters.viralSource) return true;
    if (project.status === "analyzing" || project.status === "generating" || project.status === "analyzed") return false;
    if (project.status === "failed" && (project.stage === "分析失败" || project.stage?.startsWith("生成失败"))) return false;
    const since = Math.max(Date.parse(project.analysis?.analyzedAt || "") || 0, project.planStale ? 0 : Date.parse(project.plan?.confirmedAt || "") || 0);
    return !since || Date.parse(output.createdAt) >= since;
}

export function previewOutput(project: OutputHistory) {
    const latest = project.outputs[0];
    return latest?.resourceId && (latest.status === "quality_failed" || latest.status === "succeeded") && fromCurrentAttempt(project, latest) ? latest : undefined;
}

// 后端完成基础检查的本轮成片可先播放。仍在核对时不参与已完成计数和发布。
export function inspectingPreview(project: Pick<VideoReplicationProject, "outputs" | "status" | "analysis">) {
    const latest = project.outputs[0];
    if (project.status !== "composing" || latest?.status !== "inspecting" || !latest.previewReady || !latest.resourceId) return;
    const since = Date.parse(project.analysis?.analyzedAt || "");
    if (Number.isFinite(since) && !(Date.parse(latest.createdAt) >= since)) return;
    return fromCurrentAttempt(project, latest) ? latest : undefined;
}

export function replacementVerdict(project: Scope, output: VideoReplicationOutput) {
    if (!isReplacement(project)) return;
    const checks = output.quality?.checks || [];
    const visual = checks.filter((check) => check.name.endsWith("替换复核"));
    const failed = checks.filter((check) => check.status === "fail" || check.issues?.length || (check.status === "warn" && (visual.includes(check) || check.name === "原片与成片抽帧对照" || check.name === "口播复核")));
    if (failed.length) return { label: "复核未通过", checks: failed };
    const unverified = visual.filter((check) => check.status !== "pass");
    const targets = (project.videoType || "").split(",").map((t) => t.trim() as VideoReplicationTarget);
    const missing = targets.filter((target) => !reviews[target] || visual.filter((check) => check.name === reviews[target]).length !== 1);
    if (missing.length || unverified.length)
        return { label: "替换效果待核实", checks: [...unverified, ...missing.map((target) => ({ name: reviews[target] || "替换复核", status: "skipped" as const, detail: "复核记录不完整，请对照原片检查。", issues: undefined }))] };
    if (output.status === "quality_failed" || !output.quality?.passed) return { label: "复核未通过", checks: checks.filter((check) => check.status !== "pass" && check.status !== "review") };
}

export function canDeliverVideo(project: Scope, output: VideoReplicationOutput) {
    return Boolean(output.resourceId && output.status === "succeeded" && !replacementVerdict(project, output));
}
