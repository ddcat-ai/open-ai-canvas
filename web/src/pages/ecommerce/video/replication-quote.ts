import { modelQuoteRequest } from "@/lib/model-pricing";
import { creationVideoConfig } from "@/components/creation-shared/creation-generation-config";
import { quoteModel } from "@/services/api/logical-models";
import type { useEffectiveConfig } from "@/stores/use-config-store";

export type ReplicationQuote = { credits: number | null; estimated: boolean; usage: boolean };

/**
 * 按任务逐个报价求和：原生直出传 [目标秒数]，智能分段传每段秒数。
 * 使用与工作台相同的报价接口；任何一档报不出价格时返回 usage（按实际用量结算），不编造数字。
 */
export async function quoteReplicationTasks({
    config,
    model,
    ratio,
    resolution,
    seconds,
    referenceCount,
    referenceMode,
    referenceVideo = false,
    referenceVideoDurationsMs,
    referenceSeconds,
    audioCount = 0,
    generateAudio,
    continuationReference = false,
    signal,
}: {
    config: ReturnType<typeof useEffectiveConfig>;
    model: string;
    ratio?: string;
    resolution?: string;
    seconds: number[];
    referenceCount: number;
    referenceMode: "reference" | "first_frame" | "none";
    referenceVideo?: boolean;
    referenceVideoDurationsMs?: number[];
    referenceSeconds?: number[];
    audioCount?: number;
    generateAudio?: boolean;
    continuationReference?: boolean;
    signal?: AbortSignal;
}): Promise<ReplicationQuote> {
    if (!seconds.length) return { credits: null, estimated: true, usage: false };
    const tasks = seconds.map((value, index) => ({ value, reference: referenceSeconds?.[index] ?? value, count: referenceCount + Number(continuationReference && index > 0) }));
    const taskKey = (task: (typeof tasks)[number]) => `${task.value}:${task.count}:${task.reference}`;
    const distinct = [...new Map(tasks.map((task) => [taskKey(task), task])).values()];
    const quotes = await Promise.all(
        distinct.map(async ({ value, count, reference }) => {
            const key = taskKey({ value, count, reference });
            const videoConfig = creationVideoConfig({ ...config, ...(generateAudio === undefined ? {} : { videoGenerateAudio: String(generateAudio) }) }, model, {
                ratio: ratio || "",
                seconds: String(value),
                videoQuality: (resolution || "").replace(/p$/i, ""),
            });
            const request = modelQuoteRequest(videoConfig, model, "video", {
                capability: "video",
                input: {
                    textCount: 1,
                    imageCount: count,
                    referenceImageCount: referenceMode === "reference" ? count : 0,
                    videoCount: referenceVideoDurationsMs?.length ?? (referenceVideo ? 1 : 0),
                    videoDurationsMs: referenceVideoDurationsMs ?? (referenceVideo ? [reference * 1000] : undefined),
                    audioCount,
                    characterCount: 0,
                },
                videoSeconds: String(value),
                options: { size: ratio, videoSeconds: value, vquality: (resolution || "").replace(/p$/i, ""), ...(generateAudio === undefined ? {} : { videoGenerateAudio: generateAudio }), videoWatermark: false },
            });
            if (!request) return { key, amount: null as number | null, estimated: true };
            const { quote } = await quoteModel(request, signal);
            return { key, amount: quote.amountMicrocredits / 1_000_000, estimated: quote.estimated === true };
        }),
    );
    if (quotes.some((item) => item.amount === null)) return { credits: null, estimated: true, usage: true };
    const byTask = new Map(quotes.map((item) => [item.key, item.amount || 0]));
    return { credits: tasks.reduce((sum, task) => sum + (byTask.get(taskKey(task)) || 0), 0), estimated: quotes.some((item) => item.estimated), usage: false };
}
