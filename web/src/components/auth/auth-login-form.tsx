import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { App, Button, Checkbox, Divider, Input } from "antd";
import { MessageCircle, ShieldUser } from "lucide-react";
import { useTranslation } from "react-i18next";

import { VerificationFields } from "@/components/auth/verification-fields";
import { CaptchaCancelledError, useAuthCaptcha } from "@/components/auth/use-auth-captcha";
import { REFERRAL_CODE_LENGTH, clearReferralCode, formatReferralCodeInput, isValidReferralCode, readReferralCode, type AuthView } from "@/lib/auth-entry";
import { getAuthSession, invalidateAuthSessionCache, linuxDOLoginURL, login, oidcLoginURL, register, type AuthSettings } from "@/services/api/auth";
import { ApiError } from "@/services/api/request";
import { wechatLoginURL } from "@/services/api/wechat";
import { emptyVerification, loginVerification, registrationVerificationRequired, verificationMethods, type RegistrationChallenge, type VerificationMethod } from "@/services/api/verification";
import { AuthAgreementDialog, AuthNotice, AuthTabs, LinuxDOIcon, authTabId, authTabPanelId, useAuthAgreement } from "./auth-form-parts";

type LoginMethod = "password" | VerificationMethod;

export type AuthFormProps = {
    settings: AuthSettings | null;
    /** 登录成功后的站内地址，第三方登录跳转回站时同样使用。 */
    next: string;
    onAuthenticated: () => void;
    onViewChange: (view: AuthView) => void;
};

/** 服务端确认账号不存在后进入的补充注册步骤；accountKind 决定账号按用户名还是邮箱创建。 */
type PendingRegistration = { accountKind: "username" | "email"; direct?: boolean };

/**
 * 登录注册一体表单：密码登录时账号不存在且允许注册，服务端返回 account_not_registered，
 * 表单原地补齐注册所需信息（确认密码、邮箱或验证码、服务协议）后创建账号并登录。
 */
export function AuthLoginForm({ settings, settingsFailed, onReloadSettings, next, onAuthenticated, onViewChange }: AuthFormProps & { settingsFailed: boolean; onReloadSettings: () => void }) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const tabsId = useId();
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [confirmPassword, setConfirmPassword] = useState("");
    const [email, setEmail] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const [chosenMethod, setChosenMethod] = useState<LoginMethod | null>(null);
    const [loginDraft, setLoginDraft] = useState({ ...emptyVerification });
    const [loginOnlyTicket, setLoginOnlyTicket] = useState("");
    const [challenge, setChallenge] = useState<RegistrationChallenge | null>(null);
    const [registerVerification, setRegisterVerification] = useState({ ...emptyVerification });
    const [chosenRegisterMethod, setChosenRegisterMethod] = useState<VerificationMethod | null>(null);
    const [pending, setPending] = useState<PendingRegistration | null>(null);
    const [createdAccount, setCreatedAccount] = useState<{ userId: string; successText: string } | null>(null);
    const submissionRef = useRef(false);
    const recoveryNoticeRef = useRef<HTMLSpanElement>(null);
    const [agreementAccepted, setAgreementAccepted] = useState(false);
    const [agreementOpen, setAgreementOpen] = useState(false);
    const [retryCountdown, setRetryCountdown] = useState(0);
    // 仅新建账号时绑定推广码，已有账号登录不改变归属。
    const [referralCode, setReferralCode] = useState(() => readReferralCode());
    const [showReferral, setShowReferral] = useState(Boolean(referralCode));
    const normalizedReferralCode = formatReferralCodeInput(referralCode);
    const referralCodeInvalid = Boolean(normalizedReferralCode && !isValidReferralCode(normalizedReferralCode));
    const agreement = useAuthAgreement(settings);

    // 验证码登录排在密码登录之前；配置读取失败时只保留密码登录。
    const methods: LoginMethod[] = [...(settings ? verificationMethods(settings, "login") : []), "password"];
    const method = pending ? "password" : chosenMethod && methods.includes(chosenMethod) ? chosenMethod : methods[0];
    const canRegister = Boolean(settings && (settings.firstUser || settings.registrationEnabled));
    const canAutoRegister = Boolean(canRegister && !settings?.firstUser && method !== "password" && (settings?.smsAndEmailRegistration || (method === "sms" ? settings?.smsRegistration : settings?.emailRegistration)));
    const loginOnly = Boolean(loginDraft.ticket && loginDraft.ticket === loginOnlyTicket);
    const offerSignup = canAutoRegister && !loginOnly;
    const onLoginStep = !pending && !challenge;
    const showLinuxDO = Boolean(settings?.linuxdoEnabled && !settings.smsAndEmailRegistration && onLoginStep);
    const showOIDC = Boolean(settings?.oidcEnabled && onLoginStep);
    const showWechat = Boolean(settings?.wechatEnabled && onLoginStep);
    const showAgreement = Boolean(settings);
    const verificationRequired = Boolean(settings && (pending?.direct || registrationVerificationRequired(settings)));
    const registerMethods = settings && verificationRequired ? verificationMethods(settings, "register") : [];
    const registerMethod = chosenRegisterMethod && registerMethods.includes(chosenRegisterMethod) ? chosenRegisterMethod : registerMethods[0];
    const verificationUnavailable = Boolean(pending && verificationRequired && !registerMethod);
    // 验证方式自带邮箱输入时不再重复显示；短信验证时邮箱作为可选或必填的附加信息。
    const showEmailField = Boolean(pending && pending.accountKind === "username" && registerMethod !== "email" && registerMethod !== "sms_email" && !settings?.firstUser);
    const emailRequired = Boolean(settings?.emailRequired);
    const captcha = useAuthCaptcha(settings?.captcha, challenge ? `register_extra:${challenge.registrationStep}` : pending ? `register:${registerMethod || "password"}` : `login:${method}`);
    const stepKey = pending ? `register:${pending.accountKind}:${pending.direct ? "direct" : "inline"}:${registerMethod || "password"}` : `login:${method}`;
    const prevStepKeyRef = useRef(stepKey);
    const prevLoginMethodRef = useRef(method);
    const methodLabel = (value: LoginMethod) => (value === "password" ? t("auth.login.password") : value === "sms" ? t("auth.login.smsTab") : t("auth.login.emailTab"));

    useEffect(() => {
        if (prevStepKeyRef.current !== stepKey) {
            prevStepKeyRef.current = stepKey;
            setAgreementAccepted(false);
        }
        if (prevLoginMethodRef.current !== method) {
            prevLoginMethodRef.current = method;
            setLoginDraft({ ...emptyVerification });
            setChallenge(null);
        }
    }, [stepKey, method]);

    useEffect(() => {
        if (retryCountdown <= 0) return;
        const timer = window.setInterval(() => setRetryCountdown((value) => Math.max(0, value - 1)), 1000);
        return () => window.clearInterval(timer);
    }, [retryCountdown]);

    useEffect(() => {
        if (createdAccount) recoveryNoticeRef.current?.focus();
    }, [createdAccount]);

    const finish = async (successText: string, expectedUserId?: string) => {
        const session = await getAuthSession();
        if (!session.user?.id || session.user.status !== "active" || (expectedUserId !== undefined && session.user.id !== expectedUserId)) throw new Error(t("auth.login.sessionUnavailable"));
        const { applyUserSession } = await import("@/lib/user-session");
        await applyUserSession(session);
        message.success(successText);
        onAuthenticated();
    };

    const restoreCreatedAccount = async (account: { userId: string; successText: string }) => {
        // A successful registration must never be repeated because session recovery failed.
        invalidateAuthSessionCache();
        await finish(account.successText, account.userId);
    };

    const startRegistration = (accountKind: PendingRegistration["accountKind"]) => {
        const account = username.trim();
        setPending({ accountKind });
        setConfirmPassword("");
        setEmail(accountKind === "email" ? account : "");
        setAgreementAccepted(false);
        // 邮箱账号直接带入验证码表单，用户只需获取验证码。
        setRegisterVerification({ ...emptyVerification, email: accountKind === "email" ? account : "" });
    };

    const cancelRegistration = () => {
        setPending(null);
        setChallenge(null);
        setLoginDraft({ ...emptyVerification });
        setCreatedAccount(null);
        setConfirmPassword("");
        setAgreementAccepted(false);
        setRegisterVerification({ ...emptyVerification });
    };

    const completeRegistration = async (userId: string) => {
        const created = { userId, successText: settings?.firstUser ? t("auth.register.adminCreated") : t("auth.register.success") };
        setCreatedAccount(created);
        clearReferralCode();
        if (!settings?.firstUser) window.sessionStorage.setItem("yingce:model-setup-guide", "1");
        await restoreCreatedAccount(created);
    };

    const submitLogin = async () => {
        if (!agreementAccepted) {
            message.warning(t("auth.register.agreeFirst", { title: agreement.title }));
            return;
        }
        try {
            if (method === "password") await captcha.run((proof) => login({ username: username.trim(), password, acceptedTerms: agreementAccepted, autoRegister: canRegister, ...proof }));
            else {
                if (challenge?.registrationStep !== "email_address" && !loginDraft.ticket) throw new Error(t("auth.login.needCode"));
                const verification = {
                    ...loginDraft,
                    registrationTicket: challenge?.registrationTicket,
                    referralCode: (offerSignup || challenge) && normalizedReferralCode ? normalizedReferralCode : undefined,
                };
                const result = await captcha.run((proof) => loginVerification({ ...verification, acceptedTerms: agreementAccepted, ...proof }));
                if ("registrationStep" in result) {
                    setLoginDraft({ ...emptyVerification });
                    setChallenge(result);
                    return;
                }
                if (result.registered) {
                    await completeRegistration(result.user.id);
                    return;
                }
            }
            await finish(t("auth.login.success"));
        } catch (error) {
            if (error instanceof ApiError && error.reason === "account_not_registered") {
                // The login proof has been consumed; registration obtains its own proof.
                startRegistration(error.details?.accountKind === "email" ? "email" : "username");
                return;
            }
            throw error;
        }
    };

    const submitRegistration = async (current: PendingRegistration) => {
        if (!agreementAccepted) {
            message.warning(t("auth.register.agreeFirst", { title: agreement.title }));
            return;
        }
        if (password !== confirmPassword) throw new Error(t("auth.register.mismatch"));
        if (verificationRequired && !registerVerification.ticket) throw new Error(t("auth.register.needCode"));
        const account = username.trim();
        const contactEmail = current.accountKind === "email" ? account : email.trim();
        if (emailRequired && !settings?.firstUser && !contactEmail && !registerVerification.email) throw new Error(t("auth.login.emailRequired"));
        const contact = verificationRequired ? { ...registerVerification, email: registerVerification.email || contactEmail } : { email: contactEmail };
        let userId: string;
        try {
            const result = await captcha.run((proof) =>
                register({
                    username: current.accountKind === "username" ? account : "",
                    ...contact,
                    password,
                    acceptedTerms: agreementAccepted,
                    ...(normalizedReferralCode ? { referralCode: normalizedReferralCode } : {}),
                    ...proof,
                }),
            );
            userId = result.user.id;
        } catch (error) {
            if (error instanceof ApiError && error.status === 429) setRetryCountdown(Math.max(1, Math.ceil((error.retryAfterMs ?? 60000) / 1000)));
            throw error;
        }
        await completeRegistration(userId);
    };

    const submit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submissionRef.current) return;
        if (submitting || captcha.busy || retryCountdown > 0) return;
        submissionRef.current = true;
        setSubmitting(true);
        try {
            if (createdAccount) await restoreCreatedAccount(createdAccount);
            else if (pending) await submitRegistration(pending);
            else await submitLogin();
        } catch (error) {
            if (error instanceof CaptchaCancelledError) return;
            message.error(error instanceof Error ? error.message : pending ? t("auth.register.failed") : t("auth.login.failed"));
        } finally {
            submissionRef.current = false;
            setSubmitting(false);
        }
    };

    const warnAgreementFirst = () => {
        message.warning(t("auth.register.agreeFirst", { title: agreement.title }));
    };

    const showCodeHint = onLoginStep && method !== "password";
    const codeHint = () => {
        if (!canRegister) return t("auth.login.registrationClosed");
        if (!offerSignup) return t("auth.login.verifiedOnly");
        if (settings?.smsAndEmailRegistration) return t("auth.login.dualSignup");
        if (method === "sms" && emailRequired) return t("auth.login.signupEmailRequired");
        return t(method === "sms" ? "auth.login.signupPhone" : "auth.login.signupEmail");
    };

    if (createdAccount) {
        return (
            <form onSubmit={submit} className="auth-form">
                <AuthNotice>
                    <span ref={recoveryNoticeRef} role="status" tabIndex={-1}>
                        {t("auth.login.registrationSessionPending")}
                    </span>
                </AuthNotice>
                <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={submitting}>
                    {t("auth.login.retrySession")}
                </Button>
                <Button
                    size="large"
                    block
                    disabled={submitting}
                    onClick={() => {
                        cancelRegistration();
                        setChosenMethod(method);
                    }}
                >
                    {t("auth.register.toLogin")}
                </Button>
            </form>
        );
    }

    return (
        <form onSubmit={submit} className="auth-form">
            {settings?.firstUser ? (
                <AuthNotice icon={ShieldUser} role="note">
                    {t("auth.register.firstUser")}
                </AuthNotice>
            ) : null}
            {pending ? (
                <AuthNotice>
                    <span>
                        {t(pending.direct ? "auth.register.smsTab" : "auth.login.newAccount")}{" "}
                        <button type="button" className="auth-form-link is-strong" onClick={cancelRegistration} disabled={submitting}>
                            {t(pending.direct ? "auth.register.toLogin" : "auth.login.changeAccount")}
                        </button>
                    </span>
                </AuthNotice>
            ) : null}
            {/* 协议标题只能来自后台配置：读取失败时留下失败态并允许重新读取，不用品牌名顶替。 */}
            {settingsFailed ? (
                <AuthNotice tone="warning">
                    <span>
                        {t("auth.register.settingsFailed")}{" "}
                        <button type="button" className="auth-form-link is-strong" onClick={onReloadSettings}>
                            {t("auth.register.reload")}
                        </button>
                    </span>
                </AuthNotice>
            ) : null}
            {verificationUnavailable ? <AuthNotice tone="warning">{t("auth.register.noMethod")}</AuthNotice> : null}
            {challenge ? (
                <AuthNotice>
                    <span role="status">
                        {t(challenge.registrationStep === "email_address" ? "auth.login.completeEmail" : challenge.registrationStep === "sms" ? "auth.login.verifyPhone" : "auth.login.verifyEmail")}{" "}
                        <button type="button" className="auth-form-link is-strong" onClick={cancelRegistration} disabled={submitting || captcha.busy}>
                            {t("auth.register.toLogin")}
                        </button>
                    </span>
                </AuthNotice>
            ) : null}
            {onLoginStep && methods.length > 1 ? (
                <AuthTabs
                    id={tabsId}
                    label={t("auth.login.method")}
                    items={methods.map((value) => ({ value, label: methodLabel(value) }))}
                    value={method}
                    disabled={submitting || captcha.busy}
                    onChange={(value) => {
                        if (value === method) return;
                        setChosenMethod(value);
                        setLoginDraft({ ...emptyVerification });
                        setAgreementAccepted(false);
                    }}
                />
            ) : null}
            <div {...(onLoginStep && methods.length > 1 ? { role: "tabpanel", id: authTabPanelId(tabsId), "aria-labelledby": authTabId(tabsId, method) } : {})} className="auth-form-fields">
                {challenge ? (
                    challenge.registrationStep === "email_address" ? (
                        <Input
                            size="large"
                            type="email"
                            value={loginDraft.email}
                            onChange={(event) => setLoginDraft({ ...loginDraft, email: event.target.value })}
                            aria-label={t("auth.verification.email")}
                            placeholder={t("auth.login.emailRequiredPlaceholder")}
                            autoComplete="email"
                            disabled={submitting}
                            required
                            autoFocus
                        />
                    ) : (
                        <VerificationFields key="extra" purpose="register_extra" method={challenge.registrationStep} registrationTicket={challenge.registrationTicket} value={loginDraft} onChange={setLoginDraft} disabled={submitting} captcha={captcha} />
                    )
                ) : method === "password" ? (
                    <>
                        <Input
                            size="large"
                            value={username}
                            onChange={(event) => setUsername(event.target.value)}
                            aria-label={t("auth.login.account")}
                            placeholder={t(pending?.direct ? "auth.register.usernamePlaceholder" : "auth.login.accountPlaceholder")}
                            autoComplete="username"
                            required
                            // 进入补充注册后账号锁定，改账号需要点「修改账号」回到登录。
                            readOnly={Boolean(pending && !pending.direct)}
                        />
                        <Input.Password
                            size="large"
                            value={password}
                            onChange={(event) => setPassword(event.target.value)}
                            aria-label={t("auth.login.passwordLabel")}
                            placeholder={pending ? t("auth.register.passwordPlaceholder") : t("auth.login.passwordPlaceholder")}
                            autoComplete={pending ? "new-password" : "current-password"}
                            required
                        />
                        {pending ? (
                            <>
                                <Input.Password
                                    size="large"
                                    value={confirmPassword}
                                    onChange={(event) => setConfirmPassword(event.target.value)}
                                    aria-label={t("auth.register.confirmPassword")}
                                    placeholder={t("auth.register.confirmPlaceholder")}
                                    autoComplete="new-password"
                                    required
                                    autoFocus
                                />
                                {showEmailField ? (
                                    <Input
                                        size="large"
                                        type="email"
                                        value={email}
                                        onChange={(event) => setEmail(event.target.value)}
                                        aria-label={emailRequired ? t("auth.verification.email") : t("auth.register.emailOptional")}
                                        placeholder={emailRequired ? t("auth.login.emailRequiredPlaceholder") : t("auth.register.emailPlaceholder")}
                                        autoComplete="email"
                                        required={emailRequired}
                                    />
                                ) : null}
                                {registerMethods.length > 1 ? (
                                    <AuthTabs
                                        id={`${tabsId}-register`}
                                        label={t("auth.register.method")}
                                        items={registerMethods.map((value) => ({ value, label: value === "sms" ? t("auth.register.smsTab") : t("auth.register.emailTab") }))}
                                        value={registerMethod}
                                        disabled={submitting}
                                        onChange={(value) => {
                                            setChosenRegisterMethod(value);
                                            setRegisterVerification({ ...emptyVerification, email: pending.accountKind === "email" ? username.trim() : "" });
                                            setAgreementAccepted(false);
                                        }}
                                    />
                                ) : null}
                                {registerMethod ? <VerificationFields key={registerMethod} purpose="register" method={registerMethod} value={registerVerification} onChange={setRegisterVerification} disabled={submitting} captcha={captcha} /> : null}
                            </>
                        ) : null}
                    </>
                ) : (
                    <VerificationFields key={method} purpose="login" method={method} autoRegister={canAutoRegister} onLoginOnly={setLoginOnlyTicket} value={loginDraft} onChange={setLoginDraft} disabled={submitting} captcha={captcha} />
                )}
                {showCodeHint ? (
                    <p className="auth-form-switch" role="status">
                        {codeHint()} {loginDraft.ticket && offerSignup ? t("auth.login.checkCode") : null}
                    </p>
                ) : null}
                {pending || ((offerSignup || challenge) && showReferral) ? (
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
                ) : null}
            </div>
            {captcha.widget}
            {showAgreement ? (
                <div className="auth-agreement-row" data-accepted={agreementAccepted ? "true" : "false"}>
                    <Checkbox checked={agreementAccepted} onChange={(event) => setAgreementAccepted(event.target.checked)}>
                        <span className="auth-agreement-label">{t("auth.register.agree")}</span>
                    </Checkbox>
                    <button type="button" className="auth-agreement-link" onClick={() => setAgreementOpen(true)}>
                        《{agreement.title}》
                    </button>
                </div>
            ) : null}
            <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={verificationUnavailable || retryCountdown > 0 || captcha.blocked || captcha.busy}>
                {retryCountdown > 0
                    ? t("auth.register.retryIn", { seconds: retryCountdown })
                    : pending || challenge
                      ? t("auth.login.createAndLogin")
                      : offerSignup || (canRegister && method === "password")
                        ? t("auth.login.submitOrRegister")
                        : t("auth.login.submit")}
            </Button>
            {onLoginStep && (
                <div className="auth-form-aside flex flex-wrap gap-3">
                    {offerSignup && !showReferral ? (
                        <button type="button" className="auth-form-link" disabled={submitting} onClick={() => setShowReferral(true)}>
                            {t("auth.register.referralCode")}
                        </button>
                    ) : null}
                    {canRegister && !settings?.firstUser && !settings?.smsLogin && (settings?.smsRegistration || settings?.smsAndEmailRegistration) && (
                        <button
                            type="button"
                            className="auth-form-link"
                            disabled={submitting}
                            onClick={() => {
                                setUsername("");
                                setPassword("");
                                setEmail("");
                                setConfirmPassword("");
                                setRegisterVerification({ ...emptyVerification });
                                setChosenRegisterMethod(settings?.smsAndEmailRegistration ? "sms_email" : "sms");
                                setAgreementAccepted(false);
                                setPending({ accountKind: "username", direct: true });
                            }}
                        >
                            {t("auth.register.smsTab")}
                        </button>
                    )}
                    <button type="button" className="auth-form-link" onClick={() => onViewChange("recovery")}>
                        {t("auth.login.forgot")}
                    </button>
                </div>
            )}
            {!pending && canRegister && method === "password" ? <p className="auth-form-switch">{t("auth.login.autoRegisterHint")}</p> : null}
            {showLinuxDO || showOIDC || showWechat ? (
                <>
                    <Divider plain className="auth-scene-divider auth-form-divider">
                        {t("common.or")}
                    </Divider>
                    {/* Linux.do、OIDC、微信主动登录均要求先勾选协议；未勾选时不渲染可右键/中键跳转的 href，点击只提示。 */}
                    {showLinuxDO ? (
                        <Button size="large" block icon={<LinuxDOIcon />} href={agreementAccepted ? linuxDOLoginURL(next, true) : undefined} onClick={agreementAccepted ? undefined : warnAgreementFirst}>
                            {t("auth.login.linuxdo")}
                        </Button>
                    ) : null}
                    {showOIDC ? (
                        <Button size="large" block href={agreementAccepted ? oidcLoginURL(next, true) : undefined} onClick={agreementAccepted ? undefined : warnAgreementFirst}>
                            {t("auth.login.oidc")}
                        </Button>
                    ) : null}
                    {showWechat ? (
                        <Button size="large" block icon={<MessageCircle className="size-4" aria-hidden="true" />} href={agreementAccepted ? wechatLoginURL(next, true) : undefined} onClick={agreementAccepted ? undefined : warnAgreementFirst}>
                            {t("auth.login.wechat", { defaultValue: "使用微信登录" })}
                        </Button>
                    ) : null}
                </>
            ) : null}
            <AuthAgreementDialog open={agreementOpen} title={agreement.title} paragraphs={agreement.paragraphs} onClose={() => setAgreementOpen(false)} />
        </form>
    );
}
