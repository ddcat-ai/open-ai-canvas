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
