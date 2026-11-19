import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { App, Button, Divider, Input } from "antd";
import { Info, TriangleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";

import { TurnstileWidget } from "./turnstile-widget";
import { VerificationFields } from "@/components/auth/verification-fields";
import { clearInviteCode, consumeRegisterPrefill, readInviteCode } from "@/lib/auth-entry";
import { getAuthSession, linuxDOLoginURL, register } from "@/services/api/auth";
import { ApiError } from "@/services/api/request";
import { emptyVerification, verificationMethods, type VerificationMethod } from "@/services/api/verification";
import { AuthNotice, AuthSwitchPrompt, AuthTabs, LinuxDOIcon, SiteAgreementConsent, authTabId, authTabPanelId } from "./auth-form-parts";
import type { AuthFormProps } from "./auth-login-form";

export function AuthRegisterForm({ settings, settingsFailed, onReloadSettings, next, onAuthenticated, onViewChange }: AuthFormProps & { settingsFailed: boolean; onReloadSettings: () => void }) {
    const { message } = App.useApp();
    const { t } = useTranslation();
    const tabsId = useId();
    // 从登录页验证码发送处跳转时带上未注册的联系方式，用户只需设置密码。
    const [prefill] = useState(consumeRegisterPrefill);
    const [username, setUsername] = useState("");
    const [email, setEmail] = useState("");
    const [verification, setVerification] = useState({ ...emptyVerification, ...(prefill ? (prefill.method === "email" ? { email: prefill.contact } : { phone: prefill.contact }) : {}) });
    const [chosenMethod, setChosenMethod] = useState<VerificationMethod | null>(prefill?.method ?? null);
    const [password, setPassword] = useState("");
    const [confirmPassword, setConfirmPassword] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const [registerCountdown, setRegisterCountdown] = useState(0);
    const registering = useRef(false);
    const [turnstileToken, setTurnstileToken] = useState("");
    const [turnstileResetKey, setTurnstileResetKey] = useState(0);
    const turnstileRequired = Boolean(settings?.turnstileEnabled && settings.turnstileSiteKey);
    // 二开邀请码由登录路由从 ?invite= 写入会话缓存；弹窗与独立页面都从这里读取。
    const [inviteCode, setInviteCode] = useState(readInviteCode);
    const inviteRegistration = Boolean(inviteCode.trim());

    const registrationClosed = settings?.registrationEnabled === false;
    const siteConsentRequired = Boolean(settings?.agreementConsentRequired);
    const methods = settings ? verificationMethods(settings, "register") : [];
    const method = chosenMethod && methods.includes(chosenMethod) ? chosenMethod : (methods[0] ?? "email");
    const verificationUnavailable = Boolean(settings && !settings.firstUser && methods.length === 0);
    const disabled = !settings || registrationClosed || verificationUnavailable;

    useEffect(() => {
        if (registerCountdown <= 0) return;
        const timer = window.setInterval(() => setRegisterCountdown((value) => Math.max(0, value - 1)), 1000);
        return () => window.clearInterval(timer);
    }, [registerCountdown]);

    const submit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (registering.current || registerCountdown > 0) return;
        if (password !== confirmPassword) {
            message.error(t("auth.register.mismatch"));
            return;
        }
        registering.current = true;
        setSubmitting(true);
        try {
            if (turnstileRequired && !turnstileToken) throw new Error("请完成安全验证");
            if (!settings?.firstUser && !verification.ticket) throw new Error(t("auth.register.needCode"));
            await register({
                username: inviteRegistration ? "" : username,
                ...(settings?.firstUser ? { email } : verification),
                password,
                acceptedTerms: true,
                turnstileToken: turnstileToken || undefined,
                agreeToTerms: siteConsentRequired ? true : undefined,
                ...(inviteCode.trim() ? { inviteCode: inviteCode.trim().toUpperCase() } : {}),
            });
            clearInviteCode();
            const { applyUserSession } = await import("@/lib/user-session");
            await applyUserSession(await getAuthSession());
            if (!settings?.firstUser) window.sessionStorage.setItem("yingce:model-setup-guide", "1");
            message.success(settings?.firstUser ? t("auth.register.adminCreated") : t("auth.register.success"));
            onAuthenticated();
        } catch (error) {
            if (turnstileRequired) {
                setTurnstileToken("");
                setTurnstileResetKey((value) => value + 1);
            }
            if (error instanceof ApiError && error.status === 429) setRegisterCountdown(Math.max(1, Math.ceil((error.retryAfterMs ?? 60000) / 1000)));
            message.error(error instanceof Error ? error.message : t("auth.register.failed"));
        } finally {
            registering.current = false;
            setSubmitting(false);
        }
    };

    return (
        <form onSubmit={submit} className="auth-form">
            {settings?.firstUser ? (
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
                    {t("auth.register.firstUser")}
                </AuthNotice>
            ) : null}
            {prefill && !settings?.firstUser ? (
                <AuthNotice icon={<Info className="size-3.5" />} tone="blue">
                    {t("auth.register.prefilled")}
                </AuthNotice>
            ) : null}
            {registrationClosed ? <AuthNotice icon={<TriangleAlert className="size-3.5" />}>{t("auth.register.closed")}</AuthNotice> : null}
            {verificationUnavailable ? <AuthNotice icon={<TriangleAlert className="size-3.5" />}>{t("auth.register.noMethod")}</AuthNotice> : null}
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

            {!settings?.firstUser && methods.length > 1 ? (
                <AuthTabs
                    id={tabsId}
                    label={t("auth.register.method")}
                    items={methods.map((value) => ({ value, label: value === "sms" ? t("auth.register.smsTab") : t("auth.register.emailTab") }))}
                    value={method}
                    disabled={submitting}
                    onChange={(value) => {
                        setChosenMethod(value);
                        setVerification({ ...emptyVerification });
                    }}
                />
            ) : null}

            <div {...(!settings?.firstUser && methods.length > 1 ? { role: "tabpanel", id: authTabPanelId(tabsId), "aria-labelledby": authTabId(tabsId, method) } : {})} className="auth-form-fields">
                {!inviteRegistration ? (
                    <div className="auth-form-field">
                        <Input
                            size="large"
                            value={username}
                            onChange={(event) => setUsername(event.target.value)}
                            aria-label={t("auth.register.username")}
                            placeholder={t("auth.register.usernamePlaceholder")}
                            autoComplete="username"
                            required
                            disabled={disabled}
                        />
                    </div>
                ) : null}
                <div className="auth-form-field">
                    <label htmlFor="register-invite-code" className="auth-scene-label">
                        {t("auth.register.inviteCode")}
                    </label>
                    <Input
                        id="register-invite-code"
                        size="large"
                        value={inviteCode}
                        maxLength={16}
                        onChange={(event) => setInviteCode(event.target.value.toUpperCase())}
                        aria-label={t("auth.register.inviteCode")}
                        placeholder={t("auth.register.inviteCodePlaceholder")}
                        autoComplete="off"
                        disabled={disabled}
                    />
                </div>
                {settings?.firstUser ? (
                    <Input
                        size="large"
                        type="email"
                        value={email}
                        onChange={(event) => setEmail(event.target.value)}
                        aria-label={t("auth.register.emailOptional")}
                        placeholder={t("auth.register.emailPlaceholder")}
                        autoComplete="email"
                        disabled={disabled}
                    />
                ) : methods.length > 0 ? (
                    <VerificationFields key={method} purpose="register" method={method} value={verification} onChange={setVerification} disabled={disabled || submitting} />
                ) : null}
                <div className="auth-form-pair">
                    <Input.Password
                        size="large"
                        value={password}
                        onChange={(event) => setPassword(event.target.value)}
                        aria-label={t("auth.register.password")}
                        placeholder={t("auth.register.passwordPlaceholder")}
                        autoComplete="new-password"
                        required
                        disabled={disabled}
                    />
                    <Input.Password
                        size="large"
                        value={confirmPassword}
                        onChange={(event) => setConfirmPassword(event.target.value)}
                        aria-label={t("auth.register.confirmPassword")}
                        placeholder={t("auth.register.confirmPlaceholder")}
                        autoComplete="new-password"
                        required
                        disabled={disabled}
                    />
                </div>
            </div>

            {turnstileRequired ? <TurnstileWidget siteKey={settings?.turnstileSiteKey ?? ""} resetKey={turnstileResetKey} onToken={setTurnstileToken} /> : null}
            <SiteAgreementConsent required={siteConsentRequired} />

            <Button type="primary" htmlType="submit" size="large" block loading={submitting} disabled={disabled || registerCountdown > 0 || (turnstileRequired && !turnstileToken)}>
                {registerCountdown > 0 ? t("auth.register.retryIn", { seconds: registerCountdown }) : t("auth.register.submit")}
            </Button>
            {settings?.linuxdoEnabled && !settings.smsAndEmailRegistration ? (
                <>
                    <Divider plain className="auth-scene-divider auth-form-divider">
                        {t("common.or")}
                    </Divider>
                    <Button size="large" block icon={<LinuxDOIcon />} href={linuxDOLoginURL(next, true, siteConsentRequired ? true : undefined)}>
                        {t("auth.register.linuxdo")}
                    </Button>
                </>
            ) : null}
            <AuthSwitchPrompt prompt={t("auth.register.hasAccount")} action={t("auth.register.toLogin")} onClick={() => onViewChange("login")} />
        </form>
    );
}
