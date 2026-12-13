import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

const read = (path: string) => readFileSync(resolve(import.meta.dir, "../src", path), "utf8");

describe("登录注册站点协议", () => {
    test("登录页只展示用户协议与隐私协议，不再要求勾选旧服务协议", () => {
        const login = read("components/auth/auth-login-form.tsx");

        expect(login).toContain("<SiteAgreementConsent required={siteConsentRequired} />");
        expect(login).toMatch(/if \([^\n]*retryCountdown > 0[^\n]*\) return;/);
        expect(login).not.toContain("Checkbox");
        expect(login).not.toContain("agreementAccepted");
        expect(login).not.toContain("AuthAgreementDialog");
        expect(login).not.toContain("auth.login.agreeForSignup");
    });

    test("继续登录或自动注册即表示同意，并传递 agreeToTerms", () => {
        const login = read("components/auth/auth-login-form.tsx");

        expect(login).toContain("acceptedTerms: true");
        expect(login).toContain("agreeToTerms: siteConsentRequired ? true : undefined");
        expect(login).toContain("linuxDOLoginURL(next, true, siteConsentRequired ? true : undefined)");
        expect(login).not.toContain("if (!agreementAccepted)");
    });

    test("独立注册页同样不再展示旧服务协议勾选", () => {
        const register = read("components/auth/auth-register-form.tsx");

        expect(register).toContain("<SiteAgreementConsent required={siteConsentRequired} />");
        expect(register).toContain("acceptedTerms: true");
        expect(register).toContain("agreeToTerms: siteConsentRequired ? true : undefined");
        expect(register).not.toContain("Checkbox");
        expect(register).not.toContain("agreementAccepted");
        expect(register).not.toContain("AuthAgreementDialog");
    });

    test("协议提示使用继续即表示同意，并提供两份协议入口", () => {
        const parts = read("components/auth/auth-form-parts.tsx");
        const zhCatalog = read("i18n/messages/zh-CN.ts");

        expect(parts).toContain('t("auth.login.siteAgreementPrefix")');
        expect(zhCatalog).toContain('siteAgreementPrefix: "继续即表示您同意"');
        expect(parts).toContain('href="/agreement/user"');
        expect(parts).toContain('href="/agreement/privacy"');
        expect(parts).not.toContain("Checkbox checked={accepted}");
    });

    test("公开认证设置暴露站点协议必填标记", () => {
        const auth = read("services/api/auth.ts");
        expect(auth).toContain("agreementConsentRequired?: boolean;");
    });
});
