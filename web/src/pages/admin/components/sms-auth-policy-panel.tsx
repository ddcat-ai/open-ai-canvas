import { App, Button, Skeleton } from "antd";
import { AlertTriangle, BadgeCheck, KeyRound, RefreshCw, RotateCcw, Save } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router";

import { getVerificationPolicy, saveVerificationPolicy, type VerificationPolicy } from "@/services/api/verification";
import { Switch } from "@/pages/admin/ui/controls";
import { AdminStatusBadge, SettingsSectionCard } from "./admin-ui";
import { isVerificationPolicy, updateVerificationPolicyDraft, verificationPoliciesMatch } from "./sms-settings-form";

export type SmsPolicyPanelState = { dirty: boolean; busy: boolean };

export default function SmsAuthPolicyPanel({
    disabled,
    onStateChange,
}: {
    disabled: boolean;
    onStateChange: (state: SmsPolicyPanelState) => void;
}) {
    const { message, modal } = App.useApp();
    const [saved, setSaved] = useState<VerificationPolicy | null>(null);
    const [draft, setDraft] = useState<VerificationPolicy | null>(null);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [loadError, setLoadError] = useState("");
    const [saveError, setSaveError] = useState("");
    const requestVersionRef = useRef(0);
    const dirty = Boolean(saved && draft && !verificationPoliciesMatch(saved, draft));
    const busy = loading || saving;

    useEffect(() => {
        onStateChange({ dirty, busy: saving });
    }, [dirty, saving, onStateChange]);

    const load = useCallback(async (announce = false) => {
        const version = ++requestVersionRef.current;
        setLoading(true);
        setLoadError("");
        try {
            const result = await getVerificationPolicy();
            if (version !== requestVersionRef.current) return;
            if (!isVerificationPolicy(result)) throw new Error("服务端返回的验证码登录与注册策略格式无效");
            setSaved(result);
            setDraft(result);
            setSaveError("");
            if (announce) message.success("已重新读取验证码登录与注册策略");
        } catch (error) {
            if (version !== requestVersionRef.current) return;
            const detail = error instanceof Error ? error.message : "读取验证码登录与注册策略失败";
            setLoadError(detail);
            if (announce) message.error(detail);
        } finally {
            if (version === requestVersionRef.current) setLoading(false);
        }
    }, [message]);

    useEffect(() => {
        void load();
        return () => {
            requestVersionRef.current += 1;
        };
    }, [load]);

    const refresh = () => {
        if (!dirty) {
            void load(true);
            return;
        }
        modal.confirm({
            title: "放弃验证码策略调整并重新读取？",
            content: "仅丢弃此处未保存的登录与注册策略，短信服务表单的草稿会保留。",
            okText: "放弃并刷新",
            cancelText: "继续编辑",
            okButtonProps: { danger: true },
            onOk: () => load(true),
        });
    };

    const save = async () => {
        if (!draft || !saved || disabled || busy || loadError || saveError) return;
        const expected = { ...draft };
        setSaving(true);
        try {
            const result = await saveVerificationPolicy(expected);
            if (!isVerificationPolicy(result) || !verificationPoliciesMatch(result, expected)) {
                throw new Error("服务端返回的验证码策略与本次保存内容不一致");
            }
            setSaved(result);
            setDraft(result);
            setSaveError("");
            message.success("验证码登录与注册策略已保存");
        } catch (error) {
            const detail = error instanceof Error ? error.message : "保存验证码登录与注册策略失败";
            setSaveError(`${detail}。未自动重试，请重新读取策略后核对。`);
            message.error(detail);
        } finally {
            setSaving(false);
        }
    };

    const change = (field: keyof VerificationPolicy, enabled: boolean) => {
        if (!draft || disabled || busy || loadError || saveError) return;
        setDraft(updateVerificationPolicyDraft(draft, field, enabled));
    };

    return (
        <SettingsSectionCard
            className="admin-email-section admin-sms-auth-policy"
            icon={<KeyRound className="size-4" aria-hidden="true" />}
            title="验证码登录与注册"
            description="选择用户可用的验证码入口。这里独立保存，不会修改短信凭据或允许新用户注册的总开关。"
            status={<AdminStatusBadge label={dirty ? "策略待保存" : saved ? "独立配置" : "正在读取"} tone={dirty ? "warning" : "info"} />}
            footer={
                <>
                    <div className="admin-email-footer-note">
                        <BadgeCheck className="size-4" aria-hidden="true" />
                        <span>短信入口需先保存并启用短信服务；邮件入口需启用 SMTP。</span>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        {dirty ? (
                            <Button
                                icon={<RotateCcw className="size-4" />}
                                disabled={disabled || busy}
                                onClick={() => {
                                    setDraft(saved);
                                    message.info("已撤销验证码登录与注册策略的调整");
                                }}
                            >
                                撤销策略调整
                            </Button>
                        ) : null}
                        <Button icon={<RefreshCw className="size-4" />} disabled={disabled || saving} loading={loading} onClick={refresh}>
                            刷新策略
                        </Button>
                        <Button
                            type="primary"
                            icon={<Save className="size-4" />}
                            loading={saving}
                            disabled={disabled || loading || !dirty || Boolean(loadError || saveError)}
                            onClick={() => void save()}
                        >
                            保存验证码策略
                        </Button>
                    </div>
                </>
            }
        >
            {loading && !saved ? (
                <div className="admin-email-form-section" role="status" aria-label="正在读取验证码登录与注册策略">
                    <Skeleton active paragraph={{ rows: 4 }} />
                </div>
            ) : !draft ? (
                <div className="admin-email-form-section" role="alert">
                    <p className="admin-email-footer-note">{loadError || "暂时无法读取验证码策略，请重新读取。"}</p>
                </div>
            ) : (
                <div className="admin-email-form-section">
                    {loadError || saveError ? (
                        <div className="admin-email-inline-alert" role="alert">
                            <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                            <span>{saveError || `${loadError}。保留上次读取结果，重新读取成功后可继续调整。`}</span>
                        </div>
                    ) : null}
                    <div className="admin-sms-policy-group">
                        <h3>登录</h3>
                        <div className="admin-sms-policy-grid">
                            <PolicyControl label="短信验证码登录" checked={draft.smsLogin} disabled={disabled || busy || Boolean(loadError || saveError)} onChange={(enabled) => change("smsLogin", enabled)} />
                            <PolicyControl label="邮件验证码登录" checked={draft.emailLogin} disabled={disabled || busy || Boolean(loadError || saveError)} onChange={(enabled) => change("emailLogin", enabled)} />
                        </div>
                    </div>
                    <div className="admin-sms-policy-group">
                        <h3>注册</h3>
                        <div className="admin-sms-policy-grid">
                            <PolicyControl label="短信验证码注册" checked={draft.smsRegistration} disabled={disabled || busy || Boolean(loadError || saveError)} onChange={(enabled) => change("smsRegistration", enabled)} />
                            <PolicyControl label="邮件验证码注册" checked={draft.emailRegistration} disabled={disabled || busy || Boolean(loadError || saveError)} onChange={(enabled) => change("emailRegistration", enabled)} />
                            <PolicyControl label="短信与邮件双重验证注册" checked={draft.smsAndEmailRegistration} disabled={disabled || busy || Boolean(loadError || saveError)} onChange={(enabled) => change("smsAndEmailRegistration", enabled)} />
                        </div>
                        <p className="admin-email-footer-note">双重验证注册与两种单一验证注册互斥。关闭所有验证码注册入口不会更改注册总开关。</p>
                    </div>
                    <p className="admin-email-footer-note">新用户能否注册由<Link to="/admin/settings/access">登录与注册</Link>中的注册总开关决定。</p>
                </div>
            )}
        </SettingsSectionCard>
    );
}

function PolicyControl({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled: boolean; onChange: (enabled: boolean) => void }) {
    return (
        <div className="admin-sms-policy-control">
            <span>{label}</span>
            <Switch aria-label={label} checked={checked} disabled={disabled} onChange={onChange} />
        </div>
    );
}
