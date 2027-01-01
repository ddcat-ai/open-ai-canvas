import { http } from "./request";
import type { PromotionStatement } from "./promotion";

export type PromotionL2Statement = Pick<
    PromotionStatement,
    | "id"
    | "month"
    | "status"
    | "version"
    | "consumptionMicrocredits"
    | "orderCount"
    | "commissionYuan"
    | "adjustmentYuan"
    | "carryInYuan"
    | "carryOutYuan"
    | "payableCents"
    | "paidCents"
    | "cutoffAt"
    | "calculatedAt"
    | "approvedAt"
    | "paidAt"
    | "pendingOrderCount"
    | "hasPaymentProof"
>;
export type PromotionL2Summary = { id: string; customerLabel: string; microcredits: string; orderCount: number; commissionYuan: string; pending: boolean; effectiveRateBasisPoints: number };
export type PromotionL2Refund = { id: string; month: string; originalMonth: string; customerLabel: string; microcredits: string; commissionYuan: string; calculationPending: boolean; included: boolean; createdAt: string };
export const getPromotionL2Statements = (page: number) => http.get<{ items: PromotionL2Statement[]; total: number }>("/promotion/statements", { params: { page, pageSize: 12 } });
export const getPromotionL2Statement = (id: string, page: number) => http.get<{ statement: PromotionL2Statement; items: PromotionL2Summary[]; total: number }>(`/promotion/statements/${encodeURIComponent(id)}`, { params: { page, pageSize: 15 } });
export const getPromotionL2Refunds = (id: string, page: number) => http.get<{ items: PromotionL2Refund[]; total: number }>(`/promotion/statements/${encodeURIComponent(id)}/refunds`, { params: { page, pageSize: 10 } });
