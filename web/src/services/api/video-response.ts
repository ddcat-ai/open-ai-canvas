import axios from "axios";
import { readFileAsDataUrl } from "@/lib/image-utils";

import type { ApiEnvelope, ApiVideoResponse, RequestOptions, SeedanceTask, VideoGenerationResult } from "./video-contracts";

export function videoTaskId(payload: { id?: string; request_id?: string; task_id?: string }) {
    return payload.id || payload.request_id || payload.task_id || "";
}

export function unwrapVideoResponse(payload: ApiVideoResponse) {
    return unwrapEnvelope(payload, "接口没有返回视频任务");
}

export function unwrapSeedanceTask(payload: ApiEnvelope<SeedanceTask>) {
    return unwrapEnvelope(payload, "Seedance 接口没有返回任务");
}

export function unwrapEnvelope<T>(payload: ApiEnvelope<T>, emptyMessage: string): T {
    if (!payload) throw new Error(emptyMessage);
    if (typeof payload === "object" && "code" in payload && typeof payload.code === "number") {
        if (payload.code !== 0) throw new Error(payload.msg || "请求失败");
        if (!payload.data) throw new Error(emptyMessage);
        return payload.data;
    }
    return payload as T;
}

export function readAxiosError(error: unknown, fallback: string) {
    if (axios.isCancel(error)) return "请求已取消";
    if (axios.isAxiosError<{ error?: { message?: string }; msg?: string; code?: number }>(error)) {
        const responseData = error.response?.data;
        return responseData?.msg || responseData?.error?.message || statusMessage(error.response?.status, fallback);
    }
    if (error instanceof DOMException && error.name === "AbortError") return "请求已取消";
    return error instanceof Error ? error.message : fallback;
}

export function statusMessage(status: number | undefined, fallback: string) {
    if (status === 401 || status === 403) return "鉴权失败，请检查 API Key、套餐权限或模型权限";
    if (status === 429) return "请求被限流或额度不足，请稍后重试";
    return status ? `${fallback}（${status}）` : fallback;
}

export async function assertVideoBlob(blob: Blob) {
    if (blob.size === 0) throw new Error("视频下载返回为空");
    const mimeType = blob.type.toLowerCase();
    const prefix = new TextDecoder()
        .decode(await blob.slice(0, 128).arrayBuffer())
        .trimStart()
        .toLowerCase();
    if (mimeType.startsWith("text/html") || prefix.startsWith("<!doctype html") || prefix.startsWith("<html")) throw new Error("视频下载返回了网页，请核对下载地址和访问权限");
    if (mimeType.includes("xml") || prefix.startsWith("<?xml") || prefix.startsWith("<error")) throw new Error("视频下载返回了 XML 错误响应，请核对下载地址和访问权限");
    if (mimeType.startsWith("text/")) throw new Error("视频下载返回了文本，而不是视频文件");
    if (!mimeType.includes("json") && !prefix.startsWith("{") && !prefix.startsWith("[")) return;
    let payload: { msg?: string; error?: { message?: string } } | null;
    try {
        payload = JSON.parse(await blob.text());
    } catch (cause) {
        throw new Error("视频下载返回了无法解析的错误响应", { cause });
    }
    throw new Error(payload?.error?.message || payload?.msg || "视频下载只返回了 JSON，缺少视频文件");
}

export function delay(ms: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        let timer: ReturnType<typeof setTimeout> | undefined;
        const finish = (aborted: boolean) => {
            clearTimeout(timer);
            signal?.removeEventListener("abort", cancel);
            if (aborted) reject(new DOMException("Aborted", "AbortError"));
            else resolve();
        };
        const cancel = () => finish(true);
        if (signal?.aborted) {
            cancel();
            return;
        }
        signal?.addEventListener("abort", cancel, { once: true });
        timer = setTimeout(() => finish(false), ms);
    });
}

export async function blobToDataUrl(blob: Blob) {
    try {
        return await readFileAsDataUrl(blob);
    } catch {
        throw new Error("读取本地素材失败");
    }
}

export async function videoResultFromUrl(url: string, options?: RequestOptions): Promise<VideoGenerationResult> {
    const response = await axios.get<Blob>(url, { responseType: "blob", signal: options?.signal });
    await assertVideoBlob(response.data);
    return { blob: response.data };
}

export type VideoResponseTools = {
    assertVideoBlob: typeof assertVideoBlob;
    blobToDataUrl: typeof blobToDataUrl;
    delay: typeof delay;
    readAxiosError: typeof readAxiosError;
    unwrapEnvelope: typeof unwrapEnvelope;
    unwrapEnvelopeRecord: typeof unwrapEnvelopeRecord;
    unwrapSeedanceTask: typeof unwrapSeedanceTask;
    unwrapVideoResponse: typeof unwrapVideoResponse;
    videoResultFromUrl: typeof videoResultFromUrl;
    videoTaskId: typeof videoTaskId;
};

function unwrapEnvelopeRecord(value: ApiEnvelope<Record<string, unknown>>): Record<string, unknown> {
    const state = unwrapEnvelope<Record<string, unknown>>(value, "接口没有返回任务状态");
    if (typeof value.code !== "number" && state.data && typeof state.data === "object" && !Array.isArray(state.data)) return Object.fromEntries(Object.entries(state.data));
    return state;
}

export const videoResponseTools: VideoResponseTools = {
    assertVideoBlob,
    blobToDataUrl,
    delay,
    readAxiosError,
    unwrapEnvelope,
    unwrapEnvelopeRecord,
    unwrapSeedanceTask,
    unwrapVideoResponse,
    videoResultFromUrl,
    videoTaskId,
};
