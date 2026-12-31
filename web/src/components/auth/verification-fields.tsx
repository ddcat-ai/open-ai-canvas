import { useEffect, useRef, useState } from "react";
import { App, Button, Input } from "antd";
import { useTranslation } from "react-i18next";
import { startVerification, type VerificationDraft, type VerificationMethod, type VerificationPurpose } from "@/services/api/verification";
import type { CaptchaProof } from "@/services/api/captcha";
import { ApiError } from "@/services/api/request";
import { CaptchaCancelledError, type AuthCaptchaController } from "./use-auth-captcha";

// 字段不显示可见标签：占位文案说明填写内容，aria-label 提供无障碍名称。
// 「获取验证码」按钮固定最小宽度并使用等宽数字，倒计时文案变化时输入框不跳动。
export function VerificationFields({
    purpose,
    method,
    value,
    onChange,
    disabled = false,
    password,
    captcha,
    autoRegister,
    registrationTicket,
    onLoginOnly,
}: {
    purpose: VerificationPurpose;
    method: VerificationMethod;
    value: VerificationDraft;
    onChange: (value: VerificationDraft) => void;
    disabled?: boolean;
    password?: string;
    captcha?: AuthCaptchaController;
    autoRegister?: boolean;
    registrationTicket?: string;
    onLoginOnly?: (ticket: string) => void;
}) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const [sending, setSending] = useState(false);
    const [remaining, setRemaining] = useState(0);
    const inFlight = useRef(false);
    const mounted = useRef(false);
    const targetKey = `${purpose}:${method}:${value.email}:${value.phone}:${registrationTicket ?? ""}`;
    const targetRef = useRef(targetKey);
    targetRef.current = targetKey;
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    const sms = method !== "email",
        email = method !== "sms";
    useEffect(() => {
        if (!remaining) return;
        const timer = window.setTimeout(() => setRemaining((n) => Math.max(0, n - 1)), 1000);
        return () => window.clearTimeout(timer);
    }, [remaining]);
    const changeTarget = (key: "email" | "phone", target: string) => {
        setRemaining(0);
        onChange({ ...value, [key]: target, ticket: "", emailCode: "", smsCode: "" });
    };
    const send = async () => {
        if (inFlight.current || remaining > 0 || captcha?.busy) return;
        if ((sms && !value.phone.trim()) || (email && !value.email.trim()) || (purpose === "bind" && !password)) {
            message.warning(t("auth.verification.needTarget"));
            return;
        }
        inFlight.current = true;
        setSending(true);
        try {
            const request = (proof: CaptchaProof) => {
                if (!mounted.current || targetRef.current !== targetKey) return Promise.reject(new CaptchaCancelledError());
                return startVerification({ purpose, method, email: email ? value.email.trim() : undefined, phone: sms ? value.phone.trim() : undefined, password, autoRegister, registrationTicket, ...proof });
            };
            const result = captcha && purpose !== "bind" ? await captcha.run(request) : await request({});
            if (!mounted.current || targetRef.current !== targetKey) return;
            onChange({ ...value, email: email ? value.email.trim().toLowerCase() : "", phone: sms ? value.phone.trim() : "", emailCode: "", smsCode: "", ticket: result.ticket });
            setRemaining(result.retryAfter);
            if (purpose === "login") {
                if (result.loginOnly) onLoginOnly?.(result.ticket);
            } else message.success(purpose === "password_reset" ? t("auth.verification.sentLogin") : t("auth.verification.sent"));
        } catch (error) {
            if (error instanceof CaptchaCancelledError || !mounted.current || targetRef.current !== targetKey) return;
            if (error instanceof ApiError && error.status === 429 && error.retryAfterMs) setRemaining(Math.ceil(error.retryAfterMs / 1000));
            message.error(error instanceof Error ? error.message : t("auth.verification.sendFailed"));
        } finally {
            if (mounted.current) setSending(false);
            inFlight.current = false;
        }
    };
    const counting = remaining > 0;
    // 按钮在联系方式为空时保持禁用，避免用户点了才发现没填邮箱/手机号。
    const targetReady = (sms ? Boolean(value.phone.trim()) : true) && (email ? Boolean(value.email.trim()) : true) && (purpose !== "bind" || Boolean(password));
    const codeLabel = sms ? t("auth.verification.smsCode") : t("auth.verification.emailCode");
    return (
        <div className="auth-form-fields">
            {/* 后端只接受中国大陆手机号，+86 是固定前缀，输入时可省略。 */}
            {sms && (
                <Input
                    size="large"
                    className="auth-phone-input"
                    prefix={
                        <span className="auth-phone-prefix" aria-hidden>
                            +86
                        </span>
                    }
                    value={value.phone}
                    onChange={(e) => changeTarget("phone", e.target.value)}
                    autoComplete="tel"
                    inputMode="tel"
                    aria-label={t("auth.verification.phone")}
                    placeholder={t("auth.verification.phonePlaceholder")}
                    required
                    disabled={disabled || sending}
                />
            )}
            {email && (
                <Input
                    size="large"
                    type="email"
                    value={value.email}
                    onChange={(e) => changeTarget("email", e.target.value)}
                    autoComplete="email"
                    aria-label={t("auth.verification.email")}
                    placeholder={t("auth.verification.emailPlaceholder")}
                    required
                    disabled={disabled || sending}
                />
            )}
            <div className="auth-code-row">
                <Input
                    size="large"
                    value={method === "email" ? value.emailCode : value.smsCode}
                    onChange={(event) => {
                        const code = event.target.value.replace(/\D/g, "").slice(0, 6);
                        if (method === "email") onChange({ ...value, emailCode: code });
                        else onChange({ ...value, smsCode: code });
                    }}
                    autoComplete="one-time-code"
                    inputMode="numeric"
                    required={purpose === "login" || purpose === "register_extra"}
                    pattern="[0-9]{6}"
                    aria-label={codeLabel}
                    placeholder={method === "sms_email" ? codeLabel : t("auth.verification.codePlaceholder")}
                    disabled={disabled || sending}
                />
                <Button className="auth-code-button" size="large" data-counting={counting ? "true" : "false"} loading={sending} disabled={disabled || sending || counting || !targetReady || captcha?.blocked || captcha?.busy} onClick={() => void send()}>
                    {counting ? t("auth.verification.resendIn", { seconds: remaining }) : t("auth.verification.send")}
                </Button>
            </div>
            {method === "sms_email" && (
                <>
                    <Input
                        size="large"
                        inputMode="numeric"
                        value={value.emailCode}
                        autoComplete="off"
                        aria-label={t("auth.verification.emailCode")}
                        placeholder={t("auth.verification.emailCode")}
                        disabled={disabled || sending}
                        onChange={(e) => onChange({ ...value, emailCode: e.target.value.replace(/\D/g, "").slice(0, 6) })}
                    />
                    <p className="auth-scene-muted m-0 text-xs leading-5">{t("auth.verification.dualHint")}</p>
                </>
            )}
        </div>
    );
}
