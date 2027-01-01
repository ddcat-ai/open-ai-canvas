import { http } from "./request";
export type PromotionRateStatus = "pending" | "approved" | "rejected" | "withdrawn" | "superseded";
export interface PromotionParameterValue {
    rateBasisPoints: number;
    capBasisPoints: number | null;
    startsAt: string;
}
export interface PromotionRateChange {
    id: string;
    l1PartnerId: string;
    l2PartnerId: string;
    oldRateBasisPoints: number;
    oldCapBasisPoints: number;
    newRateBasisPoints: number;
    newCapBasisPoints: number;
    status: PromotionRateStatus;
    reviewNote: string;
    createdAt: string;
    reviewedAt: string | null;
    effectiveAt: string | null;
}
export interface PromotionDownlineParameters {
    partnerId: string;
    label: string;
    enabled: boolean;
    accountActive: boolean;
    current: PromotionParameterValue | null;
    scheduled: PromotionParameterValue | null;
    requests: PromotionRateChange[];
    canSubmit: boolean;
    disabledReason: string;
}
export interface PromotionDownlineParameterList {
    items: PromotionDownlineParameters[];
    maxRateBasisPoints: number;
    maxCapBasisPoints: number | null;
    asOf: string;
}
export const getPromotionDownlineParameters = () => http.get<PromotionDownlineParameterList>("/promotion/downlines");
export const submitPromotionRateChange = (input: { l2PartnerId: string; rateBasisPoints: number; capBasisPoints: number }) => http.post<PromotionRateChange>("/promotion/rate-changes", input);
export const withdrawPromotionRateChange = (id: string) => http.post<{ success: boolean }>(`/promotion/rate-changes/${encodeURIComponent(id)}/withdraw`, {});
export const getAdminPromotionRateChanges = (status: PromotionRateStatus | "") => http.get<{ items: PromotionRateChange[] }>("/admin/promotion/rate-changes", { params: { status } });
export const reviewPromotionRateChange = (id: string, approve: boolean, note: string) => http.post<PromotionRateChange>(`/admin/promotion/rate-changes/${encodeURIComponent(id)}/review`, { approve, note });
export const promotionRateStatusLabels: Record<PromotionRateStatus, string> = { pending: "待审批", approved: "已批准", rejected: "已拒绝", withdrawn: "已撤回", superseded: "已被后续批准替换" };
