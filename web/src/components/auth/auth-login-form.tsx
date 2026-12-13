import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { App, Button, Divider, Input } from "antd";
import { Info, TriangleAlert, MessageCircle } from "lucide-react";
import { useTranslation } from "react-i18next";

import { VerificationFields } from "@/components/auth/verification-fields";
import { CaptchaCancelledError, useAuthCaptcha } from "@/components/auth/use-auth-captcha";
import { clearInviteCode, readInviteCode, type AuthView } from "@/lib/auth-entry";
import { getAuthSession, invalidateAuthSessionCache, linuxDOLoginURL, login, oidcLoginURL, register, type AuthSettings } from "@/services/api/auth";
import { ApiError } from "@/services/api/request";
import { wechatLoginURL } from "@/services/api/wechat";
import { emptyVerification, loginVerification, verificationMethods, type VerificationDraft, type VerificationMethod } from "@/services/api/verification";
import { AuthNotice, AuthTabs, LinuxDOIcon, SiteAgreementConsent, authTabId, authTabPanelId } from "./auth-form-parts";

type LoginMethod = "password" | VerificationMethod;

export type AuthFormProps = {
    settings: AuthSettings | null;
    /** 登录成功后的站内地址，Linux.do 跳转回站时同样使用。 */
    next: string;
    onAuthenticated: () => void;
    onViewChange: (view: AuthView) => void;
};

type PendingRegistration = { accountKind: "username" | "email" | "phone"; direct?: boolean; initialCooldown: number };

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
    const [verification, setVerification] = useState({ ...emptyVerification });
    const [registerVerification, setRegisterVerification] = useState({ ...emptyVerification });
    const [chosenRegisterMethod, setChosenRegisterMethod] = useState<VerificationMethod | null>(null);
    const [pending, setPending] = useState<PendingRegistration | null>(null);
    const [createdAccount, setCreatedAccount] = useState<{ userId: string; successText: string } | null>(null);
    const submissionRef = useRef(false);
    const recoveryNoticeRef = useRef<HTMLSpanElement>(null);
    const [retryCountdown, setRetryCountdown] = useState(0);
    // 二开邀请码由登录路由从 ?invite= 写入会话缓存；弹窗与独立页面都从这里读取。
    const [inviteCode, setInviteCode] = useState(readInviteCode);

    // 验证码登录排在密码登录之前；配置读取失败时只保留密码登录。
    const methods: LoginMethod[] = [...(settings && !settings.firstUser ? verificationMethods(settings, "login") : []), "password"];
    const method = pending ? "password" : chosenMethod && methods.includes(chosenMethod) ? chosenMethod : methods[0];
    const canRegister = Boolean(settings && (settings.firstUser || settings.registrationEnabled));
    const siteConsentRequired = Boolean(settings?.agreementConsentRequired);
    const showLinuxDO = Boolean(settings?.linuxdoEnabled && !settings.smsAndEmailRegistration && !pending);
    const showOIDC = Boolean(settings?.oidcEnabled && !pending);
    const showWechat = Boolean(settings?.wechatEnabled && !pending);
    const contactKind = pending?.accountKind === "phone" || pending?.accountKind === "email" ? pending.accountKind : undefined;
    const verificationRequired = Boolean(pending && settings && !settings.firstUser);
    const availableRegisterMethods = settings ? verificationMethods(settings, "register") : [];
    const contactMethod = contactKind === "phone" ? "sms" : "email";
    const registerMethods = verificationRequired ? availableRegisterMethods.filter((item) => !contactKind || item === contactMethod || item === "sms_email") : [];
    const registerMethod = chosenRegisterMethod && registerMethods.includes(chosenRegisterMethod) ? chosenRegisterMethod : registerMethods[0];
    const verificationUnavailable = Boolean(pending && verificationRequired && !registerMethod);
    const showEmailField = Boolean(pending && pending.accountKind !== "email" && registerMethod !== "email" && registerMethod !== "sms_email" && !settings?.firstUser && (settings?.emailRequired || pending.accountKind === "username"));
    const emailRequired = Boolean(settings?.emailRequired);
    const captcha = useAuthCaptcha(settings?.captcha, pending ? `register:${registerMethod || "password"}` : `login:${method}`);
    const methodLabel = (value: LoginMethod) => (value === "password" ? t("auth.login.password") : value === "sms" ? t("auth.login.smsTab") : t("auth.login.emailTab"));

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

    const startRegistration = (accountKind: PendingRegistration["accountKind"], account: string, draft?: VerificationDraft, initialCooldown = 0) => {
        setPending({ accountKind, initialCooldown });
        setUsername(account);
        setConfirmPassword("");
        setEmail(accountKind === "email" ? account : "");
        setRegisterVerification(draft ?? { ...emptyVerification, email: accountKind === "email" ? account : "", phone: accountKind === "phone" ? account : "" });
    };

    const cancelRegistration = () => {
        setPending(null);
        setCreatedAccount(null);
        setConfirmPassword("");
        setRegisterVerification({ ...emptyVerification });
    };

    const submitLogin = async () => {
        try {
            if (method === "password") await captcha.run((proof) => login({ username: username.trim(), password, autoRegister: canRegister, agreeToTerms: siteConsentRequired ? true : undefined, ...proof }));
            else {
                if (!verification.ticket) throw new Error(t("auth.login.needCode"));
                await captcha.run((proof) => loginVerification({ ...verification, agreeToTerms: siteConsentRequired ? true : undefined, ...proof }));
            }
            await finish(t("auth.login.success"));
        } catch (error) {
            if (canRegister && method === "password" && error instanceof ApiError && error.reason === "account_not_registered") {
                const kind = error.details?.accountKind;
                startRegistration(kind === "phone" || kind === "email" ? kind : "username", username.trim());
                return;
            }
            throw error;
        }
    };

    const submitRegistration = async (current: PendingRegistration) => {
        if (password !== confirmPassword) throw new Error(t("auth.register.mismatch"));
        if (!canRegister) throw new Error(t("auth.register.closed"));
        if (verificationUnavailable) throw new Error(t(contactKind ? "auth.login.contactUnavailable" : "auth.register.noMethod"));
        if (verificationRequired && (!registerVerification.ticket || (registerMethod !== "email" && !registerVerification.smsCode) || (registerMethod !== "sms" && !registerVerification.emailCode))) throw new Error(t("auth.register.needCode"));
        const account = username.trim();
        const contactEmail = current.accountKind === "email" ? account : email.trim();
        if (emailRequired && !settings?.firstUser && !contactEmail && !registerVerification.email) throw new Error(t("auth.login.emailRequired"));
        const contact = verificationRequired ? { ...registerVerification, email: registerVerification.email || contactEmail } : { email: contactEmail };
        let created: { userId: string; successText: string };
        try {
            const result = await captcha.run((proof) =>
                register({
                    username: current.accountKind === "username" ? account : "",
                    ...contact,
                    password,
                    firstLogin: verificationRequired || undefined,
                    acceptedTerms: true,
                    agreeToTerms: siteConsentRequired ? true : undefined,
                    ...(inviteCode ? { inviteCode } : {}),
                    ...proof,
                }),
            );
            created = { userId: result.user?.id || "", successText: settings?.firstUser ? t("auth.register.adminCreated") : t("auth.register.success") };
            setCreatedAccount(created);
        } catch (error) {
            if (error instanceof ApiError && error.status === 429) setRetryCountdown(Math.max(1, Math.ceil((error.retryAfterMs ?? 60000) / 1000)));
            throw error;
        }
        clearInviteCode();
        if (!settings?.firstUser) window.sessionStorage.setItem("yingce:model-setup-guide", "1");
        await restoreCreatedAccount(created);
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

    const registrationBlocked = Boolean(pending && (!canRegister || verificationUnavailable));

    if (createdAccount) {
        return (
            <form onSubmit={submit} className="auth-form">
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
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
                        setChosenMethod("password");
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
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
                    {t("auth.register.firstUser")}
                </AuthNotice>
            ) : null}
            {pending ? (
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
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
                <AuthNotice icon={<TriangleAlert className="size-3.5" />}>
                    <span>
                        {t("auth.register.settingsFailed")}{" "}
                        <button type="button" className="auth-form-link is-strong" onClick={onReloadSettings}>
                            {t("auth.register.reload")}
                        </button>
                    </span>
                </AuthNotice>
            ) : null}
            {verificationUnavailable ? <AuthNotice icon={<TriangleAlert className="size-3.5" />}>{t(contactKind ? "auth.login.contactUnavailable" : "auth.register.noMethod")}</AuthNotice> : null}
            {!pending && methods.length > 1 ? (
                <AuthTabs
                    id={tabsId}
                    label={t("auth.login.method")}
                    items={methods.map((value) => ({ value, label: methodLabel(value) }))}
                    value={method}
                    disabled={submitting}
                    onChange={(value) => {
                        setChosenMethod(value);
                        setVerification({ ...emptyVerification });
                    }}
                />
            ) : null}
            <div {...(!pending && methods.length > 1 ? { role: "tabpanel", id: authTabPanelId(tabsId), "aria-labelledby": authTabId(tabsId, method) } : {})} className="auth-form-fields">
                {method === "password" ? (
                    <>
                        {!contactKind || !registerMethod ? (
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
                        ) : null}
                        <Input.Password
                            size="large"
                            value={password}
                            onChange={(event) => setPassword(event.target.value)}
                            aria-label={t("auth.login.passwordLabel")}
                            placeholder={pending ? t("auth.register.passwordPlaceholder") : t("auth.login.passwordPlaceholder")}
                            autoComplete={pending ? "new-password" : "current-password"}
                            minLength={pending ? 8 : undefined}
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
                                    autoFocus={Boolean(password)}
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
                                        }}
                                    />
                                ) : null}
                                {registerMethod ? (
                                    <VerificationFields
                                        key={registerMethod}
                                        purpose="register"
                                        method={registerMethod}
                                        captcha={captcha}
                                        lockedContact={contactKind}
                                        initialCooldown={pending.initialCooldown}
                                        value={registerVerification}
                                        onChange={setRegisterVerification}
                                        disabled={submitting}
                                    />
                                ) : null}
                            </>
                        ) : null}
                    </>
                ) : (
                    <VerificationFields
                        key={method}
                        purpose="login"
                        method={method}
                        value={verification}
                        onChange={setVerification}
                        disabled={submitting}
                        captcha={captcha}
                        registrationMethod={availableRegisterMethods.find((item) => item === method || item === "sms_email")}
                        onAccountMissing={
                            canRegister
                                ? (draft, cooldown) => {
                                      const phone = method === "sms";
                                      setPassword("");
                                      startRegistration(phone ? "phone" : "email", phone ? draft.phone : draft.email, draft, cooldown);
                                  }
                                : undefined
                        }
                    />
                )}
            </div>
            {captcha.widget}
            {pending && <Input size="large" value={inviteCode} onChange={(event) => setInviteCode(event.target.value.trim().toUpperCase())} aria-label={t("auth.register.inviteCode")} placeholder={t("auth.register.inviteCode")} disabled={submitting} />}
            <SiteAgreementConsent required={siteConsentRequired} />
            <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={registrationBlocked || retryCountdown > 0 || captcha.blocked || captcha.busy}>
                {retryCountdown > 0 ? t("auth.register.retryIn", { seconds: retryCountdown }) : pending ? t("auth.login.createAndLogin") : canRegister && method === "password" ? t("auth.login.submitOrRegister") : t("auth.login.submit")}
            </Button>
            {!pending && (
                <div className="auth-form-aside flex flex-wrap gap-3">
                    {canRegister && !settings?.firstUser && (settings?.smsRegistration || settings?.smsAndEmailRegistration) && (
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
                                setPending({ accountKind: "username", direct: true, initialCooldown: 0 });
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
                    {showLinuxDO ? (
                        <Button size="large" block icon={<LinuxDOIcon />} href={linuxDOLoginURL(next, true, siteConsentRequired ? true : undefined)}>
                            {t("auth.login.linuxdo")}
                        </Button>
                    ) : null}
                    {showOIDC ? (
                        <Button size="large" block href={oidcLoginURL(next, Boolean(siteConsentRequired))}>
                            {t("auth.login.oidc")}
                        </Button>
                    ) : null}
                    {showWechat ? (
                        <Button size="large" block icon={<MessageCircle className="size-4" aria-hidden="true" />} href={wechatLoginURL(next, true)}>
                            {t("auth.login.wechat", { defaultValue: "使用微信登录" })}
                        </Button>
                    ) : null}
                </>
            ) : null}
        </form>
    );
}
