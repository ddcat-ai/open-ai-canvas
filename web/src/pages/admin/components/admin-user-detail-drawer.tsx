import { useEffect, useState } from "react";
import { App, Button, Progress, Skeleton, Tabs } from "antd";
import { AdminDrawer } from "@/pages/admin/ui/overlays";
import { AdminFieldTag, AdminRecordFacts, AdminRecordTime } from "../ui/record";
import { ChevronLeft, ChevronRight, Trash2 } from "lucide-react";

import { formatCredits } from "@/constant/credits";
import { IconButton } from "@/pages/admin/ui/controls";
import { AdminDataTable, AdminEmpty, AdminStatusBadge, AdminTableEmpty, PaginationBar, type AdminStatusTone } from "./admin-ui";
import { AdminUserStoragePanel } from "./admin-user-storage-panel";
import { clearAdminUserAgentHistory, getAdminUserDetail, listAdminUserAuditEvents, listAdminUserLedger, listAdminUserTasks, type AdminAuditEvent, type AdminUserDetail, type AdminUserTask } from "@/services/api/admin-users";
import type { CreditLedgerEntry } from "@/services/api/wallet";

export function AdminUserDetailDrawer({ userId, onClose, previousUserId, nextUserId, onNavigate }: { userId: string | null; onClose: () => void; previousUserId?: string; nextUserId?: string; onNavigate?: (userId: string) => void }) {
    const { message, modal } = App.useApp();
    const [historyRevision, setHistoryRevision] = useState(0);
    const [detail, setDetail] = useState<AdminUserDetail | null>(null);
    const [ledger, setLedger] = useState<CreditLedgerEntry[]>([]);
    const [tasks, setTasks] = useState<AdminUserTask[]>([]);
    const [events, setEvents] = useState<AdminAuditEvent[]>([]);
    const [loading, setLoading] = useState(false);
    const [ledgerPage, setLedgerPage] = useState(1);
    const [ledgerTotal, setLedgerTotal] = useState(0);
    const [taskPage, setTaskPage] = useState(1);
    const [taskTotal, setTaskTotal] = useState(0);
    const [auditPage, setAuditPage] = useState(1);
    const [auditTotal, setAuditTotal] = useState(0);

    useEffect(() => {
        if (!userId) return;
        let active = true;
        setLoading(true);
        setDetail(null);
        setLedgerPage(1);
        setTaskPage(1);
        setAuditPage(1);
        void getAdminUserDetail(userId)
            .then((nextDetail) => {
                if (active) setDetail(nextDetail);
            })
            .catch((error) => active && message.error(error instanceof Error ? error.message : "读取用户详情失败"))
            .finally(() => active && setLoading(false));
        return () => {
            active = false;
        };
    }, [historyRevision, message, userId]);

    useEffect(() => {
        if (!userId) return;
        let active = true;
        void listAdminUserLedger(userId, { page: ledgerPage, pageSize: 20 })
            .then((result) => {
                if (active) {
                    setLedger(result.entries);
                    setLedgerTotal(result.total);
                }
            })
            .catch((error) => active && message.error(error instanceof Error ? error.message : "读取积分流水失败"));
        return () => {
            active = false;
        };
    }, [ledgerPage, message, userId]);
    useEffect(() => {
        if (!userId) return;
        let active = true;
        void listAdminUserTasks(userId, { page: taskPage, pageSize: 20 })
            .then((result) => {
                if (active) {
                    setTasks(result.tasks);
                    setTaskTotal(result.total);
                }
            })
            .catch((error) => active && message.error(error instanceof Error ? error.message : "读取任务记录失败"));
        return () => {
            active = false;
        };
    }, [message, taskPage, userId]);
    useEffect(() => {
        if (!userId) return;
        let active = true;
        void listAdminUserAuditEvents(userId, { page: auditPage, pageSize: 20 })
            .then((result) => {
                if (active) {
                    setEvents(result.events);
                    setAuditTotal(result.total);
                }
            })
            .catch((error) => active && message.error(error instanceof Error ? error.message : "读取管理操作失败"));
        return () => {
            active = false;
        };
    }, [auditPage, historyRevision, message, userId]);

    function confirmClearHistory(target: AdminUserDetail) {
        modal.confirm({
            title: `清理 @${target.user.username} 的全部 Agent 历史？`,
            content: "所有 Agent 会话、消息、事件和撤销快照都将永久删除。已有画布、素材、任务和账务记录保留。若要保留历史，请改为调高运行时策略中的 Agent 历史容量。",
            okText: "永久清理",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                try {
                    const { freedBytes } = await clearAdminUserAgentHistory(target.user.id);
                    message.success(`已清理 @${target.user.username} 的 Agent 历史，释放 ${(freedBytes / 1024 ** 2).toFixed(2)} MiB`);
                    setHistoryRevision((revision) => revision + 1);
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "清理 Agent 历史失败");
                    throw error;
                }
            },
        });
    }

    return (
        <AdminDrawer
            detail
            title={detail ? `${detail.user.displayName || detail.user.username} · 用户详情` : "用户详情"}
            open={Boolean(userId)}
            onClose={onClose}
            extra={
                onNavigate ? (
                    <div className="flex items-center gap-1">
                        <IconButton size="sm" variant="ghost" aria-label="上一条用户" disabled={!previousUserId} icon={ChevronLeft} onClick={() => previousUserId && onNavigate(previousUserId)} />
                        <IconButton size="sm" variant="ghost" aria-label="下一条用户" disabled={!nextUserId} icon={ChevronRight} onClick={() => nextUserId && onNavigate(nextUserId)} />
                    </div>
                ) : null
            }
        >
            {loading && !detail ? (
                <Skeleton active paragraph={{ rows: 10 }} />
            ) : detail ? (
                <Tabs
                    items={[
                        {
                            key: "overview",
                            label: "账号概览",
                            children: (
                                <div className="admin-record-layout">
                                    <div className="space-y-6">
                                        <AdminRecordFacts
                                            title="账号资料"
                                            entries={[
                                                ["用户名", `@${detail.user.username}`],
                                                ["邮箱", detail.user.email || "未填写"],
                                                ["角色", <AdminFieldTag>{detail.user.role === "admin" ? "管理员" : "普通用户"}</AdminFieldTag>],
                                                ["状态", <AdminStatusBadge label={detail.user.status === "active" ? "启用" : "停用"} tone={detail.user.status === "active" ? "success" : "neutral"} />],
                                                ["注册时间", formatTime(detail.user.createdAt)],
                                                ["最后登录", detail.user.lastLoginAt ? formatTime(detail.user.lastLoginAt) : "从未登录"],
                                            ]}
                                        />
                                        <AdminRecordFacts
                                            title="积分账户"
                                            entries={[
                                                ["通用可用积分", formatCredits(detail.account.availableMicrocredits)],
                                                ...((detail.account.imageAvailableMicrocredits || 0) > 0 ? [["仅限图片积分", formatCredits(detail.account.imageAvailableMicrocredits || 0)] as const] : []),
                                                ...((detail.account.videoAvailableMicrocredits || 0) > 0 ? [["仅限视频积分", formatCredits(detail.account.videoAvailableMicrocredits || 0)] as const] : []),
                                                ["冻结积分", formatCredits(detail.account.reservedMicrocredits + (detail.account.imageReservedMicrocredits || 0) + (detail.account.videoReservedMicrocredits || 0))],
                                                ["累计充值积分", formatCredits(detail.counts.rechargeMicrocredits)],
                                                ["累计签到积分", formatCredits(detail.counts.checkinMicrocredits)],
                                            ]}
                                        />
                                    </div>
                                    <div className="space-y-6">
                                        <section className="admin-record-section">
                                            <h2>账号活动</h2>
                                            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                                                {Object.entries({ 积分流水: detail.counts.ledgerEntries, 生成任务: detail.counts.tasks, 上游请求: detail.counts.apiCalls, 管理操作: detail.counts.auditEvents }).map(([label, value]) => (
                                                    <div key={label} className="rounded-md border border-border p-3">
                                                        <div className="text-xs text-foreground/50">{label}</div>
                                                        <div className="mt-1 text-xl font-semibold tabular-nums">{value}</div>
                                                    </div>
                                                ))}
                                            </div>
                                        </section>
                                        <section className="admin-record-section">
                                            <h2>资源与配额占用</h2>
                                            <div className="grid gap-x-6 gap-y-4 sm:grid-cols-2">
                                                {quotaUsageItems(detail).map((item) => (
                                                    <div key={item.label}>
                                                        <div className="mb-1 flex items-center justify-between gap-3 text-xs">
                                                            <span className="text-foreground/60">{item.label}</span>
                                                            <span className="shrink-0 tabular-nums text-foreground/75">{item.display}</span>
                                                        </div>
                                                        <Progress percent={Math.min(100, item.limit > 0 ? Math.round((item.value / item.limit) * 100) : 0)} size="small" showInfo={false} status={item.value >= item.limit ? "exception" : "normal"} />
                                                        {item.agentHistory && item.value > 0 ? (
                                                            <Button danger size="small" icon={<Trash2 size={14} />} onClick={() => confirmClearHistory(detail)}>
                                                                清理 Agent 历史
                                                            </Button>
                                                        ) : null}
                                                    </div>
                                                ))}
                                            </div>
                                        </section>
                                    </div>
                                </div>
                            ),
                        },
                        {
                            key: "storage",
                            label: "存储空间",
                            children: <AdminUserStoragePanel userId={detail.user.id} />,
                        },
                        {
                            key: "ledger",
                            label: `积分流水 ${detail.counts.ledgerEntries}`,
                            children: (
                                <AdminDataTable
                                    table={{
                                        rowKey: "id",
                                        size: "small",
                                        dataSource: ledger,
                                        pagination: false,
                                        columns: [
                                            { title: "时间", dataIndex: "createdAt", width: 130, render: (value: string) => <AdminRecordTime value={value} /> },
                                            { title: "类型", dataIndex: "type", width: 130, render: (value: string) => <AdminFieldTag>{value}</AdminFieldTag> },
                                            { title: "变化", dataIndex: "amountMicrocredits", width: 120, align: "right", render: (value) => formatCredits(value) },
                                            { title: "说明", dataIndex: "note", ellipsis: true },
                                        ],
                                        scroll: { x: 720 },
                                    }}
                                    empty={<AdminTableEmpty />}
                                    footer={<PaginationBar alwaysShow current={ledgerPage} pageSize={20} total={ledgerTotal} onChange={(page) => setLedgerPage(page)} pageSizeOptions={[20]} />}
                                />
                            ),
                        },
                        {
                            key: "tasks",
                            label: `生成任务 ${detail.counts.tasks}`,
                            children: (
                                <AdminDataTable
                                    table={{
                                        rowKey: "id",
                                        size: "small",
                                        dataSource: tasks,
                                        pagination: false,
                                        columns: [
                                            { title: "时间", dataIndex: "createdAt", width: 130, render: (value: string) => <AdminRecordTime value={value} /> },
                                            { title: "类型", dataIndex: "type", width: 150, render: (value: string) => <AdminFieldTag>{value}</AdminFieldTag> },
                                            { title: "模型", dataIndex: "model", width: 180, ellipsis: true },
                                            { title: "状态", dataIndex: "status", width: 100, render: (value) => <AdminStatusBadge label={value || "未知"} tone={taskStatusTone(value)} /> },
                                            { title: "阶段", dataIndex: "stage", ellipsis: true },
                                        ],
                                        scroll: { x: 820 },
                                    }}
                                    empty={<AdminTableEmpty />}
                                    footer={<PaginationBar alwaysShow current={taskPage} pageSize={20} total={taskTotal} onChange={(page) => setTaskPage(page)} pageSizeOptions={[20]} />}
                                />
                            ),
                        },
                        {
                            key: "audit",
                            label: `管理操作 ${detail.counts.auditEvents}`,
                            children: (
                                <AdminDataTable
                                    table={{
                                        rowKey: "id",
                                        size: "small",
                                        dataSource: events,
                                        pagination: false,
                                        columns: [
                                            { title: "时间", dataIndex: "createdAt", width: 130, render: (value: string) => <AdminRecordTime value={value} /> },
                                            { title: "管理员", dataIndex: "actorUserId", width: 160, ellipsis: true },
                                            { title: "动作", dataIndex: "action", width: 160, render: (value: string) => <AdminFieldTag>{value}</AdminFieldTag> },
                                            { title: "摘要", dataIndex: "summary", ellipsis: true },
                                        ],
                                        scroll: { x: 720 },
                                    }}
                                    empty={<AdminTableEmpty />}
                                    footer={<PaginationBar alwaysShow current={auditPage} pageSize={20} total={auditTotal} onChange={(page) => setAuditPage(page)} pageSizeOptions={[20]} />}
                                />
                            ),
                        },
                    ]}
                />
            ) : (
                <AdminEmpty size="compact" title="没有用户详情" />
            )}
        </AdminDrawer>
    );
}

function formatTime(value?: string) {
    return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "--";
}

function taskStatusTone(value?: string): AdminStatusTone {
    const normalized = String(value || "").toLowerCase();
    if (["completed", "succeeded", "success", "done"].includes(normalized)) return "success";
    if (["failed", "error", "cancelled", "canceled"].includes(normalized)) return "error";
    if (["running", "processing", "pending", "queued"].includes(normalized)) return "warning";
    return "neutral";
}

function quotaUsageItems(detail: AdminUserDetail) {
    const structuredBytes = detail.storageUsage.assetBytes + detail.storageUsage.canvasBytes;
    const bytes = (value: number) => (value >= 1024 ** 3 ? `${(value / 1024 ** 3).toFixed(2)} GB` : `${(value / 1024 ** 2).toFixed(1)} MB`);
    const number = (value: number) => new Intl.NumberFormat("zh-CN").format(value);
    return [
        // 有效容量包含已购扩容；旧响应缺少 storageCapacity 时退回全局基础容量。
        {
            label: detail.storageCapacity?.readOnly ? "资源与附件（只读）" : detail.storageCapacity?.overLimit ? "资源与附件（超额宽限期）" : "资源与附件",
            value: detail.storedFileBytes,
            limit: detail.storageCapacity?.totalBytes ?? detail.quota.storedFileGB * 1024 ** 3,
            display: `${bytes(detail.storedFileBytes)} / ${bytes(detail.storageCapacity?.totalBytes ?? detail.quota.storedFileGB * 1024 ** 3)}`,
        },
        { label: "今日上传（UTC）", value: detail.dailyUploadBytes, limit: detail.quota.dailyUploadMB * 1024 ** 2, display: `${bytes(detail.dailyUploadBytes)} / ${detail.quota.dailyUploadMB} MB` },
        { label: "画布与素材数据", value: structuredBytes, limit: detail.quota.structuredDataMB * 1024 ** 2, display: `${bytes(structuredBytes)} / ${detail.quota.structuredDataMB} MB` },
        { label: "任务与请求日志数据", value: detail.storageUsage.taskBytes, limit: detail.quota.taskDataGB * 1024 ** 3, display: `${bytes(detail.storageUsage.taskBytes)} / ${detail.quota.taskDataGB} GB` },
        {
            agentHistory: true,
            label: "Agent 会话与撤销历史",
            value: detail.storageUsage.agentBytes,
            limit: detail.storageUsage.agentLimitBytes,
            display: `${(detail.storageUsage.agentBytes / 1024 ** 2).toFixed(2)} / ${detail.storageUsage.agentLimitBytes / 1024 ** 2} MiB`,
        },
        { label: "MCP 配额占用", value: detail.storageUsage.mcpBytes, limit: detail.storageUsage.mcpLimitBytes, display: `${bytes(detail.storageUsage.mcpBytes)} / ${bytes(detail.storageUsage.mcpLimitBytes)}` },
        { label: "素材数量", value: detail.storageUsage.assetCount, limit: detail.quota.assetCount, display: `${number(detail.storageUsage.assetCount)} / ${number(detail.quota.assetCount)}` },
        { label: "画布数量", value: detail.storageUsage.canvasCount, limit: detail.quota.canvasCount, display: `${number(detail.storageUsage.canvasCount)} / ${number(detail.quota.canvasCount)}` },
        { label: "任务历史数量", value: detail.storageUsage.taskCount, limit: detail.quota.taskCount, display: `${number(detail.storageUsage.taskCount)} / ${number(detail.quota.taskCount)}` },
        { label: "上游请求日志数量", value: detail.storageUsage.apiCallCount, limit: detail.quota.apiCallLogCount, display: `${number(detail.storageUsage.apiCallCount)} / ${number(detail.quota.apiCallLogCount)}` },
    ];
}
