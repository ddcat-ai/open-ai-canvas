import { http } from "@/services/api/request";

export type CreditAccount = {
    userId: string;
    availableMicrocredits: number;
    reservedMicrocredits: number;
    giftAvailableMicrocredits?: number;
    giftReservedMicrocredits?: number;
    topupAvailableMicrocredits?: number;
    topupReservedMicrocredits?: number;
    legacyAvailableMicrocredits?: number;
    legacyReservedMicrocredits?: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
    version: number;
    createdAt: string;
    updatedAt: string;
};

export type GeneralCreditSourceBreakdown =
    | {
          status: "ready";
          giftAvailableMicrocredits: number;
          giftReservedMicrocredits: number;
          topupAvailableMicrocredits: number;
          topupReservedMicrocredits: number;
          legacyAvailableMicrocredits: number;
          legacyReservedMicrocredits: number;
      }
    | {
          status: "unavailable";
          reason: "missing" | "mismatch";
      };

export function resolveGeneralCreditSources(
    account?: Pick<
        CreditAccount,
        "availableMicrocredits" | "reservedMicrocredits" | "giftAvailableMicrocredits" | "giftReservedMicrocredits" | "topupAvailableMicrocredits" | "topupReservedMicrocredits" | "legacyAvailableMicrocredits" | "legacyReservedMicrocredits"
    > | null,
): GeneralCreditSourceBreakdown {
    if (!account) return { status: "unavailable", reason: "missing" };
    const { availableMicrocredits, reservedMicrocredits, giftAvailableMicrocredits, giftReservedMicrocredits, topupAvailableMicrocredits, topupReservedMicrocredits, legacyAvailableMicrocredits, legacyReservedMicrocredits } = account;
    const fields = [giftAvailableMicrocredits, giftReservedMicrocredits, topupAvailableMicrocredits, topupReservedMicrocredits, legacyAvailableMicrocredits, legacyReservedMicrocredits];
    if (fields.some((value) => typeof value !== "number" || !Number.isFinite(value))) {
        return { status: "unavailable", reason: "missing" };
    }
    const availableSum = giftAvailableMicrocredits! + topupAvailableMicrocredits! + legacyAvailableMicrocredits!;
    const reservedSum = giftReservedMicrocredits! + topupReservedMicrocredits! + legacyReservedMicrocredits!;
    if (availableSum !== availableMicrocredits || reservedSum !== reservedMicrocredits) {
        return { status: "unavailable", reason: "mismatch" };
    }
    return {
        status: "ready",
        giftAvailableMicrocredits: giftAvailableMicrocredits!,
        giftReservedMicrocredits: giftReservedMicrocredits!,
        topupAvailableMicrocredits: topupAvailableMicrocredits!,
        topupReservedMicrocredits: topupReservedMicrocredits!,
        legacyAvailableMicrocredits: legacyAvailableMicrocredits!,
        legacyReservedMicrocredits: legacyReservedMicrocredits!,
    };
}

export function totalAvailableMicrocredits(account?: Pick<CreditAccount, "availableMicrocredits" | "imageAvailableMicrocredits" | "videoAvailableMicrocredits"> | null): number {
    if (!account) return 0;
    return (account.availableMicrocredits || 0) + (account.imageAvailableMicrocredits || 0) + (account.videoAvailableMicrocredits || 0);
}

export function totalReservedMicrocredits(account?: Pick<CreditAccount, "reservedMicrocredits" | "imageReservedMicrocredits" | "videoReservedMicrocredits"> | null): number {
    if (!account) return 0;
    return (account.reservedMicrocredits || 0) + (account.imageReservedMicrocredits || 0) + (account.videoReservedMicrocredits || 0);
}

export type CreditLedgerEntry = {
    id: string;
    userId: string;
    type: "redeem" | "payment_topup" | "membership_bonus" | "admin_grant" | "consume" | "refund" | "admin_adjustment" | "signup_bonus" | "checkin_bonus" | "referral_commission" | "team_transfer";
    amountMicrocredits: number;
    availableAfterMicrocredits: number;
    reservedAfterMicrocredits: number;
    billingOrderId?: string;
    paymentOrderId?: string;
    model?: string;
    channelId?: string;
    scene?: string;
    note?: string;
    createdAt: string;
};

export type WalletBillingEntry = {
    id: string;
    type: "billing";
    billingOrderId: string;
    billingStatus: "reserved" | "running" | "settled" | "refunded" | "uncertain";
    reservedMicrocredits: number;
    chargedMicrocredits: number;
    refundedMicrocredits: number;
    model?: string;
    scene?: string;
    note?: string;
    createdAt: string;
};

export type WalletCreditEntry = Pick<CreditLedgerEntry, "id" | "type" | "amountMicrocredits" | "model" | "scene" | "note" | "createdAt"> & {
    paymentProviderId?: string;
    paymentProviderName?: string;
};

export type WalletHistoryEntry = WalletBillingEntry | WalletCreditEntry;
export type WalletHistoryType = "all" | "income" | "expenses" | "consume" | "refund";

export type WalletSummary = {
    account: CreditAccount;
    entries: WalletHistoryEntry[];
    total: number;
    page: number;
    pageSize: number;
    policy: {
        signupBonusMicrocredits: number;
        checkinBonusMicrocredits: number;
        checkedInToday: boolean;
    };
    zenoManaged?: boolean;
    zenoRechargeUrl?: string;
    zenoEmail?: string;
};

export function getWallet(page = 1, pageSize = 30, type: WalletHistoryType = "all") {
    return http.get<WalletSummary>("/wallet", { params: { type, page, pageSize } });
}

export function redeemCredits(code: string) {
    return http.post<{ account: CreditAccount }>("/wallet/redeem", { code });
}

export function checkinCredits() {
    return http.post<{ account: CreditAccount; granted: boolean }>("/wallet/checkin");
}
