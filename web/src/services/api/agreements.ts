import { http } from "@/services/api/request";

export const AGREEMENT_KINDS = ["user", "privacy", "credits"] as const;
export type AgreementKind = (typeof AGREEMENT_KINDS)[number];

export const AGREEMENT_TITLES: Record<AgreementKind, string> = {
    user: "用户协议",
    privacy: "隐私协议",
    credits: "积分协议",
};

export type AgreementDoc = {
    content: string;
    updatedAt?: string;
    updatedBy?: string;
};

export type AdminAgreementsSetting = {
    user: AgreementDoc;
    privacy: AgreementDoc;
    credits: AgreementDoc;
    configured: boolean;
    updatedAt?: string;
    updatedBy?: string;
};

export type PublicAgreementDoc = {
    content: string;
    updatedAt?: string;
};

export type PublicAgreements = {
    user: PublicAgreementDoc;
    privacy: PublicAgreementDoc;
    credits: PublicAgreementDoc;
};

export function isAgreementKind(value: string | undefined | null): value is AgreementKind {
    return AGREEMENT_KINDS.includes((value ?? "") as AgreementKind);
}

export async function getPublicAgreements(signal?: AbortSignal) {
    const result = await http.get<{ agreements: PublicAgreements }>("/public/agreements", { signal });
    return result.agreements;
}

export async function getAdminAgreements(signal?: AbortSignal) {
    const result = await http.get<{ setting: AdminAgreementsSetting }>("/admin/settings/agreements", { signal });
    return result.setting;
}

export async function updateAdminAgreements(input: { user: string; privacy: string; credits: string }) {
    const result = await http.put<{ setting: AdminAgreementsSetting }>("/admin/settings/agreements", input);
    publicAgreementsCache = null;
    return result.setting;
}

let publicAgreementsCache: Promise<PublicAgreements> | null = null;
export const AGREEMENTS_UPDATED_EVENT = "agreements:updated";

/**
 * 登录/注册勾选、积分中心与合规页脚都只需要"协议是否发布"这一结论。
 * 会话内共享一次公开读取；读取失败按未发布处理，不能阻断登录注册。
 */
export function fetchPublicAgreementsCached() {
    if (!publicAgreementsCache) {
        publicAgreementsCache = getPublicAgreements().catch((error) => {
            publicAgreementsCache = null;
            throw error;
        });
    }
    return publicAgreementsCache;
}

/** 登录/注册是否需要强制勾选：用户协议与隐私协议都发布后才要求。 */
export function isAgreementConsentRequired(docs: PublicAgreements) {
    return Boolean(docs.user.content.trim()) && Boolean(docs.privacy.content.trim());
}
