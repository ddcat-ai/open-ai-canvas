import { http } from "@/services/api/request";
import type { CanvasDrawingEngineSetting } from "@/lib/canvas/canvas-drawing-engine";
import type { FeatureAvailability } from "@/stores/use-user-store";
import type { OSSConnectionTestInput, OSSConnectionTestResult, OSSProvider, S3Preset } from "@/lib/oss-settings";
import type { AuthLoginMode } from "@/services/api/auth";

export type AdminOSSSetting = {
    enabled: boolean;
    provider: OSSProvider;
    s3Preset: S3Preset;
    region: string;
    endpoint: string;
    cdnBaseUrl: string;
    cdnAuthMode: "" | "public" | "qiniu" | string;
    requireCDN: boolean;
    allowPrivateProxy: boolean;
    bucket: string;
    accessKeyId: string;
    accessKeySecret?: string;
    hasAccessKeySecret: boolean;
    sessionToken?: string;
    hasSessionToken: boolean;
    pathStyle: boolean;
    allowUserS3: boolean;
    publicBaseUrl: string;
    pathPrefix: string;
    testedAt?: string;
    testedDigest?: string;
    historyCount?: number;
    referencedResourceCount?: number;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export type AdminArkPrivateAssetSetting = {
    /** Seedance 可信参考素材自动同步。 */
    enabled: boolean;
    /** 开放用户自建真人 / 虚拟素材组，与可信素材自动同步相互独立。 */
    realEnabled: boolean;
    virtualEnabled: boolean;
    realGroupLimit: number;
    virtualGroupLimit: number;
    /** 按组一次性收费；平台积分功能关闭时不生效。 */
    billingEnabled: boolean;
    realGroupPriceMicrocredits: number;
    virtualGroupPriceMicrocredits: number;
    realReviewRequired: boolean;
    virtualReviewRequired: boolean;
    realAuthorizationDays: number;
    /** 方舟站点：火山引擎或 BytePlus 海外站，决定控制面域名。 */
    site: "volcengine" | "byteplus";
    /** 真人认证回调使用的站点公网根地址；为空时后端使用 CANVAS_PUBLIC_BASE_URL。 */
    callbackBaseUrl: string;
    region: string;
    projectName: string;
    accessKeyId: string;
    accessKeySecret?: string;
    hasAccessKeySecret: boolean;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export type LinuxDOSetting = {
    enabled: boolean;
    clientId: string;
    clientSecret?: string;
    hasClientSecret: boolean;
    authorizationUrl: string;
    tokenUrl: string;
    userInfoUrl: string;
    redirectUrl: string;
    scopes: string[];
    clientAuthMethod: "client_secret_post" | "client_secret_basic";
    subjectField: string;
    usernameField: string;
    displayNameField: string;
    emailField: string;
    avatarField: string;
    updatedAt?: string;
};

export type RegistrationSetting = {
    enabled: boolean;
    agreementTitle?: string;
    agreementContent?: string;
    /** 旧服务端未返回时按弹窗处理。 */
    loginMode?: AuthLoginMode;
    /** 注册必须填写邮箱。 */
    emailRequired?: boolean;
    /** 注册必须先通过验证码；关闭后邮箱按未验证保存，用户可在账号设置中验证。 */
    emailVerificationRequired?: boolean;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export type EmailSetting = {
    enabled: boolean;
    host: string;
    port: number;
    username: string;
    password?: string;
    encryption: "starttls" | "tls" | "none";
    fromEmail: string;
    fromName: string;
    fromNameInherited: boolean;
    hasPassword: boolean;
    registrationAllowedDomains: string[];
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export function getAdminFeatureAvailability() {
    return http.get<{ features: FeatureAvailability }>("/admin/settings/features");
}

export function updateAdminFeatureAvailability(
    features: Partial<
        Pick<
            FeatureAvailability,
            | "welcomeEnabled"
            | "shortDramaEnabled"
            | "taskCenterEnabled"
            | "creditsEnabled"
            | "teamsEnabled"
            | "customChannelsEnabled"
            | "frontendModelsEnabled"
            | "pluginCenterEnabled"
            | "systemPluginsVisibleToUsers"
            | "inspirationSourcesVisible"
            | "imageWorkbenchEnabled"
            | "videoWorkbenchEnabled"
            | "ecommerceEnabled"
            | "ecommerceVideoEnabled"
            | "localBridgeEnabled"
            | "homeHallMode"
        >
    >,
) {
    return http.patch<{ features: FeatureAvailability }>("/admin/settings/features", features);
}

export function getAdminOSSSetting() {
    return http.get<{ setting: AdminOSSSetting }>("/admin/settings/oss");
}

export function updateAdminOSSSetting(input: Partial<AdminOSSSetting>) {
    return http.patch<{ setting: AdminOSSSetting }>("/admin/settings/oss", input);
}

export function testAdminOSSConnection(input: OSSConnectionTestInput) {
    return http.post<OSSConnectionTestResult>("/admin/settings/oss/test", input);
}

export function getAdminArkPrivateAssetSetting() {
    return http.get<{ setting: AdminArkPrivateAssetSetting }>("/admin/settings/ark-private-assets");
}

export function updateAdminArkPrivateAssetSetting(input: Partial<AdminArkPrivateAssetSetting>) {
    return http.patch<{ setting: AdminArkPrivateAssetSetting }>("/admin/settings/ark-private-assets", input);
}

export function getAdminDrawingEngineSetting() {
    return http.get<{ setting: CanvasDrawingEngineSetting }>("/admin/settings/drawing-engine");
}

export function updateAdminDrawingEngineSetting(input: Pick<CanvasDrawingEngineSetting, "defaultEngine" | "tldrawLicenseKey">) {
    return http.patch<{ setting: CanvasDrawingEngineSetting }>("/admin/settings/drawing-engine", input);
}

export function getAdminLinuxDOSetting() {
    return http.get<{ setting: LinuxDOSetting }>("/admin/settings/linuxdo");
}

export function updateAdminLinuxDOSetting(input: Partial<LinuxDOSetting>) {
    return http.patch<{ setting: LinuxDOSetting }>("/admin/settings/linuxdo", input);
}

export function getAdminRegistrationSetting() {
    return http.get<{ setting: RegistrationSetting }>("/admin/settings/registration");
}

export function updateAdminRegistrationSetting(input: { enabled: boolean; agreementTitle?: string; agreementContent?: string; loginMode?: AuthLoginMode; emailRequired?: boolean; emailVerificationRequired?: boolean } | boolean) {
    const payload = typeof input === "boolean" ? { enabled: input } : input;
    return http.patch<{ setting: RegistrationSetting }>("/admin/settings/registration", payload);
}

export function getAdminEmailSetting() {
    return http.get<{ setting: EmailSetting }>("/admin/settings/email");
}

export function updateAdminEmailSetting(input: Partial<EmailSetting>) {
    return http.patch<{ setting: EmailSetting }>("/admin/settings/email", input);
}
