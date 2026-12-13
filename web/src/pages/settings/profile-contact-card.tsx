import { App, Button, Form, Input } from "antd";
import { BadgeCheck, Mail, Smartphone } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Callout } from "@/components/ui/product/callout";
import { changeProfileEmail, requestProfileEmailCode, type UserProfile } from "@/services/api/profile";
import { ApiError } from "@/services/api/request";
import { bindVerification, startVerification } from "@/services/api/verification";
import { profileReauthReady, profileSecondsRemaining } from "./profile-validation";

type Contact = "email" | "phone";
export type ProfileContactAction = Contact | "email-code" | "phone-code";
type ContactFields = { target: string; currentPassword: string; code: string };

type Props = {
    contact: Contact;
    profile: UserProfile;
    pending: string | null;
    begin: (action: ProfileContactAction) => boolean;
    end: () => void;
    finish: (notice: string, notificationFailed?: boolean) => Promise<void>;
};

export function ProfileContactCard({ contact, profile, pending, begin, end, finish }: Props) {
    const now = Date.now();
    const { t } = useTranslation();
    const { message } = App.useApp();
    const [form] = Form.useForm<ContactFields>();
    const [ticket, setTicket] = useState<{ value: string; expiresAt: number } | null>(null);
    const [retryAt, setRetryAt] = useState(0);
    const [error, setError] = useState("");
    const phone = contact === "phone";
    const current = profile.user[contact];
    const verified = phone ? profile.user.phoneVerifiedAt : profile.user.emailVerifiedAt;
    const enabled = phone ? profile.smsEnabled : profile.emailEnabled;
    const identityReady = (at: number) => profile.hasPassword || profileReauthReady(profile.reauthenticatedUntil, at);
    const disabled = !!pending || !identityReady(now);
    const retrySeconds = profileSecondsRemaining(retryAt, now);
    const ticketSeconds = ticket ? profileSecondsRemaining(ticket.expiresAt, now) : 0;
    const title = phone ? (current ? t("account.settings.profile.changePhone") : t("account.settings.profile.bindPhone")) : t("account.settings.profile.changeEmail");
    const codeAction = phone ? "phone-code" : "email-code";
    const titleId = `profile-${contact}-title`;

    const resetTicket = () => {
        setTicket(null);
        form.setFieldValue("code", "");
    };
    const sendCode = async () => {
        if (!enabled || !identityReady(Date.now()) || profileSecondsRemaining(retryAt, Date.now()) || pending) return;
        let values: ContactFields;
        try {
            values = await form.validateFields(profile.hasPassword ? ["target", "currentPassword"] : ["target"]);
        } catch {
            return;
        }
        if (!begin(codeAction)) return;
        resetTicket();
        setError("");
        const target = values.target.trim();
        const password = profile.hasPassword ? values.currentPassword : "";
        try {
            const result = phone ? await startVerification({ purpose: "bind", method: "sms", phone: target, password }) : await requestProfileEmailCode({ email: target, currentPassword: password });
            const receivedAt = Date.now();
            setTicket({ value: result.ticket, expiresAt: receivedAt + result.expiresIn * 1000 });
            setRetryAt(receivedAt + result.retryAfter * 1000);
            message.success(phone ? t("account.settings.profile.phoneCodeSent") : t("account.settings.profile.codeSent"));
        } catch (failure) {
            if (failure instanceof ApiError && failure.retryAfterMs) setRetryAt(Date.now() + failure.retryAfterMs);
            setError(failure instanceof Error ? failure.message : t("account.settings.profile.codeFailed"));
        } finally {
            end();
        }
    };

    const save = async (values: ContactFields) => {
        if (!enabled || !identityReady(Date.now()) || !ticket || !profileSecondsRemaining(ticket.expiresAt, Date.now()) || !begin(contact)) return;
        setError("");
        try {
            if (phone) {
                await bindVerification({ ticket: ticket.value, smsCode: values.code });
                await finish(t("account.settings.profile.phoneUpdated"));
            } else {
                const result = await changeProfileEmail({ ticket: ticket.value, emailCode: values.code, currentPassword: profile.hasPassword ? values.currentPassword : "" });
                const notifyFailed = result.notificationStatus === "failed";
                await finish(notifyFailed ? t("account.settings.profile.emailUpdatedNotifyFailed") : t("account.settings.profile.emailUpdated"), notifyFailed);
            }
        } catch (failure) {
            setError(failure instanceof Error ? failure.message : phone ? t("account.settings.profile.phoneFailed") : t("account.settings.profile.emailFailed"));
        } finally {
            end();
        }
    };

    return (
        <section className="profile-security-card" aria-labelledby={titleId}>
            <div className="profile-card-heading">
                <span className="profile-card-icon">{phone ? <Smartphone className="size-5" /> : <Mail className="size-5" />}</span>
                <div>
                    <h4 id={titleId}>{title}</h4>
                    <p>{phone ? t("account.settings.profile.phoneHint") : t("account.settings.profile.emailHint")}</p>
                </div>
            </div>
            <div className="profile-current-email">
                <span>{phone ? t("account.settings.profile.currentPhone") : t("account.settings.profile.currentEmail")}</span>
                <strong>{phone ? current?.replace(/(\d{3})\d{4}(\d{4})$/, "$1 **** $2") || t("auth.phone.unbound") : current || t("account.settings.profile.emailUnbound")}</strong>
                {current ? (
                    <span className={`profile-email-status${verified ? " is-verified" : ""}`}>
                        {verified ? <BadgeCheck className="size-3.5" /> : null}
                        {verified ? t("account.settings.profile.verifiedStatus") : t("account.settings.profile.unverifiedStatus")}
                    </span>
                ) : null}
            </div>
            {!enabled ? (
                <Callout tone="warning" title={phone ? t("account.settings.profile.smsDisabledTitle") : t("account.settings.profile.emailDisabledTitle")}>
                    {phone ? t("account.settings.profile.smsDisabled") : t("account.settings.profile.emailDisabled")}
                </Callout>
            ) : (
                <Form
                    form={form}
                    name={`profile-${contact}`}
                    layout="vertical"
                    requiredMark={false}
                    className="profile-form"
                    disabled={disabled}
                    onFinish={save}
                    onValuesChange={(changed) => {
                        setError("");
                        if ("target" in changed || "currentPassword" in changed) resetTicket();
                    }}
                >
                    {profile.hasPassword ? (
                        <Form.Item name="currentPassword" label={t("account.settings.profile.currentPassword")} rules={[{ required: true, message: t("account.settings.profile.currentPasswordVerify") }]}>
                            <Input.Password autoComplete="current-password" />
                        </Form.Item>
                    ) : null}
                    <Form.Item
                        name="target"
                        label={phone ? t("account.settings.profile.newPhone") : t("account.settings.profile.newEmail")}
                        rules={[
                            { required: true, whitespace: true, message: phone ? t("auth.verification.phonePlaceholder") : t("account.settings.profile.newEmailRequired") },
                            phone
                                ? { pattern: /^(?:\+86)?1[3-9]\d{9}$/, transform: (value: string) => value?.trim(), message: t("account.settings.profile.phoneInvalid") }
                                : { type: "email", transform: (value: string) => value?.trim(), message: t("account.settings.profile.emailInvalid") },
                            {
                                validator: async (_, value: string = "") => {
                                    if (!verified || !current) return;
                                    if (phone && value.trim().replace(/^\+86/, "") === current.replace(/^\+86/, "")) throw new Error(t("account.settings.profile.phoneSame"));
                                    if (!phone && value.trim().toLowerCase() === current.toLowerCase()) throw new Error(t("account.settings.profile.emailSame"));
                                },
                            },
                        ]}
                    >
                        <Input type={phone ? "tel" : "email"} autoComplete={phone ? "tel" : "email"} />
                    </Form.Item>
                    <div className="profile-code-row">
                        <Form.Item
                            name="code"
                            label={phone ? t("auth.verification.smsCode") : t("auth.recovery.code")}
                            rules={[
                                { required: true, message: phone ? t("account.settings.profile.codeInvalid") : t("account.settings.profile.codeRequired") },
                                { pattern: /^\d{6}$/, message: t("account.settings.profile.codeInvalid") },
                            ]}
                        >
                            <Input inputMode="numeric" autoComplete="one-time-code" maxLength={6} />
                        </Form.Item>
                        <Button loading={pending === codeAction} disabled={disabled || retrySeconds > 0} onClick={() => void sendCode()}>
                            {retrySeconds ? t("auth.verification.resendIn", { seconds: retrySeconds }) : ticket ? t("auth.recovery.resend") : t("auth.recovery.send")}
                        </Button>
                    </div>
                    {ticket ? (
                        <p className="profile-hint" role="status">
                            {ticketSeconds ? t("account.settings.profile.codeValid", { minutes: Math.ceil(ticketSeconds / 60) }) : t("account.settings.profile.codeExpired")}
                        </p>
                    ) : null}
                    {error ? (
                        <Callout tone="error" role="alert" className="profile-feedback">
                            {error}
                        </Callout>
                    ) : null}
                    <Button type="primary" htmlType="submit" loading={pending === contact} disabled={disabled || !ticketSeconds}>
                        {title}
                    </Button>
                </Form>
            )}
        </section>
    );
}
