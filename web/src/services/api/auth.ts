import type { CanvasDrawingEngineSetting } from "@/lib/canvas/canvas-drawing-engine";
import type { FeatureAvailability } from "@/stores/use-user-store";
import { http, apiBaseURL } from "@/services/api/request";
import type { VerificationPolicy } from "./verification";
import type { CaptchaProof, PublicCaptchaSetting } from "./captcha";
import type { PublicUserGroup } from "@/services/api/user-groups";

let authSessionRequest: Promise<AuthSessionPayload> | null = null;
let authSessionCache: { payload: AuthSessionPayload; expiresAt: number } | null = null;
let authSessionGeneration = 0;

export function invalidateAuthSessionCache() {
    authSessionGeneration += 1;
    authSessionCache = null;
    authSessionRequest = null;
}

export type LocalUser = {
    id: string;
    username: string;
    email?: string;
    phone?: string;
    emailVerifiedAt?: string;
    phoneVerifiedAt?: string;
    displayName: string;
    avatarUrl?: string;
    avatarMode?: "custom" | "default" | "";
    avatarPreset?: string;
    identityProvider?: string;
    identityId?: string;
    identityUsername?: string;
    role: "admin" | "user";
    status: "active" | "disabled";
    isPromoter?: boolean;
    /** 分组编码；空串属于 default 分组。 */
    userGroup?: string;
    lastLoginAt?: string;
    createdAt: string;
    updatedAt: string;
};

export type AuthSessionPayload = {
    user: LocalUser | null;
    runtimeLimits?: RuntimeLimits;
    drawingEngine?: CanvasDrawingEngineSetting;
    features?: FeatureAvailability;
    /** 当前账号能否进入推广中心；由后台推广设置和推广人标记共同决定。 */
    referralAvailable?: boolean;
    /** 当前账号所属分组的展示信息；分组配置缺失时为空。 */
    userGroup?: PublicUserGroup | null;
};

export type RuntimeLimits = {
    activeTaskLimit: number;
    resourceUploadMB: number;
    storedFileGB: number;
    recycleBinRetentionDays?: number;
};

/** 登录注册打开方式：modal 在当前页面弹窗，page 跳转独立的 /login 页面。 */
export type AuthLoginMode = "modal" | "page";

export type AuthSettings = VerificationPolicy & {
    firstUser: boolean;
    registrationEnabled: boolean;
    linuxdoEnabled: boolean;
    wechatEnabled?: boolean;
    oidcEnabled?: boolean;
    zenoEnabled?: boolean;
    emailEnabled: boolean;
    emailCodeRequired: boolean;
    /** 注册必须填写邮箱。旧服务端未返回时按选填处理。 */
    emailRequired?: boolean;
    /** 注册必须先通过验证码。旧服务端未返回时按必须处理。 */
    emailVerificationRequired?: boolean;
    smsBindingAvailable: boolean;
    emailBindingAvailable: boolean;
    agreementTitle?: string;
    agreementContent?: string;
    loginMode: AuthLoginMode;
    captcha: PublicCaptchaSetting;
};

export function getAuthSettings() {
    return http.get<AuthSettings>("/auth/settings", { session: "public" });
}

export function linuxDOLoginURL(next: string, acceptedTerms?: boolean) {
    const base = String(apiBaseURL).replace(/\/$/, "");
    const termsQuery = acceptedTerms === undefined ? "" : `&acceptedTerms=${acceptedTerms ? "true" : "false"}`;
    return `${base}/auth/linuxdo/start?next=${encodeURIComponent(next)}${termsQuery}`;
}

export function oidcLoginURL(next: string, acceptedTerms: boolean) {
    const base = String(apiBaseURL).replace(/\/$/, "");
    const query = new URLSearchParams({ next, acceptedTerms: String(acceptedTerms) });
    return `${base}/auth/oidc/start?${query}`;
}

export function zenoLoginURL(next: string) {
    const base = String(apiBaseURL).replace(/\/$/, "");
    const query = new URLSearchParams({ next });
    return `${base}/auth/zeno/start?${query}`;
}

export function getAuthSession() {
    const now = Date.now();
    if (authSessionCache && authSessionCache.expiresAt > now) return Promise.resolve(authSessionCache.payload);
    if (authSessionRequest) return authSessionRequest;
    const generation = authSessionGeneration;
    const pending = http
        .get<AuthSessionPayload>("/auth/session", { session: "public" })
        .then((payload) => {
            if (generation !== authSessionGeneration) throw new DOMException("认证会话已变化", "AbortError");
            authSessionCache = { payload, expiresAt: Date.now() + 5_000 };
            return payload;
        })
        .finally(() => {
            if (authSessionRequest === pending) authSessionRequest = null;
        });
    authSessionRequest = pending;
    return authSessionRequest;
}

export function getPublicHomeHallConfig() {
    return http.get<{ homeHallMode: FeatureAvailability["homeHallMode"]; inspirationSourcesVisible: boolean }>("/public/home-hall", { session: "public" });
}

export function getFeatureAvailability() {
    return http.get<{ features: FeatureAvailability }>("/features");
}

/** autoRegister：一体表单在账号不存在且允许注册时收到 reason=account_not_registered，而不是“密码不正确”。 */
export async function login(input: { username: string; password: string; acceptedTerms: boolean; autoRegister?: boolean } & CaptchaProof) {
    const result = await http.post<{ user: LocalUser }>("/auth/login", input, { session: "public" });
    // 登录会改变服务端会话身份，不能让登录前缓存的游客 session 污染后续恢复。
    invalidateAuthSessionCache();
    return result;
}

export function sendRegistrationEmailCode(email: string, proof: CaptchaProof = {}) {
    return http.post<{ sent: boolean }>("/auth/email-code", { email, ...proof }, { session: "public" });
}

export function sendPasswordResetEmailCode(email: string, proof: CaptchaProof = {}) {
    return http.post<{ sent: boolean }>("/auth/password-reset-code", { email, ...proof }, { session: "public" });
}

export function resetPassword(input: { email: string; emailCode: string; password: string } | { phone: string; ticket: string; smsCode: string; password: string }) {
    return http.post<{ reset: boolean }>("/auth/password-reset", input, { session: "public" });
}

export async function register(
    input: {
        username: string;
        email?: string;
        emailCode?: string;
        phone?: string;
        smsCode?: string;
        ticket?: string;
        displayName?: string;
        password: string;
        acceptedTerms: boolean;
        referralCode?: string;
    } & CaptchaProof,
) {
    const result = await http.post<{ user: LocalUser }>("/auth/register", input, { session: "public" });
    invalidateAuthSessionCache();
    return result;
}

export async function logout() {
    const result = await http.post<{ ok: boolean }>("/auth/logout");
    invalidateAuthSessionCache();
    return result;
}
