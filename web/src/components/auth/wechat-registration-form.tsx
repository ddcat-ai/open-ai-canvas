import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button, Checkbox, Input, Skeleton } from "antd";
import { Info, TriangleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { REFERRAL_CODE_LENGTH, authPageURL, clearReferralCode, formatReferralCodeInput, isValidReferralCode, readReferralCode, safeAuthNext } from "@/lib/auth-entry";
import { applyUserSession } from "@/lib/user-session";
import { getAuthSession, invalidateAuthSessionCache, type AuthSettings } from "@/services/api/auth";
import { cancelWechatRegistration, completeWechatRegistration, getWechatRegistration, type WechatRegistrationInfo } from "@/services/api/wechat";
import { emptyVerification, registrationVerificationRequired, verificationMethods, type VerificationMethod } from "@/services/api/verification";
import { VerificationFields } from "./verification-fields";
import { CaptchaCancelledError, useAuthCaptcha } from "./use-auth-captcha";
import { AuthAgreementDialog, AuthNotice, AuthTabs, useAuthAgreement } from "./auth-form-parts";

export function WechatRegistrationForm({ settings, settingsFailed, onReloadSettings, next }: { settings: AuthSettings | null; settingsFailed: boolean; onReloadSettings: () => void; next: string }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const agreement = useAuthAgreement(settings);
    const [info, setInfo] = useState<WechatRegistrationInfo | null>(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const submittingRef = useRef(false);
    const [createdAccount, setCreatedAccount] = useState<{ userId: string; next: string } | null>(null);
    const recoveryNoticeRef = useRef<HTMLSpanElement>(null);
    const [verification, setVerification] = useState({ ...emptyVerification });
    const [chosenMethod, setChosenMethod] = useState<VerificationMethod | null>(null);
    const [email, setEmail] = useState("");
    const [referralCode, setReferralCode] = useState(() => readReferralCode());
    const normalizedReferralCode = formatReferralCodeInput(referralCode);
    const referralCodeInvalid = Boolean(normalizedReferralCode && !isValidReferralCode(normalizedReferralCode));
    const [accepted, setAccepted] = useState(false);
    const [agreementOpen, setAgreementOpen] = useState(false);
    const required = settings ? registrationVerificationRequired(settings) : true;
    const methods = settings && required ? verificationMethods(settings, "register") : [];
    const method = chosenMethod && methods.includes(chosenMethod) ? chosenMethod : methods[0];
    const captcha = useAuthCaptcha(settings?.captcha, `wechat-register:${method || "email"}`);
    const blocked = !settings || settingsFailed || !settings.registrationEnabled || (required && !method);
    useEffect(() => {
        if (createdAccount) recoveryNoticeRef.current?.focus();
    }, [createdAccount]);
    useEffect(() => {
        const controller = new AbortController();
        getWechatRegistration(controller.signal)
            .then((value) => {
                if (!controller.signal.aborted) {
                    setInfo(value);
                    setAccepted(value.acceptedTerms);
                }
            })
            .catch((cause) => {
                if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "读取微信注册信息失败");
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
        return () => controller.abort();
    }, []);
    const cancel = async () => {
        if (submittingRef.current) return;
        if (createdAccount) {
            navigate(authPageURL("login", createdAccount.next), { replace: true });
            return;
        }
        submittingRef.current = true;
        setSubmitting(true);
        try {
            await cancelWechatRegistration();
            navigate(authPageURL("login", next), { replace: true });
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "退出微信注册失败");
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };
    const restoreCreatedAccount = async (account: { userId: string; next: string }) => {
        invalidateAuthSessionCache();
        const session = await getAuthSession();
        if (!account.userId || session.user?.id !== account.userId || session.user.status !== "active") throw new Error(t("auth.login.sessionUnavailable"));
        await applyUserSession(session);
        navigate(account.next, { replace: true });
    };
    const submit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submittingRef.current || (!createdAccount && (blocked || !info || !accepted || captcha.blocked || captcha.busy))) return;
        submittingRef.current = true;
        setSubmitting(true);
        setError("");
        let account = createdAccount;
        try {
            if (!account) {
                const contactEmail = method === "email" || method === "sms_email" ? verification.email : email.trim();
                const result = await captcha.run((proof) =>
                    completeWechatRegistration({ ...(required ? verification : {}), email: contactEmail, acceptedTerms: accepted, ...(normalizedReferralCode ? { referralCode: normalizedReferralCode } : {}), ...proof }),
                );
                // The registration ticket and captcha proof are consumed; only restore this confirmed account.
                account = { userId: result.user?.id || "", next: safeAuthNext(result.next) };
                setCreatedAccount(account);
                clearReferralCode();
            }
            await restoreCreatedAccount(account);
        } catch (cause) {
            if (cause instanceof CaptchaCancelledError) return;
            setError(cause instanceof Error ? cause.message : account ? t("auth.login.sessionUnavailable") : "微信注册失败");
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };
    if (loading) return <Skeleton active paragraph={{ rows: 3 }} />;
    if (createdAccount) {
        return (
            <form className="auth-form" onSubmit={submit}>
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
                    <span ref={recoveryNoticeRef} role="status" tabIndex={-1}>
                        {t("auth.login.registrationSessionPending")}
                    </span>
                </AuthNotice>
                {error ? (
                    <AuthNotice icon={<TriangleAlert className="size-3.5" />}>
                        <span role="alert">{error}</span>
                    </AuthNotice>
                ) : null}
                <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={submitting}>
                    {t("auth.login.retrySession")}
                </Button>
                <Button size="large" block disabled={submitting} onClick={() => void cancel()}>
                    {t("auth.register.toLogin")}
                </Button>
            </form>
        );
    }
    return (
        <form className="auth-form" onSubmit={submit}>
            <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
                {t("auth.wechat.newAccount", { defaultValue: "首次使用微信登录，请完成本站注册。已有账号请先登录，再在个人设置中绑定微信。" })}
            </AuthNotice>
            {info ? <p className="auth-form-switch">{info.displayName}</p> : null}
            {error ? (
                <AuthNotice icon={<TriangleAlert className="size-3.5" />}>
                    <span role="alert">{error}</span>
                </AuthNotice>
            ) : null}
            {settingsFailed ? <Button onClick={onReloadSettings}>{t("auth.register.reload")}</Button> : null}
            {settings && !settings.registrationEnabled ? <AuthNotice icon={<TriangleAlert className="size-3.5" />}>{t("auth.wechat.registrationClosed", { defaultValue: "管理员已关闭新用户注册，请使用已有账号登录后绑定微信。" })}</AuthNotice> : null}
            {settings && required && !method ? <AuthNotice icon={<TriangleAlert className="size-3.5" />}>{t("auth.register.noMethod")}</AuthNotice> : null}
            {required && methods.length > 1 ? (
                <AuthTabs
                    id="wechat-registration-method"
                    label={t("auth.login.method")}
                    items={methods.map((value) => ({ value, label: value === "sms" ? t("auth.login.smsTab") : t("auth.login.emailTab") }))}
                    value={method}
                    disabled={submitting}
                    onChange={(value) => {
                        setChosenMethod(value);
                        setVerification({ ...emptyVerification });
                    }}
                />
            ) : null}
            {required && method ? <VerificationFields key={method} purpose="register" method={method} value={verification} onChange={setVerification} disabled={submitting} captcha={captcha} /> : null}
            {method !== "email" && method !== "sms_email" ? (
                <Input
                    size="large"
                    type="email"
                    aria-label={t("auth.verification.email")}
                    placeholder={settings?.emailRequired ? t("auth.login.emailRequired") : t("auth.verification.emailPlaceholder")}
                    required={Boolean(settings?.emailRequired)}
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                    disabled={submitting}
                />
            ) : null}
            <div className="flex flex-col gap-1">
                <Input
                    size="large"
                    allowClear
                    value={referralCode}
                    maxLength={REFERRAL_CODE_LENGTH}
                    onChange={(event) => setReferralCode(formatReferralCodeInput(event.target.value))}
                    aria-label={t("auth.register.referralCode")}
                    placeholder={t("auth.register.referralCodePlaceholder")}
                    autoComplete="off"
                    disabled={submitting}
                    status={referralCodeInvalid ? "warning" : undefined}
                />
                {referralCodeInvalid ? (
                    <span className="auth-turnstile-status" role="note">
                        {t("auth.register.referralCodeInvalidHint")}
                    </span>
                ) : null}
            </div>
            {captcha.widget}
            {settings && !settingsFailed ? (
                <div className="auth-agreement-row" data-accepted={accepted ? "true" : "false"}>
                    <Checkbox checked={accepted} onChange={(event) => setAccepted(event.target.checked)}>
                        {t("auth.register.agree")}
                    </Checkbox>
                    <button type="button" className="auth-agreement-link" onClick={() => setAgreementOpen(true)}>
                        《{agreement.title}》
                    </button>
                </div>
            ) : null}
            <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={blocked || !info || !accepted || (required && !verification.ticket) || captcha.blocked || captcha.busy}>
                {t("auth.wechat.submit", { defaultValue: "完成注册并登录" })}
            </Button>
            <Button size="large" block disabled={submitting} onClick={() => void cancel()}>
                {t("auth.wechat.existingAccount", { defaultValue: "使用已有账号登录" })}
            </Button>
            <AuthAgreementDialog open={agreementOpen} title={agreement.title} paragraphs={agreement.paragraphs} onClose={() => setAgreementOpen(false)} />
        </form>
    );
}
