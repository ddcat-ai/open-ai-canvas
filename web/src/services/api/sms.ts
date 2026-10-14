import { http } from "./request";

export type SmsProvider = "aliyun" | "tencent";
export type SmsRisk = {
    maxVerifyAttempts: number;
    sendIntervalSeconds: number;
    dailySendLimit: number;
};
export type SmsAliyunInput = {
    accessKeyId: string;
    accessKeySecret?: string;
    signName: string;
    templateCode: string;
};
export type SmsTencentInput = {
    secretId: string;
    secretKey?: string;
    sdkAppId: string;
    signName: string;
    templateId: string;
};
export type SmsSetting = {
    enabled: boolean;
    provider: SmsProvider;
    aliyun: Omit<SmsAliyunInput, "accessKeySecret"> & { hasAccessKeySecret: boolean };
    tencent: Omit<SmsTencentInput, "secretKey"> & { hasSecretKey: boolean };
    risk: SmsRisk;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};
export type SmsSettingInput = {
    enabled: boolean;
    provider: SmsProvider;
    aliyun: SmsAliyunInput;
    tencent: SmsTencentInput;
    risk: SmsRisk;
};
export type SmsTestInput = {
    phone: string;
    provider: SmsProvider;
    aliyun: SmsAliyunInput;
    tencent: SmsTencentInput;
};
export type SmsRecord = {
    id: string;
    provider: SmsProvider;
    purpose: string;
    maskedPhone: string;
    state: "accepted" | "rejected" | "unknown";
    errorCode?: string;
    createdAt: string;
};

export function getAdminSmsSetting() {
    return http.get<{ setting: SmsSetting }>("/admin/settings/sms");
}

export function updateAdminSmsSetting(input: SmsSettingInput) {
    return http.patch<{ setting: SmsSetting }>("/admin/settings/sms", input);
}

export function testAdminSms(input: SmsTestInput) {
    return http.post<{ record: SmsRecord }>("/admin/settings/sms/test", input);
}
