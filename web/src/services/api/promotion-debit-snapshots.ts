import type { PromotionPageResult } from "./promotion";
import { compactApiParams, http } from "./request";

export type PromotionDebit = {
    orderId: string;
    settledAt: string;
    actualMicrocredits: string;
    payerType: "company" | "personal" | "unknown";
    companyId?: string;
    attributionState: "bound" | "review";
};

export const debitPageSize = 15;
export type DebitScope = { kind: "statement"; statementId: string; cutoffAt: string } | { kind: "review" };

export function getPromotionDebits(scope: DebitScope, page: number, signal: AbortSignal) {
    const path = scope.kind === "review" ? "/debit-snapshots/review" : `/statements/${encodeURIComponent(scope.statementId)}/debit-snapshots`;
    return http.get<PromotionPageResult<PromotionDebit>>(`/admin/promotion${path}`, { params: compactApiParams({ page, pageSize: debitPageSize }), signal });
}
