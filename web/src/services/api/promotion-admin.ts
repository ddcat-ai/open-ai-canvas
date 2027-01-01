import { http } from "./request";
import type { PromotionSubject } from "./promotion";
export type PromotionOwnershipHistory = PromotionSubject & {
    id: string;
    customerId?: string;
    customerLabel: string;
    partnerId: string;
    startsAt: string;
    endsAt: string | null;
    operator: string;
    reason: string;
    state: "current" | "scheduled" | "history";
};
export const getPromotionOwnershipHistory = (id: string) => http.get<{ items: PromotionOwnershipHistory[] }>(`/admin/promotion/partners/${encodeURIComponent(id)}/ownership-history`);
export const disablePromotionL2 = (id: string, confirmed: boolean) => http.post<{ success: boolean }>(`/admin/promotion/partners/${encodeURIComponent(id)}/disable-l2`, { confirmed });
