import localforage from "localforage";
import { createClientUUID } from "@/lib/client-id";
import { generateViralVideo, type ViralGenerateInput } from "@/services/api/viral-plan";

type Receipt = { input: ViralGenerateInput };
const receipts = localforage.createInstance({ name: "yingce", storeName: "viral_video_submissions" });
const active = new Set<string>();

/** Persist before submitting. Network failure and refresh reuse the same paid request. */
export async function submitViralVideo(owner: string, projectId: string, input: Omit<ViralGenerateInput, "idempotencyKey">) {
    if (!owner || !projectId) throw new Error("请登录后再生成");
    // Price estimates do not change the requested work and may refresh on retry.
    const { estimatedCredits: _estimate, ...identity } = input;
    const bytes = new TextEncoder().encode(JSON.stringify([owner, projectId, identity]));
    const digest = await crypto.subtle.digest("SHA-256", bytes);
    const key = Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
    const send = async () => {
        if (active.has(key)) throw new Error("这条视频正在提交，请稍候");
        active.add(key);
        try {
            const saved = await receipts.getItem<Receipt>(key);
            const receipt = saved || {
                input: {
                    ...input,
                    idempotencyKey: createClientUUID()
                        .replace(/[^A-Za-z0-9_-]/g, "")
                        .slice(0, 32),
                },
            };
            if (!saved) await receipts.setItem(key, receipt);
            const result = await generateViralVideo(projectId, receipt.input);
            // Cleanup failure must not turn an accepted generation into an error.
            // Retaining the receipt is safe: the next retry restores the same project.
            await receipts.removeItem(key).catch(() => undefined);
            return result;
        } finally {
            active.delete(key);
        }
    };
    if (navigator.locks?.request) {
        return navigator.locks.request("viral-video:" + key, { ifAvailable: true }, (lock) => {
            if (!lock) throw new Error("另一个页面正在提交这条视频，请稍候");
            return send();
        });
    }
    return send();
}
