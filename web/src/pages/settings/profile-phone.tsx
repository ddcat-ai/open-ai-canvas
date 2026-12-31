import { useState, type FormEvent } from "react";
import { App, Button, Input } from "antd";
import { Smartphone } from "lucide-react";
import { useTranslation } from "react-i18next";
import { VerificationFields } from "@/components/auth/verification-fields";
import { useAuthSettings } from "@/hooks/use-auth-entry";
import { bindVerification, emptyVerification } from "@/services/api/verification";
import type { LocalUser } from "@/services/api/auth";
import type { UserProfile } from "@/services/api/profile";

export function ProfilePhone({ profile, onSaved }: { profile: UserProfile; onSaved: (user: LocalUser) => void }) {
    const { t } = useTranslation();
    const { message } = App.useApp();
    const { settings, failed, reload } = useAuthSettings();
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [password, setPassword] = useState("");
    const [draft, setDraft] = useState({ ...emptyVerification });
    const [error, setError] = useState("");
    const bound = !!(profile.user.phone && profile.user.phoneVerifiedAt);
    const label = t(bound ? "auth.phone.change" : "auth.phone.bind");
    const close = () => {
        setOpen(false);
        setDraft({ ...emptyVerification });
        setPassword("");
        setError("");
    };
    const save = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (busy || !draft.ticket) return;
        setBusy(true);
        setError("");
        try {
            const { user } = await bindVerification(draft);
            onSaved(user);
            close();
            message.success(t("auth.phone.saved"));
        } catch (err) {
            setError(err instanceof Error ? err.message : t("auth.phone.failed"));
        } finally {
            setBusy(false);
        }
    };
    if (!bound && !settings?.smsBindingAvailable && !failed) return null;
    return (
        <section className="profile-security-card" aria-labelledby="profile-phone-title">
            <div className="profile-card-heading">
                <span className="profile-card-icon">
                    <Smartphone className="size-5" />
                </span>
                <div>
                    <h4 id="profile-phone-title">{t("auth.verification.phone")}</h4>
                    <p>{bound ? profile.user.phone?.replace(/(\d{3})\d{4}(\d{4})$/, "$1 **** $2") : t("auth.phone.unbound")}</p>
                </div>
            </div>
            {failed && <Button onClick={() => void reload()}>{t("auth.register.reload")}</Button>}
            {settings?.smsBindingAvailable &&
                (profile.hasPassword ? (
                    open ? (
                        <form onSubmit={save} className="flex flex-col gap-3">
                            <Input.Password
                                aria-label={t("account.settings.profile.currentPassword")}
                                placeholder={t("account.settings.profile.currentPassword")}
                                autoComplete="current-password"
                                value={password}
                                disabled={busy}
                                onChange={(e) => {
                                    setPassword(e.target.value);
                                    setDraft({ ...draft, ticket: "", smsCode: "" });
                                }}
                            />
                            <VerificationFields method="sms" purpose="bind" value={draft} onChange={setDraft} password={password} disabled={busy} />
                            {error && <p role="alert">{error}</p>}
                            <div className="flex gap-2">
                                <Button type="primary" htmlType="submit" loading={busy} disabled={!draft.ticket || draft.smsCode.length !== 6}>
                                    {label}
                                </Button>
                                <Button disabled={busy} onClick={close}>
                                    {t("auth.phone.cancel")}
                                </Button>
                            </div>
                        </form>
                    ) : (
                        <Button onClick={() => setOpen(true)}>{label}</Button>
                    )
                ) : (
                    <p>{t("auth.phone.setPasswordFirst")}</p>
                ))}
        </section>
    );
}
