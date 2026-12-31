import { App, Button, Checkbox, Form, Input, InputNumber, Select } from "antd";
import { useState } from "react";
import { AdminDrawer } from "../ui/overlays";
import { saveSMSChannel, smsScenes, type SMSChannel, type SMSProvider, type SMSScene, type SMSTemplate } from "@/services/api/sms";

type Fields = { name: string; provider: SMSProvider; enabled: boolean; priority: number; dailyLimit: number; signName: string; appId: string; accessId: string; accessKey: string; scenes: Partial<Record<SMSScene, { id: string; params: string }>> };
export function SMSChannelEditor({ channel, onClose, onSaved }: { channel: SMSChannel | null; onClose: () => void; onSaved: () => void }) {
    const { message } = App.useApp();
    const [busy, setBusy] = useState(false);
    const [form] = Form.useForm<Fields>();
    const provider = Form.useWatch("provider", form) ?? channel?.provider ?? "aliyun";
    const initial = {
        name: "",
        provider: "aliyun",
        enabled: true,
        priority: 10,
        dailyLimit: 100,
        signName: "",
        appId: "",
        ...channel,
        scenes: Object.fromEntries((channel?.templates ?? []).map((t) => [t.purpose, { id: t.templateId, params: t.parameters.map((p) => p.name + "=" + p.value).join(", ") }])),
    };
    const submit = async (v: Fields) => {
        if (busy) return;
        setBusy(true);
        try {
            const templates: SMSTemplate[] = [];
            for (const purpose of Object.keys(smsScenes) as SMSScene[]) {
                const entry = v.scenes?.[purpose];
                if (!entry?.id?.trim()) continue;
                const fields = (entry.params?.trim() || (v.provider === "aliyun" ? "code=code" : "0=code")).split(",");
                const parameters = fields.map((pair, index) => {
                    const match = /^([a-zA-Z0-9_]+)\s*=\s*(code|minutes)$/.exec(pair.trim());
                    if (!match || (v.provider === "tencent" && match[1] !== String(index))) throw new Error(smsScenes[purpose] + "的参数映射无效");
                    return { name: match[1], value: match[2] as "code" | "minutes" };
                });
                templates.push({ purpose, templateId: entry.id.trim(), parameters });
            }
            await saveSMSChannel(channel?.id, {
                name: v.name,
                enabled: v.enabled,
                priority: v.priority,
                dailyLimit: v.dailyLimit,
                provider: v.provider,
                signName: v.signName,
                appId: v.provider === "tencent" ? v.appId : "",
                accessId: v.accessId || "",
                accessKey: v.accessKey || "",
                version: channel?.version ?? 0,
                templates,
            });
            message.success("短信渠道已保存");
            onSaved();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setBusy(false);
        }
    };
    return (
        <AdminDrawer
            open
            title={channel ? "编辑短信渠道" : "新增短信渠道"}
            onClose={() => {
                if (!busy) onClose();
            }}
            width={510}
        >
            <Form form={form} layout="vertical" initialValues={initial} onFinish={submit} disabled={busy}>
                <Form.Item name="provider" label="供应商">
                    <Select
                        disabled={!!channel}
                        options={[
                            { value: "aliyun", label: "阿里云" },
                            { value: "tencent", label: "腾讯云" },
                        ]}
                    />
                </Form.Item>
                <Form.Item name="name" label="渠道名称" rules={[{ required: true }]}>
                    <Input maxLength={80} />
                </Form.Item>
                <Form.Item name="signName" label="已审核的短信签名" rules={[{ required: true }]}>
                    <Input maxLength={80} />
                </Form.Item>
                {provider === "tencent" && (
                    <Form.Item name="appId" label="短信 SDK AppID" rules={[{ required: true }]}>
                        <Input />
                    </Form.Item>
                )}
                <Form.Item name="accessId" label={provider === "aliyun" ? "AccessKey ID" : "SecretId"} rules={[{ required: !channel }]}>
                    <Input autoComplete="off" />
                </Form.Item>
                <Form.Item name="accessKey" label={provider === "aliyun" ? "AccessKey Secret" : "SecretKey"} extra={channel ? "两项凭据同时留空可保留原值。" : undefined} rules={[{ required: !channel }]}>
                    <Input.Password autoComplete="new-password" />
                </Form.Item>
                <div className="grid grid-cols-2 gap-3">
                    <Form.Item name="priority" label="优先级（小值优先）" rules={[{ required: true }]}>
                        <InputNumber min={0} max={1000} precision={0} />
                    </Form.Item>
                    <Form.Item name="dailyLimit" label="每日发送上限" rules={[{ required: true }]}>
                        <InputNumber min={1} max={100000} precision={0} />
                    </Form.Item>
                </div>
                <p>填入需要开放的场景模板。参数取值支持 code（验证码）和 minutes（有效分钟数）。</p>
                {(Object.keys(smsScenes) as SMSScene[]).map((scene) => (
                    <div className="grid grid-cols-1 gap-x-3 sm:grid-cols-2" key={scene}>
                        <Form.Item name={["scenes", scene, "id"]} label={smsScenes[scene] + "模板 ID"}>
                            <Input placeholder="留空表示未配置" />
                        </Form.Item>
                        <Form.Item name={["scenes", scene, "params"]} label={provider === "aliyun" ? "命名参数" : "有序参数"}>
                            <Input placeholder={provider === "aliyun" ? "code=code" : "0=code"} />
                        </Form.Item>
                    </div>
                ))}
                <Form.Item name="enabled" valuePropName="checked">
                    <Checkbox>启用渠道</Checkbox>
                </Form.Item>
                <Button type="primary" htmlType="submit" loading={busy}>
                    保存渠道
                </Button>
            </Form>
        </AdminDrawer>
    );
}
