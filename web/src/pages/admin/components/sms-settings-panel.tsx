import { App, Button, Form, Input, InputNumber, Skeleton } from "antd";
import { AlertTriangle, BadgeCheck, MessageSquareText, MessageSquareWarning, RefreshCw, RotateCcw, Save, Send, ShieldCheck, Smartphone } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useBlocker } from "react-router";

import { cn } from "@/lib/utils";
import { SegmentedControl, Select, Switch } from "@/pages/admin/ui/controls";
import { getAdminSmsSetting, testAdminSms, updateAdminSmsSetting, type SmsSetting } from "@/services/api/sms";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { AdminStatusBadge, configuredSecretText, SettingsSectionCard } from "./admin-ui";
import { Link } from "react-router";
import { Checkbox, Pagination, Select as ChannelSelect } from "antd";
import { useQuery } from "@tanstack/react-query";
import { getAuthSettings, type AuthSettings } from "@/services/api/auth";
import { fetchAdminPlugins, setPluginPlatformAvailability } from "@/services/api/plugins";
import { getVerificationPolicy, saveVerificationPolicy, type VerificationPolicy } from "@/services/api/verification";
import { listSMSChannels, listSMSRecords, testSMSChannel, smsScenes, type SMSChannel, type SMSScene } from "@/services/api/sms";
import { useAuthSettingsStore } from "@/stores/use-auth-settings-store";
import { SMSChannelEditor } from "./sms-channel-editor";
import { AdminModal } from "../ui/overlays";
import { isVerificationPolicy, verificationPoliciesMatch, updateVerificationPolicyDraft } from "./sms-settings-form";
import "./sms-settings.css";
import { hasSmsChanges, isDraftProviderReady, isSmsSetting, normalizeSmsFormValues, smsResponseMatches, toSmsFormValues, toSmsSettingRequest, toSmsTestRequest, validateSmsDraft, type SmsFormValues } from "./sms-settings-form";

function SmsProviderSettings({ policyDirty, policyBusy, onSaved }: { policyDirty: boolean; policyBusy: boolean; onSaved: () => void }) {
    const { message, modal } = App.useApp();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const [setting, setSetting] = useState<SmsSetting | null>(null);
    const [draft, setDraft] = useState<SmsFormValues>(() => normalizeSmsFormValues({}));
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [saving, setSaving] = useState(false);
    const [loadError, setLoadError] = useState("");
    const [saveError, setSaveError] = useState("");
    const [testPhone, setTestPhone] = useState("");
    const [testError, setTestError] = useState("");
    const [testing, setTesting] = useState(false);
    const [form] = Form.useForm<SmsFormValues>();
    const requestVersionRef = useRef(0);
    const navigationConfirmOpenRef = useRef(false);
    const navigationTriggerRef = useRef<HTMLElement | null>(null);
    const dirty = hasSmsChanges(draft, setting);
    const anyDirty = dirty || policyDirty;
    const writing = saving || testing || policyBusy;
    const busy = loading || refreshing || writing;
    const editingDisabled = busy || Boolean(loadError || saveError);
    const blocker = useBlocker(anyDirty || writing);

    const load = useCallback(
        async (initial = false, announce = false) => {
            const requestVersion = ++requestVersionRef.current;
            if (initial) setLoading(true);
            else setRefreshing(true);
            setLoadError("");
            try {
                const result = await getAdminSmsSetting();
                if (requestVersion !== requestVersionRef.current) return;
                if (!isSmsSetting(result.setting)) throw new Error("服务端返回的短信配置格式无效");
                const nextValues = toSmsFormValues(result.setting);
                form.setFieldsValue(nextValues);
                setDraft(nextValues);
                setSetting(result.setting);
                setSaveError("");
                if (announce) message.success("已重新读取当前短信服务配置");
            } catch (error) {
                if (requestVersion !== requestVersionRef.current) return;
                const detail = error instanceof Error ? error.message : "读取短信配置失败";
                setLoadError(detail);
                if (!initial) message.error(detail);
            } finally {
                if (requestVersion === requestVersionRef.current) {
                    setLoading(false);
                    setRefreshing(false);
                }
            }
        },
        [form, message],
    );

    useEffect(() => {
        void load(true);
        return () => {
            requestVersionRef.current += 1;
        };
    }, [load]);

    useEffect(() => {
        const beforeUnload = (event: BeforeUnloadEvent) => {
            if (!anyDirty && !writing) return;
            event.preventDefault();
        };
        window.addEventListener("beforeunload", beforeUnload);
        return () => window.removeEventListener("beforeunload", beforeUnload);
    }, [anyDirty, writing]);

    useEffect(() => {
        if (blocker.state !== "blocked" || navigationConfirmOpenRef.current) return;
        if (writing) {
            blocker.reset();
            message.info("短信配置或测试正在处理，请等待结果后离开。");
            return;
        }
        navigationConfirmOpenRef.current = true;
        navigationTriggerRef.current = document.activeElement instanceof HTMLElement && document.activeElement !== document.body ? document.activeElement : null;
        modal.confirm({
            title: "放弃短信与验证码策略调整？",
            content: "当前页面有尚未保存的短信服务或验证码入口调整，离开后这些草稿会丢失。服务端已保存的设置不会改变。",
            okText: "放弃并离开",
            cancelText: "继续编辑",
            okButtonProps: { danger: true },
            onOk: () => {
                navigationConfirmOpenRef.current = false;
                navigationTriggerRef.current = null;
                blocker.proceed();
            },
            onCancel: () => {
                navigationConfirmOpenRef.current = false;
                blocker.reset();
                window.requestAnimationFrame(() => {
                    const fallback = document.querySelector<HTMLButtonElement>(".admin-sms-settings .admin-email-command-actions button");
                    const target = navigationTriggerRef.current?.isConnected ? navigationTriggerRef.current : fallback;
                    target?.focus();
                    navigationTriggerRef.current = null;
                });
            },
        });
    }, [blocker, message, modal, writing]);

    const resetDraft = () => {
        if (!setting || busy) return;
        const nextValues = toSmsFormValues(setting);
        form.setFieldsValue(nextValues);
        form.setFields((Object.keys(nextValues) as Array<keyof SmsFormValues>).map((name) => ({ name, errors: [] })));
        setDraft(nextValues);
        message.info("已撤销短信服务的未保存调整");
    };

    const requestRefresh = () => {
        if (!dirty) {
            void load(false, true);
            return;
        }
        modal.confirm({
            title: "放弃短信调整并重新读取？",
            content: "重新读取会丢弃短信服务表单中的未保存内容。验证码登录与注册策略的草稿会保留。",
            okText: "放弃并刷新",
            cancelText: "继续编辑",
            okButtonProps: { danger: true },
            onOk: () => load(false, true),
        });
    };

    const submitSave = async () => {
        if (!setting || busy || loadError || saveError) return;
        try {
            await form.validateFields();
        } catch {
            return;
        }
        const expected = normalizeSmsFormValues(form.getFieldsValue(true));
        const validationError = validateSmsDraft(expected, setting);
        if (validationError) {
            message.error(validationError);
            return;
        }
        setSaving(true);
        setSaveError("");
        try {
            const result = await updateAdminSmsSetting(toSmsSettingRequest(expected));
            if (!isSmsSetting(result.setting) || !smsResponseMatches(result.setting, expected, setting)) {
                throw new Error("服务端返回的短信配置与本次保存内容不一致");
            }
            const nextValues = toSmsFormValues(result.setting);
            form.setFieldsValue(nextValues);
            setDraft(nextValues);
            setSetting(result.setting);
            message.success("短信服务配置已保存");
            onSaved();
        } catch (error) {
            const detail = error instanceof Error ? error.message : "保存短信配置失败";
            setSaveError(`${detail}。未自动重试，请重新读取当前配置后再核对。`);
            message.error(detail);
        } finally {
            setSaving(false);
        }
    };

    const changeSetting = (field: "enabled" | "provider", value: boolean | SmsSetting["provider"]) => {
        if (editingDisabled) return;
        form.setFieldValue(field, value);
        setDraft(normalizeSmsFormValues(form.getFieldsValue(true)));
        setTestError("");
    };

    const providerReady = isDraftProviderReady(draft, setting);
    const testReady = providerReady && /^1[3-9]\d{9}$/.test(testPhone.trim());
    const sendTest = async () => {
        if (!testReady || busy || loadError || saveError) return;
        setTesting(true);
        setTestError("");
        try {
            const result = await testAdminSms(toSmsTestRequest(draft, testPhone));
            if (!result.record || typeof result.record.id !== "string" || !result.record.id || result.record.state !== "accepted") {
                throw new Error("短信受理结果未确认");
            }
            message.success("服务商已受理测试短信，请查收");
        } catch (error) {
            const detail = error instanceof Error ? error.message : "测试短信受理结果未确认";
            setTestError(`${detail}。系统不会自动重发，请先核对手机与服务商记录。`);
            message.error(detail);
        } finally {
            setTesting(false);
        }
    };

    if (loading && !setting) {
        return (
            <div className="admin-settings-stack admin-email-settings admin-sms-settings" aria-label="正在读取短信服务配置" role="status">
                <div className="admin-email-loading-card">
                    <Skeleton active paragraph={{ rows: 7 }} />
                </div>
            </div>
        );
    }
    if (!setting) {
        return (
            <div className="admin-settings-stack admin-email-settings admin-sms-settings">
                <div className="admin-email-load-error" role="alert">
                    <span className="admin-email-load-error-icon">
                        <AlertTriangle className="size-5" aria-hidden="true" />
                    </span>
                    <div>
                        <h2>无法读取短信服务配置</h2>
                        <p>{loadError || "当前没有可显示的配置，请稍后重试。"}</p>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={refreshing} onClick={() => void load(false, true)}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    const saveActions = (
        <div className="flex flex-wrap items-center gap-2">
            {dirty ? (
                <Button icon={<RotateCcw className="size-4" />} disabled={busy} onClick={resetDraft}>
                    撤销
                </Button>
            ) : null}
            <Button type="primary" icon={<Save className="size-4" />} loading={saving} disabled={!dirty || editingDisabled} onClick={() => void submitSave()}>
                保存短信设置
            </Button>
        </div>
    );

    return (
        <div className="admin-settings-stack admin-email-settings admin-sms-settings">
            <div className={cn("admin-email-command-bar", dirty && "is-dirty")}>
                <div className="admin-email-command-copy" aria-live="polite">
                    <span className="admin-email-command-icon">
                        <MessageSquareText className="size-4" aria-hidden="true" />
                    </span>
                    <div>
                        <strong>{dirty ? "有未保存的短信调整" : `短信服务：${setting.enabled ? "已启用" : "未启用"}`}</strong>
                        <p>{dirty ? "完成当前配置后保存生效。" : `${formatSettingTime(setting.updatedAt)} · ${providerLabel(setting.provider)}`}</p>
                    </div>
                </div>
                <div className="admin-email-command-actions">
                    {dirty ? (
                        <Button icon={<RotateCcw className="size-4" />} disabled={busy} onClick={resetDraft}>
                            撤销调整
                        </Button>
                    ) : null}
                    <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={loading || writing} onClick={requestRefresh}>
                        刷新状态
                    </Button>
                </div>
            </div>
            {loadError || saveError ? (
                <div className="admin-email-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <span>{saveError || `${loadError}。页面仍显示上一次成功读取的配置，重新读取成功后可继续调整。`}</span>
                </div>
            ) : null}
            <Form
                form={form}
                className="admin-email-form-stack"
                layout="vertical"
                requiredMark={false}
                disabled={editingDisabled}
                onValuesChange={() => {
                    setDraft(normalizeSmsFormValues(form.getFieldsValue(true)));
                    setTestError("");
                }}
            >
                <Form.Item name="enabled" valuePropName="checked" hidden>
                    <Switch />
                </Form.Item>
                <Form.Item name="provider" hidden>
                    <Select />
                </Form.Item>
                <SettingsSectionCard
                    className="admin-email-section admin-email-delivery-section"
                    icon={<MessageSquareText className="size-4" aria-hidden="true" />}
                    title="1. 是否发送短信验证码"
                    description="这是短信登录、注册与手机号绑定场景的发送总开关。阿里云与腾讯云任选其一，服务配置保存后生效。"
                    status={<AdminStatusBadge label={dirty && draft.enabled !== setting.enabled ? (draft.enabled ? "待启用" : "待停用") : draft.enabled ? "已启用" : "未启用"} tone={dirty ? "warning" : draft.enabled ? "success" : "neutral"} />}
                    footer={
                        !draft.enabled ? (
                            <>
                                <div className="admin-email-footer-note">
                                    <BadgeCheck className="size-4" aria-hidden="true" />
                                    <span>关闭后，所有短信验证码发送停止，不改变已有登录会话。</span>
                                </div>
                                {saveActions}
                            </>
                        ) : undefined
                    }
                >
                    <div className="admin-email-delivery-policy">
                        <span className="admin-email-policy-icon">
                            <MessageSquareWarning className="size-5" aria-hidden="true" />
                        </span>
                        <div className="admin-email-policy-copy">
                            <div className="flex flex-wrap items-center gap-2">
                                <strong>发送短信验证码</strong>
                                <AdminStatusBadge label="保存后生效" tone="info" />
                            </div>
                            <p>启用后，已开放的短信登录与注册使用 6 位验证码；失败或受理结果未知时不会保留可用验证码。</p>
                            <span>不改变新用户注册总开关与已有登录会话。验证码入口在下方独立配置。</span>
                        </div>
                        <Switch checked={draft.enabled} disabled={editingDisabled} aria-label="发送短信验证码" onChange={(enabled) => changeSetting("enabled", enabled)} />
                    </div>
                    {draft.enabled ? (
                        <div className="admin-email-form-section">
                            <div className="admin-email-form-section-heading">
                                <span>
                                    <Smartphone className="size-4" aria-hidden="true" />
                                </span>
                                <div>
                                    <h3>短信服务商（任选其一）</h3>
                                    <p>切换后另一家配置保留。本页不改动额外配置的原生短信渠道。</p>
                                </div>
                            </div>
                            <SegmentedControl
                                value={draft.provider}
                                onChange={(provider) => changeSetting("provider", provider)}
                                options={[
                                    { label: "阿里云短信", value: "aliyun", disabled: editingDisabled },
                                    { label: "腾讯云短信", value: "tencent", disabled: editingDisabled },
                                ]}
                                ariaLabel="选择短信服务商"
                            />
                        </div>
                    ) : null}
                </SettingsSectionCard>
                {draft.enabled ? (
                    <>
                        <SettingsSectionCard
                            className="admin-email-section admin-email-configuration-section"
                            icon={<Smartphone className="size-4" aria-hidden="true" />}
                            title={`2. 配置${providerLabel(draft.provider)}凭据`}
                            description={
                                draft.provider === "aliyun"
                                    ? "填写已审批的短信签名与模板 CODE，模板需包含 ${code} 变量。此模板用于短信登录、注册与手机号绑定场景。"
                                    : "填写短信 SDKAppID、已审批的签名与模板 ID，模板使用验证码参数 {1}。此模板用于短信登录、注册与手机号绑定场景。"
                            }
                            status={<AdminStatusBadge label={dirty ? "待保存" : providerReady ? "已配置" : "待配置"} tone={dirty ? "warning" : providerReady ? "success" : "neutral"} />}
                            footer={
                                <>
                                    <div className="admin-email-footer-note">
                                        <BadgeCheck className="size-4" aria-hidden="true" />
                                        <span>密钥由服务端加密保存且不回显明文；更换凭据 ID 需同时填写新密钥。</span>
                                    </div>
                                    {saveActions}
                                </>
                            }
                        >
                            <div className="admin-email-form-section">
                                {draft.provider === "aliyun" ? (
                                    <div className="admin-email-form-grid">
                                        <Form.Item name="aliyunAccessKeyId" label="AccessKeyId" rules={[{ required: true, whitespace: true, message: "请输入 AccessKeyId" }]}>
                                            <Input aria-label="阿里云 AccessKeyId" autoComplete="off" placeholder="LTAI5t..." />
                                        </Form.Item>
                                        <Form.Item name="aliyunAccessKeySecret" label={setting.aliyun.hasAccessKeySecret ? `AccessKeySecret（${configuredSecretText}）` : "AccessKeySecret"} extra="凭据 ID 未变时，留空保留已保存密钥。">
                                            <Input.Password aria-label="阿里云 AccessKeySecret" autoComplete="new-password" placeholder={setting.aliyun.hasAccessKeySecret ? "留空保留原密钥" : "阿里云 AccessKeySecret"} />
                                        </Form.Item>
                                        <Form.Item name="aliyunSignName" label="短信签名" rules={[{ required: true, whitespace: true, message: "请输入短信签名" }]} extra="填写阿里云审批通过的签名名称。">
                                            <Input aria-label="阿里云短信签名" placeholder={brandName} />
                                        </Form.Item>
                                        <Form.Item name="aliyunTemplateCode" label="模板 CODE" rules={[{ required: true, whitespace: true, message: "请输入模板 CODE" }]} extra="模板内容需包含 ${code} 变量。">
                                            <Input aria-label="阿里云模板 CODE" placeholder="SMS_46xxxxxx" />
                                        </Form.Item>
                                    </div>
                                ) : (
                                    <div className="admin-email-form-grid">
                                        <Form.Item name="tencentSecretId" label="SecretId" rules={[{ required: true, whitespace: true, message: "请输入 SecretId" }]}>
                                            <Input aria-label="腾讯云 SecretId" autoComplete="off" placeholder="AKID..." />
                                        </Form.Item>
                                        <Form.Item name="tencentSecretKey" label={setting.tencent.hasSecretKey ? `SecretKey（${configuredSecretText}）` : "SecretKey"} extra="凭据 ID 未变时，留空保留已保存密钥。">
                                            <Input.Password aria-label="腾讯云 SecretKey" autoComplete="new-password" placeholder={setting.tencent.hasSecretKey ? "留空保留原密钥" : "腾讯云 SecretKey"} />
                                        </Form.Item>
                                        <Form.Item name="tencentSdkAppId" label="SDKAppID（SmsSdkAppId）" rules={[{ required: true, whitespace: true, message: "请输入 SDKAppID" }]} extra="腾讯云短信应用 ID，通常为 14 开头的数字串。">
                                            <Input aria-label="腾讯云 SDKAppID" inputMode="numeric" placeholder="1400000000" />
                                        </Form.Item>
                                        <Form.Item name="tencentSignName" label="短信签名" rules={[{ required: true, whitespace: true, message: "请输入短信签名" }]} extra="填写腾讯云审批通过的签名内容。">
                                            <Input aria-label="腾讯云短信签名" placeholder={brandName} />
                                        </Form.Item>
                                        <Form.Item name="tencentTemplateId" label="模板 ID" rules={[{ required: true, whitespace: true, message: "请输入模板 ID" }]} extra="模板内容需包含验证码参数 {1}。">
                                            <Input aria-label="腾讯云模板 ID" placeholder="20xxxxxx" />
                                        </Form.Item>
                                    </div>
                                )}
                            </div>
                        </SettingsSectionCard>
                        <SettingsSectionCard
                            className="admin-email-section"
                            icon={<ShieldCheck className="size-4" aria-hidden="true" />}
                            title="3. 风控策略"
                            description="控制单条验证码的校验次数与同一手机号的短信发送频率。"
                            status={<AdminStatusBadge label="保存后生效" tone="info" />}
                            footer={
                                <>
                                    <div className="admin-email-footer-note">
                                        <BadgeCheck className="size-4" aria-hidden="true" />
                                        <span>发送预占风控额度；失败或受理未知仍计入频控。每个手机号每小时最多 5 次的上游限额仍保留。</span>
                                    </div>
                                    {saveActions}
                                </>
                            }
                        >
                            <div className="admin-email-form-section">
                                <div className="admin-email-form-grid">
                                    <Form.Item name="riskAttempts" label="单条验证码可尝试次数" rules={[{ required: true, message: "请输入可尝试次数" }]} extra="范围 1-10 次；达到上限后验证码作废。">
                                        <InputNumber aria-label="单条验证码可尝试次数" min={1} max={10} precision={0} controls={false} />
                                    </Form.Item>
                                    <Form.Item name="riskInterval" label="发送间隔（秒）" rules={[{ required: true, message: "请输入发送间隔" }]} extra="同一手机号两次发送之间至少间隔 30-600 秒。">
                                        <InputNumber aria-label="短信发送间隔（秒）" min={30} max={600} precision={0} controls={false} />
                                    </Form.Item>
                                    <Form.Item name="riskDaily" label="每日发送上限（条）" rules={[{ required: true, message: "请输入每日上限" }]} extra="按 UTC 自然日限制同一手机号，范围 1-100 条。">
                                        <InputNumber aria-label="短信每日发送上限（条）" min={1} max={100} precision={0} controls={false} />
                                    </Form.Item>
                                </div>
                            </div>
                        </SettingsSectionCard>
                        <SettingsSectionCard
                            className="admin-email-section"
                            icon={<Send className="size-4" aria-hidden="true" />}
                            title="4. 测试发送"
                            description="使用当前表单草稿发送一条测试短信，密钥留空时沿用同家已保存密钥。测试不会保存配置，也不能用于登录或注册。"
                            status={<AdminStatusBadge label={providerReady ? "可以测试" : "待配置"} tone={providerReady ? "success" : "neutral"} />}
                        >
                            <div className="admin-email-form-section">
                                <div className="admin-email-form-grid admin-sms-test-grid">
                                    <Form.Item label="测试手机号" extra="测试短信可能产生服务商费用；每位管理员最多 5 次/小时。" className="admin-sms-test-field">
                                        <Input
                                            aria-label="测试手机号"
                                            value={testPhone}
                                            onChange={(event) => {
                                                setTestPhone(event.target.value.replace(/\D/g, "").slice(0, 11));
                                                setTestError("");
                                            }}
                                            placeholder="13800138000"
                                            inputMode="numeric"
                                            maxLength={11}
                                            disabled={editingDisabled}
                                        />
                                    </Form.Item>
                                    <Form.Item label=" " className="admin-sms-test-action">
                                        <Button icon={<Send className="size-4" />} loading={testing} disabled={!testReady || editingDisabled} onClick={() => void sendTest()}>
                                            发送测试短信
                                        </Button>
                                    </Form.Item>
                                </div>
                                {!providerReady ? (
                                    <p className="admin-email-footer-note">
                                        <BadgeCheck className="size-4" aria-hidden="true" />
                                        <span>请完整填写所选服务商的凭据、签名与模板后测试。</span>
                                    </p>
                                ) : null}
                                {testError ? (
                                    <div className="admin-email-inline-alert" role="alert">
                                        <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                                        <span>{testError}</span>
                                    </div>
                                ) : null}
                            </div>
                        </SettingsSectionCard>
                    </>
                ) : null}
            </Form>
        </div>
    );
}

function providerLabel(provider: SmsSetting["provider"]) {
    return provider === "tencent" ? "腾讯云短信" : "阿里云短信";
}

function formatSettingTime(value?: string) {
    if (!value) return "使用系统默认值";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) || date.getFullYear() < 2000 ? "使用系统默认值" : `更新于 ${date.toLocaleString("zh-CN", { hour12: false })}`;
}

const policyLabels = { smsLogin: "短信验证码登录", emailLogin: "邮箱验证码登录", smsPasswordReset: "短信找回密码", smsRegistration: "手机号注册", emailRegistration: "邮箱注册", smsAndEmailRegistration: "注册同时验证短信和邮箱" } satisfies Record<
    keyof VerificationPolicy,
    string
>;
const providerNames = { aliyun: "阿里云", tencent: "腾讯云" };
const recordStates = { accepted: "服务商已受理", rejected: "服务商已拒绝", unknown: "受理结果未知" };
const scenesByPolicy = { smsLogin: "login", smsPasswordReset: "password_reset", smsRegistration: "register", smsAndEmailRegistration: "register" } as const;
function methodStatus(key: keyof VerificationPolicy, enabled: boolean, channels: SMSChannel[], settings: AuthSettings) {
    if (!enabled) return "已关闭";
    if (key.endsWith("Registration")) {
        if (!settings.registrationEnabled) return "注册总开关已关闭";
        if (key === "emailRegistration" && settings.emailVerificationRequired === false) return "注册未要求验证联系方式";
    }
    if ((key === "emailLogin" || key === "emailRegistration" || key === "smsAndEmailRegistration") && !settings.emailEnabled) return "邮件服务未启用";
    if (key in scenesByPolicy) {
        const scene = scenesByPolicy[key as keyof typeof scenesByPolicy];
        if (!settings[key] && !channels.some((c) => c.enabled && c.pluginEnabled && c.templates.some((t) => t.purpose === scene))) return "缺少此场景的可用短信渠道";
    }
    return "前台已生效";
}
const describeError = (error: unknown) => (error instanceof Error ? error.message : "请求失败，请重试");
export default function SMSSettingsPanel() {
    const { message } = App.useApp();
    const [editor, setEditor] = useState<SMSChannel | null | undefined>(undefined);
    const [testing, setTesting] = useState<SMSChannel | null>(null);
    const [draft, setDraft] = useState<VerificationPolicy | null>(null);
    const [busy, setBusy] = useState(false);
    const [page, setPage] = useState(1);
    const channels = useQuery({ queryKey: ["admin-sms-channels"], queryFn: listSMSChannels });
    const plugins = useQuery({ queryKey: ["admin-sms-plugins"], queryFn: fetchAdminPlugins });
    const [savingPlugin, setSavingPlugin] = useState("");
    const policy = useQuery({ queryKey: ["admin-verification-policy"], queryFn: getVerificationPolicy });
    const effective = useQuery({ queryKey: ["admin-public-auth-settings"], queryFn: getAuthSettings, staleTime: 0 });
    const records = useQuery({ queryKey: ["admin-sms-records", page], queryFn: () => listSMSRecords(page) });
    const selected = draft ?? policy.data;
    const refresh = () => Promise.all([plugins.refetch(), channels.refetch(), policy.refetch(), effective.refetch(), records.refetch(), useAuthSettingsStore.getState().load({ maxAgeMs: 0 })]);
    const submitPolicy = async () => {
        if (!draft || busy) return;
        setBusy(true);
        try {
            const result = await saveVerificationPolicy(draft);
            if (!isVerificationPolicy(result) || !verificationPoliciesMatch(result, draft) || !!result.smsPasswordReset !== !!draft.smsPasswordReset) throw new Error("服务端返回的认证策略与本次保存内容不一致");
            await refresh();
            setDraft(null);
            message.success("认证策略已保存");
        } catch (error) {
            message.error(describeError(error));
        } finally {
            setBusy(false);
        }
    };
    const trial = async (v: { phone: string; purpose: SMSScene }) => {
        if (!testing || busy) return;
        setBusy(true);
        try {
            await testSMSChannel(testing.id, v.phone.trim(), v.purpose);
            message.success("服务商已受理试发");
            setTesting(null);
        } catch (error) {
            message.error(describeError(error));
        } finally {
            setBusy(false);
            setPage(1);
            void records.refetch();
        }
    };
    return (
        <div className="admin-settings-stack">
            <SmsProviderSettings policyDirty={!!draft} policyBusy={busy} onSaved={() => void refresh()} />
            <div className="flex flex-wrap items-center gap-4">
                <Link to="/admin/plugins">管理短信插件</Link>
                <Link to="/admin/settings/access">注册总开关与微信登录</Link>
                <Button onClick={refresh}>刷新状态</Button>
            </div>
            <SettingsSectionCard title="短信渠道" layout="stacked" description="启用对应插件后，配置签名、凭据和场景模板。相同场景优先使用优先级数值较小的可用渠道。">
                {plugins.isError && <p role="alert">{describeError(plugins.error)}</p>}
                {plugins.data?.plugins
                    .filter((plugin) => plugin.management.kind === "sms")
                    .map((plugin) => {
                        const id = plugin.manifest.id;
                        const active = plugins.data.states[id]?.platformAvailable ?? plugin.status === "enabled";
                        return (
                            <div key={id} className="flex items-center justify-between gap-3 py-2">
                                <strong>{plugin.manifest.name}</strong>
                                <Switch
                                    checked={active}
                                    aria-label={"启用" + plugin.manifest.name}
                                    disabled={Boolean(savingPlugin)}
                                    loading={savingPlugin === id}
                                    onChange={async (value) => {
                                        setSavingPlugin(id);
                                        try {
                                            await setPluginPlatformAvailability(id, value);
                                            await refresh();
                                            message.success(value ? "插件已启用，请确认对应渠道及场景模板" : "插件已停用");
                                        } catch (error) {
                                            message.error(describeError(error));
                                        } finally {
                                            setSavingPlugin("");
                                        }
                                    }}
                                />
                            </div>
                        );
                    })}
                {channels.isError && <p role="alert">{describeError(channels.error)}</p>}
                {channels.isLoading && <p>正在读取渠道…</p>}
                {channels.data?.length === 0 && <p>尚未配置短信渠道。</p>}
                {channels.data?.map((c) => (
                    <div key={c.id} className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--admin-border)] py-3">
                        <div>
                            <strong>{c.name}</strong>
                            <div>
                                {providerNames[c.provider]} · {c.pluginEnabled ? "插件已启用" : "插件已停用"} · {c.enabled ? "渠道已启用" : "渠道已停用"}
                            </div>
                            <small>
                                {c.templates.map((t) => smsScenes[t.purpose]).join("、")} · 日限额 {c.dailyLimit}
                            </small>
                        </div>
                        <div className="flex gap-2">
                            <Button onClick={() => setEditor(c)}>编辑渠道</Button>
                            <Button disabled={!c.pluginEnabled || !c.enabled} onClick={() => setTesting(c)}>
                                试发
                            </Button>
                        </div>
                    </div>
                ))}
                <Button onClick={() => setEditor(null)}>新增渠道</Button>
            </SettingsSectionCard>
            <SettingsSectionCard title="认证策略" description="可同时开放短信、邮箱和微信登录。右侧状态反映已保存配置。" layout="stacked">
                {(policy.isError || effective.isError) && <p role="alert">{describeError(policy.error ?? effective.error)}</p>}
                {selected && policy.data && effective.data && channels.data && (
                    <>
                        {(Object.keys(policyLabels) as (keyof VerificationPolicy)[]).map((k) => (
                            <div key={k} className="flex flex-wrap items-center justify-between gap-3 py-2">
                                <Checkbox
                                    checked={!!selected[k]}
                                    disabled={busy || ((k === "smsRegistration" || k === "emailRegistration") && selected.smsAndEmailRegistration)}
                                    onChange={(e) => setDraft(updateVerificationPolicyDraft(selected, k, e.target.checked))}
                                >
                                    {policyLabels[k]}
                                </Checkbox>
                                <span>{methodStatus(k, !!policy.data[k], channels.data, effective.data)}</span>
                            </div>
                        ))}
                        <div className="flex justify-between gap-3 py-2">
                            <Link to="/admin/settings/access">配置微信登录</Link>
                            <span>{effective.data.wechatEnabled ? "前台已生效" : "已关闭"}</span>
                        </div>
                        <Button disabled={!draft || busy} onClick={() => setDraft(null)}>
                            撤销调整
                        </Button>
                        <Button type="primary" disabled={!draft} loading={busy} onClick={() => void submitPolicy()}>
                            保存认证策略
                        </Button>
                    </>
                )}
            </SettingsSectionCard>
            <SettingsSectionCard title="短信发送记录" description="服务商受理后，实际送达情况以供应商回执为准。结果未知时请先核对流水。" layout="stacked">
                {records.isError && <p role="alert">{describeError(records.error)}</p>}
                {records.data?.items.length === 0 && <p>暂无发送记录。</p>}
                {records.data?.items.map((r) => (
                    <div key={r.id} className="flex flex-wrap justify-between gap-3 border-b border-[var(--admin-border)] py-2">
                        <div>
                            {r.maskedPhone} · {r.purpose.startsWith("test:") ? "试发 · " : ""}
                            {smsScenes[r.purpose.replace(/^test:/, "") as SMSScene] ?? r.purpose}
                            <small className="block">
                                {new Date(r.createdAt).toLocaleString()} · {r.channelName}
                            </small>
                        </div>
                        <div>
                            {recordStates[r.state]}
                            <small className="block">{[r.errorCode, r.requestId].filter(Boolean).join(" · ")}</small>
                        </div>
                    </div>
                ))}
                {(records.data?.total ?? 0) > 20 && <Pagination current={page} pageSize={20} showSizeChanger={false} total={records.data?.total} onChange={setPage} />}
            </SettingsSectionCard>
            {editor !== undefined && (
                <SMSChannelEditor
                    channel={editor}
                    onClose={() => setEditor(undefined)}
                    onSaved={() => {
                        setEditor(undefined);
                        refresh();
                    }}
                />
            )}
            {testing && (
                <AdminModal
                    open
                    title={"试发 · " + testing.name}
                    footer={null}
                    onCancel={() => {
                        if (!busy) setTesting(null);
                    }}
                >
                    <p>确认后将向填写的号码发送一条真实短信，供应商可能计费。</p>
                    <Form layout="vertical" onFinish={trial} initialValues={{ purpose: testing.templates[0]?.purpose }} disabled={busy}>
                        <Form.Item name="purpose" label="场景" rules={[{ required: true }]}>
                            <ChannelSelect options={testing.templates.map((t) => ({ value: t.purpose, label: smsScenes[t.purpose] }))} />
                        </Form.Item>
                        <Form.Item name="phone" label="接收手机号" rules={[{ required: true, pattern: /^(\+86)?1[3-9]\d{9}$/, message: "请输入大陆手机号" }]}>
                            <Input type="tel" />
                        </Form.Item>
                        <Button htmlType="submit" type="primary" loading={busy}>
                            确认发送测试短信
                        </Button>
                    </Form>
                </AdminModal>
            )}
        </div>
    );
}
