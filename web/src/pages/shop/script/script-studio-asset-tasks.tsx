import { useEffect } from "react";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { parseBackendGenerationResult } from "@/services/api/generation-task";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { queryGenerationTask, type GenerationTask } from "@/services/api/task-center";
import { ApiError } from "@/services/api/request";

export const studioAssetFields = {
    image: { resource: "imageId", task: "imageTask", failed: "imageFailed", pending: "imagePending" },
    audio: { resource: "audioId", task: "audioTask", failed: "audioFailed", pending: "audioPending" },
} as const;

function StudioAssetTask({ taskId, kind, id, storyId, update }: { taskId: string; kind: "image" | "audio"; id: string; storyId: string; update: ViralPlan["updateStudioAsset"] }) {
    useEffect(() => {
        const controller = new AbortController();
        let timer: ReturnType<typeof setTimeout>;
        const field = studioAssetFields[kind];
        const expected = { kind, taskId };
        const fail = () => update(storyId, id, { [field.pending]: false, [field.failed]: true }, expected);
        const poll = async () => {
            let task: GenerationTask | undefined;
            try {
                task = await queryGenerationTask(taskId, { signal: controller.signal });
            } catch (error) {
                if (controller.signal.aborted) return;
                if (error instanceof ApiError && (error.status === 403 || error.status === 404)) {
                    fail();
                    return;
                }
            }
            if (controller.signal.aborted) return;
            if (task?.status === "succeeded") {
                try {
                    const result = parseBackendGenerationResult(task);
                    const media = kind === "image" ? result.images?.[0] : result.audio || result.audios?.[0];
                    const resource = resourceIdFromStorageKey(media?.storageKey);
                    if (resource) {
                        update(storyId, id, { [field.pending]: false, [field.resource]: resource, [field.failed]: undefined }, expected);
                        return;
                    }
                } catch {
                    // The task is terminal, so an unreadable result needs a retry or replacement.
                }
                fail();
                return;
            }
            if (task?.status === "failed" || task?.status === "cancelled") {
                fail();
                return;
            }
            timer = setTimeout(poll, 2500);
        };
        void poll();
        return () => { controller.abort(); clearTimeout(timer); };
    }, [id, kind, storyId, taskId, update]);
    return null;
}

export function StudioAssetTasks({ p }: { p: ViralPlan }) {
    const storyId = p.story?.id;
    if (!storyId || storyId !== p.options.studioStoryId) return null;
    return (p.options.studioAssets || []).flatMap((asset) =>
        (["image", "audio"] as const).map((kind) => {
            const field = studioAssetFields[kind];
            const taskId = asset[field.task];
            return taskId && asset[field.pending] ? <StudioAssetTask key={taskId} taskId={taskId} kind={kind} id={asset.id} storyId={storyId} update={p.updateStudioAsset} /> : null;
        }),
    );
}
