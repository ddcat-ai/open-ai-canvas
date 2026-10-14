import type { SmsSetting, SmsSettingInput, SmsTestInput } from "@/services/api/sms";
import type { VerificationPolicy } from "@/services/api/verification";

export type SmsFormValues = {
    enabled: boolean;
    provider: SmsSetting["provider"];
    aliyunAccessKeyId: string;
    aliyunAccessKeySecret: string;
    aliyunSignName: string;
    aliyunTemplateCode: string;
    tencentSecretId: string;
    tencentSecretKey: string;
    tencentSdkAppId: string;
    tencentSignName: string;
    tencentTemplateId: string;
    riskAttempts: number;
    riskInterval: number;
    riskDaily: number;
};

const PUBLIC_FIELDS: Array<keyof SmsFormValues> = [
    "enabled", "provider",
    "aliyunAccessKeyId", "aliyunSignName", "aliyunTemplateCode",
    "tencentSecretId", "tencentSdkAppId", "tencentSignName", "tencentTemplateId",
    "riskAttempts", "riskInterval", "riskDaily",
];
const POLICY_FIELDS: Array<keyof VerificationPolicy> = [
    "smsLogin", "emailLogin", "smsRegistration", "emailRegistration", "smsAndEmailRegistration",
];

export function toSmsFormValues(setting: SmsSetting): SmsFormValues {
    return {
        enabled: setting.enabled,
        provider: setting.provider,
        aliyunAccessKeyId: setting.aliyun.accessKeyId,
        aliyunAccessKeySecret: "",
        aliyunSignName: setting.aliyun.signName,
        aliyunTemplateCode: setting.aliyun.templateCode,
        tencentSecretId: setting.tencent.secretId,
        tencentSecretKey: "",
        tencentSdkAppId: setting.tencent.sdkAppId,
        tencentSignName: setting.tencent.signName,
        tencentTemplateId: setting.tencent.templateId,
        riskAttempts: setting.risk.maxVerifyAttempts,
        riskInterval: setting.risk.sendIntervalSeconds,
        riskDaily: setting.risk.dailySendLimit,
    };
}

export function normalizeSmsFormValues(values: Partial<SmsFormValues>): SmsFormValues {
    return {
        enabled: Boolean(values.enabled),
        provider: values.provider === "tencent" ? "tencent" : "aliyun",
        aliyunAccessKeyId: values.aliyunAccessKeyId?.trim() || "",
        aliyunAccessKeySecret: values.aliyunAccessKeySecret?.trim() || "",
        aliyunSignName: values.aliyunSignName?.trim() || "",
        aliyunTemplateCode: values.aliyunTemplateCode?.trim() || "",
        tencentSecretId: values.tencentSecretId?.trim() || "",
        tencentSecretKey: values.tencentSecretKey?.trim() || "",
        tencentSdkAppId: values.tencentSdkAppId?.trim() || "",
        tencentSignName: values.tencentSignName?.trim() || "",
        tencentTemplateId: values.tencentTemplateId?.trim() || "",
        riskAttempts: values.riskAttempts === undefined ? 5 : Number(values.riskAttempts),
        riskInterval: values.riskInterval === undefined ? 60 : Number(values.riskInterval),
        riskDaily: values.riskDaily === undefined ? 20 : Number(values.riskDaily),
    };
}

export function toSmsSettingRequest(values: SmsFormValues): SmsSettingInput {
    return {
        enabled: values.enabled,
        provider: values.provider,
        aliyun: {
            accessKeyId: values.aliyunAccessKeyId,
            accessKeySecret: values.aliyunAccessKeySecret || undefined,
            signName: values.aliyunSignName,
            templateCode: values.aliyunTemplateCode,
        },
        tencent: {
            secretId: values.tencentSecretId,
            secretKey: values.tencentSecretKey || undefined,
            sdkAppId: values.tencentSdkAppId,
            signName: values.tencentSignName,
            templateId: values.tencentTemplateId,
        },
        risk: {
            maxVerifyAttempts: values.riskAttempts,
            sendIntervalSeconds: values.riskInterval,
            dailySendLimit: values.riskDaily,
        },
    };
}

export function toSmsTestRequest(values: SmsFormValues, phone: string): SmsTestInput {
    const request = toSmsSettingRequest(values);
    return { phone: phone.trim().replace(/^\+86/, ""), provider: request.provider, aliyun: request.aliyun, tencent: request.tencent };
}

export function validateSmsProvider(values: SmsFormValues, setting: SmsSetting | null) {
    if (values.provider === "aliyun") {
        if (!values.aliyunAccessKeyId || !values.aliyunSignName || !values.aliyunTemplateCode) return "请完整填写阿里云 AccessKeyId、短信签名和模板 CODE";
        if (!values.aliyunAccessKeySecret && (!setting?.aliyun.hasAccessKeySecret || values.aliyunAccessKeyId !== setting.aliyun.accessKeyId)) {
            return setting?.aliyun.hasAccessKeySecret ? "更换 AccessKeyId 时必须同时填写对应的 AccessKeySecret" : "请填写阿里云 AccessKeySecret";
        }
    } else {
        if (!values.tencentSecretId || !values.tencentSdkAppId || !values.tencentSignName || !values.tencentTemplateId) return "请完整填写腾讯云 SecretId、SDKAppID、短信签名和模板 ID";
        if (!/^\d+$/.test(values.tencentSdkAppId)) return "腾讯云 SDKAppID 应为数字";
        if (!values.tencentSecretKey && (!setting?.tencent.hasSecretKey || values.tencentSecretId !== setting.tencent.secretId)) {
            return setting?.tencent.hasSecretKey ? "更换 SecretId 时必须同时填写对应的 SecretKey" : "请填写腾讯云 SecretKey";
        }
    }
    return "";
}

export function validateSmsDraft(values: SmsFormValues, setting: SmsSetting | null) {
    if (!Number.isInteger(values.riskAttempts) || values.riskAttempts < 1 || values.riskAttempts > 10) return "单条验证码可尝试次数需为 1-10 之间的整数";
    if (!Number.isInteger(values.riskInterval) || values.riskInterval < 30 || values.riskInterval > 600) return "验证码发送间隔需为 30-600 秒之间的整数";
    if (!Number.isInteger(values.riskDaily) || values.riskDaily < 1 || values.riskDaily > 100) return "每日验证码发送上限需为 1-100 条之间的整数";
    if (values.aliyunAccessKeyId !== setting?.aliyun.accessKeyId && setting?.aliyun.hasAccessKeySecret && !values.aliyunAccessKeySecret) return "更换 AccessKeyId 时必须同时填写对应的 AccessKeySecret";
    if (values.tencentSecretId !== setting?.tencent.secretId && setting?.tencent.hasSecretKey && !values.tencentSecretKey) return "更换 SecretId 时必须同时填写对应的 SecretKey";
    return values.enabled ? validateSmsProvider(values, setting) : "";
}

export function isDraftProviderReady(values: SmsFormValues, setting: SmsSetting | null) {
    return validateSmsProvider(values, setting) === "";
}

export function hasSmsChanges(values: Partial<SmsFormValues>, setting: SmsSetting | null) {
    if (!setting) return false;
    const draft = normalizeSmsFormValues(values);
    const saved = toSmsFormValues(setting);
    return Boolean(draft.aliyunAccessKeySecret || draft.tencentSecretKey) || PUBLIC_FIELDS.some((field) => draft[field] !== saved[field]);
}

export function smsResponseMatches(setting: SmsSetting, expected: SmsFormValues, previous: SmsSetting | null) {
    const actual = toSmsFormValues(setting);
    const expectsAliyunSecret = Boolean(expected.aliyunAccessKeySecret || previous?.aliyun.hasAccessKeySecret);
    const expectsTencentSecret = Boolean(expected.tencentSecretKey || previous?.tencent.hasSecretKey);
    return PUBLIC_FIELDS.every((field) => actual[field] === expected[field]) &&
        setting.aliyun.hasAccessKeySecret === expectsAliyunSecret &&
        setting.tencent.hasSecretKey === expectsTencentSecret;
}

export function isSmsSetting(value: unknown): value is SmsSetting {
    if (!value || typeof value !== "object") return false;
    const setting = value as Partial<SmsSetting>;
    const { aliyun, tencent, risk } = setting;
    return typeof setting.enabled === "boolean" &&
        (setting.provider === "aliyun" || setting.provider === "tencent") &&
        Boolean(aliyun) && typeof aliyun!.accessKeyId === "string" && typeof aliyun!.hasAccessKeySecret === "boolean" &&
        typeof aliyun!.signName === "string" && typeof aliyun!.templateCode === "string" &&
        Boolean(tencent) && typeof tencent!.secretId === "string" && typeof tencent!.hasSecretKey === "boolean" &&
        typeof tencent!.sdkAppId === "string" && typeof tencent!.signName === "string" && typeof tencent!.templateId === "string" &&
        Boolean(risk) && Number.isInteger(risk!.maxVerifyAttempts) && risk!.maxVerifyAttempts >= 1 && risk!.maxVerifyAttempts <= 10 &&
        Number.isInteger(risk!.sendIntervalSeconds) && risk!.sendIntervalSeconds >= 30 && risk!.sendIntervalSeconds <= 600 &&
        Number.isInteger(risk!.dailySendLimit) && risk!.dailySendLimit >= 1 && risk!.dailySendLimit <= 100 &&
        [setting.createdAt, setting.updatedAt, setting.updatedBy].every((field) => field === undefined || typeof field === "string");
}

export function isVerificationPolicy(value: unknown): value is VerificationPolicy {
    if (!value || typeof value !== "object") return false;
    const policy = value as Partial<VerificationPolicy>;
    return POLICY_FIELDS.every((field) => typeof policy[field] === "boolean") &&
        !(policy.smsAndEmailRegistration && (policy.smsRegistration || policy.emailRegistration));
}

export function verificationPoliciesMatch(left: VerificationPolicy, right: VerificationPolicy) {
    return POLICY_FIELDS.every((field) => left[field] === right[field]);
}

export function updateVerificationPolicyDraft(policy: VerificationPolicy, field: keyof VerificationPolicy, enabled: boolean): VerificationPolicy {
    const next = { ...policy, [field]: enabled };
    if (enabled && field === "smsAndEmailRegistration") {
        next.smsRegistration = false;
        next.emailRegistration = false;
    } else if (enabled && (field === "smsRegistration" || field === "emailRegistration")) {
        next.smsAndEmailRegistration = false;
    }
    return next;
}
