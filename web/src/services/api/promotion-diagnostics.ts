import { http } from "./request";

export interface PromotionDailyStatus {
    completedDay: string;
    attemptedAt: string | null;
    targetDay: string;
    failedMonth: string;
    status: "unknown" | "succeeded" | "failed";
    reason: string;
    summary: string;
}
export const getPromotionDailyStatus = (partnerId: string) => http.get<PromotionDailyStatus>(`/admin/promotion/partners/${encodeURIComponent(partnerId)}/daily-status`);
