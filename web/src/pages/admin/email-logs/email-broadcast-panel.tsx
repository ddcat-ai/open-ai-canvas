import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, Input, Progress, Skeleton, Tabs } from "antd";
import type { ColumnsType } from "antd/es/table";
import { ArrowLeft, RefreshCw, Send } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { Select } from "@/components/ui/base/select";
import { createClientUUID } from "@/lib/client-id";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { createAdminEmailBatch, getAdminEmailBatch, listAdminEmailBatches, type EmailBatchDraft, type EmailBatchMode, type EmailBatchRecipient, type EmailBatchSummary } from "@/services/api/email";
import { useUserStore } from "@/stores/use-user-store";
import { AdminDataTable, AdminStatusBadge, AdminTableEmpty, PaginationBar } from "../components/admin-ui";
import { useAdminUserOptions } from "../components/use-admin-user-options";
import { AdminDrawer } from "../ui/overlays";
import { AdminRecordCell, AdminRecordFacts, AdminRecordTime } from "../ui/record";

const modeLabels: Record<EmailBatchMode, string> = { all: "全体用户", emails: "指定邮箱", users: "指定用户" };
const recipientStates = {
    pending: { label: "待发送", tone: "neutral" },
    sending: { label: "发送中", tone: "info" },
    sent: { label: "已投递", tone: "success" },
    failed: { label: "发送失败", tone: "error" },
    unknown: { label: "待核对", tone: "warning" },
} as const;
const activeBatch = (batch: EmailBatchSummary) => batch.counts.pending + batch.counts.sending > 0;
const batchQueryKey = (userId: string) => ["admin-email-batches", userId];
type ComposeValues = Omit<EmailBatchDraft, "idempotencyKey">;

export function EmailBroadcastPanel({ open, onClose }: { open: boolean; onClose: () => void }) {
    const { message } = App.useApp();
    const userId = useUserStore((state) => state.user?.id || "");
    const queryClient = useQueryClient();
    const [tab, setTab] = useState("compose");
    const [page, setPage] = useState(1);
    const [batchId, setBatchId] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const busyRef = useRef(false);
    const submission = useRef({ signature: "", key: "" });
    const [form] = Form.useForm<ComposeValues>();
    const mode = Form.useWatch("mode", form) || "emails";
    useEffect(() => {
        setTab("compose");
        setPage(1);
        setBatchId("");
        setError("");
        submission.current = { signature: "", key: "" };
        form.resetFields();
    }, [userId, form]);
    const query = useQuery({
        queryKey: [...batchQueryKey(userId), page],
        queryFn: ({ signal }) => listAdminEmailBatches(page, signal),
        enabled: open && tab === "history" && !batchId && Boolean(userId),
        refetchInterval: (current) => (current.state.data?.batches.some(activeBatch) ? 3000 : false),
    });

    const send = async (values: ComposeValues) => {
        if (busyRef.current) return;
        const draft: ComposeValues = { mode: values.mode, subject: values.subject.trim(), content: values.content.trim(), ...(values.mode === "emails" ? { emails: values.emails } : values.mode === "users" ? { userIds: values.userIds } : {}) };
        const signature = JSON.stringify(draft);
        if (submission.current.signature !== signature) submission.current = { signature, key: createClientUUID() };
        busyRef.current = true;
        setBusy(true);
        setError("");
        try {
            const session = captureUserSession();
            const batch = await createAdminEmailBatch({ ...draft, idempotencyKey: submission.current.key });
            assertCurrentUserSession(session);
            submission.current = { signature: "", key: "" };
            form.resetFields();
            setBatchId(batch.id);
            setTab("history");
            setPage(1);
            void queryClient.invalidateQueries({ queryKey: batchQueryKey(userId) });
            message.success(`已创建发送任务，共 ${batch.total} 个邮箱`);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "提交失败，请重试");
        } finally {
            busyRef.current = false;
            setBusy(false);
        }
    };

    const columns: ColumnsType<EmailBatchSummary> = [
        {
            title: "邮件",
            render: (_, batch) => (
                <AdminRecordCell
                    primary={batch.subject}
                    secondary={
                        <>
                            <span>
                                {modeLabels[batch.mode]} · {batch.total} 个邮箱
                            </span>
                            <AdminRecordTime value={batch.createdAt} />
                        </>
                    }
                />
            ),
        },
        {
            title: "进度",
            width: 180,
            render: (_, batch) => (
                <AdminRecordCell
                    primary={activeBatch(batch) ? `已处理 ${batch.total - batch.counts.pending - batch.counts.sending} / ${batch.total}` : "已结束"}
                    secondary={`成功 ${batch.counts.sent} · 失败 ${batch.counts.failed} · 待核对 ${batch.counts.unknown}`}
                />
            ),
        },
        {
            title: "操作",
            width: 74,
            render: (_, batch) => (
                <Button size="small" onClick={() => setBatchId(batch.id)} aria-label={`查看群发 ${batch.subject}`}>
                    查看
                </Button>
            ),
        },
    ];

    return (
        <AdminDrawer open={open} onClose={onClose} title="邮件群发" size="large" destroyOnHidden={false} closable={!busy} maskClosable={!busy} keyboard={!busy}>
            <Tabs
                activeKey={tab}
                onChange={(value) => {
                    setTab(value);
                    setBatchId("");
                }}
                items={[
                    {
                        key: "compose",
                        label: "写邮件",
                        disabled: busy,
                        children: (
                            <>
                                <p className="text-body-sm text-muted-foreground">使用已保存的邮件服务逐封发送，收件人互相不可见。任务提交后可关闭页面。</p>
                                {error ? <Alert showIcon type="error" title="提交未完成，请核对后重试" description={error} className="mb-4" /> : null}
                                <Form form={form} layout="vertical" initialValues={{ mode: "emails", userIds: [] }} disabled={busy} onFinish={(values) => void send(values)} onValuesChange={() => setError("")}>
                                    <Form.Item name="mode" label="发送给" rules={[{ required: true }]}>
                                        <Select options={Object.entries(modeLabels).map(([value, label]) => ({ value, label }))} ariaLabel="收件人范围" />
                                    </Form.Item>
                                    {mode === "all" ? (
                                        <p role="note" className="mb-4 text-body-sm text-muted-foreground">
                                            发送给所有填写了有效邮箱的用户，重复邮箱只发一封；没有有效邮箱的用户会跳过。
                                        </p>
                                    ) : mode === "emails" ? (
                                        <Form.Item name="emails" label="收件邮箱" extra="一行一个邮箱，重复地址会自动去重，最多 10,000 个。" rules={[{ required: true, whitespace: true, message: "请填写收件邮箱" }]}>
                                            <Input.TextArea rows={5} maxLength={2000000} placeholder={"reader@example.com\ncreator@example.com"} />
                                        </Form.Item>
                                    ) : (
                                        <Form.Item name="userIds" label="收件用户" extra="可搜索用户名、昵称或邮箱并多选。没有有效邮箱的用户会跳过。" rules={[{ required: true, type: "array", min: 1, max: 10000, message: "请选择 1 至 10,000 个用户" }]}>
                                            <RecipientUsers disabled={busy} />
                                        </Form.Item>
                                    )}
                                    <Form.Item
                                        name="subject"
                                        label="邮件主题"
                                        rules={[
                                            { required: true, whitespace: true, message: "请填写邮件主题" },
                                            { max: 200, message: "主题最多 200 字" },
                                        ]}
                                    >
                                        <Input maxLength={200} showCount aria-label="邮件主题" />
                                    </Form.Item>
                                    <Form.Item
                                        name="content"
                                        label="邮件内容"
                                        extra="按输入的文字和换行发送。"
                                        rules={[
                                            { required: true, whitespace: true, message: "请填写邮件内容" },
                                            { max: 20000, message: "内容最多 20,000 字" },
                                        ]}
                                    >
                                        <Input.TextArea rows={9} maxLength={20000} showCount aria-label="邮件内容" />
                                    </Form.Item>
                                    <div className="flex flex-wrap items-center gap-3">
                                        <Button type="primary" htmlType="submit" icon={<Send className="size-4" />} loading={busy}>
                                            {mode === "all" ? "发送给全体用户" : "发送邮件"}
                                        </Button>
                                        <span className="text-body-sm text-muted-foreground">可在“群发记录”查看发送结果。</span>
                                    </div>
                                </Form>
                            </>
                        ),
                    },
                    {
                        key: "history",
                        label: "群发记录",
                        disabled: busy,
                        children: batchId ? (
                            <EmailBatchDetails key={`${userId}:${batchId}`} batchId={batchId} userId={userId} active={open && tab === "history"} onBack={() => setBatchId("")} />
                        ) : (
                            <>
                                {query.isError ? <Alert type="error" showIcon title="群发记录读取失败" description={query.error.message} action={<Button onClick={() => void query.refetch()}>重试</Button>} /> : null}
                                <AdminDataTable<EmailBatchSummary>
                                    toolbar={
                                        <Button icon={<RefreshCw className="size-4" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                                            刷新
                                        </Button>
                                    }
                                    table={{ rowKey: "id", dataSource: query.data?.batches || [], columns, pagination: false, loading: query.isLoading, scroll: { x: 520 }, size: "small" }}
                                    empty={<AdminTableEmpty title={query.isError ? "记录暂时无法读取" : "暂无群发记录"} description={query.isError ? "请重试。" : "发送邮件后，可在这里查看任务进度和每个邮箱的结果。"} />}
                                    footer={<PaginationBar alwaysShow current={page} pageSize={20} pageSizeOptions={[20]} total={query.data?.total || 0} onChange={setPage} />}
                                />
                            </>
                        ),
                    },
                ]}
            />
        </AdminDrawer>
    );
}

function RecipientUsers({ value = [], onChange, disabled }: { value?: string[]; onChange?: (ids: string[]) => void; disabled: boolean }) {
    const users = useAdminUserOptions(value);
    return (
        <Select
            mode="multiple"
            showSearch
            allowClear
            disabled={disabled}
            value={value}
            onChange={onChange}
            filterOption={false}
            loading={users.searching}
            onSearch={users.onSearch}
            options={users.options}
            placeholder="搜索用户名、昵称或邮箱"
            ariaLabel="收件用户"
            className="w-full"
        />
    );
}

function EmailBatchDetails({ batchId, userId, active, onBack }: { batchId: string; userId: string; active: boolean; onBack: () => void }) {
    const [page, setPage] = useState(1);
    const query = useQuery({
        queryKey: [...batchQueryKey(userId), "detail", batchId, page],
        queryFn: ({ signal }) => getAdminEmailBatch(batchId, page, signal),
        enabled: active && Boolean(userId),
        refetchInterval: (current) => (current.state.data && activeBatch(current.state.data.batch) ? 3000 : false),
    });
    const batch = query.data?.batch;
    const columns: ColumnsType<EmailBatchRecipient> = [
        { title: "收件邮箱", dataIndex: "email", ellipsis: true },
        { title: "结果", width: 104, render: (_, row) => <AdminStatusBadge {...recipientStates[row.status]} /> },
        { title: "说明", dataIndex: "reason", render: (value) => value || "—" },
    ];
    return (
        <div className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-2">
                <Button icon={<ArrowLeft className="size-4" />} onClick={onBack}>
                    返回记录
                </Button>
                <Button icon={<RefreshCw className="size-4" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                    刷新
                </Button>
            </div>
            {query.isError ? <Alert showIcon type="error" title="发送进度读取失败" description={query.error.message} /> : null}
            {query.isLoading ? (
                <Skeleton active paragraph={{ rows: 4 }} />
            ) : batch ? (
                <>
                    <AdminRecordFacts
                        title={batch.subject}
                        entries={[
                            ["收件范围", modeLabels[batch.mode]],
                            ["收件邮箱", `${batch.total} 个`],
                            ["跳过用户", `${batch.skipped} 个（未填写有效邮箱）`],
                            ["创建时间", <AdminRecordTime value={batch.createdAt} />],
                        ]}
                    />
                    <div role="status" aria-live="polite">
                        <p className="text-body-sm">
                            已处理 {batch.total - batch.counts.pending - batch.counts.sending} / {batch.total} · 成功 {batch.counts.sent} · 失败 {batch.counts.failed} · 待核对 {batch.counts.unknown}
                        </p>
                        <Progress percent={batch.total ? Math.round(((batch.total - batch.counts.pending - batch.counts.sending) / batch.total) * 100) : 100} status={activeBatch(batch) ? "active" : "normal"} />
                    </div>
                    {batch.counts.unknown > 0 ? <Alert type="warning" showIcon title="部分邮件的投递结果待核对" description="邮件服务未返回明确结果，系统不会自动重发。请先核对邮件服务的发送记录。" /> : null}
                    <details>
                        <summary className="cursor-pointer text-body-sm">查看邮件正文</summary>
                        <p className="mt-3 whitespace-pre-wrap break-words text-body-sm">{batch.content}</p>
                    </details>
                    <AdminDataTable<EmailBatchRecipient>
                        table={{ rowKey: "id", dataSource: query.data?.recipients || [], columns, pagination: false, scroll: { x: 480 }, size: "small" }}
                        empty={<AdminTableEmpty title="暂无收件记录" />}
                        footer={<PaginationBar alwaysShow current={page} pageSize={20} pageSizeOptions={[20]} total={query.data?.total || 0} onChange={setPage} />}
                    />
                </>
            ) : null}
        </div>
    );
}
