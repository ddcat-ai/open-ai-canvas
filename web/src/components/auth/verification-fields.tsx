import { useEffect, useRef, useState } from "react";
import { App, Button, Input } from "antd";
import { useTranslation } from "react-i18next";
import { startVerification, type VerificationDraft, type VerificationMethod, type VerificationPurpose } from "@/services/api/verification";
import { ApiError } from "@/services/api/request";
import type { CaptchaProof } from "@/services/api/captcha";
import { CaptchaCancelledError, type AuthCaptchaController } from "./use-auth-captcha";

export function VerificationFields({
    purpose,
    method,
    value,
    onChange,
    disabled = false,
    password,
    lockedContact,
    registrationMethod,
    onAccountMissing,
    initialCooldown = 0,
    captcha,
}: {
    purpose: VerificationPurpose;
    method: VerificationMethod;
    value: VerificationDraft;
    onChange: (value: VerificationDraft) => void;
    disabled?: boolean;
    password?: string;
    lockedContact?: "email" | "phone";
    registrationMethod?: VerificationMethod;
    onAccountMissing?: (draft: VerificationDraft, retryAfter: number) => void;
    initialCooldown?: number;
    captcha?: AuthCaptchaController;
}) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const [sending, setSending] = useState(false);
    const [remaining, setRemaining] = useState(initialCooldown);
    const inFlight = useRef(false);
    const mounted = useRef(false);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    const targetKey = `${purpose}:${method}:${value.email}:${value.phone}`;
    const targetRef = useRef(targetKey);
    targetRef.current = targetKey;
    const sms = method !== "email",
        email = method !== "sms";
    useEffect(() => {
        if (!remaining) return;
        const timer = window.setTimeout(() => setRemaining((n) => Math.max(0, n - 1)), 1000);
        return () => window.clearTimeout(timer);
    }, [remaining]);
    const targetReady = (!sms || Boolean(value.phone.trim())) && (!email || Boolean(value.email.trim())) && (purpose !== "bind" || Boolean(password));
    const changeTarget = (key: "email" | "phone", target: string) => onChange({ ...value, [key]: target, ticket: "", emailCode: "", smsCode: "" });
    const send = async () => {
        if (!targetReady || inFlight.current || remaining > 0 || captcha?.busy) return;
        inFlight.current = true;
        setSending(true);
        try {
            const request = (proof: CaptchaProof) => {
                if (!mounted.current || targetRef.current !== targetKey) return Promise.reject(new CaptchaCancelledError());
                // Only start the cooldown once a send is attempted, not when a challenge is cancelled.
                setRemaining(60);
                onChange({ ...value, ticket: "", emailCode: "", smsCode: "" });
                return startVerification({ purpose, method, email: email ? value.email.trim() : undefined, phone: sms ? value.phone.trim() : undefined, password, ...proof });
            };
            const result = captcha && purpose !== "bind" ? await captcha.run(request) : await request({});
            if (!mounted.current || targetRef.current !== targetKey) return;
            onChange({ ...value, email: email ? value.email.trim().toLowerCase() : "", phone: sms ? value.phone.trim() : "", emailCode: "", smsCode: "", ticket: result.ticket });
            setRemaining(result.retryAfter);
            message.success(purpose === "login" || purpose === "password_reset" ? t("auth.verification.sentLogin") : t("auth.verification.sent"));
        } catch (error) {
            if (error instanceof CaptchaCancelledError || !mounted.current || targetRef.current !== targetKey) return;
            if (onAccountMissing && error instanceof ApiError && error.reason === "account_not_registered") {
                const draft = { ...value, email: email ? value.email.trim().toLowerCase() : "", phone: sms ? value.phone.trim() : "", ticket: "", emailCode: "", smsCode: "" };
                // 登录发码已消耗安全凭证，需要新凭证或另一联系方式时，在注册表单重新发码。
                if (registrationMethod !== method || captcha?.widget) {
                    onAccountMissing(draft, 0);
                    return;
                }
                try {
                    const result = await startVerification({ purpose: "register", method, email: draft.email || undefined, phone: draft.phone || undefined });
                    if (!mounted.current || targetRef.current !== targetKey) return;
                    onAccountMissing({ ...draft, ticket: result.ticket }, result.retryAfter);
                    message.success(t("auth.verification.sent"));
                } catch (cause) {
                    if (mounted.current && targetRef.current === targetKey) message.error(cause instanceof Error ? cause.message : t("auth.verification.sendFailed"));
                }
                return;
            }
            message.error(error instanceof Error ? error.message : t("auth.verification.sendFailed"));
        } finally {
            if (mounted.current) setSending(false);
            inFlight.current = false;
        }
    };
    const counting = remaining > 0;
    const codeInput = (channel: "sms" | "email") => {
        const field = channel === "sms" ? "smsCode" : "emailCode";
        return (
            <Input
                size="large"
                value={value[field]}
                onChange={(event) => onChange({ ...value, [field]: event.target.value.replace(/\D/g, "").slice(0, 6) })}
                autoComplete="one-time-code"
                inputMode="numeric"
                aria-label={t(`auth.verification.${field}`)}
                placeholder={method === "sms_email" ? t(`auth.verification.${field}`) : t("auth.verification.codePlaceholder")}
                disabled={disabled || sending}
            />
        );
    };
    return (
        <div className="auth-form-fields">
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
                    readOnly={lockedContact === "phone"}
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
                    readOnly={lockedContact === "email"}
                    disabled={disabled || sending}
                />
            )}
            <div className="auth-code-row">
                {codeInput(sms ? "sms" : "email")}
                <Button className="auth-code-button" size="large" data-counting={counting ? "true" : "false"} loading={sending} disabled={disabled || sending || counting || !targetReady || captcha?.blocked || captcha?.busy} onClick={() => void send()}>
                    {counting ? t("auth.verification.resendIn", { seconds: remaining }) : t("auth.verification.send")}
                </Button>
            </div>
            {method === "sms_email" && (
                <>
                    {codeInput("email")}
                    <p className="auth-scene-muted m-0 text-xs leading-5">{t("auth.verification.dualHint")}</p>
                </>
            )}
        </div>
    );
}
