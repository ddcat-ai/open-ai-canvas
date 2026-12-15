import type { EcommerceWorkRemix } from "@/services/api/canvas-templates";
export type HotLaunch = { work: EcommerceWorkRemix; analysisCredits: number };
let next: { key: string; launch: HotLaunch; expires: number } | undefined;
// Browser history cannot replay a paid request. Only the current tab's explicit action can start one.
export function prepareHotLaunch(work: EcommerceWorkRemix, analysisCredits: number) {
    const key = crypto.randomUUID();
    next = { key, launch: { work, analysisCredits }, expires: Date.now() + 60000 };
    return key;
}
export function takeHotLaunch(key: unknown) {
    if (!next || key !== next.key) return;
    const pending = next;
    next = undefined;
    if (Date.now() < pending.expires) return pending.launch;
}
