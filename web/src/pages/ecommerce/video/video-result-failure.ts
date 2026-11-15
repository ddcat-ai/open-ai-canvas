import type { VideoReplicationProject } from "@/services/api/video-replication";

type FailureProject = Pick<VideoReplicationProject, "status" | "stage" | "error" | "paused" | "pauseReason" | "parameters">;

/** 失败状态会覆盖进行中的 status；只用服务端明确的阶段标记识别失败环节。 */
export function videoResultFailure(project: FailureProject) {
    if (project.status !== "failed" && !project.error && project.parameters.auto && project.paused && project.pauseReason) {
        return { titleKey: "ecommerceVideo.results.paused", detail: project.pauseReason };
    }
    const detail = project.error || project.stage;
    const stage = project.stage.trim();
    if (project.status === "analyzing" || /^(分析失败|视频理解失败)(?:$|[：:])/u.test(stage)) {
        return { titleKey: "ecommerceVideo.results.analysisFailed", detail };
    }
    if (project.status === "composing" || /^(合成失败|成片合成失败|成片质量检查未通过)(?:$|[：:])/u.test(stage)) {
        return { titleKey: "ecommerceVideo.results.compositionFailed", detail };
    }
    if (project.status === "generating" || /^(生成失败|视频生成失败|第\s*\d+\s*段生成失败)(?:$|[：:])/u.test(stage)) {
        return { titleKey: "ecommerceVideo.results.videoGenerationFailed", detail };
    }
    return { titleKey: "ecommerceVideo.results.failed", detail };
}
