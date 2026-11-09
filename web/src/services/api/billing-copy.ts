import { http } from "@/services/api/request";

export type BillingCopy = {
    walletTitle: string;
    walletSubtitle: string;
    plansTitle: string;
    plansSubtitle: string;
    topupTitle: string;
    topupSubtitle: string;
    planFeatures: string[];
    noteLines: string[];
    summarySelected: string;
    summaryOriginal: string;
    summaryDiscount: string;
    summaryCredits: string;
    summaryValidity: string;
    summaryPayable: string;
    payButton: string;
    securityNote: string;
    highlightNote: string;
    footerNotes: string[];
    creditsMarketBadgeEnabled: boolean;
};

export function getBillingCopy() {
    return http.get<BillingCopy>("/billing/copy");
}

export function getAdminBillingCopy() {
    return http.get<BillingCopy>("/admin/billing-copy");
}

export function updateAdminBillingCopy(value: BillingCopy) {
    return http.put<BillingCopy>("/admin/billing-copy", value);
}

export type CustomTopupTier = { minCredits: number; discountPermille: number };
export type CustomTopupConfig = {
    enabled: boolean;
    minCredits: number;
    maxCredits: number;
    tiers: CustomTopupTier[];
};

export function getCustomTopupConfig() {
    return http.get<CustomTopupConfig>("/billing/custom-topup");
}

export function getAdminCustomTopupConfig() {
    return http.get<CustomTopupConfig>("/admin/custom-topup");
}

export function updateAdminCustomTopupConfig(value: CustomTopupConfig) {
    return http.put<CustomTopupConfig>("/admin/custom-topup", value);
}
