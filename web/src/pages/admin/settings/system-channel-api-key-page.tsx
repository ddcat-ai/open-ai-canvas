import { App, Button, Form, Input, InputNumber, Select, Space, Typography } from "antd";
import { Copy, KeyRound, Plus, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

import {
    listAdminSystemChannelApiKeys,
    issueAdminSystemChannelApiKey,
    revokeAdminSystemChannelApiKey,
    setAdminSystemChannelApiKeyAuthEnabled,
    setAdminSystemChannelApiKeyChannelEnabled,
    type AdminSystemChannelApiKey,
    type AdminSystemChannelApiKeyList,
} from "@/services/api/auth";
import { useAdminContext } from "../admin-context";
import { AdminPageFrame } from "../components/admin-shell";
import { AdminStatusBadge } from "../components/admin-ui";
import { Switch } from "../ui/controls";
import { AdminDrawer, AdminModal } from "../ui/overlays";

type IssueFormValues = {
    userId: string;
    label?: string;
    channels?: string[];
    rateLimitPerMinute?: number;
};

function formatTime(value?: string) {
    if (!value) return "—";
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return value;
    return parsed.toLocaleString("zh-CN");
}

export default function SystemChannelApiKeyPage() {
    const { message, modal } = App.useApp();
    const { references } = useAdminContext();
    const [data, setData] = useState<AdminSystemChannelApiKeyList | null>(null);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [issueOpen, setIssueOpen] = useState(false);
    const [issuing, setIssuing] = useState(false);
    const [issuedKey, setIssuedKey] = useState("");
    const [detailKey, setDetailKey] = useState("");
    const [form] = Form.useForm<IssueFormValues>();

    const load = useCallback(async () => {
        setLoading(true);
        try {
            setData(await listAdminSystemChannelApiKeys());
            setLoadError("");
        } catch (error) {
            setLoadError(error instanceof Error ? error.message : "读取渠道 API Key 失败");
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        void load();
    }, [load]);

    const toggleAuth = async (enabled: boolean) => {
        try {
            await setAdminSystemChannelApiKeyAuthEnabled(enabled);
            message.success(enabled ? "已开启 API Key 通道总开关" : "已关闭 API Key 通道总开关");
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调整通道总开关失败");
        }
    };

    const toggleChannel = async (channelId: string, enabled: boolean) => {
        try {
            await setAdminSystemChannelApiKeyChannelEnabled(channelId, enabled);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调整渠道开关失败");
        }
    };

    const submitIssue = async () => {
        const values = await form.validateFields();
        setIssuing(true);
        try {
            const issued = await issueAdminSystemChannelApiKey({
                userId: values.userId,
                label: values.label ?? "",
                channels: values.channels ?? [],
                rateLimitPerMinute: values.rateLimitPerMinute ?? 0,
            });
            setIssueOpen(false);
            form.resetFields();
            // 明文只在这一次显示：不写任何持久存储，关闭弹窗后不再保留。
            setIssuedKey(issued.key);
            await load();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "签发渠道 API Key 失败");
        } finally {
            setIssuing(false);
        }
    };

    const revoke = (item: AdminSystemChannelApiKey) => {
        modal.confirm({
            title: "吊销这把渠道 API Key？",
            content: `吊销后使用该 Key 的请求会立刻失败，且无法恢复。归属用户：${item.userId}。`,
            okText: "确认吊销",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                try {
                    await revokeAdminSystemChannelApiKey(item.id);
                    message.success("已吊销该渠道 API Key");
                    await load();
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "吊销渠道 API Key 失败");
                }
            },
        });
    };

    const copyIssuedKey = async () => {
        try {
            await navigator.clipboard.writeText(issuedKey);
            message.success("已复制明文 Key");
        } catch {
            message.error("复制失败，请手动选择文本复制");
        }
    };

    const userName = (userId: string) => {
        const user = references.users.find((item) => item.id === userId);
        if (!user) return userId || "—";
        return user.displayName || user.username || userId;
    };

    const channelName = (channelId: string) => {
        const channel = references.channels.find((item) => item.id === channelId);
        return channel ? channel.name || channelId : channelId;
    };

    const authOn = Boolean(data?.enabled);
    const keys = data?.keys ?? [];
    const detail = keys.find((item) => item.id === detailKey);

    return (
        <AdminPageFrame
            title="渠道 API Key"
            description="为系统渠道签发调用凭据：明文只在签发时显示一次，服务端只保存哈希。"
            actions={
                <Space>
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => void load()}>
                        刷新
                    </Button>
                    <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setIssueOpen(true)}>
                        签发 API Key
                    </Button>
                </Space>
            }
        >
            <div className="flex flex-col gap-3">
                {loadError ? <Typography.Text type="danger">{loadError}</Typography.Text> : null}

                <p className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                    <span className="font-semibold" style={{ color: "var(--admin-text)" }}>
                        {keys.length}
                    </span>
                    {" 把 Key"}
                    {authOn ? " · 通道已开启" : " · 通道已关闭"}
                </p>

                {/* 通道开关：总开关是闸门，单独一行说清；渠道位收成紧凑清单。 */}
                <div className="overflow-hidden" style={{ border: "1px solid var(--admin-border)", borderRadius: "var(--admin-radius-lg)", background: "var(--admin-surface)" }}>
                    <div className="flex items-center gap-3 px-3.5 py-2.5">
                        <span className="size-1.5 shrink-0 rounded-full" style={{ background: authOn ? "var(--admin-status-success)" : "var(--admin-text-muted)" }} aria-hidden="true" />
                        <span className="flex min-w-0 flex-col">
                            <span className="font-semibold" style={{ color: "var(--admin-text)" }}>
                                API Key 通道
                            </span>
                            <span className="truncate text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                {authOn ? "已开启 · Bearer 凭据现在会生效（仍需对应的渠道位也打开）" : "已关闭 · 关闭时任何 Bearer 凭据都不生效"}
                            </span>
                        </span>
                        <span className="flex-1" />
                        <Switch aria-label="API Key 通道总开关" checked={authOn} disabled={loading} onChange={(checked) => void toggleAuth(checked)} />
                    </div>
                    {references.channels.map((channel, index) => (
                        <div key={channel.id} className="flex items-center gap-3 px-3.5 py-2" style={index > 0 ? { borderTop: "1px solid var(--admin-divider)" } : { borderTop: "1px solid var(--admin-divider)" }}>
                            <span className="flex min-w-0 flex-col">
                                <span className="truncate font-semibold" style={{ color: "var(--admin-text)" }}>
                                    {channel.name || channel.id}
                                </span>
                                <span className="truncate font-mono text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                    {channel.id}
                                </span>
                            </span>
                            <span className="flex-1" />
                            <Switch aria-label={`渠道 ${channel.name || channel.id} 的 API Key 开关`} checked={Boolean(data?.channelEnabled?.[channel.id])} disabled={loading} onChange={(checked) => void toggleChannel(channel.id, checked)} />
                        </div>
                    ))}
                </div>

                {/* Key 清单：只留标签与状态，明细进抽屉——一屏放得下，窄屏也不横向滚。 */}
                {keys.length > 0 ? (
                    <div className="overflow-hidden" style={{ border: "1px solid var(--admin-border)", borderRadius: "var(--admin-radius-lg)", background: "var(--admin-surface)" }}>
                        {keys.map((item, index) => (
                            <div key={item.id} className="flex items-center gap-3 px-3.5 py-2.5" style={index > 0 ? { borderTop: "1px solid var(--admin-divider)" } : undefined}>
                                <button type="button" onClick={() => setDetailKey(item.id)} className="flex min-w-0 flex-1 items-center gap-2.5 text-left">
                                    <span className="flex size-6 shrink-0 items-center justify-center rounded" style={{ background: "var(--admin-surface-2)", color: "var(--admin-text-secondary)" }}>
                                        <KeyRound className="size-3.5" aria-hidden="true" />
                                    </span>
                                    <span className="flex min-w-0 flex-col">
                                        <span className="truncate font-semibold" style={{ color: "var(--admin-text)" }}>
                                            {item.label || "未命名"}
                                        </span>
                                        <span className="truncate text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                            {userName(item.userId)} · {item.channels.length ? item.channels.map(channelName).join("、") : "跟随渠道开关"}
                                        </span>
                                    </span>
                                </button>
                                <AdminStatusBadge label={item.enabled ? "可用" : "已吊销"} tone={item.enabled ? "success" : "neutral"} />
                                <Button size="small" onClick={() => setDetailKey(item.id)}>
                                    详情
                                </Button>
                            </div>
                        ))}
                    </div>
                ) : (
                    <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        {loading ? "正在读取 Key 清单…" : "还没有签发过 Key。"}
                    </p>
                )}
            </div>

            {/* 明细进抽屉：页面不滚、不动。 */}
            <AdminDrawer open={Boolean(detail)} title={detail ? detail.label || "未命名" : "渠道 API Key"} onClose={() => setDetailKey("")}>
                {detail ? (
                    <div className="flex flex-col gap-4">
                        <div className="flex items-center gap-2">
                            <AdminStatusBadge label={detail.enabled ? "可用" : "已吊销"} tone={detail.enabled ? "success" : "neutral"} />
                            <span className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                服务端只保存哈希，列表里没有明文
                            </span>
                        </div>
                        <dl className="flex flex-col gap-2 text-xs">
                            {[
                                ["归属用户", userName(detail.userId)],
                                ["绑定渠道", detail.channels.length ? detail.channels.map(channelName).join("、") : "跟随渠道开关"],
                                ["频次上限", detail.rateLimitPerMinute > 0 ? `${detail.rateLimitPerMinute} 次/分钟` : "跟随账号统一限流"],
                                ["签发时间", formatTime(detail.createdAt)],
                                ["最近使用", formatTime(detail.lastUsedAt)],
                                ["Key 标识", detail.id],
                            ].map(([label, value]) => (
                                <div key={label} className="flex items-baseline gap-3">
                                    <dt className="w-20 shrink-0" style={{ color: "var(--admin-text-muted)" }}>
                                        {label}
                                    </dt>
                                    <dd className="min-w-0 break-all" style={{ color: "var(--admin-text-secondary)" }}>
                                        {value}
                                    </dd>
                                </div>
                            ))}
                        </dl>
                        <div className="flex justify-end gap-2">
                            {detail.enabled ? (
                                <Button danger onClick={() => revoke(detail)}>
                                    吊销这把 Key
                                </Button>
                            ) : null}
                            <Button onClick={() => setDetailKey("")}>关闭</Button>
                        </div>
                    </div>
                ) : null}
            </AdminDrawer>

            <AdminModal title="签发渠道 API Key" open={issueOpen} onCancel={() => setIssueOpen(false)} onOk={() => void submitIssue()} confirmLoading={issuing} okText="签发" cancelText="取消" destroyOnHidden>
                <Form form={form} layout="vertical" className="pt-2">
                    <Form.Item name="userId" label="归属用户" rules={[{ required: true, message: "请选择归属用户" }]}>
                        <Select showSearch optionFilterProp="label" placeholder="选择这把 Key 归属的账号" options={references.users.map((user) => ({ value: user.id, label: user.displayName || user.username || user.id }))} />
                    </Form.Item>
                    <Form.Item name="label" label="标签">
                        <Input placeholder="例如：运营侧调用" maxLength={60} />
                    </Form.Item>
                    <Form.Item name="channels" label="绑定渠道" extra="留空表示跟随渠道开关；选定后这把 Key 只能在这些渠道上使用。">
                        <Select mode="multiple" allowClear placeholder="选择可用的系统渠道" options={references.channels.map((channel) => ({ value: channel.id, label: channel.name || channel.id }))} />
                    </Form.Item>
                    <Form.Item name="rateLimitPerMinute" label="调用频次上限（次/分钟）" extra="留空或 0 表示沿用账号维度的统一限流。">
                        <InputNumber min={0} max={10000} precision={0} className="w-full" />
                    </Form.Item>
                </Form>
            </AdminModal>

            <AdminModal title="API Key 已签发" open={Boolean(issuedKey)} onCancel={() => setIssuedKey("")} onOk={() => setIssuedKey("")} okText="我已保存" cancelButtonProps={{ style: { display: "none" } }} destroyOnHidden>
                <div className="flex flex-col gap-3 pt-2">
                    <Typography.Text type="secondary">明文只在这一次显示，关闭后无法再次查看。服务端只保存哈希。</Typography.Text>
                    <Typography.Paragraph copyable={{ text: issuedKey, tooltips: ["复制明文 Key", "已复制"] }} className="!mb-0">
                        <code className="break-all">{issuedKey}</code>
                    </Typography.Paragraph>
                    <Button icon={<Copy className="size-4" />} onClick={() => void copyIssuedKey()}>
                        复制明文
                    </Button>
                </div>
            </AdminModal>
        </AdminPageFrame>
    );
}
