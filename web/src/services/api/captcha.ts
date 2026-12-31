import { http } from "./request";

export type CaptchaProvider = "none" | "turnstile" | "geetest";
export type PublicCaptchaSetting = { provider: CaptchaProvider; siteKey?: string; captchaId?: string };
export type GeetestProof = { lot_number: string; captcha_output: string; pass_token: string; gen_time: string };
export type CaptchaProof = { turnstileToken?: string; geetest?: GeetestProof };

export type AdminCaptchaSetting = {
    provider: CaptchaProvider;
    siteKey: string;
    hasSecretKey: boolean;
    captchaId: string;
    hasCaptchaKey: boolean;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export async function getAdminCaptchaSetting(signal?: AbortSignal) {
    const result = await http.get<{ setting: AdminCaptchaSetting }>("/admin/settings/captcha", { signal });
    return result.setting;
}

/** Empty secrets preserve the encrypted values already stored by the server. */
export async function updateAdminCaptchaSetting(input: { provider: CaptchaProvider; siteKey: string; captchaId: string; secretKey?: string; captchaKey?: string }) {
    const result = await http.patch<{ setting: AdminCaptchaSetting }>("/admin/settings/captcha", input);
    return result.setting;
}
