import { describe, expect, test } from "bun:test";

import type { SmsSetting } from "../src/services/api/sms";
import type { VerificationPolicy } from "../src/services/api/verification";
import {
    hasSmsChanges,
    isDraftProviderReady,
    isSmsSetting,
    isVerificationPolicy,
    normalizeSmsFormValues,
    smsResponseMatches,
    toSmsFormValues,
    toSmsSettingRequest,
    toSmsTestRequest,
    updateVerificationPolicyDraft,
    validateSmsDraft,
    verificationPoliciesMatch,
} from "../src/pages/admin/components/sms-settings-form";

function savedSetting(): SmsSetting {
    return {
        enabled: true,
        provider: "aliyun",
        aliyun: { accessKeyId: "ali-id", hasAccessKeySecret: true, signName: "站点", templateCode: "SMS_123" },
        tencent: { secretId: "tx-id", hasSecretKey: true, sdkAppId: "1400000000", signName: "站点", templateId: "123" },
        risk: { maxVerifyAttempts: 5, sendIntervalSeconds: 60, dailySendLimit: 20 },
    };
}

function policy(): VerificationPolicy {
    return { smsLogin: false, emailLogin: false, smsRegistration: false, emailRegistration: true, smsAndEmailRegistration: false };
}

describe("SMS settings credentials and persistence", () => {
    test("never echoes a saved secret or sends response-only credential flags", () => {
        const setting = savedSetting();
        const draft = toSmsFormValues(setting);
        expect(draft.aliyunAccessKeySecret).toBe("");
        expect(draft.tencentSecretKey).toBe("");
        expect(hasSmsChanges(draft, setting)).toBe(false);
        const request = toSmsSettingRequest(draft);
        expect(request.aliyun.accessKeySecret).toBeUndefined();
        expect(request.tencent.secretKey).toBeUndefined();
        expect("hasAccessKeySecret" in request.aliyun).toBe(false);
        expect("hasSecretKey" in request.tencent).toBe(false);
        expect("updatedAt" in request).toBe(false);
    });

    test("reuses a blank secret only while its credential ID matches the saved ID", () => {
        const setting = savedSetting();
        const draft = toSmsFormValues(setting);
        expect(isDraftProviderReady(draft, setting)).toBe(true);
        expect(validateSmsDraft(draft, setting)).toBe("");
        const changed = { ...draft, aliyunAccessKeyId: "ali-new-id" };
        expect(isDraftProviderReady(changed, setting)).toBe(false);
        expect(validateSmsDraft(changed, setting)).toContain("同时填写");
        expect(validateSmsDraft({ ...changed, aliyunAccessKeySecret: "new-secret" }, setting)).toBe("");
    });

    test("requires matching secrets for Tencent ID changes, including while disabled", () => {
        const setting = savedSetting();
        const changed = { ...toSmsFormValues(setting), enabled: false, provider: "tencent" as const, tencentSecretId: "tx-new-id" };
        expect(validateSmsDraft(changed, setting)).toContain("SecretKey");
        expect(validateSmsDraft({ ...changed, tencentSecretKey: "new-key" }, setting)).toBe("");
    });

    test("detects changes to inactive provider fields and new secrets", () => {
        const setting = savedSetting();
        const draft = toSmsFormValues(setting);
        expect(hasSmsChanges({ ...draft, tencentTemplateId: "456" }, setting)).toBe(true);
        expect(hasSmsChanges({ ...draft, aliyunAccessKeySecret: "secret" }, setting)).toBe(true);
        expect(hasSmsChanges({ ...draft, enabled: false }, setting)).toBe(true);
        expect(hasSmsChanges({ ...draft, aliyunAccessKeyId: " ali-id " }, setting)).toBe(false);
    });

    test("compares all saved public fields and preserved secret presence", () => {
        const setting = savedSetting();
        const expected = toSmsFormValues(setting);
        expect(smsResponseMatches(setting, expected, setting)).toBe(true);
        expect(smsResponseMatches({ ...setting, aliyun: { ...setting.aliyun, hasAccessKeySecret: false } }, expected, setting)).toBe(false);
        expect(smsResponseMatches({ ...setting, tencent: { ...setting.tencent, templateId: "unexpected" } }, expected, setting)).toBe(false);
        expect(smsResponseMatches({ ...setting, risk: { ...setting.risk, dailySendLimit: 5 } }, expected, setting)).toBe(false);
    });

    test("test requests omit service enablement, risk and auth policy", () => {
        const draft = toSmsFormValues(savedSetting());
        const input = toSmsTestRequest(draft, " +8613800138000 ");
        expect(input.phone).toBe("13800138000");
        expect(input.provider).toBe("aliyun");
        expect("enabled" in input).toBe(false);
        expect("risk" in input).toBe(false);
        expect("smsLogin" in input).toBe(false);
    });
});

describe("SMS limits and server response validation", () => {
    test("retains explicit zero and nonfinite inputs so they cannot become valid defaults", () => {
        const setting = savedSetting();
        const draft = toSmsFormValues(setting);
        expect(normalizeSmsFormValues({ riskAttempts: 0, riskInterval: 0, riskDaily: 0 })).toMatchObject({ riskAttempts: 0, riskInterval: 0, riskDaily: 0 });
        expect(validateSmsDraft({ ...draft, riskAttempts: 0 }, setting)).toContain("可尝试次数");
        expect(validateSmsDraft({ ...draft, riskInterval: Number.NaN }, setting)).toContain("发送间隔");
        expect(validateSmsDraft({ ...draft, riskDaily: Number.POSITIVE_INFINITY }, setting)).toContain("每日");
        expect(validateSmsDraft({ ...draft, enabled: false, riskDaily: 1.5 }, setting)).toContain("整数");
    });

    test("uses native v1.6.7 limits only for absent draft fields", () => {
        expect(normalizeSmsFormValues({})).toMatchObject({ riskAttempts: 5, riskInterval: 60, riskDaily: 20 });
        const setting = savedSetting();
        const draft = toSmsFormValues(setting);
        expect(validateSmsDraft({ ...draft, riskAttempts: 10, riskInterval: 600, riskDaily: 100 }, setting)).toBe("");
        expect(validateSmsDraft({ ...draft, riskAttempts: 11 }, setting)).not.toBe("");
        expect(validateSmsDraft({ ...draft, riskInterval: 29 }, setting)).not.toBe("");
        expect(validateSmsDraft({ ...draft, riskDaily: 101 }, setting)).not.toBe("");
    });

    test("rejects partial provider objects, invalid enums and out of range server limits", () => {
        const setting = savedSetting();
        expect(isSmsSetting(setting)).toBe(true);
        expect(isSmsSetting({ ...setting, provider: "other" })).toBe(false);
        expect(isSmsSetting({ ...setting, tencent: { ...setting.tencent, signName: undefined } })).toBe(false);
        expect(isSmsSetting({ ...setting, risk: { ...setting.risk, dailySendLimit: 0 } })).toBe(false);
        expect(isSmsSetting({ ...setting, updatedAt: 123 })).toBe(false);
    });

    test("checks Tencent application IDs before allowing a test", () => {
        const setting = savedSetting();
        const draft = { ...toSmsFormValues(setting), provider: "tencent" as const };
        expect(isDraftProviderReady(draft, setting)).toBe(true);
        expect(isDraftProviderReady({ ...draft, tencentSdkAppId: "not-a-number" }, setting)).toBe(false);
    });
});

describe("independent verification policy", () => {
    test("enabling double verification turns off both single registration methods", () => {
        const draft = updateVerificationPolicyDraft({ ...policy(), smsRegistration: true }, "smsAndEmailRegistration", true);
        expect(draft).toMatchObject({ smsAndEmailRegistration: true, smsRegistration: false, emailRegistration: false });
        expect(draft.smsLogin).toBe(false);
    });

    test("a single registration method turns off double verification without changing login", () => {
        const draft = updateVerificationPolicyDraft({ ...policy(), smsLogin: true, emailRegistration: false, smsAndEmailRegistration: true }, "smsRegistration", true);
        expect(draft).toMatchObject({ smsLogin: true, smsRegistration: true, emailRegistration: false, smsAndEmailRegistration: false });
    });

    test("only accepts all five booleans and compatible registration flags", () => {
        expect(isVerificationPolicy(policy())).toBe(true);
        expect(isVerificationPolicy({ smsLogin: false })).toBe(false);
        expect(isVerificationPolicy({ ...policy(), smsAndEmailRegistration: true })).toBe(false);
        expect(isVerificationPolicy({ ...policy(), emailRegistration: "true" })).toBe(false);
    });

    test("compares every policy field rather than only the currently visible method", () => {
        expect(verificationPoliciesMatch(policy(), { ...policy() })).toBe(true);
        expect(verificationPoliciesMatch(policy(), { ...policy(), emailLogin: true })).toBe(false);
        expect(verificationPoliciesMatch(policy(), { ...policy(), smsLogin: true })).toBe(false);
    });
});
