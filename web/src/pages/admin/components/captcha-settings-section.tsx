import { App, Button, Form, Input } from "antd";
import { RefreshCw, RotateCcw, Save, ShieldCheck } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Select } from "@/components/ui/base/select";
import { updateAdminCaptchaSetting, type AdminCaptchaSetting, type CaptchaProvider } from "@/services/api/captcha";
import { useAuthSettingsStore } from "@/stores/use-auth-settings-store";
import { AdminStatusBadge, SettingsSectionCard } from "./admin-ui";

type Draft = { provider: CaptchaProvider; siteKey: string; secretKey: string; captchaId: string; captchaKey: string };
type Props = {
    setting: AdminCaptchaSetting;
    refreshing: boolean;
    onSaved: (setting: AdminCaptchaSetting) => void;
    onDirtyChange: (dirty: boolean) => void;
    onSavingChange: (saving: boolean) => void;
    onRefresh: () => void;
};

const providerLabels: Record<CaptchaProvider, string> = { none: "关闭", turnstile: "Cloudflare Turnstile", geetest: "极验第四代" };
const draftFrom = (setting: AdminCaptchaSetting): Draft => ({ provider: setting.provider, siteKey: setting.siteKey, secretKey: "", captchaId: setting.captchaId, captchaKey: "" });

export function CaptchaSettingsSection({ setting, refreshing, onSaved, onDirtyChange, onSavingChange, onRefresh }: Props) {
    const { message } = App.useApp();
    const [form] = Form.useForm<Draft>();
    const [provider, setProvider] = useState(setting.provider);
    const [dirty, setDirty] = useState(false);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");
    const savingRef = useRef(false);

    useEffect(() => {
        form.setFieldsValue(draftFrom(setting));
        form.setFields([]);
        setProvider(setting.provider);
        setDirty(false);
        setError("");
        onDirtyChange(false);
    }, [setting, form, onDirtyChange]);

    const markDirty = () => {
        const value = form.getFieldsValue(true);
        const changed = value.provider !== setting.provider || value.siteKey.trim() !== setting.siteKey || value.captchaId.trim() !== setting.captchaId || Boolean(value.secretKey.trim() || value.captchaKey.trim());
        setProvider(value.provider);
        setDirty(changed);
        onDirtyChange(changed);
        setError("");
    };

    const reset = () => {
        form.resetFields();
        form.setFieldsValue(draftFrom(setting));
        setProvider(setting.provider);
        setDirty(false);
        setError("");
        onDirtyChange(false);
    };

    const save = async () => {
        if (savingRef.current || refreshing) return;
        savingRef.current = true;
        let draft: Draft;
        try {
            const values = await form.validateFields();
            draft = { ...form.getFieldsValue(true), ...values };
        } catch {
            savingRef.current = false;
            return;
        }
        draft = { ...draft, siteKey: draft.siteKey.trim(), secretKey: draft.secretKey.trim(), captchaId: draft.captchaId.trim(), captchaKey: draft.captchaKey.trim() };
        setSaving(true);
        onSavingChange(true);
        setError("");
        try {
            const saved = await updateAdminCaptchaSetting(draft);
            if (saved.provider !== draft.provider || saved.siteKey !== draft.siteKey || saved.captchaId !== draft.captchaId || (saved.provider === "turnstile" && !saved.hasSecretKey) || (saved.provider === "geetest" && !saved.hasCaptchaKey)) {
                throw new Error("服务端返回的人机验证配置与本次保存不一致");
            }
            form.setFieldsValue(draftFrom(saved));
            setDirty(false);
            onDirtyChange(false);
            onSaved(saved);
            await useAuthSettingsStore.getState().load({ maxAgeMs: 0 });
            message.success("人机验证配置已保存");
        } catch (cause) {
            setError(`${cause instanceof Error ? cause.message : "保存失败"}。请重新读取配置后再决定是否保存。`);
        } finally {
            savingRef.current = false;
            setSaving(false);
            onSavingChange(false);
        }
    };

    return (
        <div id="admin-access-captcha" className="admin-settings-anchor">
            <SettingsSectionCard
                className="admin-access-section"
                icon={<ShieldCheck className="size-4" aria-hidden="true" />}
                title="6. 人机验证"
                description="保护登录、注册、微信注册补全，以及登录、注册和找回密码的验证码发送。"
                status={<AdminStatusBadge label={dirty ? "待保存" : providerLabels[setting.provider]} tone={dirty ? "warning" : setting.provider === "none" ? "neutral" : "success"} />}
                footer={
                    <>
                        <span className="admin-access-footer-note">保存后生效 · 同一时间只使用一种验证方式</span>
                        <div className="flex flex-wrap items-center gap-2">
                            <Button icon={<RefreshCw className="size-4" />} disabled={saving || refreshing} onClick={onRefresh}>
                                重新读取
                            </Button>
                            {dirty ? (
                                <Button icon={<RotateCcw className="size-4" />} disabled={saving || refreshing} onClick={reset}>
                                    撤销
                                </Button>
                            ) : null}
                            <Button type="primary" icon={<Save className="size-4" />} disabled={!dirty || refreshing} loading={saving} onClick={() => void save()}>
                                保存人机验证
                            </Button>
                        </div>
                    </>
                }
            >
                {error ? (
                    <div className="admin-access-inline-alert" role="alert">
                        {error}
                    </div>
                ) : null}
                <Form form={form} className="admin-access-form-section" layout="vertical" requiredMark={false} initialValues={draftFrom(setting)} disabled={saving || refreshing} onValuesChange={markDirty}>
                    <Form.Item name="provider" label="验证方式" extra="切换方式会保留已保存的密钥；关闭时不加载验证组件。">
                        <Select<CaptchaProvider> ariaLabel="人机验证方式" options={Object.entries(providerLabels).map(([value, label]) => ({ value, label }))} />
                    </Form.Item>
                    {provider === "geetest" ? (
                        <div className="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
                            <Form.Item name="captchaId" label="验证 ID（captcha_id）" rules={[{ required: true, whitespace: true, message: "请输入极验验证 ID" }]} extra="在极验控制台创建第四代验证应用后获取。">
                                <Input autoComplete="off" maxLength={256} placeholder="极验第四代验证 ID" />
                            </Form.Item>
                            <Form.Item
                                name="captchaKey"
                                label="验证密钥（captcha_key）"
                                rules={[{ required: !setting.hasCaptchaKey, whitespace: true, message: "请输入极验验证密钥" }]}
                                extra={setting.hasCaptchaKey ? "已配置；留空保留原密钥。更换验证 ID 时请同时更新密钥。" : "仅在服务端加密保存，不向浏览器返回密钥原文。"}
                            >
                                <Input.Password autoComplete="new-password" maxLength={512} placeholder={setting.hasCaptchaKey ? "留空保留原密钥" : "极验第四代验证密钥"} />
                            </Form.Item>
                        </div>
                    ) : provider === "turnstile" ? (
                        <div className="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
                            <Form.Item name="siteKey" label="站点密钥（Site key）" rules={[{ required: true, whitespace: true, message: "请输入 Turnstile 站点密钥" }]} extra="可公开的站点标识，用于加载验证组件。">
                                <Input autoComplete="off" maxLength={256} placeholder="Cloudflare Turnstile 站点密钥" />
                            </Form.Item>
                            <Form.Item
                                name="secretKey"
                                label="验证密钥（Secret key）"
                                rules={[{ required: !setting.hasSecretKey, whitespace: true, message: "请输入 Turnstile 验证密钥" }]}
                                extra={setting.hasSecretKey ? "已配置；留空保留原密钥。" : "仅在服务端加密保存，不向浏览器返回密钥原文。"}
                            >
                                <Input.Password autoComplete="new-password" maxLength={512} placeholder={setting.hasSecretKey ? "留空保留原密钥" : "Cloudflare Turnstile 验证密钥"} />
                            </Form.Item>
                        </div>
                    ) : null}
                    {provider === "geetest" ? (
                        <p className="admin-access-footer-note">
                            <a href="https://docs.geetest.com/gt4/quick_integration_guide" target="_blank" rel="noreferrer">
                                查看极验第四代接入文档
                            </a>{" "}
                            · 启用前请在极验控制台完成本站域名配置。
                        </p>
                    ) : null}
                </Form>
            </SettingsSectionCard>
        </div>
    );
}
