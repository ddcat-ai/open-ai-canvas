import { useEffect, useRef, useState } from "react";
import { App, Button, Input } from "antd";
import { useTranslation } from "react-i18next";
import { startVerification, type VerificationDraft, type VerificationMethod, type VerificationPurpose } from "@/services/api/verification";
import { ApiError } from "@/services/api/request";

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
}) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const [sending, setSending] = useState(false);
    const [remaining, setRemaining] = useState(initialCooldown);
    const inFlight = useRef(false);
    const mounted = useRef(false);
    const sms = method !== "email",
        email = method !== "sms";
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);
    useEffect(() => {
        if (!remaining) return;
        const timer = window.setTimeout(() => setRemaining((n) => Math.max(0, n - 1)), 1000);
        return () => window.clearTimeout(timer);
    }, [remaining]);
    const targetReady = (!sms || Boolean(value.phone.trim())) && (!email || Boolean(value.email.trim())) && (purpose !== "bind" || Boolean(password));
    const changeTarget = (key: "email" | "phone", target: string) => onChange({ ...value, [key]: target, ticket: "", emailCode: "", smsCode: "" });
    const send = async () => {
        if (!targetReady || inFlight.current || remaining > 0) return;
        inFlight.current = true;
        setSending(true);
        setRemaining(60);
        const draft = { email: email ? value.email.trim().toLowerCase() : "", phone: sms ? value.phone.trim() : "", emailCode: "", smsCode: "", ticket: "" };
        onChange(draft);
        try {
            const input = { method, email: draft.email || undefined, phone: draft.phone || undefined };
            let result;
            try {
                result = await startVerification({ ...input, purpose, password });
            } catch (error) {
                if (!mounted.current) return;
                if (!onAccountMissing || !(error instanceof ApiError) || error.reason !== "account_not_registered") throw error;
                if (registrationMethod !== method) {
                    // 双通道需要补另一联系方式；禁用对应注册渠道时交由登录表单展示策略提示。
                    onAccountMissing(draft, 0);
                    return;
                }
                result = await startVerification({ ...input, purpose: "register" });
                if (mounted.current) {
                    onAccountMissing({ ...draft, ticket: result.ticket }, result.retryAfter);
                    message.success(t("auth.verification.sent"));
                }
                return;
            }
            if (!mounted.current) return;
            onChange({ ...draft, ticket: result.ticket });
            setRemaining(result.retryAfter);
            message.success(purpose === "login" ? t("auth.verification.sentLogin") : t("auth.verification.sent"));
        } catch (error) {
            if (mounted.current) message.error(error instanceof Error ? error.message : t("auth.verification.sendFailed"));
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
                <Button className="auth-code-button" size="large" data-counting={counting ? "true" : "false"} loading={sending} disabled={disabled || sending || counting || !targetReady} onClick={() => void send()}>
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
