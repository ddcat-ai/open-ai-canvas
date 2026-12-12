import { createClientUUID } from "@/lib/client-id";
import { probeMediaDurationMs, probeMediaUrlDurationMs } from "@/lib/media-metadata";
import { modelCompatibilityError } from "@/lib/model-selection";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { submitBackendGenerationTask } from "@/services/api/generation-task";
import { getResource, resourceStorageKey, uploadResourceFile } from "@/services/api/resources";
import { resolveWorkbenchResourceURL } from "@/services/api/workbench";
import type { AiConfig } from "@/stores/use-config-store";
import { checkDuration, directorInput, type DirectorDraft, type DirectorImage, type DirectorStage, type DirectorVideo } from "./director-draft";

export async function readDirectorVideo(item: DirectorImage): Promise<DirectorVideo> {
    const resource = await getResource(item.resourceId);
    if (resource.kind !== "video") throw new Error("请选择视频文件");
    let ms = resource.durationMs;
    if (!ms) {
        const url = await resolveWorkbenchResourceURL(item.resourceId, "original");
        if (url) ms = await probeMediaUrlDurationMs(url, "video");
    }
    checkDuration(ms);
    return { resourceId: item.resourceId, name: item.name, durationMs: ms, bytes: resource.size, mimeType: resource.mimeType };
}

export async function uploadDirectorFiles(files: File[], kind: "image" | "video") {
    const session = captureUserSession();
    if (files.some((file) => !file.type.startsWith(kind + "/"))) throw new Error(kind === "video" ? "请选择视频" : "请选择图片");
    return Promise.all(
        files.map(async (file) => {
            const durationMs = kind === "video" ? await probeMediaDurationMs(file) : undefined;
            if (kind === "video") checkDuration(durationMs);
            assertCurrentUserSession(session);
            const resource = await uploadResourceFile(file, kind, { fileName: file.name, durationMs, idempotencyKey: createClientUUID(), signal: session.signal, expectedUserId: session.scope });
            assertCurrentUserSession(session);
            if (resource.kind !== kind || !resource.id) throw new Error("未能取得有效素材，请重新选择");
            return { resourceId: resource.id, name: file.name };
        }),
    );
}

export async function startDirectorTask(draft: DirectorDraft, stage: DirectorStage, config: AiConfig, model: string, signal: AbortSignal) {
    const { input, images, video, prompt, systemPrompt } = directorInput(draft, stage);
    const issue = modelCompatibilityError(config, model, { capability: "text", input });
    if (issue) throw new Error(issue);
    return submitBackendGenerationTask({
        mode: "text",
        prompt,
        config: { ...config, model, systemPrompt, taskWorkflowProvider: "model" },
        metadata: { source: "workbench-director", stage },
        clientOperationId: createClientUUID(),
        signal,
        referenceImages: images.map(({ resourceId }, i) => ({ id: resourceId, name: "图片" + (i + 1), type: "image/*", storageKey: resourceStorageKey(resourceId), dataUrl: "" })),
        referenceVideos: video ? [{ id: video.resourceId, name: video.name, type: video.mimeType, url: "", storageKey: resourceStorageKey(video.resourceId), bytes: video.bytes, durationMs: video.durationMs }] : [],
    });
}
