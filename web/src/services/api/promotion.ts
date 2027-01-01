import { http } from "./request";

export type PromotionPartner = { userId: string; enabled: boolean; level: 1 | 2; parentPartnerId: string | null; rateBasisPoints: number; version: number };
export type PromotionSubject = { customerType: "company"; companyId: string; companyName: string } | { customerType: "personal"; companyId?: never; companyName?: never };
export type PromotionCustomer = PromotionSubject & { userId?: string; partnerId: string; customerLabel: string; createdAt: string };

export type PromotionAccess = { enabled: boolean; role: "none" | "l1" | "l2"; userId: string; parentPartnerId?: string; pendingInvitationCount: number; downlines: { partnerId: string; label: string }[] };
export const getPromotionAccess = () => http.get<PromotionAccess>("/promotion/access");
export const getPromotionPartners = () => http.get<{ items: PromotionPartner[] }>("/admin/promotion/partners");
export const savePromotionPartner = (input: Pick<PromotionPartner, "userId" | "enabled" | "rateBasisPoints" | "version">) => http.put<{ saved: boolean }>("/admin/promotion/partners", input);
export const bindPromotionCustomer = (input: { partnerId: string; userId: string; customerLabel: string } | { partnerId: string; companyId: string }) => http.post<{ saved: boolean }>("/admin/promotion/customers", input);
export const getPromotionCompanyOptions = () => http.get<{ items: { id: string; name: string }[] }>("/admin/promotion/companies");
export const transferPromotionCompany = (companyId: string, input: { expectedPartnerId: string; targetPartnerId: string; reason: string }) => http.post<{ saved: boolean }>(`/admin/promotion/companies/${encodeURIComponent(companyId)}/transfer`, input);
export const getPromotionCustomers = (id: string) => http.get<{ items: PromotionCustomer[] }>(`/admin/promotion/partners/${encodeURIComponent(id)}/customers`);

export type PromotionTransferCustomer = PromotionSubject & { customerId?: string; customerLabel: string; partnerId: string; pendingPartnerId?: string; effectiveAt?: string; canTransfer: boolean; disabledReason: string; nextEffectiveAt: string };
export type PromotionTransferRequest = { customerId: string; targetPartnerId: string; requestId: string; reason: string };
export type PromotionTransferView = { id: string; customerId: string; targetPartnerId: string; effectiveAt: string };
export const getPromotionMyCustomers = () => http.get<{ items: PromotionTransferCustomer[] }>("/promotion/customers");
export const transferPromotionCustomer = (input: PromotionTransferRequest) => http.post<PromotionTransferView>("/promotion/customers/transfer", input);

export function formatPromotionCredits(value: string): string {
    const amount = BigInt(value);
    const absolute = amount < BigInt(0) ? -amount : amount;
    const scale = BigInt(1_000_000);
    const fraction = (absolute % scale).toString().padStart(6, "0").replace(/0+$/, "");
    return `${amount < BigInt(0) ? "-" : ""}${absolute / scale}${fraction ? `.${fraction}` : ""}`;
}

export function promotionCurrentMonth(): string {
    const parts = new Intl.DateTimeFormat("en-US", { timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit" }).formatToParts(new Date());
    return `${parts.find((p) => p.type === "year")?.value}-${parts.find((p) => p.type === "month")?.value}`;
}

export type PromotionStatement = {
    payoutAccountId?: string;
    id: string;
    month: string;
    status: "draft" | "approved" | "paid" | "carried";
    version: number;
    consumptionMicrocredits: string;
    orderCount: number;
    commissionYuan: string;
    adjustmentYuan: string;
    carryInYuan: string;
    carryOutYuan: string;
    payableCents: string;
    cutoffAt: string;
    calculatedAt: string;
    approvedAt: string | null;
    paidAt: string | null;
    paidCents: string;
    paymentMethod: string;
    paymentReference: string;
    paymentNote: string;
    hasPaymentProof: boolean;
    nominalYuan: string;
    capReductionYuan: string;
    pendingYuan: string;
    downlineYuan: string;
    downlinePending: boolean;
    cappedOrderCount: number;
    pendingOrderCount: number;
};
export type PromotionSummary = {
    id: string;
    customerLabel: string;
    model: string;
    capability: string;
    usageSpecJson: string;
    billingMode: string;
    unitPriceMicrocredits: string;
    inputPriceMicrocredits: string;
    outputPriceMicrocredits: string;
    cachedPriceMicrocredits: string;
    multiplierBasisPoints: number;
    rateBasisPoints: number;
    fixedAmountMicrocredits: string;
    orderCount: number;
    quantity: string;
    inputTokens: string;
    outputTokens: string;
    cachedTokens: string;
    microcredits: string;
    commissionYuan: string;
    role: "direct" | "downline_share";
    nominalYuan: string;
    capReductionYuan: string;
    capLimitYuan: string;
    capState: "uncapped" | "within_limit" | "capped" | "pending_cost";
    capPolicyVersion: number;
    profitBasisPoints: number;
};
export type PromotionRefund = { id: string; month: string; originalMonth: string; customerLabel: string; microcredits: string; commissionYuan: string; reason: string; createdAt: string; included: boolean; calculationPending: boolean };
export type PromotionCapPolicy = { version: number; enabled: boolean; profitBasisPoints: number; startsAt: string };
export type PromotionPayoutAccount = {
    id: string;
    version: number;
    method: "alipay" | "wechat" | "bank";
    holder: string;
    account: string;
    bank: string;
    status: "pending" | "approved" | "rejected";
    reviewNote: string;
    reviewedAt: string | null;
    hasImage: boolean;
    createdAt: string;
};
export type PromotionNotice =
    { role: "l2"; token: string; acceptedAt: string | null; effectiveRateBasisPoints: number; asOf: string } | { role?: "l1"; token: string; rateBasisPoints: number; capEnabled: boolean; profitBasisPoints: number; acceptedAt: string | null };
const payoutBase = (partnerId?: string) => (partnerId ? `/admin/promotion/partners/${encodeURIComponent(partnerId)}/payout-account` : "/promotion/payout-account");
export const getPromotionPayout = (partnerId?: string, accountId?: string) => http.get<PromotionPayoutAccount | null>(payoutBase(partnerId), { params: { accountId } });
export const submitPromotionPayout = (data: FormData) => http.post<PromotionPayoutAccount>(payoutBase(), data);
export const reviewPromotionPayout = (partnerId: string, input: { id: string; status: "approved" | "rejected"; note: string }) => http.post<PromotionPayoutAccount>(`${payoutBase(partnerId)}/review`, input);
export async function getPromotionPayoutImage(partnerId: string | undefined, accountId: string, signal?: AbortSignal) {
    const response = await http.raw<Blob>({ method: "get", url: `${payoutBase(partnerId)}/image`, params: { accountId }, responseType: "blob", signal });
    return response.data;
}
export const getPromotionNotice = () => http.get<PromotionNotice>("/promotion/notice");
export const acceptPromotionNotice = (token: string) => http.post<PromotionNotice>("/promotion/notice/accept", { token, confirmed: true });
export type PromotionPendingCost = { orderId: string; customerLabel: string; model: string; microcredits: string; settledAt: string };
export type PromotionPageResult<T> = { items: T[]; total: number };
const promotionBase = (admin: boolean) => (admin ? "/admin/promotion" : "/promotion");
export const getPromotionCapPolicy = (admin: boolean) => http.get<PromotionCapPolicy>(`${promotionBase(admin)}/cap-policy`);
export const savePromotionCapPolicy = (input: Pick<PromotionCapPolicy, "version" | "enabled" | "profitBasisPoints">) => http.put<PromotionCapPolicy>("/admin/promotion/cap-policy", input);
export const getPromotionPendingCosts = (id: string, page: number) => http.get<PromotionPageResult<PromotionPendingCost>>(`/admin/promotion/statements/${encodeURIComponent(id)}/pending-costs`, { params: { page, pageSize: 10 } });
export const resolvePromotionCost = (partnerId: string, input: { orderId: string; microcredits: string; reason: string }) => http.post<{ saved: boolean }>(`/admin/promotion/partners/${encodeURIComponent(partnerId)}/costs`, input);
export const getPromotionStatements = (page: number, partnerId?: string) =>
    http.get<PromotionPageResult<PromotionStatement>>(partnerId ? `/admin/promotion/partners/${encodeURIComponent(partnerId)}/statements` : "/promotion/statements", { params: { page, pageSize: 12 } });
export const getPromotionStatement = (id: string, page: number, admin: boolean) =>
    http.get<PromotionPageResult<PromotionSummary> & { statement: PromotionStatement }>(`${promotionBase(admin)}/statements/${encodeURIComponent(id)}`, { params: { page, pageSize: 15 } });
export const getPromotionRefunds = (id: string, page: number, admin: boolean) => http.get<PromotionPageResult<PromotionRefund>>(`${promotionBase(admin)}/statements/${encodeURIComponent(id)}/refunds`, { params: { page, pageSize: 10 } });
export const refreshPromotionStatement = (partnerId: string, month: string) => http.post<PromotionStatement>(`/admin/promotion/partners/${encodeURIComponent(partnerId)}/statements`, { month });
export const approvePromotionStatement = (id: string, version: number) => http.post<PromotionStatement>(`/admin/promotion/statements/${encodeURIComponent(id)}/approve`, { version });
export const recordPromotionPayment = (id: string, data: FormData) => http.post<PromotionStatement>(`/admin/promotion/statements/${encodeURIComponent(id)}/payment`, data);
export const refundPromotionConsumption = (partnerId: string, input: { orderId: string; requestId: string; microcredits: string; reason: string }) => http.post<PromotionRefund>(`/admin/promotion/partners/${encodeURIComponent(partnerId)}/refunds`, input);
export async function getPromotionProof(id: string, admin: boolean, signal?: AbortSignal) {
    const response = await http.raw<Blob>({ method: "get", url: `${promotionBase(admin)}/statements/${encodeURIComponent(id)}/proof`, responseType: "blob", signal });
    return response.data;
}
export function promotionDecimal(value: string): string {
    return value.includes(".") ? value.replace(/0+$/, "").replace(/\.$/, "") : value;
}
export function promotionCents(value: string): string {
    const n = BigInt(value);
    return `${n / BigInt(100)}.${(n % BigInt(100)).toString().padStart(2, "0")}`;
}
export function promotionParseCredits(value: string, allowZero = false): string {
    if (!/^\d+(\.\d{1,6})?$/.test(value)) throw new Error("积分应为非负数，最多六位小数");
    const [whole, fraction = ""] = value.split(".");
    const n = BigInt(whole) * BigInt(1_000_000) + BigInt(fraction.padEnd(6, "0"));
    if (n < BigInt(0) || (!allowZero && n === BigInt(0)) || n > BigInt("9223372036854775807")) throw new Error("积分数额超出范围");
    return n.toString();
}
export function promotionSpec(value: string): string {
    try {
        const spec = JSON.parse(value) as Record<string, unknown>;
        const labels: Record<string, string> = { operation: "模式", size: "尺寸", quality: "画质", imageResolution: "分辨率", resolution: "分辨率", vquality: "分辨率", videoSeconds: "时长", duration: "时长", aspectRatio: "比例" };
        return (
            Object.entries(spec)
                .filter(([key, v]) => labels[key] && ["string", "number"].includes(typeof v))
                .map(([key, v]) => `${labels[key]} ${v}${["videoSeconds", "duration"].includes(key) ? "秒" : ""}`)
                .join(" · ") || "未记录规格"
        );
    } catch {
        return "未记录规格";
    }
}
