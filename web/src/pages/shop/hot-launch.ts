import type { EcommerceWorkRemix } from "@/services/api/canvas-templates";
let next: { key: string; work: EcommerceWorkRemix; expires: number } | undefined;
// Browser history cannot replay a paid request. Only the current tab's explicit action can start one.
export function prepareHotLaunch(work: EcommerceWorkRemix) {
    const key = crypto.randomUUID();
    next = { key, work, expires: Date.now() + 60000 };
    return key;
}
export function takeHotLaunch(key: unknown) {
    if (!next || key !== next.key) return;
    const pending = next;
    next = undefined;
    if (Date.now() < pending.expires) return pending.work;
}
