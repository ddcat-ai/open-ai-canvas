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
export const smsScenes = { login: "短信登录", register: "短信注册", password_reset: "找回密码", bind: "绑定与换绑" } as const;
export type SMSScene = keyof typeof smsScenes;
export type SMSProvider = "aliyun" | "tencent";
export type SMSTemplate = { purpose: SMSScene; templateId: string; parameters: { name: string; value: "code" | "minutes" }[] };
export type SMSConfig = { name: string; provider: SMSProvider; enabled: boolean; priority: number; dailyLimit: number; signName: string; appId: string; templates: SMSTemplate[]; version: number };
export type SMSChannel = SMSConfig & { id: string; pluginEnabled: boolean; hasCredentials: boolean };
export type SMSRecord = { id: string; createdAt: string; purpose: string; channelName: string; maskedPhone: string; state: "accepted" | "rejected" | "unknown"; errorCode: string; requestId: string };
export const listSMSChannels = () => http.get<SMSChannel[]>("/admin/sms/channels");
export const saveSMSChannel = (id: string | undefined, input: SMSConfig & { accessId: string; accessKey: string }) =>
    id ? http.put<SMSChannel>("/admin/sms/channels/" + encodeURIComponent(id), input) : http.post<SMSChannel>("/admin/sms/channels", input);
export const testSMSChannel = (id: string, phone: string, purpose: SMSScene) => http.post<SMSRecord>("/admin/sms/channels/" + encodeURIComponent(id) + "/test", { phone, purpose });
export const listSMSRecords = (page: number) => http.get<{ items: SMSRecord[]; total: number }>("/admin/sms/records", { params: { page, pageSize: 20 } });
